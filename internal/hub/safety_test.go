package hub_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func blocked(t *testing.T, e *Env) (out []string, failed []string) {
	t.Helper()
	r := Must(e.ListBlocked(t.Context(), &v1.ListBlockedRequest{}))(t)
	for _, p := range r.People {
		known := ""
		if p.PersonId != "" {
			known = " known"
		}
		out = append(out, p.Network+" "+p.Name+known)
	}
	return out, r.FailedNetworks
}

func blocks(t *testing.T, e *Env, person string) bool {
	t.Helper()
	return slices.ContainsFunc(chat(t, e, person).Person.Identities, func(i *v1.Identity) bool { return i.Blocked })
}

func TestBlockAPerson(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	set := func(on bool) error {
		_, err := e.SetBlocked(ctx, &v1.SetBlockedRequest{Network: "whatsapp", Address: "+33600000002", Blocked: on})
		return err
	}
	if err := set(true); err != nil {
		t.Fatal(err)
	}
	if got := signals(t, e); !slices.Contains(got, "whatsapp block +33600000002") || !blocks(t, e, person) {
		t.Errorf("signals = %q", got)
	}
	if got, failed := blocked(t, e); !slices.Equal(got, []string{"whatsapp Alice known"}) || failed != nil {
		t.Errorf("blocked = %q, %q", got, failed)
	}
	// Nothing leaves to a person that the user blocked.
	_, err := e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "x"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = e.StartCall(ctx, &v1.StartCallRequest{PersonId: person, Network: "whatsapp"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	if err := set(false); err != nil {
		t.Fatal(err)
	}
	if got, _ := blocked(t, e); got != nil || blocks(t, e, person) {
		t.Errorf("blocked = %q", got)
	}
	say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "x"})

	breaks(t, e, "whatsapp", "no network")
	wantCode(t, set(true), connect.CodeUnavailable)
	if blocks(t, e, person) {
		t.Error("a block that failed looks done")
	}
	_, err = e.SetBlocked(ctx, &v1.SetBlockedRequest{Network: "whatsapp", Blocked: true})
	wantCode(t, err, connect.CodeInvalidArgument)
	_, err = e.SetBlocked(ctx, &v1.SetBlockedRequest{Network: "sms", Address: "+33600000002", Blocked: true})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = e.SetBlocked(ctx, &v1.SetBlockedRequest{Network: "linkedin", Address: "ALICE"})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

// A message that waits for its time must not leave after a block.
func TestABlockStopsAMessageThatWaits(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	changeSettings(t, e, func(s *v1.Settings) { s.UndoSendSeconds = 2 })
	id := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "late"}))(t).MessageId
	Must(e.SetBlocked(ctx, &v1.SetBlockedRequest{Network: "whatsapp", Address: "+33600000002", Blocked: true}))(t)
	m := left(t, e, id)
	if d := m.Deliveries[0]; d.Status != v1.DeliveryStatus_DELIVERY_STATUS_FAILED || !strings.Contains(d.Error, "blocked") {
		t.Errorf("delivery = %v", d)
	}
	if got := e.Sent(); len(got) != 0 {
		t.Errorf("sent = %q", got)
	}
}

func TestPeopleBlockedElsewhere(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, alice("hello"))
	person := personOf(t, e, "Alice")
	elsewhere := func(network, address, name string, on bool) {
		t.Helper()
		Must(e.Fake.BlockElsewhere(ctx, &v1.BlockElsewhereRequest{Network: network, Person: &v1.FakeContact{Address: address, Name: name}, Blocked: on}))(t)
	}
	elsewhere("whatsapp", "+33600000002", "Alice", true)
	elsewhere("signal", "+33600000009", "Zoe", true)
	e.Eventually("the block of Alice", func() bool { return blocks(t, e, person) })
	// Tutti does not know Zoe, and creates no person for her.
	if got, _ := blocked(t, e); !slices.Equal(got, []string{"whatsapp Alice known", "signal Zoe"}) {
		t.Errorf("blocked = %q", got)
	}
	// A network without an answer: Tutti shows what it knows.
	breaks(t, e, "whatsapp", "no network")
	if got, failed := blocked(t, e); !slices.Equal(got, []string{"whatsapp Alice known", "signal Zoe"}) || !slices.Equal(failed, []string{"whatsapp"}) {
		t.Errorf("blocked = %q, %q", got, failed)
	}
	breaks(t, e, "whatsapp", "")
	elsewhere("whatsapp", "+33600000002", "Alice", false)
	e.Eventually("the end of the block", func() bool { return !blocks(t, e, person) })

	// Instagram gives no list, so Tutti knows only its own blocks.
	receive(t, e, &v1.ReceiveRequest{Network: "instagram", FromAddress: "17", FromName: "Ines", Body: "hello"})
	Must(e.SetBlocked(ctx, &v1.SetBlockedRequest{Network: "instagram", Address: "17", Blocked: true}))(t)
	if got, failed := blocked(t, e); !slices.Equal(got, []string{"instagram Ines known", "signal Zoe"}) || failed != nil {
		t.Errorf("blocked = %q, %q", got, failed)
	}
	// The list does not tell the name of a hidden chat.
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Ines")}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	if got, _ := blocked(t, e); !slices.Equal(got, []string{"signal Zoe"}) {
		t.Errorf("blocked = %q", got)
	}
	_, err := e.SetBlocked(ctx, &v1.SetBlockedRequest{Network: "instagram", Address: "17"})
	wantCode(t, err, connect.CodePermissionDenied)
}

