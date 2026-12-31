package hub

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/webpush"
)

func TestNameAndTypeOfAFile(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`C:\Users\x\plan.pdf`: "plan.pdf", "../../etc/passwd": "passwd", "a\x00b\n.txt": "ab.txt", "": "file", "/": "file",
		strings.Repeat("a", 300) + ".txt": strings.Repeat("a", 196) + ".txt",
	} {
		if got := cleanName(in); got != want {
			t.Errorf("cleanName(%q) = %q", in, got)
		}
	}
	for in, want := range map[[2]string]string{
		{"image/png; x=1", "a"}: "image/png", {"", "a.png"}: "image/png", {"application/octet-stream", "a.unknown"}: "application/octet-stream",
	} {
		if got := cleanType(in[0], in[1]); got != want {
			t.Errorf("cleanType(%q) = %q", in, got)
		}
	}
	for code, want := range map[connect.Code]int{
		connect.CodeNotFound: 404, connect.CodePermissionDenied: 403, connect.CodeUnavailable: 502, connect.CodeInternal: 500,
	} {
		w := httptest.NewRecorder()
		if httpError(w, connect.NewError(code, errors.New("no"))); w.Code != want {
			t.Errorf("%s = %d", code, w.Code)
		}
	}
}

func TestLimitsOfANetwork(t *testing.T) {
	t.Parallel()
	caps := connector.Capabilities{OneFile: true, NoCaption: true}
	for _, x := range []struct {
		files int
		voice bool
		text  string
		good  bool
	}{{0, false, "text", true}, {1, false, "", true}, {2, false, "", false}, {1, false, "text", false}, {1, true, "text", true}} {
		e := envelope{files: make([]string, x.files), voice: x.voice}
		if err := checkFiles("imessage", caps, e, x.text, x.text); (err == nil) != x.good {
			t.Errorf("%+v = %v", x, err)
		}
	}
}

func TestRuleOfANetwork(t *testing.T) {
	t.Parallel()
	no := false
	s := &tuttiv1.Settings{TypingSignal: true, ReadReceipts: true, NetworkRules: map[string]*tuttiv1.NetworkRules{
		"slack": {TypingSignal: &no, ReadReceipts: &no, ReplyLanguage: "German"},
	}}
	if sendsTyping(s, "slack") || !sendsTyping(s, "sms") || sendsReceipts(s, "slack") || !sendsReceipts(s, "sms") {
		t.Error("the rule of the network does not win")
	}
	if languageRule(s, "slack", nil) != "in German" || languageRule(s, "sms", nil) != "in the language of the conversation" {
		t.Error("the language of the network does not win")
	}
	s.ReplyLanguage = "French"
	if languageRule(s, "slack", nil) != "in German" || languageRule(s, "sms", nil) != "in French" {
		t.Error("the language for everywhere is wrong")
	}
	if got := languageRule(s, "slack", &tuttiv1.ChatOptions{ReplyLanguages: []string{"English", "German"}}); got != "in English or German" {
		t.Errorf("the languages of the chat = %q", got)
	}
	if list, more := oldestFirst([]*tuttiv1.Message{{Id: "3"}, {Id: "2"}, {Id: "1"}}, 3); !more || len(list) != 2 || list[0].Id != "2" {
		t.Errorf("messages = %v, %v", list, more)
	}
	if page(0) != defaultLimit+1 || page(9999) != defaultLimit+1 || page(2) != 3 {
		t.Error("the limit of a page")
	}
}

func TestQuietLog(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	l := slog.New(warnOnly{slog.NewTextHandler(&out, nil)}).With("a", 1).WithGroup("g")
	l.Info("routine")
	l.Warn("problem")
	if s := out.String(); strings.Contains(s, "routine") || !strings.Contains(s, "problem") {
		t.Errorf("log = %s", s)
	}
}

// A client that does not read its events must not stop the hub.
func TestSlowClient(t *testing.T) {
	t.Parallel()
	h := &Hub{}
	ch, stop := h.bus.subscribe()
	defer stop()
	for range cap(ch) + 5 {
		h.bus.directory()
	}
	n := 0
	for range ch {
		n++
	}
	if n != cap(ch) {
		t.Errorf("%d events", n)
	}
}

// Requests from many addresses must not end the wait of a device that tried
// too many passwords.
func TestManyDevicesDoNotEndTheWaitOfAGuesser(t *testing.T) {
	t.Parallel()
	var g guesses
	wrong := func() bool { return false }
	for range maxFailures {
		if err := g.check("attacker", "a", wrong); !errors.Is(err, errWrongLogin) {
			t.Fatalf("a wrong password = %v", err)
		}
	}
	for i := range maxGuessers + 10 {
		if err := g.check(fmt.Sprint("device ", i), "a", wrong); !errors.Is(err, errWrongLogin) {
			t.Fatalf("device %d = %v", i, err)
		}
	}
	if err := g.check("attacker", "a", wrong); !errors.Is(err, errManyGuesses) {
		t.Errorf("the device that must wait = %v", err)
	}
	if len(g.by) > maxGuessers {
		t.Errorf("the memory holds %d devices", len(g.by))
	}
	if err := g.check("device 1", "a", func() bool { return true }); err != nil {
		t.Errorf("the right password = %v", err)
	}
}

