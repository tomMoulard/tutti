package phonesms_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/connector/phonesms"
	"github.com/tomMoulard/tutti/internal/connector/phonesms/phonesmstest"
)

const sam = "+33600000001"

var quick = phonesms.Times{
	Sign: 50 * time.Millisecond, Away: 100 * time.Millisecond, Change: 500 * time.Millisecond,
	Take: 2 * time.Second, Answer: 300 * time.Millisecond,
}

// start returns a phone and its connector, which are not connected.
func start(t *testing.T) (*phonesmstest.Phone, *phonesms.Connector) {
	t.Helper()
	phones := phonesms.New(quick)
	server := httptest.NewServer(phones)
	t.Cleanup(server.Close)
	phone := phonesmstest.New(t, server.URL, "a")
	login, err := phones.Start(phone.Secret)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(login.Phone, phone.Secret) {
		t.Error("the login has the secret of the phone")
	}
	return phone, phones.Open(login)
}

// run runs a connector, and gives its events and its end.
func run(t *testing.T, c connector.Connector) (events chan connector.Event, ended chan error) {
	t.Helper()
	events, ended = make(chan connector.Event, 100), make(chan error, 1)
	go func() {
		ended <- c.Run(t.Context(), func(_ context.Context, e connector.Event) error {
			events <- e
			return nil
		})
	}()
	return events, ended
}

func next[T any](t *testing.T, from <-chan T) T {
	t.Helper()
	select {
	case x := <-from:
		return x
	case <-time.After(5 * time.Second):
		t.Fatal("nothing arrived")
		panic("no return")
	}
}

func message(t *testing.T, events chan connector.Event) connector.MessageReceived {
	t.Helper()
	m, ok := next(t, events).(connector.MessageReceived)
	if !ok {
		t.Fatal("this is not a message")
	}
	return m
}

func connected(t *testing.T, phone *phonesmstest.Phone, c connector.Connector) (chan connector.Event, chan error, func()) {
	t.Helper()
	_, end := phone.Connect()
	events, ended := run(t, c)
	if e, ok := next(t, events).(connector.Connected); !ok {
		t.Fatalf("the first event is %+v", e)
	}
	return events, ended, end
}

func TestContract(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	phone.Connect()
	contracttest.Run(t, c, sam)
}

func TestMessagesArrive(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	old := time.Now().Add(-10 * 24 * time.Hour)
	phone.Has(phonesmstest.SMS{Address: "06 00 00 00 01", Body: "too old", At: old.Add(-40 * 24 * time.Hour).UnixMilli()})
	phone.Has(phonesmstest.SMS{Address: "06 00 00 00 01", Body: "old", At: old.UnixMilli(), Read: true})
	events, _, _ := connected(t, phone, c)
	m := message(t, events)
	if m.Body != "old" || m.Sender == nil || m.Sender.Address != sam || m.Sender.Phone != sam || m.Conversation.ID != sam || !m.Seen || m.At.UnixMilli() != old.UnixMilli() {
		t.Errorf("the old message = %+v", m)
	}
	phone.Receive("Shop", "a code")
	if m := message(t, events); m.Sender.Address != "Shop" || m.Sender.Phone != "" || m.Seen {
		t.Errorf("a sender without a number = %+v", m)
	}
	phone.Has(phonesmstest.SMS{Address: sam, Body: "from the phone", At: time.Now().UnixMilli(), Mine: true})
	phone.Report()
	if m := message(t, events); m.Sender != nil || m.Conversation.Peer.Address != sam {
		t.Errorf("a message of the owner = %+v", m)
	}
}

func send(t *testing.T, c connector.Connector, body string) (string, error) {
	t.Helper()
	return c.Send(t.Context(), connector.Outgoing{Ref: "ref", ConversationID: sam, Body: body})
}

func TestSendTellsWhatOccurred(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	connected(t, phone, c)
	phone.Refuse = "The phone has no network."
	if _, err := send(t, c, "one"); err == nil || err.Error() != phone.Refuse || !connector.DidNotLeave(err) {
		t.Errorf("without a network: %v", err)
	}
	phone.Unsure = true
	if _, err := send(t, c, "two"); err == nil || connector.DidNotLeave(err) {
		t.Errorf("a part left: %v", err)
	}
	phone.Refuse, phone.Forgets = "", true
	if id, err := send(t, c, "three"); err != nil || id != "ref" {
		t.Errorf("a phone that does not keep it: %q, %v", id, err)
	}
	phone.Lose()
	if _, err := send(t, c, "four"); err == nil || !strings.Contains(err.Error(), "possibly sent") || connector.DidNotLeave(err) {
		t.Errorf("without an answer: %v", err)
	}
	if got := phone.Sent(); !slices.Equal(got, []string{sam + ":three", sam + ":four"}) {
		t.Errorf("the phone sent %q", got)
	}
}

