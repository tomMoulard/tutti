package email

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

var literal = regexp.MustCompile(`\{(\d+)\}\r\n$`)

// cut is a connection to a server that stops after some lines of its answer.
// It never stops inside a literal, because the IMAP library then has a data
// race of its own.
func cut(t *testing.T, server string) (address string, lines *atomic.Int64) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(func() { _ = l.Close() })
	lines = &atomic.Int64{}
	serve := func(client net.Conn) {
		defer client.Close() //nolint:errcheck // The end of the test.
		up, err := net.Dial("tcp", server)
		if err != nil {
			return
		}
		defer up.Close() //nolint:errcheck // The end of the test.
		go func() { _, _ = io.Copy(up, client); _ = up.Close() }()
		from := bufio.NewReader(up)
		for range lines.Load() {
			line, err := from.ReadString('\n')
			if err != nil {
				return
			}
			for m := literal.FindStringSubmatch(line); m != nil; {
				n, _ := strconv.Atoi(m[1])
				text := make([]byte, n)
				if _, err := io.ReadFull(from, text); err != nil {
					return
				}
				rest, err := from.ReadString('\n')
				if err != nil {
					return
				}
				line += string(text) + rest
				m = literal.FindStringSubmatch(rest)
			}
			if _, err := io.WriteString(client, line); err != nil {
				return
			}
		}
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	return l.Addr().String(), lines
}

// A mail server can close the connection at each point. The connector must
// tell it, and it must not wait without an end.
func TestLostConnections(t *testing.T) {
	s, l := start(t)
	must(t, s.Deliver("INBOX", "From: sam@example.com\nTo: me@example.com\nMessage-ID: <1@x>\nContent-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: text/html\n\n<p>Hi</p>\n--b\nContent-Type: application/pdf; name=a.pdf\nContent-Disposition: attachment; filename=a.pdf\n\nAAAA\n--b--\n"))
	file := listen(t, New(l))().Files[0].Remote
	imapServer, imapLines := cut(t, l.IMAP)
	smtpServer, smtpLines := cut(t, l.SMTP)
	bad := l
	bad.IMAP, bad.SMTP = imapServer, smtpServer
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()

	received := 0
	for n := int64(0); received == 0 && n < 100; n++ {
		imapLines.Store(n)
		c := New(bad)
		c.interval = 10 * time.Millisecond
		err := c.Run(ctx, func(_ context.Context, e connector.Event) error {
			if _, ok := e.(connector.MessageReceived); ok && n > 30 {
				received++
			}
			return nil
		})
		if err == nil || ctx.Err() != nil {
			t.Fatalf("the end after %d lines = %v", n, err)
		}
	}
	// The mail arrived. The next lines are a part of the wait.
	for n := range int64(12) {
		imapLines.Add(1)
		c := New(bad)
		c.interval = 10 * time.Millisecond
		if err := c.Run(ctx, func(context.Context, connector.Event) error { return nil }); err == nil || ctx.Err() != nil {
			t.Fatalf("the end %d lines after the mail = %v", n, err)
		}
	}
	complete := false
	for n := int64(0); !complete && n < 40; n++ {
		imapLines.Store(n)
		_, err := New(bad).Download(ctx, file)
		complete = err == nil
	}
	if !complete {
		t.Error("the download never works")
	}

	// The mail leaves one time, or it fails. A lost copy is not a failed mail.
	message := connector.Outgoing{Ref: "r", ConversationID: "direct:sam@example.com", Body: "Hi"}
	imapLines.Store(1000)
	complete = false
	for n := int64(0); !complete && n < 40; n++ {
		smtpLines.Store(n)
		c := New(bad)
		close(c.ready)
		before := len(s.Sent())
		_, err := c.Send(ctx, message)
		complete = err == nil
		if complete && len(s.Sent()) != before+1 {
			t.Errorf("after %d lines: %v, and %d mails left", n, err, len(s.Sent())-before)
		}
	}
	if !complete {
		t.Error("a mail never leaves")
	}
	for n := range int64(12) {
		imapLines.Store(n)
		c := New(bad)
		close(c.ready)
		if _, err := c.Send(ctx, message); err != nil {
			t.Errorf("a mail without a copy = %v", err)
		}
	}
	if err := New(l).Run(ctx, func(context.Context, connector.Event) error { return io.EOF }); !errors.Is(err, io.EOF) {
		t.Errorf("the hub refused the start = %v", err)
	}
}