func TestSplitLanguage(t *testing.T) {
	t.Parallel()
	for _, x := range []struct{ text, answer, body, from string }{
		{"Bonjour", "[French]\nHello", "Hello", "French"},
		{"Bonjour", " [French] Hello\nyou", "Hello\nyou", "French"},
		{"Hoi", "[Swiss German]\n\nHello", "Hello", "Swiss German"},
		{"[Photo] La porte", "[Photo] The door", "[Photo] The door", ""},
		{"Bonjour", "Hello", "Hello", ""},
		{"[12]\nBonjour", "[12]\nHello", "[12]\nHello", ""},
		// The first line of the text is in brackets, for example the subject.
		{"[Facture]\n\nBonjour", "[Invoice]\n\nHello", "[Invoice]\n\nHello", ""},
		{"[Facture]\n\nBonjour", "[French]\n[Invoice]\n\nHello", "[Invoice]\n\nHello", "French"},
		{"[Faktura]\n\nHej", "[Swedish]\n[Invoice]\n\nHello", "[Invoice]\n\nHello", "Swedish"},
	} {
		if body, from := splitLanguage(x.answer, x.text); body != x.body || from != x.from {
			t.Errorf("splitLanguage(%q, %q) = %q, %q", x.answer, x.text, body, from)
		}
	}
}

// Two devices can start a download at the same moment. Each download that loses
// its place must stop, or the hub waits for it at its end.
func TestDownloadsThatStartTogether(t *testing.T) {
	t.Parallel()
	var l localModelDownload
	var calls sync.WaitGroup
	for range 1000 {
		calls.Go(func() {
			l.start(core.LocalModels[0], func(ctx context.Context, _ *download) { <-ctx.Done() })
		})
	}
	calls.Wait()
	ended := make(chan struct{})
	go func() {
		l.end()
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("a download that nobody can stop still runs")
	}
	l.start(core.LocalModels[0], func(context.Context, *download) { t.Error("a download after the end") })
}

// The memory of the hub holds a small number of letters, for one day at most.
// testLines returns the lines of a user, and a way to send them a letter.
func testLines(t *testing.T) (*lines, func(session, endpoint, messageID string)) {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var l lines
	return &l, func(session, endpoint, messageID string) {
		t.Helper()
		d := webpush.Device{Endpoint: endpoint, Key: key.PublicKey().Bytes(), Auth: make([]byte, 16)}
		if err := l.send([]byte(session), d, messageID, []byte("text")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLettersForAPhoneThatIsAway(t *testing.T) {
	t.Parallel()
	l, send := testLines(t)
	for range maxLetters + 10 {
		send("away", "one", "")
	}
	if n := len(l.by["away"].letters); n != maxLetters {
		t.Errorf("%d letters wait", n)
	}
	send("open", "one", "")
	c := l.open(t.Context(), []byte("open"), "one")
	l.dropOld(time.Now().Add(letterTime + time.Minute))
	if len(l.by) != 1 || len(c.after("")) != 0 {
		t.Errorf("after one day: %+v", l.by)
	}
	c.end()
	if l.dropOld(time.Now()); len(l.by) != 0 {
		t.Errorf("without a connection: %+v", l.by)
	}
	if l.send([]byte("away"), webpush.Device{Endpoint: "one"}, "", nil) == nil {
		t.Error("a phone without a key gets a letter")
	}
}

func TestOldLettersDoNotArrive(t *testing.T) {
	t.Parallel()
	l, send := testLines(t)
	send("away", "one", "")
	l.by["away"].letters[0].at = time.Now().Add(-letterTime - time.Minute)
	if c := l.open(t.Context(), []byte("away"), "one"); len(c.after("")) != 0 {
		t.Error("the phone gets a letter of the last week")
	}
}

func TestLateLetterToAnOldAddress(t *testing.T) {
	t.Parallel()
	l, send := testLines(t)
	c := l.open(t.Context(), []byte("phone"), "new")
	send("phone", "old", "")
	if c.ctx.Err() != nil || len(c.after("")) != 0 {
		t.Error("a letter to the old address changes the connection")
	}
	send("phone", "new", "")
	if len(c.after("")) != 1 {
		t.Error("a letter to the new address does not arrive")
	}
}

func TestLinesOfManyPhones(t *testing.T) {
	t.Parallel()
	l, send := testLines(t)
	c := l.open(t.Context(), []byte("open"), "one")
	for i := range maxLines + 5 {
		send(fmt.Sprint("away", i), "one", "")
	}
	if len(l.by) != maxLines {
		t.Errorf("%d phones have a line", len(l.by))
	}
	if l.by["away0"] != nil || l.by[fmt.Sprint("away", maxLines+4)] == nil || c.ctx.Err() != nil {
		t.Error("a different phone than the one that waits longest lost its line")
	}
}
