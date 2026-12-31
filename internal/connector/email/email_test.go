package email

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/connector/email/mailtest"
)

func start(t *testing.T) (*mailtest.Server, Login) {
	t.Helper()
	s, err := mailtest.Start("me@example.com", "right")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	l, err := Prepare(t.Context(), Login{Address: "Me@Example.com", Password: "right", Name: "Tom", IMAP: s.IMAP, SMTP: s.SMTP})
	if err != nil {
		t.Fatal(err)
	}
	return s, l
}

// listen runs a connector and returns its messages.
func listen(t *testing.T, c *Connector) func() connector.MessageReceived {
	t.Helper()
	c.interval = 200 * time.Millisecond
	ctx, stop := context.WithCancel(t.Context())
	events, done := make(chan connector.MessageReceived, 64), make(chan struct{})
	go func() {
		defer close(done)
		_ = c.Run(ctx, func(_ context.Context, e connector.Event) error {
			if m, ok := e.(connector.MessageReceived); ok {
				events <- m
			}
			return nil
		})
	}()
	t.Cleanup(func() { stop(); <-done })
	return func() connector.MessageReceived {
		t.Helper()
		select {
		case m := <-events:
			return m
		case <-time.After(10 * time.Second):
			t.Fatal("no message")
			return connector.MessageReceived{}
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestContract(t *testing.T) {
	_, l := start(t)
	contracttest.Run(t, New(l), "alice@example.com")
}

func TestCheck(t *testing.T) {
	_, l := start(t)
	must(t, Check(t.Context(), l))
	l.Password = "wrong"
	if err := Check(t.Context(), l); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("error = %v, want ErrLogin", err)
	}
	if err := New(l).Run(t.Context(), func(context.Context, connector.Event) error { return nil }); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("Run error = %v, want ErrLogin", err)
	}
}

func TestReceive(t *testing.T) {
	s, l := start(t)
	must(t, s.Receive("Sam Rivera <Sam@Example.com>", "Lunch", "Are you free?", ""))
	next := listen(t, New(l))
	m := next()
	if m.Sender == nil || m.Sender.Name != "Sam Rivera" || m.Conversation.ID != "direct:sam@example.com" || m.Body != "Lunch\n\nAre you free?" {
		t.Errorf("message = %+v", m)
	}
	// This mail arrives while the connector waits.
	must(t, s.Receive("Sam Rivera <sam@example.com>", "Re: Lunch", "Friday?\n\nOn Monday, me wrote:\n> hello", "x@y"))
	if m := next(); m.Body != "Friday?" {
		t.Errorf("body = %q", m.Body)
	}
}

func TestSendAnswersTheLastMail(t *testing.T) {
	s, l := start(t)
	must(t, s.Receive("sam@example.com", "Déjeuner", "Hi", ""))
	c := New(l)
	next := listen(t, c)
	first := next()
	id, err := c.Send(t.Context(), connector.Outgoing{Ref: "r1", ConversationID: "direct:sam@example.com", Body: "Yes, à midi\nTom"})
	must(t, err)
	if echo := next(); echo.Sender != nil || echo.Ref != "r1" || echo.ExternalID != id || echo.Body != "Yes, à midi\nTom" {
		t.Errorf("echo = %+v", echo)
	}
	sent := s.Sent()
	if len(sent) != 1 || strings.Join(sent[0].To, ",") != "sam@example.com" {
		t.Fatalf("sent = %+v", sent)
	}
	for _, want := range []string{"In-Reply-To: <" + first.ExternalID + ">", "From: \"Tom\" <me@example.com>", "Subject: Re: =?utf-8?q?D=C3=A9jeuner?="} {
		if !strings.Contains(sent[0].Raw, want) && !strings.Contains(sent[0].Raw, strings.ReplaceAll(want, "Re: =?utf-8?q?", "=?utf-8?q?Re:_")) {
			t.Errorf("no %q in:\n%s", want, sent[0].Raw)
		}
	}
}

func TestNewThreadAnswersNoMail(t *testing.T) {
	s, l := start(t)
	must(t, s.Receive("sam@example.com", "Lunch", "Hi", ""))
	c := New(l)
	listen(t, c)()
	_, err := c.Send(t.Context(), connector.Outgoing{Ref: "r1", ConversationID: "direct:sam@example.com", Body: "The invoice", NewThread: true})
	must(t, err)
	if raw := s.Sent()[0].Raw; strings.Contains(raw, "In-Reply-To") || !strings.Contains(raw, "Subject: The invoice") {
		t.Errorf("the mail is an answer:\n%s", raw)
	}
	_, err = c.Send(t.Context(), connector.Outgoing{Ref: "r2", ConversationID: "direct:sam@example.com", Body: "Here it is", NewThread: true, Subject: "Invoice 114"})
	must(t, err)
	if raw := s.Sent()[1].Raw; !strings.Contains(raw, "Subject: Invoice 114") {
		t.Errorf("the mail has a different subject:\n%s", raw)
	}
}

func TestRefusedMailFails(t *testing.T) {
	s, l := start(t)
	c := New(l)
	listen(t, c)
	s.Refuse(errors.New("no such person"))
	_, err := c.Send(t.Context(), connector.Outgoing{Ref: "r1", ConversationID: "direct:sam@example.com", Body: "Hi"})
	if err == nil || !strings.Contains(err.Error(), "no such person") {
		t.Errorf("error = %v", err)
	}
	if len(s.Sent()) != 0 {
		t.Error("the mail left")
	}
}

func TestGroup(t *testing.T) {
	s, l := start(t)
	must(t, s.Deliver("INBOX", "From: Bob <bob@example.com>\nTo: me@example.com, Alice <alice@example.com>\nSubject: Re: Trip\nIn-Reply-To: <a@b>\nMessage-ID: <g1@b>\n\nI am in."))
	c := New(l)
	next := listen(t, c)
	m := next()
	if m.Conversation.Peer != nil || m.Conversation.ID != "group:alice@example.com,bob@example.com" || m.Conversation.Title != "Trip" || len(m.Conversation.Members) != 2 {
		t.Fatalf("conversation = %+v", m.Conversation)
	}
	_, err := c.Send(t.Context(), connector.Outgoing{Ref: "r2", ConversationID: m.Conversation.ID, Body: "Me too"})
	must(t, err)
	if to := strings.Join(s.Sent()[0].To, ","); to != "alice@example.com,bob@example.com" {
		t.Errorf("to = %s", to)
	}
	if echo := next(); echo.Conversation.ID != m.Conversation.ID || echo.Ref != "r2" {
		t.Errorf("echo = %+v", echo)
	}
}

func TestOnlyMailFromPeople(t *testing.T) {
	s, l := start(t)
	for _, raw := range []string{
		"From: shop@example.com\nTo: me@example.com\nList-Unsubscribe: <https://x>\n\nSale",
		"From: no-reply@example.com\nTo: me@example.com\n\nYour code",
		"From: bot@example.com\nTo: me@example.com\nPrecedence: bulk\n\nNews",
		"From: me@example.com\nTo: bob@example.com\n\nA false mail in the name of the owner",
	} {
		must(t, s.Deliver("INBOX", raw))
	}
	must(t, s.Deliver("INBOX", "From: Mail <mailer-daemon@example.com>\nTo: me@example.com\nAuto-Submitted: auto-replied\n\nYour mail did not arrive"))
	if m := listen(t, New(l))(); m.Sender.Address != "mailer-daemon@example.com" {
		t.Errorf("message = %+v", m)
	}
}

func TestHiddenCopyAndAlias(t *testing.T) {
	for _, to := range []string{"undisclosed-recipients:;", "tom@other.example", "me+shop@example.com"} {
		s, l := start(t)
		must(t, s.Deliver("INBOX", "From: sam@example.com\nTo: "+to+"\nMessage-ID: <1@x>\n\nHi"))
		if m := listen(t, New(l))(); m.Conversation.ID != "direct:sam@example.com" {
			t.Errorf("to %s: conversation = %q", to, m.Conversation.ID)
		}
	}
}

func TestMultipart(t *testing.T) {
	s, l := start(t)
	must(t, s.Deliver("INBOX", `From: =?iso-8859-1?q?Andr=E9?= <andre@example.com>
To: me@example.com
Subject: =?utf-8?b?w4l0w6k=?=
Message-ID: <m1@x>
Content-Type: multipart/mixed; boundary=out

--out
Content-Type: multipart/alternative; boundary=in

--in
Content-Type: text/html; charset=iso-8859-1
Content-Transfer-Encoding: quoted-printable

<style>p{}</style><p>=C0 bient=F4t &amp; merci</p><p>See <a href=3D"https://example.com/a">this</a></p>
--in--
--out
Content-Type: application/pdf; name="plan.pdf"
Content-Disposition: attachment; filename="plan.pdf"
Content-Transfer-Encoding: base64

AAAA
--out--
`))
	c := New(l)
	m := listen(t, c)()
	want := "Été\n\nÀ bientôt & merci\n\nSee this (https://example.com/a)"
	if m.Sender.Name != "André" || m.Body != want {
		t.Errorf("name = %q, body = %q, want %q", m.Sender.Name, m.Body, want)
	}
	if len(m.Files) != 1 || m.Files[0].Name != "plan.pdf" || m.Files[0].MediaType != "application/pdf" || m.Seen {
		t.Fatalf("message = %+v", m)
	}
	data, err := c.Download(t.Context(), m.Files[0].Remote)
	must(t, err)
	if string(data) != "\x00\x00\x00" {
		t.Errorf("content = %q", data)
	}
}

func TestAnswerToAnOlderMail(t *testing.T) {
	s, l := start(t)
	must(t, s.Receive("sam@example.com", "First", "one", ""))
	must(t, s.Receive("sam@example.com", "Second", "two", ""))
	c := New(l)
	next := listen(t, c)
	first := next()
	next()
	_, err := c.Send(t.Context(), connector.Outgoing{Ref: "r1", ConversationID: "direct:sam@example.com", Body: "to one", ReplyTo: first.ExternalID})
	must(t, err)
	if raw := s.Sent()[0].Raw; !strings.Contains(raw, "In-Reply-To: <"+first.ExternalID+">") || !strings.Contains(raw, "Subject: Re: First") {
		t.Errorf("mail = %s", raw)
	}
	if echo := next(); echo.ReplyTo != first.ExternalID || !echo.InChat {
		t.Errorf("echo = %+v", echo)
	}
}

func TestAnswerComesAfterItsQuestion(t *testing.T) {
	c := New(Login{})
	asked := time.Date(2026, 1, 5, 9, 0, 0, 700, time.UTC)
	c.remember("x", thread{at: asked, references: []string{"q"}})
	early := asked.Add(-time.Second)
	if got := c.afterQuestion(envelope{at: early, references: []string{"a", "q"}}); !got.After(asked) {
		t.Errorf("the answer is at %s", got)
	}
	if got := c.afterQuestion(envelope{at: early, references: []string{"other"}}); !got.Equal(early) {
		t.Errorf("another mail moved to %s", got)
	}
}

// Only the selected people get an answer, and the mail names them.
func TestSelectedReceivers(t *testing.T) {
	s, l := start(t)
	must(t, s.Deliver("INBOX", "From: Bob <bob@example.com>\nTo: me@example.com, Dan <dan@example.com>\nCc: Alice <alice@example.com>, me+x@example.com, dan@example.com\nSubject: Trip\nMessage-ID: <g1@b>\n\nWho comes?"))
	c := New(l)
	next := listen(t, c)
	m := next()
	var got []string
	for _, r := range m.Receivers {
		name := "me"
		if r.Contact != nil {
			name = r.Contact.Address
		}
		if r.Copy {
			name += " copy"
		}
		got = append(got, name)
	}
	if strings.Join(got, ",") != "me,dan@example.com,alice@example.com copy" || m.Subject != "Trip" {
		t.Errorf("receivers = %v, subject = %q", got, m.Subject)
	}
	contact := func(address, name string) *connector.Contact {
		return &connector.Contact{Address: address, Name: name}
	}
	_, err := c.Send(t.Context(), connector.Outgoing{
		Ref: "r1", ConversationID: m.Conversation.ID, Body: "Me", ReplyTo: "g1@b", Subject: "Trip",
		Receivers: []connector.Receiver{{Contact: contact("bob@example.com", "Bob")}, {Contact: contact("eve@example.com", "eve@example.com"), Copy: true}},
	})
	must(t, err)
	raw := s.Sent()[0].Raw
	if to := strings.Join(s.Sent()[0].To, ","); to != "bob@example.com,eve@example.com" {
		t.Errorf("to = %s", to)
	}
	for _, want := range []string{"To: \"Bob\" <bob@example.com>", "Cc: <eve@example.com>", "Subject: Re: Trip", "In-Reply-To: <g1@b>"} {
		if !strings.Contains(raw, want) {
			t.Errorf("the mail has no %q:\n%s", want, raw)
		}
	}
	// The next mail to everyone does not answer the mail to some of them.
	next()
	_, err = c.Send(t.Context(), connector.Outgoing{Ref: "r2", ConversationID: m.Conversation.ID, Body: "All", ReplyTo: "old@b", Subject: "Trip", Receivers: []connector.Receiver{{Contact: contact("bob@example.com", "Bob")}}})
	must(t, err)
	if raw := s.Sent()[1].Raw; !strings.Contains(raw, "Subject: Re: Trip") || !strings.Contains(raw, "In-Reply-To: <old@b>") {
		t.Errorf("mail = %s", raw)
	}
}

func TestOlder(t *testing.T) {
	s, l := start(t)
	old := func(folder, from, to, subject string, days int) {
		t.Helper()
		at := time.Now().AddDate(0, 0, -days)
		must(t, s.DeliverAt(folder, fmt.Sprintf("From: %s\nTo: %s\nSubject: %s\nMessage-ID: <%s-%d@x>\nContent-Type: text/plain\n\nHi\n", from, to, subject, folder, days), at))
	}
	const me = "me@example.com"
	for i := range batchSize + 10 {
		old("INBOX", "sam@example.com", me, "from Sam", 200-i)
	}
	old("INBOX", "alice@example.com", me, "private", 100)
	old("INBOX", "alice@example.com", me+", sam@example.com", "a group", 100)
	old("Sent", me, "sam@example.com", "to Sam", 1000)
	c := New(l)
	read := func(conv string, before connector.Place) connector.Page {
		t.Helper()
		page, err := c.Older(t.Context(), conv, before)
		must(t, err)
		for i, e := range page.Events[min(1, len(page.Events)):] {
			if timeOf(e).Before(timeOf(page.Events[i])) {
				t.Error("the oldest mail is not first")
			}
		}
		return page
	}
	first := read("direct:sam@example.com", connector.Place{ID: "simulated-1@example.com", At: time.Now()})
	if len(first.Events) != batchSize+1 || first.Next == nil {
		t.Fatalf("the first page has %d mails, next %v", len(first.Events), first.Next)
	}
	// The inbox has more after its oldest mail of this page. The mail of the
	// other folder is much older, and that folder is complete.
	if age := time.Since(first.Next.At); age > 201*24*time.Hour {
		t.Errorf("the next page starts %s ago", age)
	}
	if last := read("direct:sam@example.com", *first.Next); len(last.Events) != 10 && len(last.Events) != 11 || last.Next != nil {
		t.Errorf("the last page has %d mails, next %v", len(last.Events), last.Next)
	}
	page := read("group:alice@example.com,sam@example.com", connector.Place{At: time.Now()})
	if len(page.Events) != 1 || page.Events[0].(connector.MessageReceived).Subject != "a group" {
		t.Errorf("the group = %+v", page.Events)
	}
	if page := read("direct:nobody@example.com", connector.Place{At: time.Now()}); len(page.Events) != 0 || page.Next != nil {
		t.Errorf("nobody = %+v", page)
	}
	if _, err := c.Older(t.Context(), "unknown", connector.Place{}); err == nil {
		t.Error("an unknown conversation is not an error")
	}
	l.Password = "wrong"
	if _, err := New(l).Older(t.Context(), "direct:sam@example.com", connector.Place{}); err == nil {
		t.Error("a wrong password is not an error")
	}
}

// The simulated server announces a mail that arrives just before the wait. A
// real server does it too, and without it a mail waits for the next interval.
func TestMailJustBeforeTheWait(t *testing.T) {
	s, l := start(t)
	changed := make(chan struct{}, 8)
	client, err := l.dialIMAP(t.Context(), func() { changed <- struct{}{} })
	must(t, err)
	defer func() { _ = client.Close() }()
	_, err = client.Select("INBOX", nil).Wait()
	must(t, err)
	must(t, client.Noop().Wait())
	for len(changed) > 0 {
		<-changed
	}
	must(t, s.Receive("Sam Rivera <sam@example.com>", "Lunch", "Are you free?", ""))
	idle, err := client.Idle()
	must(t, err)
	select {
	case <-changed:
	case <-time.After(5 * time.Second):
		t.Error("the server did not announce the mail")
	}
	must(t, idle.Close())
	must(t, idle.Wait())
}

// A folder with old mail only stays closed: the second read must not take the
// mail of all the years.
func TestOldMailStaysOut(t *testing.T) {
	s, l := start(t)
	old := "From: sam@example.com\nTo: me@example.com\nSubject: Old\nMessage-ID: <old@x>\nContent-Type: text/plain\n\nLast year\n"
	must(t, s.DeliverAt("INBOX", old, time.Now().Add(-60*24*time.Hour)))
	c := New(l)
	next := listen(t, c)
	select {
	case <-c.ready:
	case <-time.After(10 * time.Second):
		t.Fatal("the first read never ends")
	}
	must(t, s.Receive("sam@example.com", "New", "Today", ""))
	if m := next(); m.Body != "New\n\nToday" {
		t.Errorf("message = %q, want the new mail only", m.Body)
	}
}

// A second run continues after the last mail. It does not read the month again.
func TestSecondRunReadsNewMailOnly(t *testing.T) {
	s, l := start(t)
	must(t, s.Receive("sam@example.com", "One", "First", ""))
	c := New(l)
	c.interval = 50 * time.Millisecond
	run := func() []string {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		var bodies []string
		err := c.Run(ctx, func(_ context.Context, e connector.Event) error {
			if m, ok := e.(connector.MessageReceived); ok {
				bodies = append(bodies, m.Body)
				stop()
			}
			return nil
		})
		if ctx.Err() == nil {
			t.Fatalf("Run = %v", err)
		}
		return bodies
	}
	if got := run(); len(got) != 1 || got[0] != "One\n\nFirst" {
		t.Fatalf("first run = %q", got)
	}
	must(t, s.Receive("sam@example.com", "Two", "Second", ""))
	if got := run(); len(got) != 1 || got[0] != "Two\n\nSecond" {
		t.Errorf("second run = %q, want the new mail only", got)
	}
}

// The hub starts the same connector again when the user wants older mail.
func TestLongerPeriodReadsAgain(t *testing.T) {
	s, l := start(t)
	old := "From: sam@example.com\nTo: me@example.com\nSubject: Old\nMessage-ID: <old@x>\nContent-Type: text/plain\n\nTwo months ago\n"
	must(t, s.DeliverAt("INBOX", old, time.Now().AddDate(0, 0, -60)))
	must(t, s.Receive("sam@example.com", "New", "Today", ""))
	c := New(l)
	run := func(last string) (bodies []string) {
		ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
		defer stop()
		_ = c.Run(ctx, func(_ context.Context, e connector.Event) error {
			if m, ok := e.(connector.MessageReceived); ok {
				if bodies = append(bodies, m.Body); m.Body == last {
					stop()
				}
			}
			return nil
		})
		return bodies
	}
	if got := run("New\n\nToday"); len(got) != 1 {
		t.Fatalf("first run = %q, want the new mail only", got)
	}
	c.ReadBack(90 * 24 * time.Hour)
	if got := run("New\n\nToday"); len(got) != 2 || got[0] != "Old\n\nTwo months ago" {
		t.Errorf("a longer period = %q, want the old mail also", got)
	}
	c.ReadBack(0)
	must(t, s.Receive("sam@example.com", "Next", "Later", ""))
	if got := run("Next\n\nLater"); len(got) != 1 {
		t.Errorf("a shorter period = %q, want the next mail only", got)
	}
}