// A person writes to one of two accounts. The other one cannot block this
// person, or does not answer.
func TestBlockWithTwoAccounts(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	Must(e.Fake.AddAccount(ctx, &v1.AddAccountRequest{Network: "telegram", Address: "b"}))(t)
	receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "7", FromName: "Theo", Body: "hello"})
	person := personOf(t, e, "Theo")
	set := func(on bool) error {
		_, err := e.SetBlocked(ctx, &v1.SetBlockedRequest{Network: "telegram", Address: "7", Blocked: on})
		return err
	}
	breaks(t, e, "telegram:b", connector.ErrStranger.Error())
	for _, on := range []bool{true, false} {
		if err := set(on); err != nil || blocks(t, e, person) != on {
			t.Errorf("blocked %t with an account that never met the person: %v", on, err)
		}
	}
	// The user learns about an account without an answer. Tutti stores what the
	// other one accepted.
	for _, broken := range []string{"telegram:b", "telegram"} {
		breaks(t, e, "telegram:b", "")
		breaks(t, e, broken, "no network")
		for _, on := range []bool{true, false} {
			err := set(on)
			wantCode(t, err, connect.CodeUnavailable)
			if !strings.Contains(err.Error(), "one of your accounts") || blocks(t, e, person) != on {
				t.Errorf("blocked %t without %s: %v", on, broken, err)
			}
		}
	}
	say(t, e, &v1.SendMessageRequest{PersonId: person, Network: "telegram", Body: "x", AccountId: accountOf(t, e, "telegram", "b")})
	breaks(t, e, "telegram:b", "no network")
	wantCode(t, set(true), connect.CodeUnavailable)
	if blocks(t, e, person) {
		t.Error("a block that each account refused looks done")
	}
}

// The user blocked a person before Tutti knew this person.
func TestAPersonWhoWasBlockedBefore(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	elsewhere := func(address string) {
		t.Helper()
		Must(e.Fake.BlockElsewhere(ctx, &v1.BlockElsewhereRequest{Network: "signal", Person: &v1.FakeContact{Address: address, Name: "Zoe"}, Blocked: true}))(t)
	}
	receive(t, e, &v1.ReceiveRequest{Network: "signal", FromAddress: "+33600000008", FromName: "Yan", Body: "hello"})
	yan := personOf(t, e, "Yan")
	elsewhere("+33600000009")
	elsewhere("+33600000007")
	elsewhere("+33600000008")
	e.Eventually("the list of the blocks", func() bool { return blocks(t, e, yan) })
	zoe := Must(e.StartChat(ctx, &v1.StartChatRequest{Phone: "+33600000009", Network: "signal"}))(t).PersonId
	if !blocks(t, e, zoe) {
		t.Error("the person of a new chat is not blocked")
	}
	_, err := e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: zoe, Network: "signal", Body: "x"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	// The end of a block counts too, before Tutti knows the person.
	Must(e.SetBlocked(ctx, &v1.SetBlockedRequest{Network: "signal", Address: "+33600000007"}))(t)
	receive(t, e, &v1.ReceiveRequest{Network: "signal", FromAddress: "+33600000007", FromName: "Xan", Body: "hello"})
	if blocks(t, e, personOf(t, e, "Xan")) {
		t.Error("a person without a block is blocked")
	}
}

func TestPresence(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "7", FromName: "Theo", Body: "hello"})
	person := personOf(t, e, "Theo")
	get := func() []*v1.Presence {
		t.Helper()
		return Must(e.GetPresence(ctx, &v1.GetPresenceRequest{PersonId: person}))(t).Presences
	}
	if got := get(); len(got) != 0 {
		t.Errorf("a person who hides it = %v", got)
	}
	news := listen(t, e)
	Must(e.Fake.SetPresence(ctx, &v1.SetPresenceRequest{Network: "telegram", Address: "7", Online: true}))(t)
	e.Eventually("the news", func() bool {
		return slices.Contains(kinds(news.take(), v1.ChangeKind_CHANGE_KIND_PRESENCE), person)
	})
	if got := get(); len(got) != 1 || !got[0].Online || got[0].Network != "telegram" {
		t.Errorf("presence = %v", got)
	}
	Must(e.Fake.SetPresence(ctx, &v1.SetPresenceRequest{Network: "telegram", Address: "7", SecondsAgo: 3600}))(t)
	if got := get(); len(got) != 1 || got[0].Online || time.Since(got[0].LastSeen.AsTime()).Round(time.Minute) != time.Hour {
		t.Errorf("presence = %v", got)
	}
	breaks(t, e, "telegram", "no network")
	if got := get(); len(got) != 0 {
		t.Errorf("without an answer = %v", got)
	}
	breaks(t, e, "telegram", "")
	// A person that Tutti does not know, and a hidden one, give no news.
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	news.take()
	for _, address := range []string{"7", "8"} {
		Must(e.Fake.SetPresence(ctx, &v1.SetPresenceRequest{Network: "telegram", Address: address, Online: true}))(t)
	}
	receive(t, e, alice("after"))
	if got := kinds(news.take(), v1.ChangeKind_CHANGE_KIND_PRESENCE); got != nil {
		t.Errorf("news = %q", got)
	}
}

