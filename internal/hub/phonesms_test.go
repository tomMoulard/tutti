package hub_test

import (
	"context"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector/phonesms"
	"github.com/tomMoulard/tutti/internal/connector/phonesms/phonesmstest"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

// startPhones starts a hub with short waits for its phones.
func startPhones(t *testing.T) *Env {
	t.Helper()
	e := StartReal(t)
	restartPhones(e)
	return e
}

func restartPhones(e *Env) {
	e.PhoneSMS = phonesms.New(phonesms.Times{
		Sign: 50 * time.Millisecond, Away: 100 * time.Millisecond, Change: 300 * time.Millisecond,
		Take: time.Second, Answer: time.Second,
	})
	e.Restart()
}

// connectPhone gives the SMS of a phone to a user. The function ends its connection.
func connectPhone(t *testing.T, e *Env, digit string) (*phonesmstest.Phone, func()) {
	t.Helper()
	phone := phonesmstest.New(t, e.URL, digit)
	Must(e.ConnectAccount(t.Context(), phoneLogin(phone.Secret, "Pixel "+digit)))(t)
	_, end := phone.Connect()
	phoneState(t, e, v1.AccountState_ACCOUNT_STATE_CONNECTED)
	return phone, end
}

func phoneLogin(secret, name string) *v1.ConnectAccountRequest {
	return &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_PhoneSms{PhoneSms: &v1.PhoneSmsLogin{Secret: secret, Phone: name}}}
}

func phoneAccount(t *testing.T, e *Env) *v1.Account {
	t.Helper()
	all := Must(e.ListAccounts(t.Context(), &v1.ListAccountsRequest{}))(t).Accounts
	return all[slices.IndexFunc(all, func(a *v1.Account) bool { return a.Network == "sms" })]
}

func phoneState(t *testing.T, e *Env, want v1.AccountState) {
	t.Helper()
	e.Eventually("the state "+want.String(), func() bool { return phoneAccount(t, e).State == want })
}

// loseConnection waits until the hub knows that the phone is away.
func loseConnection(t *testing.T, e *Env, end func()) {
	t.Helper()
	end()
	phoneState(t, e, v1.AccountState_ACCOUNT_STATE_FAILED)
}

func smsChat(t *testing.T, e *Env, phone *phonesmstest.Phone) string {
	t.Helper()
	phone.Receive("06 00 00 00 01", "beer?")
	e.Eventually("the chat", func() bool {
		return len(Must(e.ListChats(t.Context(), &v1.ListChatsRequest{}))(t).Chats) == 1
	})
	return Must(e.ListChats(t.Context(), &v1.ListChatsRequest{}))(t).Chats[0].GetPersonId()
}

func hasStatus(t *testing.T, e *Env, person string, want v1.DeliveryStatus) {
	t.Helper()
	e.Eventually("the status "+want.String(), func() bool {
		d := last(t, e, person).Deliveries
		return len(d) == 1 && d[0].Status == want
	})
}

func TestPhoneCarriesSMS(t *testing.T) {
	t.Parallel()
	e := startPhones(t)
	phone, _ := connectPhone(t, e, "a")
	if a := phoneAccount(t, e); a.Address != "Pixel a" || !a.CanImport {
		t.Errorf("account = %v", a)
	}
	sam := smsChat(t, e, phone)
	sendAll(t, e, sam, "sms", "yes")
	hasStatus(t, e, sam, sent)
	if got := phone.Sent(); !slices.Equal(got, []string{"+33600000001:yes"}) {
		t.Errorf("the phone sent %q", got)
	}
	time.Sleep(200 * time.Millisecond)
	if n := len(chat(t, e, sam).Messages); n != 2 {
		t.Errorf("the chat has %d messages, not 2: the SMS in the list of the phone is the one of Tutti", n)
	}
}

func TestSMSWaitsForThePhone(t *testing.T) {
	t.Parallel()
	e := startPhones(t)
	phone, end := connectPhone(t, e, "a")
	sam := smsChat(t, e, phone)
	loseConnection(t, e, end)
	sendAll(t, e, sam, "sms", "one", "two")
	e.Eventually("the wait", func() bool { return waits(t, e, sam) })
	restartPhones(e) // The hub knows the phone after a new start.
	phone.URL = e.URL
	_, end = phone.Connect()
	e.Eventually("the messages in their order", func() bool {
		return slices.Equal(phone.Sent(), []string{"+33600000001:one", "+33600000001:two"})
	})
	hasStatus(t, e, sam, sent)

	loseConnection(t, e, end)
	sendAll(t, e, sam, "sms", "late")
	e.Eventually("the wait", func() bool { return waits(t, e, sam) })
	ageWaits(t, e)
	phone.Connect()
	hasStatus(t, e, sam, failed)
	if got := phone.Sent(); len(got) != 2 {
		t.Errorf("the phone sent %q without a question", got)
	}
}

func TestSMSWaitsForAPhoneThatSleeps(t *testing.T) {
	t.Parallel()
	e := startPhones(t)
	phone, _ := connectPhone(t, e, "a")
	sam := smsChat(t, e, phone)
	phone.Sleep(true)
	sendAll(t, e, sam, "sms", "one")
	e.Eventually("the wait", func() bool { return waits(t, e, sam) })
	phone.Sleep(false)
	phone.Connect()
	hasStatus(t, e, sam, sent)
	if got := phone.Sent(); !slices.Equal(got, []string{"+33600000001:one"}) {
		t.Errorf("the phone sent %q", got)
	}
}