func TestAnOrderThatThePhoneDidNotTakeNeverLeaves(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	_, ended, _ := connected(t, phone, c)
	phone.Sleep(true)
	if _, err := send(t, c, "one"); !connector.DidNotLeave(err) {
		t.Errorf("a phone that sleeps: %v", err)
	}
	if err := next(t, ended); err == nil {
		t.Error("the connection to a phone that sleeps stays")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: sam, Body: "two"}); !connector.DidNotLeave(err) || !errors.Is(err, context.Canceled) {
		t.Errorf("a send that stops: %v", err)
	}
	phone.Sleep(false)
	phone.Report()
	if got := phone.Sent(); len(got) > 0 {
		t.Errorf("the phone sent %q later", got)
	}
}

func TestASendThatStopsAfterThePhoneTookIt(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	connected(t, phone, c)
	phone.Lose()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: sam, Body: "one"}); err == nil || connector.DidNotLeave(err) {
		t.Errorf("Send = %v", err)
	}
}

func TestOlderMessages(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	first := time.Now().Add(-100 * 24 * time.Hour)
	for i := range 60 {
		phone.Has(phonesmstest.SMS{Address: "0600000001", Body: fmt.Sprint(i), At: first.Add(time.Duration(i) * time.Minute).UnixMilli()})
	}
	phone.Has(phonesmstest.SMS{Address: "0700000001", Body: "a different person", At: first.Add(59 * time.Minute).UnixMilli()})
	connected(t, phone, c)
	page, err := c.Older(t.Context(), sam, connector.Place{At: time.Now()})
	if err != nil || page.Next == nil || len(page.Events) != 49 {
		t.Fatalf("the first page has %d messages, then %v: %v", len(page.Events), page.Next, err)
	}
	if last := page.Events[48].(connector.MessageReceived); last.Body != "59" {
		t.Errorf("the last message = %+v", last)
	}
	page, err = c.Older(t.Context(), sam, *page.Next)
	if err != nil || page.Next != nil || page.Events[0].(connector.MessageReceived).Body != "0" {
		t.Errorf("the second page = %+v, %v", page, err)
	}
	c.Forget(t.Context()) //nolint:errcheck // It has no error.
	if _, err := c.Older(t.Context(), sam, connector.Place{At: time.Now()}); err == nil {
		t.Error("a phone that is gone gives messages")
	}
}

func TestALongerPeriodReadsAgain(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	phone.Has(phonesmstest.SMS{Address: sam, Body: "old", At: time.Now().Add(-60 * 24 * time.Hour).UnixMilli()})
	events, _, _ := connected(t, phone, c)
	c.ReadBack(90 * 24 * time.Hour)
	phone.Report()
	if m := message(t, events); m.Body != "old" {
		t.Errorf("message = %+v", m)
	}
}

func TestAPhoneThatChangesItsNetworkStaysConnected(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	_, ended, _ := connected(t, phone, c)
	second, end := phone.Connect()
	time.Sleep(200 * time.Millisecond)
	select {
	case err := <-ended:
		t.Fatalf("the run ended: %v", err)
	case status := <-second:
		t.Fatalf("the new connection ended: %d", status)
	default:
	}
	end()
	if err := next(t, ended); err == nil || !strings.Contains(err.Error(), "does not answer") {
		t.Errorf("a phone that is away: %v", err)
	}
}

// After two runs in vain, the next one waits, so the phone finds it at once.
func TestRunWaitsForThePhone(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	for range 2 {
		_, ended := run(t, c)
		if err := next(t, ended); err == nil {
			t.Error("a run without a phone has no error")
		}
	}
	events, ended := run(t, c)
	select {
	case err := <-ended:
		t.Fatalf("the third run ended: %v", err)
	case <-time.After(3 * quick.Away):
	}
	phone.Connect()
	if _, ok := next(t, events).(connector.Connected); !ok {
		t.Error("the phone is not connected")
	}
}