func TestOwnProfile(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	accounts := map[string]string{}
	for _, a := range Must(e.ListAccounts(ctx, &v1.ListAccountsRequest{}))(t).Accounts {
		accounts[a.Network] = a.Id
	}
	get := func() *v1.GetProfileResponse {
		t.Helper()
		return Must(e.GetProfile(ctx, &v1.GetProfileRequest{AccountId: accounts["telegram"]}))(t)
	}
	if got := get(); got.Profile.Name != "Owner" || got.Profile.Status != "Hello" || !got.CanSetName || !got.CanSetStatus || !got.CanSetPhoto || got.MaxStatus != 70 {
		t.Errorf("profile = %v", got)
	}
	set := func(change func(*v1.SetProfileRequest)) error {
		r := &v1.SetProfileRequest{AccountId: accounts["telegram"]}
		change(r)
		_, err := e.SetProfile(ctx, r)
		return err
	}
	name, status, long, empty := " Tom M ", "At sea", strings.Repeat("x", 501), " "
	if err := set(func(r *v1.SetProfileRequest) { r.Name, r.Status, r.Photo = &name, &status, sized(t, 640, 360) }); err != nil {
		t.Fatal(err)
	}
	if got := get().Profile; got.Name != "Tom M" || got.Status != status || len(got.Photo) == 0 {
		t.Errorf("profile = %v", got)
	}
	// The networks want a square, and each person sees it large.
	if got := signals(t, e); !slices.Contains(got, "telegram photo 360x360") {
		t.Errorf("signals = %q", got)
	}
	if err := set(func(r *v1.SetProfileRequest) { r.Photo = []byte{} }); err != nil || len(get().Profile.Photo) != 0 || get().Profile.Name != "Tom M" {
		t.Errorf("without a photo: %v", err)
	}
	for what, change := range map[string]func(*v1.SetProfileRequest){
		"no name":        func(r *v1.SetProfileRequest) { r.Name = &empty },
		"a long text":    func(r *v1.SetProfileRequest) { r.Status = &long },
		"a photo of txt": func(r *v1.SetProfileRequest) { r.Photo = []byte("text") },
		"a small photo":  func(r *v1.SetProfileRequest) { r.Photo = sized(t, 640, 100) },
		"a WebP photo":   func(r *v1.SetProfileRequest) { r.Photo = []byte("RIFF\x00\x00\x00\x00WEBPVP8 ") },
	} {
		if err := set(change); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s = %v", what, err)
		}
	}
	breaks(t, e, "telegram", "no network")
	wantCode(t, set(func(r *v1.SetProfileRequest) { r.Status = &status }), connect.CodeUnavailable)
	_, err := e.GetProfile(ctx, &v1.GetProfileRequest{AccountId: accounts["telegram"]})
	wantCode(t, err, connect.CodeUnavailable)
	_, err = e.GetProfile(ctx, &v1.GetProfileRequest{AccountId: accounts["sms"]})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = e.SetProfile(ctx, &v1.SetProfileRequest{AccountId: missing})
	wantCode(t, err, connect.CodeNotFound)
}

func TestChangeName(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	_, second, _ := setUp(t, e)
	if u := Must(second.ChangeName(ctx, &v1.ChangeNameRequest{Name: " Ana Belle "}))(t).User; u.Name != "Ana Belle" {
		t.Errorf("user = %v", u)
	}
	for name, code := range map[string]connect.Code{" ": connect.CodeInvalidArgument, "tom": connect.CodeAlreadyExists} {
		_, err := second.ChangeName(ctx, &v1.ChangeNameRequest{Name: name})
		wantCode(t, err, code)
	}
	// The new name is the name for the login.
	_, device := browser(t, e)
	Must(device.LogIn(ctx, &v1.LogInRequest{Name: "ana belle", Password: password}))(t)
	_, err := device.LogIn(ctx, &v1.LogInRequest{Name: "ana", Password: password})
	wantCode(t, err, connect.CodePermissionDenied)
}