func TestNoServer(t *testing.T) {
	_, l := start(t)
	ctx := t.Context()
	good := l
	l.IMAP, l.SMTP = "127.0.0.1:1", "127.0.0.1:1"
	if err := Check(ctx, l); err == nil || errors.Is(err, connector.ErrLogin) {
		t.Errorf("no server = %v", err)
	}
	c := New(l)
	close(c.ready)
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "direct:a@b", Body: "x"}); err == nil {
		t.Error("a mail left without a server")
	}
	if _, err := c.Download(ctx, "{}"); err == nil {
		t.Error("a file came without a server")
	}
	// A normal server that never encrypts. The names are for a server that is
	// not on this computer, so the password must not leave.
	for _, port := range []string{"143", "993"} {
		short, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		if _, err := (Login{IMAP: "localhost.invalid:" + port, SMTP: "localhost.invalid:" + port}).dialSMTP(short); err == nil {
			t.Errorf("port %s works", port)
		}
	}
	for _, place := range []string{"[", `{"Folder":"Nothing"}`, `{"Folder":"INBOX","Validity":999}`} {
		if _, err := New(good).Download(ctx, place); err == nil {
			t.Errorf("download of %s works", place)
		}
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := New(good).Send(stopped, connector.Outgoing{ConversationID: "direct:a@b", Body: "x"}); !errors.Is(err, context.Canceled) {
		t.Errorf("a stopped mail = %v", err)
	}
	if _, err := New(good).Send(ctx, connector.Outgoing{ConversationID: "other", Body: "x"}); err == nil {
		t.Error("a mail to nobody left")
	}
	if _, err := New(good).OpenDirect(ctx, "nobody"); err == nil {
		t.Error("a name is an address")
	}
	for _, err := range []error{New(good).AnswerCall(ctx, ""), New(good).EndCall(ctx, "")} {
		if !errors.Is(err, connector.ErrUnsupported) {
			t.Errorf("a call = %v", err)
		}
	}
}

func TestFindTheServers(t *testing.T) {
	for host, want := range map[string]string{
		"aspmx.l.google.com.": "imap.gmail.com", "mx01.mail.icloud.com.": "mail.me.com", "in1-smtp.messagingengine.com": "fastmail", "x.outlook.com.": "", "mx.example.com": "",
	} {
		s, err := fromMX([]string{host})
		if (want == "") != (err != nil) || !strings.Contains(s.imap, want) {
			t.Errorf("%s = %+v, %v", host, s, err)
		}
	}
	short, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := discover(short, "nothing.invalid"); !errors.Is(err, ErrUnknownServer) {
		t.Errorf("an unknown domain = %v", err)
	}
	if _, err := withPort("a:b:c", "1"); err == nil {
		t.Error("two ports work")
	}
}

func TestMailWithoutTheUsualParts(t *testing.T) {
	if e := (envelope{}); true {
		if _, ok := e.conversation("me@example.com"); ok {
			t.Error("a mail without people is a chat")
		}
	}
	if got := contacts([]imap.Address{{Name: "Group"}, {Mailbox: "a", Host: "b.c"}}); len(got) != 1 {
		t.Errorf("contacts = %+v", got)
	}
	if r := receivers("other:x"); r != nil {
		t.Errorf("receivers = %v", r)
	}
	if p := partsOf(nil); p.text != nil || p.files != nil {
		t.Errorf("parts = %+v", p)
	}
	if s := decode(&imap.BodyStructureSinglePart{Type: "text", Subtype: "plain", Encoding: "nothing"}, []byte("raw")); s != "raw" {
		t.Errorf("an unknown encoding = %q", s)
	}
	if s := body(envelope{}, "", "", false); s != "[Empty mail]" {
		t.Errorf("an empty mail = %q", s)
	}
	if s := core.FirstWords(strings.Repeat("word ", 50)); !strings.HasSuffix(s, "...") || len(s) > 90 {
		t.Errorf("the subject = %q", s)
	}
	if s := refOf("x@y"); s != "" {
		t.Errorf("the ref of a different program = %q", s)
	}
	if s := baseSubject("Re: "); s != "" {
		t.Errorf("the subject of an answer = %q", s)
	}
	group := envelope{from: connector.Contact{Address: "a@b.c"}, others: []connector.Contact{{Address: "me@b.c"}, {Address: "d@b.c"}}}
	if c, ok := group.conversation("me@b.c"); !ok || c.Title != "Email group" {
		t.Errorf("a group without a subject = %+v, %v", c, ok)
	}
	_, raw, err := compose(Login{Address: "me@example.com"}, connector.Outgoing{ConversationID: "direct:a@b.c", Files: []connector.File{{Name: "plan.pdf", MediaType: "application/pdf", Data: []byte("x")}}}, thread{}, time.Now())
	if err != nil || !strings.Contains(string(raw), "Subject: plan.pdf") {
		t.Errorf("a mail with a file only = %s, %v", raw, err)
	}
}