func TestRunEndsWhenTheHubDoesNotListen(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	phone.Connect()
	no := errors.New("no")
	if err := c.Run(t.Context(), func(context.Context, connector.Event) error { return no }); !errors.Is(err, no) {
		t.Errorf("Run = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	err := c.Run(ctx, func(context.Context, connector.Event) error {
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run after a stop = %v", err)
	}
}

func TestAReportBeforeTheHubListensComesAgain(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	phone.Has(phonesmstest.SMS{Address: sam, Body: "early", At: time.Now().UnixMilli()})
	reported := make(chan struct{})
	go func() {
		phone.Report()
		close(reported)
	}()
	time.Sleep(100 * time.Millisecond)
	events, _ := run(t, c)
	phone.Connect()
	next(t, events)
	if m := message(t, events); m.Body != "early" {
		t.Errorf("message = %+v", m)
	}
	next(t, reported)
}

// The hub refuses the messages, and the phone hangs up before the answer.
func TestAPhoneThatHangsUpGetsNoOrder(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	phone.Connect()
	listens, asked := make(chan struct{}), make(chan struct{})
	go c.Run(t.Context(), func(ctx context.Context, e connector.Event) error { //nolint:errcheck // The test ends it.
		if _, ok := e.(connector.Connected); ok {
			close(listens)
			return nil
		}
		close(asked)
		<-ctx.Done()
		return ctx.Err()
	})
	next(t, listens)
	phone.Sleep(true)
	sent := make(chan error, 1)
	go func() {
		_, err := c.Send(t.Context(), connector.Outgoing{Ref: "ref", ConversationID: sam, Body: "one"})
		sent <- err
	}()
	time.Sleep(100 * time.Millisecond) // The order waits.
	ctx, hangUp := context.WithCancel(t.Context())
	go func() {
		<-asked
		hangUp()
	}()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, phone.URL+phonesms.Path, strings.NewReader(`{"messages": [{"address": "Shop"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+phone.Secret)
	if res, err := http.DefaultClient.Do(r); err == nil {
		_ = res.Body.Close()
		t.Error("the phone got an answer")
	}
	if err := next(t, sent); !connector.DidNotLeave(err) {
		t.Errorf("Send = %v", err)
	}
}

func TestTheServerKnowsItsPhones(t *testing.T) {
	t.Parallel()
	phone, c := start(t)
	other := phonesmstest.New(t, phone.URL, "b")
	if got := other.Status("{}"); got != http.StatusGone {
		t.Errorf("an unknown phone = %d", got)
	}
	if got := phone.Status("no JSON"); got != http.StatusBadRequest {
		t.Errorf("a wrong report = %d", got)
	}
	ended, _ := phone.Connect()
	events, _ := run(t, c)
	next(t, events)
	if err := c.Forget(t.Context()); err != nil {
		t.Error(err)
	}
	if got := next(t, ended); got != http.StatusOK {
		t.Errorf("the connection of a phone that is removed = %d", got)
	}
	ended, _ = phone.Connect()
	if got := next(t, ended); got != http.StatusGone {
		t.Errorf("a phone that is removed = %d", got)
	}
}

func TestOneSecretIsOnePhone(t *testing.T) {
	t.Parallel()
	phones := phonesms.New(quick)
	for _, wrong := range []string{"", "abc", strings.Repeat("A", 64)} {
		if _, err := phones.Start(wrong); !errors.Is(err, connector.ErrLogin) {
			t.Errorf("Start(%q) = %v", wrong, err)
		}
	}
	secret := strings.Repeat("c", 64)
	login, err := phones.Start(secret)
	if err != nil {
		t.Fatal(err)
	}
	phones.Open(login)
	if _, err := phones.Start(secret); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a second user gets the phone: %v", err)
	}
}

func TestWhatAnSMSCannotDo(t *testing.T) {
	t.Parallel()
	_, c := start(t)
	ctx := t.Context()
	_, download := c.Download(ctx, "")
	_, group := c.CreateGroup(ctx, "", nil)
	for name, err := range map[string]error{
		"MarkRead": c.MarkRead(ctx, sam, ""), "Typing": c.Typing(ctx, sam), "Download": download, "CreateGroup": group,
		"PlaceCall": c.PlaceCall(ctx, "", sam), "AnswerCall": c.AnswerCall(ctx, ""), "EndCall": c.EndCall(ctx, ""),
	} {
		if !errors.Is(err, connector.ErrUnsupported) {
			t.Errorf("%s = %v", name, err)
		}
	}
}