// The hub takes the SMS of the Messages app only after the end of the send,
// and the send needs the phone.
func TestSMSLeavesAfterAnAnswerInTheMessagesApp(t *testing.T) {
	t.Parallel()
	e := startPhones(t)
	phone, _ := connectPhone(t, e, "a")
	sam := smsChat(t, e, phone)
	phone.Sleep(true)
	sendAll(t, e, sam, "sms", "from Tutti")
	e.Eventually("the send", func() bool { return count(t, e, "SELECT count(*) FROM delivery WHERE status = 'sending'") == 1 })
	phone.Has(phonesmstest.SMS{Address: "+33600000001", Body: "from the Messages app", At: time.Now().UnixMilli(), Mine: true})
	phone.Sleep(false)
	phone.Report()
	e.Eventually("the two messages after the first one", func() bool { return len(chat(t, e, sam).Messages) == 3 })
	if got := phone.Sent(); !slices.Equal(got, []string{"+33600000001:from Tutti"}) {
		t.Errorf("the phone sent %q", got)
	}
	for _, m := range chat(t, e, sam).Messages {
		if len(m.Deliveries) > 0 && m.Deliveries[0].Status != sent {
			t.Errorf("delivery = %v", m.Deliveries[0])
		}
	}
}

func TestSMSWithoutAResultFails(t *testing.T) {
	t.Parallel()
	e := startPhones(t)
	phone, _ := connectPhone(t, e, "a")
	sam := smsChat(t, e, phone)
	changeSettings(t, e, func(s *v1.Settings) { s.SendTries = 3 })
	phone.Lose()
	sendAll(t, e, sam, "sms", "one")
	hasStatus(t, e, sam, failed)
	if d := last(t, e, sam).Deliveries[0]; !strings.Contains(d.Error, "possibly sent") || d.NextTryAt != nil {
		t.Errorf("delivery = %v", d)
	}
	if got := phone.Sent(); len(got) != 1 {
		t.Errorf("the phone sent %q", got)
	}
	phone.Report()
	if n := len(chat(t, e, sam).Messages); n != 2 {
		t.Errorf("the chat has %d messages, not 2", n)
	}
}

func TestPhoneIsForgotten(t *testing.T) {
	t.Parallel()
	e := startPhones(t)
	phone, _ := connectPhone(t, e, "a")
	Must(e.DisconnectAccount(t.Context(), &v1.DisconnectAccountRequest{Network: "sms"}))(t)
	wantGone(t, phone)
	phone, _ = connectPhone(t, e, "b")
	next := phonesmstest.New(t, e.URL, "c")
	Must(e.ConnectAccount(t.Context(), phoneLogin(next.Secret, "Pixel b")))(t)
	wantGone(t, phone)
}

func wantGone(t *testing.T, phone *phonesmstest.Phone) {
	t.Helper()
	if got := phone.Status("{}"); got != http.StatusGone {
		t.Errorf("the hub answers %d to the old phone", got)
	}
}

func TestPhoneBelongsToOneUser(t *testing.T) {
	t.Parallel()
	e := startPhones(t)
	_, _, id := setUp(t, e)
	tom, ana := e.As("me"), e.As(id)
	mine, _ := connectPhone(t, tom, "a")
	hers, _ := connectPhone(t, ana, "b")
	mine.Receive("+33600000001", "for the first user")
	hers.Receive("+33600000002", "for Ana")
	for user, want := range map[*Env]string{tom: "for the first user", ana: "for Ana"} {
		user.Eventually("one chat", func() bool {
			chats := Must(user.ListChats(t.Context(), &v1.ListChatsRequest{}))(t).Chats
			return len(chats) == 1 && chat(t, user, chats[0].GetPersonId()).Messages[0].Body == want
		})
	}
	_, err := ana.ConnectAccount(t.Context(), phoneLogin(mine.Secret, "Pixel"))
	wantCode(t, err, connect.CodeInvalidArgument)
}

// The code of the Android app reports to this hub.
func TestTheAndroidAppReportsItsSMS(t *testing.T) {
	t.Parallel()
	classes := compileAndroid(t)
	e := startPhones(t)
	phone, _ := connectPhone(t, e, "a")
	out, err := exec.CommandContext(t.Context(), "java", "-cp", classes, "app.tutti.PostTest", e.URL+phonesms.Path, phone.Secret).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	e.Eventually("the SMS", func() bool {
		chats := Must(e.ListChats(t.Context(), &v1.ListChatsRequest{}))(t).Chats
		return len(chats) == 1 && chats[0].LastBody == "Zoé 🎉"
	})
}

func TestTheAndroidAppKnowsItsLateSMS(t *testing.T) {
	t.Parallel()
	out, err := exec.CommandContext(t.Context(), "java", "-cp", compileAndroid(t), "app.tutti.SmsOrdersTest").CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestPhoneLoginValues(t *testing.T) {
	t.Parallel()
	e := startPhones(t)
	secret := strings.Repeat("d", 64)
	for _, r := range []*v1.ConnectAccountRequest{phoneLogin("no", "Pixel"), phoneLogin(secret, strings.Repeat("a", 200))} {
		_, err := e.ConnectAccount(t.Context(), r)
		wantCode(t, err, connect.CodeInvalidArgument)
	}
	Must(e.ConnectAccount(t.Context(), phoneLogin(secret, " ")))(t)
	if a := phoneAccount(t, e); a.Address != "Android phone" {
		t.Errorf("address = %q", a.Address)
	}
}

func TestPhoneLoginGivesItsErrors(t *testing.T) {
	t.Parallel()
	e := startPhones(t)
	secret := strings.Repeat("d", 64) // A login that failed leaves nothing, so the same one works later.
	EachFault(t, func() func(context.Context) error {
		Must(e.DisconnectAccount(t.Context(), &v1.DisconnectAccountRequest{Network: "sms"}))(t)
		return func(ctx context.Context) error {
			_, err := e.Hub.ConnectAccount(ctx, phoneLogin(secret, "Pixel"))
			return err
		}
	})
}
