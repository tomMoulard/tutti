package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/bridges/internal/files"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/core"
)

var (
	me    = types.NewJID("33700000000", types.DefaultUserServer)
	mine  = types.NewJID("900", types.HiddenUserServer)
	alice = types.NewJID("33600000001", types.DefaultUserServer)
	lid   = types.NewJID("901", types.HiddenUserServer) // Alice.
	carol = types.NewJID("902", types.HiddenUserServer) // Her number is not known.
	group = types.NewJID("123", types.GroupServer)
	town  = types.NewJID("500", types.GroupServer) // A community.
	news  = types.NewJID("501", types.GroupServer) // Its group for the announcements.
	room  = types.NewJID("502", types.GroupServer) // A different group of the community.
)

// A closed port, so that no test speaks to WhatsApp.
func TestMain(m *testing.M) {
	for _, name := range []string{"HTTPS_PROXY", "HTTP_PROXY"} {
		_ = os.Setenv(name, "http://127.0.0.1:1")
	}
	os.Exit(m.Run())
}

// fakePhone is a WhatsApp server that sends each message back.
type fakePhone struct {
	changes           []string // Of the groups.
	*whatsmeow.Client          // It makes a call of a method that is not here fail.

	mu      sync.Mutex
	handler whatsmeow.EventHandler
	n       int
	files   map[string][]byte
	sent    []*waE2E.Message
	read    []string
	fail    error
	older   []types.MessageInfo // The requests for older messages.
	answer  *waHistorySync.HistorySync
	photo   string // The address of the photo of Alice.
	asked   int    // The requests for a group.
	// groupFail is the answer to the next request for a group, one time.
	groupFail error
	below     int // The requests for the groups of a community.
	// pictures has the address of the picture of each group.
	pictures map[types.JID]string
	// What the owner changed.
	timer   time.Duration
	blocked []types.BlocklistItem
	name    string
	about   string
	picture []byte
}

func (p *fakePhone) SetDisappearingTimer(_ context.Context, _ types.JID, timer time.Duration, _ time.Time) error {
	p.timer = timer
	return p.fail
}

func (p *fakePhone) GetBlocklist(context.Context, string) (*types.Blocklist, error) {
	return &types.Blocklist{Items: p.blocked}, p.fail
}

func (p *fakePhone) UpdateBlocklist(_ context.Context, jid types.JID, action events.BlocklistChangeAction, _ string) (*types.Blocklist, error) {
	p.blocked = nil
	if action == events.BlocklistChangeActionBlock {
		p.blocked = []types.BlocklistItem{{PN: jid}}
	}
	return nil, p.fail
}

func (p *fakePhone) GetUserInfo(context.Context, []types.JID) (map[types.JID]types.UserInfo, error) {
	return map[types.JID]types.UserInfo{me: {Status: p.about}}, p.fail
}

func (p *fakePhone) SetStatusMessage(_ context.Context, s types.SetStatusInput) error {
	p.about = *s.Text
	return p.fail
}

func (p *fakePhone) SetGroupPhoto(_ context.Context, jid types.JID, photo []byte) (string, error) {
	if !jid.IsEmpty() {
		return "", errors.New("the photo of a group")
	}
	p.picture = photo
	return "", p.fail
}

func (p *fakePhone) pushName() string { return p.name }
func (p *fakePhone) setPushName(_ context.Context, name string) error {
	p.name = name
	return p.fail
}

func (p *fakePhone) askOlder(_ context.Context, before *types.MessageInfo, _ int) error {
	p.older = append(p.older, *before)
	if p.answer != nil {
		p.emit(&events.HistorySync{Data: p.answer})
	}
	return p.fail
}

func (p *fakePhone) GetProfilePictureInfo(_ context.Context, jid types.JID, r *whatsmeow.GetProfilePictureParams) (*types.ProfilePictureInfo, error) {
	switch {
	case p.fail != nil:
		return nil, p.fail
	case jid.Server == types.GroupServer:
		p.mu.Lock()
		address := p.pictures[jid]
		p.mu.Unlock()
		switch {
		case address == "":
			return nil, whatsmeow.ErrProfilePictureNotSet
		case r.IsCommunity != (jid == town):
			return nil, whatsmeow.ErrProfilePictureUnauthorized
		case r.ExistingID == address:
			return nil, nil //nolint:nilnil // The library tells an equal photo so.
		}
		return &types.ProfilePictureInfo{ID: address, URL: address}, nil
	case jid != alice || p.photo == "":
		return nil, whatsmeow.ErrProfilePictureNotSet
	case r.ExistingID == "7":
		return nil, nil //nolint:nilnil // The library tells an equal photo so.
	}
	return &types.ProfilePictureInfo{ID: "7", URL: p.photo}, nil
}

func (p *fakePhone) AddEventHandler(h whatsmeow.EventHandler) uint32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.handler = h
	return 1
}

func (p *fakePhone) emit(e any) {
	for range 1000 { // Run sets the handler, maybe after the first request.
		p.mu.Lock()
		h := p.handler
		p.mu.Unlock()
		if h != nil {
			h(e)
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func (p *fakePhone) Connect() error {
	if p.fail != nil {
		return p.fail
	}
	go p.emit(&events.Connected{})
	return nil
}
func (*fakePhone) Disconnect()                 {}
func (*fakePhone) own() (types.JID, types.JID) { return me, mine }
func (p *fakePhone) GenerateMessageID() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.n++
	return fmt.Sprint("M", p.n)
}

func (*fakePhone) numberOf(_ context.Context, jid types.JID) types.JID {
	if jid == lid {
		return alice
	}
	return types.EmptyJID
}

func (*fakePhone) nameOf(_ context.Context, jid types.JID) string {
	return map[types.JID]string{alice: "Alice"}[jid]
}

func (p *fakePhone) SendMessage(_ context.Context, _ types.JID, m *waE2E.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	if p.fail != nil {
		return whatsmeow.SendResponse{}, p.fail
	}
	id := "reaction"
	if len(extra) > 0 {
		id = extra[0].ID
	}
	p.mu.Lock()
	p.sent = append(p.sent, m)
	p.mu.Unlock()
	// The library gives no event for a message of this device.
	return whatsmeow.SendResponse{ID: id, Timestamp: time.Now()}, nil
}

func (p *fakePhone) BuildReaction(chat, sender types.JID, id, text string) *waE2E.Message {
	return &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{
		Key: &waCommon.MessageKey{ID: &id, RemoteJID: proto.String(chat.String()), Participant: proto.String(sender.String())}, Text: &text,
	}}
}

func (*fakePhone) BuildPollCreation(name string, answers []string, selectable int) *waE2E.Message {
	return (*whatsmeow.Client)(nil).BuildPollCreation(name, answers, selectable)
}

// BuildPollVote makes a vote that everybody can read.
func (*fakePhone) BuildPollVote(_ context.Context, poll *types.MessageInfo, answers []string) (*waE2E.Message, error) {
	vote, err := proto.Marshal(&waE2E.PollVoteMessage{SelectedOptions: whatsmeow.HashPollOptions(answers)})
	return &waE2E.Message{PollUpdateMessage: &waE2E.PollUpdateMessage{
		PollCreationMessageKey: &waCommon.MessageKey{ID: &poll.ID}, Vote: &waE2E.PollEncValue{EncPayload: vote},
	}}, err
}

func (p *fakePhone) DecryptPollVote(_ context.Context, e *events.Message) (*waE2E.PollVoteMessage, error) {
	var vote waE2E.PollVoteMessage
	return &vote, errors.Join(p.fail, proto.Unmarshal(e.Message.GetPollUpdateMessage().GetVote().GetEncPayload(), &vote))
}

func (*fakePhone) buildEventAnswer(_ context.Context, event *types.MessageInfo, r waE2E.EventResponseMessage_EventResponseType) (*waE2E.Message, error) {
	return &waE2E.Message{EncEventResponseMessage: &waE2E.EncEventResponseMessage{
		EventCreationMessageKey: &waCommon.MessageKey{ID: &event.ID}, EncPayload: []byte{byte(r)},
	}}, nil
}

func (*fakePhone) readEventAnswer(_ context.Context, e *events.Message) (waE2E.EventResponseMessage_EventResponseType, error) {
	return waE2E.EventResponseMessage_EventResponseType(e.Message.GetEncEventResponseMessage().GetEncPayload()[0]), nil
}

func change(id string, p *waE2E.ProtocolMessage) *waE2E.Message {
	p.Key = &waCommon.MessageKey{ID: &id}
	return &waE2E.Message{ProtocolMessage: p}
}

func (*fakePhone) BuildEdit(_ types.JID, id string, m *waE2E.Message) *waE2E.Message {
	return change(id, &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(), EditedMessage: m})
}

func (*fakePhone) BuildRevoke(_, _ types.JID, id string) *waE2E.Message {
	return change(id, &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_REVOKE.Enum()})
}

func (p *fakePhone) Upload(_ context.Context, data []byte, _ whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
	path := "/" + p.GenerateMessageID()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.files[path] = data
	return whatsmeow.UploadResponse{DirectPath: path, FileLength: uint64(len(data))}, nil
}

func (p *fakePhone) DownloadAny(_ context.Context, m *waE2E.Message) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.files[m.GetDocumentMessage().GetDirectPath()+m.GetImageMessage().GetDirectPath()], nil
}

func (p *fakePhone) MarkRead(_ context.Context, ids []string, _ time.Time, chat, sender types.JID, _ ...types.ReceiptType) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.read = append(p.read, fmt.Sprint(chat.User, " ", sender.User, " ", strings.Join(ids, ",")))
	return nil
}

func (*fakePhone) IsOnWhatsApp(_ context.Context, phones []string) ([]types.IsOnWhatsAppResponse, error) {
	if phones[0] == "+33600000001" {
		return []types.IsOnWhatsAppResponse{{JID: lid, PhoneNumber: alice, IsIn: true}}, nil
	}
	return []types.IsOnWhatsAppResponse{{IsIn: false}}, nil
}

func (*fakePhone) CreateGroup(_ context.Context, r whatsmeow.ReqCreateGroup) (*types.GroupInfo, error) {
	out := &types.GroupInfo{JID: group}
	if r.Name == "refused" {
		out.Participants = []types.GroupParticipant{{JID: r.Participants[0], Error: 403}}
	}
	return out, nil
}

func (p *fakePhone) SetGroupName(_ context.Context, _ types.JID, name string) error {
	p.changes = append(p.changes, "name "+name)
	return p.fail
}

func (p *fakePhone) UpdateGroupParticipants(_ context.Context, _ types.JID, people []types.JID, change whatsmeow.ParticipantChange) ([]types.GroupParticipant, error) {
	p.changes = append(p.changes, string(change)+" "+people[0].String())
	out := []types.GroupParticipant{{JID: people[0]}}
	if people[0] == carol {
		out[0].Error = 403
	}
	return out, p.fail
}

func (p *fakePhone) LeaveGroup(context.Context, types.JID) error {
	p.changes = append(p.changes, "leave")
	return p.fail
}

func (p *fakePhone) GetGroupInfo(_ context.Context, jid types.JID) (*types.GroupInfo, error) {
	p.mu.Lock()
	p.asked++
	fail := p.groupFail
	p.groupFail = nil
	p.mu.Unlock()
	if fail != nil {
		return nil, fail
	}
	switch jid {
	case town:
		return &types.GroupInfo{JID: town, GroupName: types.GroupName{Name: "Town"}, GroupParent: types.GroupParent{IsParent: true}}, nil
	case news:
		return &types.GroupInfo{
			JID: news, GroupName: types.GroupName{Name: "Town news"},
			GroupLinkedParent: types.GroupLinkedParent{LinkedParentJID: town}, GroupIsDefaultSub: types.GroupIsDefaultSub{IsDefaultSubGroup: true},
		}, nil
	case room:
		return &types.GroupInfo{JID: room, GroupName: types.GroupName{Name: "Town room"}, GroupLinkedParent: types.GroupLinkedParent{LinkedParentJID: town}}, nil
	case group:
	default:
		return nil, fmt.Errorf("%w: 403", whatsmeow.ErrNotInGroup)
	}
	return &types.GroupInfo{JID: group, GroupName: types.GroupName{Name: "Climbing"}, Participants: []types.GroupParticipant{
		{JID: mine, PhoneNumber: me}, {JID: lid, PhoneNumber: alice}, {JID: carol, DisplayName: "+1∙∙∙80"},
	}}, nil
}

func (p *fakePhone) GetSubGroups(_ context.Context, community types.JID) ([]*types.GroupLinkTarget, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.below++
	if p.fail != nil {
		return nil, p.fail
	}
	return []*types.GroupLinkTarget{
		{JID: types.NewJID("502", types.GroupServer)},
		{JID: news, GroupIsDefaultSub: types.GroupIsDefaultSub{IsDefaultSubGroup: true}},
	}, nil
}

func (*fakePhone) ParseWebMessage(chat types.JID, m *waWeb.WebMessageInfo) (*events.Message, error) {
	sender := chat
	if m.GetKey().GetFromMe() {
		sender = me
	}
	e := message(chat, sender, m.GetKey().GetID(), m.GetMessage())
	e.Info.Timestamp = time.Unix(int64(m.GetMessageTimestamp()), 0) //nolint:gosec // A time of this test.
	return e, nil
}

func message(chat, sender types.JID, id string, m *waE2E.Message) *events.Message {
	return &events.Message{Message: m, Info: types.MessageInfo{ID: id, Timestamp: time.Now(), PushName: "push", MessageSource: types.MessageSource{
		Chat: chat, Sender: sender, IsFromMe: sender.User == me.User, IsGroup: chat.Server == types.GroupServer,
	}}}
}

func text(s string) *waE2E.Message { return &waE2E.Message{Conversation: &s} }

func start(t *testing.T) (*whatsApp, *fakePhone) {
	t.Helper()
	w, p := startOffline(t)
	w.online.Do(func() { close(w.connected) })
	return w, p
}

// startOffline is start before the first connection to WhatsApp.
func startOffline(t *testing.T) (*whatsApp, *fakePhone) {
	t.Helper()
	db, err := files.Database(t.Context(), t.TempDir(), "x.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	h, err := newHistory(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	p := &fakePhone{files: map[string][]byte{}}
	return newConnector(p, h), p
}

func TestContract(t *testing.T) {
	t.Parallel()
	w, _ := start(t)
	contracttest.Run(t, w, "+33600000001")
}

// A group has a picture as a person has. A community answers only a question
// for a community, and its group for the announcements shows its picture.
func TestPictureOfAGroup(t *testing.T) {
	t.Parallel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.URL.Path)) }))
	t.Cleanup(s.Close)
	w, p := start(t)
	ctx := t.Context()
	left := types.NewJID("9", types.GroupServer)
	w.photos, p.pictures = s.URL+"/", map[types.JID]string{group: s.URL + "/climbing", town: s.URL + "/town"}
	for chat, want := range map[types.JID]string{group: "/climbing", town: "/town", news: "/town"} {
		got, err := w.Photo(ctx, connector.PhotoRequest{ConversationID: chat.String()})
		if err != nil || string(got.Data) != want || got.Version != s.URL+want {
			t.Errorf("%s: %+v, %v", chat, got, err)
		}
		again, err := w.Photo(ctx, connector.PhotoRequest{ConversationID: chat.String(), Version: got.Version})
		if err != nil || again.Data != nil || again.Version != got.Version {
			t.Errorf("%s again: %+v, %v", chat, again, err)
		}
	}
	// A group without a picture, one of a community that is not for the
	// announcements, and one that the owner left.
	p.mu.Lock()
	delete(p.pictures, group)
	p.mu.Unlock()
	for _, chat := range []types.JID{group, room, left} {
		if got, err := w.Photo(ctx, connector.PhotoRequest{ConversationID: chat.String(), Version: "old"}); err != nil || got.Data != nil || got.Version != "" {
			t.Errorf("%s without a picture: %+v, %v", chat, got, err)
		}
	}

	// WhatsApp tells a new picture. The one of a community is also the one of its
	// group for the announcements.
	changed := func(jid types.JID) []connector.Event {
		return w.translate(ctx, &events.Picture{JID: jid, PictureID: "8"})
	}
	if got := one[connector.PhotoChanged](t, changed(group)); got != (connector.PhotoChanged{ConversationID: group.String()}) {
		t.Errorf("group = %+v", got)
	}
	both := changed(town)
	if len(both) != 2 || both[0] != (connector.PhotoChanged{ConversationID: town.String()}) || both[1] != (connector.PhotoChanged{ConversationID: news.String()}) {
		t.Errorf("community = %+v", both)
	}
	for _, jid := range []types.JID{alice, lid} {
		if got := one[connector.PhotoChanged](t, changed(jid)); got != (connector.PhotoChanged{Address: "+33600000001"}) {
			t.Errorf("%s = %+v", jid, got)
		}
	}
	if got := one[connector.PhotoChanged](t, changed(carol)); got != (connector.PhotoChanged{Address: carol.String()}) {
		t.Errorf("a hidden number = %+v", got)
	}
	for _, jid := range []types.JID{me, mine} {
		if got := changed(jid); len(got) != 0 {
			t.Errorf("the owner = %+v", got)
		}
	}
}

// WhatsApp does not describe the group one time. The hub then keeps the picture
// that it has: an answer without a picture deletes it for a week.
func TestPictureOfAGroupThatIsNotDescribed(t *testing.T) {
	t.Parallel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.URL.Path)) }))
	t.Cleanup(s.Close)
	w, p := start(t)
	w.photos, p.pictures = s.URL+"/", map[types.JID]string{town: s.URL + "/town"}
	p.groupFail = whatsmeow.ErrIQRateOverLimit
	ask := connector.PhotoRequest{ConversationID: news.String(), Version: "old"}
	if got, err := w.Photo(t.Context(), ask); !errors.Is(err, whatsmeow.ErrIQRateOverLimit) {
		t.Errorf("a group that is not described: %+v, %v", got, err)
	}
	if got, err := w.Photo(t.Context(), ask); err != nil || string(got.Data) != "/town" {
		t.Errorf("the next time: %+v, %v", got, err)
	}
}

// After a start, the bridge does not know the group for the announcements of a
// community. It asks WhatsApp, one time.
func TestPictureOfACommunityAfterAStart(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	changed := func(jid types.JID) []connector.Event {
		return w.translate(t.Context(), &events.Picture{JID: jid, PictureID: "8"})
	}
	for range 2 {
		both := changed(town)
		if len(both) != 2 || both[0] != (connector.PhotoChanged{ConversationID: town.String()}) || both[1] != (connector.PhotoChanged{ConversationID: news.String()}) {
			t.Errorf("community = %+v", both)
		}
	}
	for range 2 {
		if got := one[connector.PhotoChanged](t, changed(group)); got != (connector.PhotoChanged{ConversationID: group.String()}) {
			t.Errorf("group = %+v", got)
		}
	}
	// A group that WhatsApp does not describe, and a community without an answer.
	left := types.NewJID("9", types.GroupServer)
	if got := one[connector.PhotoChanged](t, changed(left)); got != (connector.PhotoChanged{ConversationID: left.String()}) {
		t.Errorf("left = %+v", got)
	}
	// The group for the announcements has no group below it.
	if got := one[connector.PhotoChanged](t, changed(news)); got != (connector.PhotoChanged{ConversationID: news.String()}) {
		t.Errorf("announcements = %+v", got)
	}
	p.mu.Lock()
	if p.below != 1 || p.asked != 4 {
		t.Errorf("%d requests for the groups of a community, %d for a group", p.below, p.asked)
	}
	p.mu.Unlock()

	w, p = start(t)
	p.fail = errors.New("no answer")
	if got := one[connector.PhotoChanged](t, changed(town)); got != (connector.PhotoChanged{ConversationID: town.String()}) {
		t.Errorf("without an answer = %+v", got)
	}
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/alice" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("jpeg"))
	}))
	t.Cleanup(s.Close)
	w, p := start(t)
	w.photos, p.photo = s.URL+"/", s.URL+"/alice"
	contracttest.Run(t, w, "+33600000001")
	photo := func(r connector.PhotoRequest) connector.Photo {
		t.Helper()
		got, err := w.Photo(t.Context(), r)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := photo(connector.PhotoRequest{Address: "+33600000001"}); string(got.Data) != "jpeg" || got.Version != "7" {
		t.Errorf("photo = %+v", got)
	}
	for _, r := range []connector.PhotoRequest{{Address: carol.String()}, {ConversationID: group.String()}} {
		if got := photo(r); got.Data != nil || got.Version != "" {
			t.Errorf("%+v: %+v", r, got)
		}
	}
	for _, address := range []string{"ftp://example.com/alice", s.URL + "/gone", s.URL + "/%zz"} {
		p.photo = address
		if _, err := w.Photo(t.Context(), connector.PhotoRequest{Address: "+33600000001"}); err == nil {
			t.Errorf("%s gives no error", address)
		}
	}
	p.photo = s.URL + "/alice"
	s.Close()
	if _, err := w.Photo(t.Context(), connector.PhotoRequest{Address: "+33600000001"}); err == nil || strings.Contains(err.Error(), "alice") {
		t.Errorf("a lost server: %v", err)
	}
	p.fail = errors.New("no")
	if _, err := w.Photo(t.Context(), connector.PhotoRequest{Address: "+33600000001"}); err == nil {
		t.Error("no error")
	}
}

func one[E connector.Event](t *testing.T, all []connector.Event) E {
	t.Helper()
	if len(all) == 1 {
		if e, ok := all[0].(E); ok {
			return e
		}
	}
	var none E
	t.Errorf("events = %+v, want one %T", all, none)
	return none
}

func TestMessages(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	ctx := t.Context()
	// The hidden ID and the number of a person are the same conversation.
	first := one[connector.MessageReceived](t, w.translate(ctx, message(lid, lid, "A", text("hi"))))
	if first.Conversation.ID != alice.String() || first.Sender.Address != "+33600000001" || first.Sender.Name != "Alice" || first.Conversation.Peer.Phone != "+33600000001" {
		t.Errorf("message = %+v", first)
	}
	reply := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("yes @900"), ContextInfo: &waE2E.ContextInfo{
		StanzaID: proto.String("M0"), Participant: proto.String(mine.String()), QuotedMessage: text("who?"),
	}}}
	in := one[connector.MessageReceived](t, w.translate(ctx, message(group, carol, "B", reply)))
	if in.Conversation.Title != "Climbing" || len(in.Conversation.Members) != 2 || !in.Mentioned || in.ReplyTo != "M0" || in.Sender.Address != carol.String() || in.Sender.Name != "push" {
		t.Errorf("group = %+v", in)
	}
	if *in.Quote != (connector.Quote{Body: "who?", Mine: true}) || first.Quote != nil {
		t.Errorf("quotes = %+v and %+v", in.Quote, first.Quote)
	}
	picture := w.quoteOf(ctx, &waE2E.ContextInfo{Participant: proto.String(alice.String()), QuotedMessage: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Mimetype: proto.String("image/png")}}})
	if *picture != (connector.Quote{Body: "picture.png", Author: "Alice"}) {
		t.Errorf("the quote of a picture = %+v", picture)
	}
	w.translate(ctx, &events.GroupInfo{JID: group})
	if len(w.groups) != 0 {
		t.Error("a change of the group has no effect")
	}
	other := one[connector.MessageReceived](t, w.translate(ctx, message(types.NewJID("9", types.GroupServer), alice, "C", text("x"))))
	// A group that WhatsApp cannot describe has no member list. A list with only
	// the author makes the hub remove all the other members of a known group.
	if other.Conversation.Title != "WhatsApp group" || len(other.Conversation.Members) != 0 || other.Sender == nil {
		t.Errorf("an unknown group = %+v", other)
	}
	if e := one[connector.MessageReceived](t, w.translate(ctx, message(alice, me, "D", text("from the phone")))); e.Sender != nil || e.Conversation.Peer.Name != "Alice" {
		t.Errorf("mine = %+v", e)
	}

	key := &waCommon.MessageKey{ID: proto.String("A")}
	edit := &waE2E.ProtocolMessage{Key: key, Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(), EditedMessage: text("hello")}
	if e := one[connector.MessageEdited](t, w.translate(ctx, message(lid, lid, "E", &waE2E.Message{ProtocolMessage: edit}))); e.Body != "hello" || e.ExternalID != "A" {
		t.Errorf("edit = %+v", e)
	}
	revoke := &waE2E.ProtocolMessage{Key: key, Type: waE2E.ProtocolMessage_REVOKE.Enum()}
	if e := one[connector.MessageDeleted](t, w.translate(ctx, message(lid, lid, "F", &waE2E.Message{ProtocolMessage: revoke}))); e.ExternalID != "A" {
		t.Errorf("deletion = %+v", e)
	}
	if e := one[connector.ReactionChanged](t, w.translate(ctx, message(lid, lid, "G", p.BuildReaction(alice, me, "A", "")))); !e.Removed || e.From.Name != "Alice" {
		t.Errorf("reaction = %+v", e)
	}
	for name, raw := range map[string]any{
		"the keys of a device": message(lid, lid, "H", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_APP_STATE_SYNC_KEY_SHARE.Enum()}}),
		"the status page":      message(types.StatusBroadcastJID, alice, "I", text("status")),
		"an empty message":     message(alice, alice, "J", &waE2E.Message{}),
		"a played recording":   &events.Receipt{MessageIDs: []string{"A"}, Type: types.ReceiptTypePlayed},
		"an unknown receipt":   &events.Receipt{MessageIDs: []string{"none"}, Type: types.ReceiptTypeRead},
		"a different event":    &events.Presence{},
	} {
		if got := w.translate(ctx, raw); len(got) != 0 {
			t.Errorf("%s = %+v", name, got)
		}
	}
}

func TestMentions(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	ctx := t.Context()
	said := func(s string, all uint32, ids ...string) *waE2E.Message {
		return &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: &s, ContextInfo: &waE2E.ContextInfo{MentionedJID: ids, NonJIDMentions: &all}}}
	}
	in := one[connector.MessageReceived](t, w.translate(ctx, message(group, carol, "A",
		said("🎉 @901, @9012 and @900 @33600000001", 0, lid.String(), mine.String(), "a:b:c@x", alice.String()))))
	if in.Body != "🎉 @Alice, @9012 and @900 @Alice" || !in.Mentioned || len(in.Mentions) != 3 || !in.Mentions[1].Owner || in.Mentions[2].Address != "+33600000001" {
		t.Fatalf("message = %+v", in)
	}
	if name := core.TextAt(in.Body, in.Mentions[2].Part); name != "@Alice" {
		t.Errorf("mention = %q", name)
	}
	in = one[connector.MessageReceived](t, w.translate(ctx, message(group, carol, "B", said("@all look", 1))))
	if !in.Mentioned || len(in.Mentions) != 1 || !in.Mentions[0].Everyone {
		t.Errorf("a message for all = %+v", in)
	}
	edit := &waE2E.ProtocolMessage{Key: &waCommon.MessageKey{ID: proto.String("A")}, Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(), EditedMessage: said("only @901", 0, lid.String())}
	if e := one[connector.MessageEdited](t, w.translate(ctx, message(group, carol, "C", &waE2E.Message{ProtocolMessage: edit}))); e.Body != "only @Alice" || len(e.Mentions) != 1 {
		t.Errorf("edit = %+v", e)
	}

	// The group uses the hidden ID of Alice. Bob is not a member.
	out := connector.Outgoing{ConversationID: group.String(), Body: "@Al @Bob @Al @everyone", Mentions: []connector.Mention{
		{Part: core.Part{Start: 0, Length: 3}, Address: "+33600000001"},
		{Part: core.Part{Start: 4, Length: 4}, Address: "+33600000009"},
		{Part: core.Part{Start: 9, Length: 3}, Address: "+33600000001"},
		{Part: core.Part{Start: 13, Length: 9}, Everyone: true},
	}}
	if _, err := w.Send(ctx, out); err != nil {
		t.Fatal(err)
	}
	x := p.sent[0].GetExtendedTextMessage()
	if x.GetText() != "@901 @Bob @901 @all" || strings.Join(x.GetContextInfo().GetMentionedJID(), ",") != lid.String() || x.GetContextInfo().GetNonJIDMentions() != 1 {
		t.Errorf("sent = %+v", x)
	}
	out.ConversationID = "9@g.us"
	if _, err := w.Send(ctx, out); err == nil {
		t.Error("a mention leaves for an unknown group")
	}
	change := connector.Edit{ConversationID: out.ConversationID, ExternalID: "M1", Body: out.Body, Mentions: out.Mentions}
	if err := w.Edit(ctx, change); err == nil {
		t.Error("a new text leaves for an unknown group")
	}
	change.ConversationID = group.String()
	if err := w.Edit(ctx, change); err != nil {
		t.Fatal(err)
	}
	if x := p.sent[1].GetProtocolMessage().GetEditedMessage().GetExtendedTextMessage(); x.GetText() != "@901 @Bob @901 @all" || len(x.GetContextInfo().GetMentionedJID()) != 1 {
		t.Errorf("edited = %+v", x)
	}
}

func TestReceipts(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	ctx := t.Context()
	for i, sender := range []types.JID{alice, carol, alice} {
		e := message(group, sender, fmt.Sprint("G", i), text("x"))
		e.Info.Timestamp = time.Unix(int64(1000+i), 0)
		w.translate(ctx, e)
	}
	if err := w.MarkRead(ctx, group.String(), "G1"); err != nil {
		t.Fatal(err)
	}
	if err := w.MarkRead(ctx, group.String(), "G2"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(p.read, "|"); len(p.read) != 3 || !strings.Contains(got, "123 902 G1") || p.read[2] != "123 33600000001 G2" {
		t.Errorf("read = %s", got)
	}
	id, err := w.Send(ctx, connector.Outgoing{ConversationID: alice.String(), Body: "seen?"})
	_ = err // The handler of this test is empty.
	source := types.MessageSource{Chat: lid, Sender: lid}
	if e := one[connector.MessagesRead](t, w.translate(ctx, &events.Receipt{MessageSource: source, MessageIDs: []string{id}, Type: types.ReceiptTypeRead})); e.ByOwner || e.ConversationID != alice.String() || e.ExternalID != id {
		t.Errorf("read = %+v", e)
	}
	if e := one[connector.MessagesArrived](t, w.translate(ctx, &events.Receipt{MessageSource: source, MessageIDs: []string{id}})); e.ConversationID != alice.String() || e.ExternalID != id || !e.Only || e.From != nil {
		t.Errorf("arrived = %+v", e)
	}
	source = types.MessageSource{Chat: group, Sender: alice, IsGroup: true}
	if e := one[connector.MessagesArrived](t, w.translate(ctx, &events.Receipt{MessageSource: source, MessageIDs: []string{"mine"}})); e.ConversationID != group.String() || e.From.Address != "+33600000001" {
		t.Errorf("arrived in a group = %+v", e)
	}
	if e := one[connector.MessagesRead](t, w.translate(ctx, &events.Receipt{MessageSource: source, MessageIDs: []string{"G2"}, Type: types.ReceiptTypeRead})); e.ByOwner || e.From.Address != "+33600000001" {
		t.Errorf("read in a group = %+v", e)
	}
	source = types.MessageSource{Chat: group, Sender: me, IsFromMe: true, IsGroup: true}
	if e := one[connector.MessagesRead](t, w.translate(ctx, &events.Receipt{MessageSource: source, MessageIDs: []string{"G2"}, Type: types.ReceiptTypeRead})); !e.ByOwner {
		t.Errorf("read on the phone = %+v", e)
	}
	if got := w.translate(ctx, &events.Receipt{MessageSource: source, MessageIDs: []string{"G2"}}); len(got) != 0 {
		t.Errorf("the other device of the owner got it: %+v", got)
	}
}

func old(id string, age time.Duration, fromMe bool) *waHistorySync.HistorySyncMsg {
	return &waHistorySync.HistorySyncMsg{Message: &waWeb.WebMessageInfo{
		Key: &waCommon.MessageKey{ID: &id, FromMe: &fromMe}, Message: text(id), MessageTimestamp: proto.Uint64(uint64(time.Now().Add(-age).Unix())), //nolint:gosec // A time of this test.
	}}
}

func TestOlder(t *testing.T) { //nolint:paralleltest // It changes phoneWait.
	w, p := start(t)
	ctx := t.Context()
	p.AddEventHandler(func(e any) { w.translate(ctx, e) })
	w.message(ctx, message(alice, me, "first", text("hello")), true, "")
	chat := &waHistorySync.Conversation{ID: proto.String(lid.String()), Messages: []*waHistorySync.HistorySyncMsg{old("b", 60*24*time.Hour, false), old("a", 90*24*time.Hour, true)}}
	p.answer = &waHistorySync.HistorySync{SyncType: waHistorySync.HistorySync_ON_DEMAND.Enum(), Conversations: []*waHistorySync.Conversation{chat}}
	page, err := w.Older(ctx, alice.String(), connector.Place{ID: "first", At: time.Now()})
	if err != nil || len(page.Events) != 2 || page.Events[0].(connector.MessageReceived).Body != "a" || page.Next == nil || page.Next.ID != "a" || !p.older[0].IsFromMe {
		t.Fatalf("page = %+v, %v, asked %+v", page, err, p.older)
	}
	chat.EndOfHistoryTransferType = waHistorySync.Conversation_COMPLETE_AND_NO_MORE_MESSAGE_REMAIN_ON_PRIMARY.Enum()
	if page, err := w.Older(ctx, alice.String(), *page.Next); err != nil || page.Next != nil {
		t.Errorf("the last page = %+v, %v", page, err)
	}
	if page, err := w.Older(ctx, alice.String(), connector.Place{}); err != nil || page.Next != nil {
		t.Errorf("without a message = %+v, %v", page, err)
	}
	if _, err := w.Older(ctx, "a:b:c@x", connector.Place{ID: "x"}); err == nil {
		t.Error("a wrong chat is not an error")
	}
	w.translate(ctx, &events.HistorySync{Data: p.answer}) // Nobody waits for this one.
	p.answer = nil
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := w.Older(stopped, alice.String(), connector.Place{ID: "a"}); !errors.Is(err, context.Canceled) {
		t.Errorf("a stop = %v", err)
	}
	defer func(d time.Duration) { phoneWait = d }(phoneWait)
	phoneWait = time.Millisecond
	if _, err := w.Older(ctx, alice.String(), connector.Place{ID: "a"}); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Errorf("a phone that is off = %v", err)
	}
	p.fail = errors.New("no network")
	if _, err := w.Older(ctx, alice.String(), connector.Place{ID: "a"}); err == nil {
		t.Error("a problem of WhatsApp is not an error")
	}
}

func TestHistory(t *testing.T) {
	t.Parallel()
	w, _ := start(t)
	data := &waHistorySync.HistorySync{Conversations: []*waHistorySync.Conversation{
		{ID: proto.String(alice.String()), UnreadCount: proto.Uint32(1), Messages: []*waHistorySync.HistorySyncMsg{
			old("new", time.Minute, false), old("mine", time.Hour, true), old("seen", 2*time.Hour, false), old("first", 900*24*time.Hour, false),
		}},
		{ID: proto.String("a:b:c@x")},
	}}
	var got []string
	for _, e := range w.translate(t.Context(), &events.HistorySync{Data: data}) {
		m := e.(connector.MessageReceived)
		got = append(got, fmt.Sprint(m.Body, " ", m.Seen))
	}
	if strings.Join(got, "|") != "first true|seen true|mine true|new false" {
		t.Errorf("history = %q", got)
	}
}

func TestTheLoginAsksForAllMessages(t *testing.T) {
	t.Parallel()
	d := proto.CloneOf(store.DeviceProps)
	describe(d)
	if c := d.HistorySyncConfig; d.GetOs() != "Tutti" || !d.GetRequireFullSync() || c.GetFullSyncDaysLimit() < 3*365 || !c.GetSupportGroupHistory() {
		t.Errorf("device = %v", d)
	}
}

// A group that WhatsApp does not describe gives no list of members: the hub
// makes the members of the team equal to a list that is not empty.
func TestGroupWithoutADescription(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	ctx := t.Context()
	left := types.NewJID("9", types.GroupServer)
	asked := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.asked
	}
	for _, id := range []string{"A", "B", "C"} {
		m := one[connector.MessageReceived](t, w.translate(ctx, message(left, alice, id, text("x"))))
		if m.Conversation.ID != left.String() || m.Conversation.Title != "WhatsApp group" || len(m.Conversation.Members) != 0 || m.Sender.Name != "Alice" {
			t.Errorf("message %s = %+v", id, m)
		}
	}
	if n := asked(); n != 1 {
		t.Errorf("%d requests for a group that WhatsApp does not describe", n)
	}

	// The history of the phone has the name of the group.
	old := &waHistorySync.HistorySyncMsg{Message: &waWeb.WebMessageInfo{
		Key: &waCommon.MessageKey{ID: proto.String("D")}, Message: text("before"), MessageTimestamp: proto.Uint64(uint64(time.Now().Add(-time.Hour).Unix())), //nolint:gosec // A time of this test.
	}}
	data := &waHistorySync.HistorySync{Conversations: []*waHistorySync.Conversation{
		{ID: proto.String(left.String()), Name: proto.String("Old friends"), Messages: []*waHistorySync.HistorySyncMsg{old}},
	}}
	m := one[connector.MessageReceived](t, w.translate(ctx, &events.HistorySync{Data: data}))
	if m.Conversation.Title != "Old friends" || len(m.Conversation.Members) != 0 || asked() != 1 {
		t.Errorf("history = %+v, %d requests", m, asked())
	}

	// The bridge asks again after some minutes, and after a change of the group.
	w.mu.Lock()
	w.failed[left] = time.Now().Add(-groupRetry - time.Second)
	w.mu.Unlock()
	w.translate(ctx, message(left, alice, "E", text("x")))
	w.translate(ctx, &events.GroupInfo{JID: left})
	w.translate(ctx, message(left, alice, "F", text("x")))
	if n := asked(); n != 3 {
		t.Errorf("%d requests after the wait and the change", n)
	}

	// A group with a description is not in this list.
	in := one[connector.MessageReceived](t, w.translate(ctx, message(group, carol, "G", text("x"))))
	if in.Conversation.Title != "Climbing" || len(in.Conversation.Members) != 2 || len(w.failed) != 1 {
		t.Errorf("group = %+v, failed %v", in, w.failed)
	}
}

// The hub can give a message to the bridge before WhatsApp answered.
func TestSendWaitsForTheConnection(t *testing.T) {
	t.Parallel()
	w, p := startOffline(t)
	ctx := t.Context()
	sent := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return len(p.sent)
	}
	done := make(chan error, 1)
	go func() { done <- second(w.Send(ctx, connector.Outgoing{ConversationID: alice.String(), Body: "early"})) }()
	select {
	case err := <-done:
		t.Fatalf("the send did not wait: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if sent() != 0 {
		t.Fatal("a message left without a connection")
	}
	go func() { _ = w.Run(ctx, func(context.Context, connector.Event) error { return nil }) }()
	select {
	case err := <-done:
		if err != nil || sent() != 1 {
			t.Errorf("send = %v, %d messages left", err, sent())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the send did not continue after the connection")
	}

	// Without a connection, the message fails and nothing leaves.
	w, p = startOffline(t)
	w.connectWait = 20 * time.Millisecond
	if _, err := w.Send(ctx, connector.Outgoing{ConversationID: alice.String(), Body: "never"}); err == nil || !strings.Contains(err.Error(), "not connected") || sent() != 0 {
		t.Errorf("send without a connection = %v, %d messages left", err, sent())
	}
	if _, err := w.history.get(ctx, alice, "M1"); err == nil {
		t.Error("the history has a message that did not leave")
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := w.Send(stopped, connector.Outgoing{ConversationID: alice.String(), Body: "never"}); !errors.Is(err, context.Canceled) {
		t.Errorf("send after the end = %v", err)
	}
}

// A file and a name in a group need a request to WhatsApp before the message.
func TestSendAsksNothingBeforeTheConnection(t *testing.T) {
	t.Parallel()
	for name, out := range map[string]connector.Outgoing{
		"file": {ConversationID: alice.String(), Files: []connector.File{{Name: "a.png", MediaType: "image/png", Data: []byte("png")}}},
		"name": {ConversationID: group.String(), Body: "@Al", Mentions: []connector.Mention{{Part: core.Part{Start: 0, Length: 3}, Address: "+33600000001"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, p := startOffline(t)
			ctx := t.Context()
			asked := func() int {
				p.mu.Lock()
				defer p.mu.Unlock()
				return p.asked + len(p.files) + len(p.sent)
			}
			done := make(chan error, 1)
			go func() { done <- second(w.Send(ctx, out)) }()
			select {
			case err := <-done:
				t.Fatalf("the send did not wait: %v", err)
			case <-time.After(100 * time.Millisecond):
			}
			if asked() != 0 {
				t.Fatal("WhatsApp got a request without a connection")
			}
			go func() { _ = w.Run(ctx, func(context.Context, connector.Event) error { return nil }) }()
			select {
			case err := <-done:
				if err != nil || asked() != 2 {
					t.Errorf("send = %v, %d requests", err, asked())
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the send did not continue after the connection")
			}
		})
	}
}

func TestFiles(t *testing.T) {
	t.Parallel()
	w, _ := start(t)
	ctx := t.Context()
	quote := &waE2E.ContextInfo{StanzaID: proto.String("Q")}
	for _, tt := range []struct {
		file          connector.File
		caption, name string
		body          string
	}{
		{connector.File{Name: "a.png", MediaType: "image/png"}, "look", "picture.png", "look"},
		{connector.File{Name: "a.mp4", MediaType: "video/mp4"}, "", "video.mp4", ""},
		{connector.File{Name: "a.ogg", MediaType: "audio/ogg; codecs=opus", Voice: true, Duration: 3 * time.Second}, "", "sound.ogg", ""},
		// A sound has no text, so it leaves as a document.
		{connector.File{Name: "a.ogg", MediaType: "audio/ogg"}, "listen", "a.ogg", "listen"},
		{connector.File{Name: "a.pdf", MediaType: "application/pdf"}, "", "a.pdf", ""},
	} {
		tt.file.Data = []byte("OpusHead")
		m, err := w.media(ctx, tt.file, tt.caption, quote)
		if err != nil {
			t.Fatal(err)
		}
		body, info, f := content(m)
		if body != tt.body || info.GetStanzaID() != "Q" || f == nil || f.Name != tt.name || f.MediaType != tt.file.MediaType || f.Voice != tt.file.Voice || f.Size != 8 || f.Duration != tt.file.Duration {
			t.Errorf("%s = %q %+v", tt.file.Name, body, f)
		}
	}
	for _, tt := range []struct {
		mediaType, data string
		voice           bool
		seconds         time.Duration
		want            string
	}{
		{"audio/ogg; codecs=opus", "OggS OpusHead", true, 900 * time.Millisecond, "audio/ogg; codecs=opus true 1"},
		{"audio/ogg", "OggS OpusHead", true, 61500 * time.Millisecond, "audio/ogg; codecs=opus true 62"},
		{"audio/ogg", "OggS OpusHead", false, 0, "audio/ogg; codecs=opus false 0"},
		{"audio/mp4", "ftyp", true, time.Second, "audio/mp4 false 1"},
		{"audio/mpeg", "ID3", false, 0, "audio/mpeg false 0"},
		// The phone does not play these, so they leave as documents.
		{"audio/ogg", "OggS vorbis", true, time.Second, "document audio/ogg"},
		{"audio/webm", "webm", true, time.Second, "document audio/webm"},
		{"audio/wav", "RIFF", false, 0, "document audio/wav"},
	} {
		m, err := w.media(ctx, connector.File{Name: "a", MediaType: tt.mediaType, Data: []byte(tt.data), Voice: tt.voice, Duration: tt.seconds}, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		got := "document " + m.GetDocumentMessage().GetMimetype()
		if a := m.GetAudioMessage(); a != nil {
			got = fmt.Sprint(a.GetMimetype(), " ", a.GetPTT(), " ", a.GetSeconds())
		}
		if got != tt.want {
			t.Errorf("%s %q = %s, want %s", tt.mediaType, tt.data, got, tt.want)
		}
	}
	for want, m := range map[string]*waE2E.Message{
		"on my way": {LiveLocationMessage: &waE2E.LiveLocationMessage{Caption: proto.String("on my way")}},
	} {
		if body, _, _ := content(m); body != want {
			t.Errorf("content = %q, want %q", body, want)
		}
	}
	if _, _, f := content(&waE2E.Message{StickerMessage: &waE2E.StickerMessage{}}); f == nil || f.MediaType != "image/webp" {
		t.Errorf("sticker = %+v", f)
	}
}

func TestPlaces(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	home := core.Place{Name: "Home", Address: "1 Long Road", Latitude: 1.5, Longitude: 2}
	if _, err := w.Send(t.Context(), connector.Outgoing{ConversationID: alice.String(), Place: &home}); err != nil {
		t.Fatal(err)
	}
	if got := placeOf(p.sent[0]); got == nil || *got != home {
		t.Errorf("the place left as %+v", got)
	}
	live := placeOf(&waE2E.Message{LiveLocationMessage: &waE2E.LiveLocationMessage{
		DegreesLatitude: proto.Float64(1.5), DegreesLongitude: proto.Float64(2), AccuracyInMeters: proto.Uint32(9),
	}})
	if live == nil || live.Latitude != 1.5 || live.Accuracy != 9 || !strings.Contains(live.Address, "on your phone only") {
		t.Errorf("a live location = %+v", live)
	}
	if got := placeOf(&waE2E.Message{}); got != nil {
		t.Errorf("a text has the place %+v", got)
	}
	received := w.message(t.Context(), message(alice, alice, "place", &waE2E.Message{LocationMessage: locationMessage(home, nil)}), false, "")
	if len(received) != 1 || received[0].(connector.MessageReceived).Place == nil {
		t.Errorf("received = %+v", received)
	}
	// JSON has no such number, so the hub would never get the event.
	nowhere := proto.Float64(math.NaN())
	for id, m := range map[string]*waE2E.Message{
		"nowhere":      {LocationMessage: &waE2E.LocationMessage{DegreesLatitude: nowhere}},
		"live nowhere": {LiveLocationMessage: &waE2E.LiveLocationMessage{DegreesLongitude: nowhere}},
	} {
		received := w.message(t.Context(), message(alice, alice, id, m), false, "")
		if len(received) != 1 {
			t.Fatalf("%s = %+v", id, received)
		}
		if e := received[0].(connector.MessageReceived); e.Place != nil || e.Body != "[Location in WhatsApp]" {
			t.Errorf("%s = %+v", id, e)
		}
	}
}

func TestProblems(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	ctx := t.Context()
	nothing := func(context.Context, connector.Event) error { return nil }
	for raw, login := range map[any]bool{
		&events.LoggedOut{}: true, &events.TemporaryBan{Expire: time.Hour}: true, &events.ClientOutdated{}: false, &events.StreamReplaced{}: false,
	} {
		done := make(chan error)
		go func() {
			done <- w.Run(ctx, func(context.Context, connector.Event) error { go p.emit(raw); return nil })
		}()
		if err := <-done; err == nil || errors.Is(err, connector.ErrLogin) != login {
			t.Errorf("%T = %v", raw, err)
		}
	}
	p.fail = errors.New("no network")
	if err := w.Run(ctx, nothing); !errors.Is(err, p.fail) {
		t.Errorf("error = %v", err)
	}
	if _, err := w.Send(ctx, connector.Outgoing{ConversationID: alice.String(), Body: "x"}); !errors.Is(err, p.fail) || len(p.sent) != 0 {
		t.Errorf("error = %v", err)
	}
	for name, err := range map[string]error{
		"an unknown question": second(w.Send(ctx, connector.Outgoing{ConversationID: alice.String(), ReplyTo: "none"})),
		"an unknown message":  w.React(ctx, connector.Reaction{ConversationID: alice.String(), ExternalID: "none"}),
		"an edit":             w.Edit(ctx, connector.Edit{ConversationID: alice.String(), ExternalID: "x"}),
		"a deletion":          w.Delete(ctx, alice.String(), "x"),
		"a wrong chat 4":      w.Edit(ctx, connector.Edit{ConversationID: "a:b:c@x"}),
		"a wrong chat 5":      w.Delete(ctx, "a:b:c@x", ""),
		"an unknown receipt":  w.MarkRead(ctx, alice.String(), "none"),
		"a wrong chat":        second(w.Send(ctx, connector.Outgoing{ConversationID: "a:b:c@x"})),
		"a wrong chat 2":      w.React(ctx, connector.Reaction{ConversationID: "a:b:c@x"}),
		"a wrong chat 3":      w.MarkRead(ctx, "a:b:c@x", ""),
		"no WhatsApp":         second(w.OpenDirect(ctx, "+1")),
		"no number":           second(w.FindNumber(ctx, "+1")),
		"a refused member":    second(w.CreateGroup(ctx, "refused", []string{"+33600000001"})),
		"a wrong member":      second(w.CreateGroup(ctx, "x", []string{"+1"})),
		"a wrong file":        second(w.Download(ctx, "%")),
		"a wrong file 2":      second(w.Download(ctx, "AAAA")),
	} {
		if err == nil {
			t.Errorf("%s works", name)
		}
	}
	if c, err := w.FindNumber(ctx, "+33600000001"); err != nil || c.Address != "+33600000001" || c.Phone != c.Address {
		t.Errorf("the person of a number = %+v, %v", c, err)
	}
	if id, err := w.OpenDirect(ctx, carol.String()); err != nil || id != carol.String() {
		t.Errorf("a person without a number = %q, %v", id, err)
	}
}

func second[T any](_ T, err error) error { return err }

func TestPair(t *testing.T) {
	t.Parallel()
	for last, want := range map[string]string{
		"success": "", "timeout": "no phone", "err-client-outdated": "update Tutti", "passkey-request": "passkey", "error": "boom", "err-other": "err-other", "": "stopped",
	} {
		codes := make(chan whatsmeow.QRChannelItem, 2)
		codes <- whatsmeow.QRChannelItem{Event: "code", Code: "1@x"}
		if last != "" {
			item := whatsmeow.QRChannelItem{Event: last}
			if last == "error" {
				item.Error = errors.New("boom")
			}
			codes <- item
		}
		close(codes)
		shown := ""
		err := pair(codes, scan(func(s connector.Step) { shown = s.Text }))
		if shown != "1@x" || (err == nil) != (want == "") || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%q = %v after %q", last, err, shown)
		}
	}
}

// phoneLinker gives the code that the user enters on the phone.
type phoneLinker struct {
	numbers []string
	err     error
}

func (l *phoneLinker) PairPhone(_ context.Context, phone string, _ bool, _ whatsmeow.PairClientType, _ string) (string, error) {
	l.numbers = append(l.numbers, phone)
	return "ABCD-1234", l.err
}

func TestPairWithoutACamera(t *testing.T) {
	t.Parallel()
	login := func(l *phoneLinker) ([]connector.Step, error) {
		codes := make(chan whatsmeow.QRChannelItem, 3)
		codes <- whatsmeow.QRChannelItem{Event: "code", Code: "1@x"}
		codes <- whatsmeow.QRChannelItem{Event: "code", Code: "2@x"}
		codes <- whatsmeow.QRChannelItem{Event: "success"}
		var shown []connector.Step
		err := pair(codes, enter(t.Context(), l, "+33612345678", func(s connector.Step) { shown = append(shown, s) }))
		return shown, err
	}
	l := &phoneLinker{}
	shown, err := login(l)
	if err != nil || len(shown) != 1 || shown[0].Kind != connector.StepConfirm || shown[0].Text != "ABCD-1234" || !strings.Contains(shown[0].Help, "Link with phone number") {
		t.Errorf("steps = %+v, %v", shown, err)
	}
	if len(l.numbers) != 1 || l.numbers[0] != "+33612345678" {
		t.Errorf("Tutti asked for the codes of %q", l.numbers)
	}
	if shown, err := login(&phoneLinker{err: whatsmeow.ErrPhoneNumberTooShort}); !errors.Is(err, whatsmeow.ErrPhoneNumberTooShort) || len(shown) != 0 {
		t.Errorf("a wrong number = %+v, %v", shown, err)
	}
	if _, err := (driver{}).Start(t.Context(), map[string]string{"phone": "0612345678"}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a number without its country = %v", err)
	}
}

func TestDevices(t *testing.T) {
	t.Setenv(bridge.DataVariable, t.TempDir())
	ctx := t.Context()
	if (driver{}).Network() != "whatsapp" || (driver{}).Form().Action != "" {
		t.Error("driver")
	}
	c, _, err := devices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []types.JID{types.NewADJID("1", 0, 3), types.NewADJID("33700000000", 0, 3), types.NewADJID("33700000000", 0, 4)} {
		d := c.NewDevice()
		d.ID, d.LID = &id, types.NewADJID("9"+id.User, 1, uint8(id.Device)) //nolint:gosec // A small number.
		d.Account = &waAdv.ADVSignedDeviceIdentity{
			Details: []byte("x"), AccountSignature: make([]byte, 64), AccountSignatureKey: make([]byte, 32), DeviceSignature: make([]byte, 64),
		}
		if err := c.PutDevice(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	step, err := finish(ctx, c, types.NewADJID("33700000000", 0, 4))
	if err != nil || step.Address != "+33700000000" {
		t.Fatalf("step = %+v, %v", step, err)
	}
	if all, err := c.GetAllDevices(ctx); err != nil || len(all) != 2 {
		t.Errorf("devices = %v, %v", all, err)
	}
	conn, err := driver{}.Open(step.Login, nil)
	if err != nil || conn.Network() != "whatsapp" {
		t.Fatalf("connector = %v, %v", conn, err)
	}
	number, _ := conn.(*whatsApp).phone.own()
	if number.User != "33700000000" || conn.(*whatsApp).phone.nameOf(ctx, alice) != "" || !conn.(*whatsApp).phone.numberOf(ctx, lid).IsEmpty() {
		t.Error("the client has no device")
	}
	gone, _ := json.Marshal(login{types.NewADJID("5", 0, 1)})
	if _, err := (driver{}).Open(gone, nil); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a removed device = %v", err)
	}
	if _, err := (driver{}).Open(json.RawMessage("["), nil); err == nil {
		t.Error("a wrong login opens")
	}
}

// Without a network, the login must end and tell the reason.
func TestLoginWithoutANetwork(t *testing.T) {
	t.Setenv(bridge.DataVariable, t.TempDir())
	for _, phone := range []string{"", "+33612345678"} {
		p, err := driver{}.Start(t.Context(), map[string]string{"phone": phone})
		if err != nil {
			t.Fatal(err)
		}
		if step, err := p.Next(t.Context(), connector.Step{}); err == nil {
			t.Errorf("step = %+v with the number %q", step, phone)
		}
		p.Close()
	}
}

func TestDatabaseProblems(t *testing.T) {
	t.Setenv(bridge.DataVariable, filepath.Join(t.TempDir(), "missing"))
	if _, err := (driver{}).Start(t.Context(), nil); err == nil {
		t.Error("a login without a folder works")
	}
	if _, err := (driver{}).Open(json.RawMessage(`{"Device": "1:2@s.whatsapp.net"}`), nil); err == nil {
		t.Error("a connector without a folder works")
	}
	w, _ := start(t)
	ctx := t.Context()
	exec := func(query string) {
		if _, err := w.history.db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO tutti_message VALUES ('" + alice.String() + "', 'x', 'a:b:c@x', 'hi', 1, 0)")
	if err := w.MarkRead(ctx, alice.String(), "x"); err == nil {
		t.Error("a wrong author works")
	}
	exec("DROP TABLE tutti_message")
	if err := w.MarkRead(ctx, alice.String(), "x"); err == nil {
		t.Error("a receipt without the database works")
	}
	if _, err := w.history.unseen(ctx, alice, time.Now()); err == nil {
		t.Error("no database")
	}
}

// Two accounts in one group see a different author for the same message.
func TestHistoryOfTwoAccounts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := files.Database(ctx, t.TempDir(), "x.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	first, err := newHistory(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	// A row from before the second account has no account.
	if _, err := db.ExecContext(ctx, `INSERT INTO tutti_message (chat, id, sender, body, at) VALUES (?, 'old', '', 'before', 1)`, alice.String()); err != nil {
		t.Fatal(err)
	}
	second := &history{db: db}
	if err := errors.Join(first.use(ctx, "1"), second.use(ctx, "2")); err != nil {
		t.Fatal(err)
	}
	for h, sender := range map[*history]types.JID{first: {}, second: alice} {
		if err := h.add(ctx, entry{id: "m", chat: alice, sender: sender, text: "hi", at: time.Unix(2, 0)}, false); err != nil {
			t.Fatal(err)
		}
		if e, err := h.get(ctx, alice, "m"); err != nil || e.sender != sender {
			t.Errorf("author = %v, %v, want %v", e.sender, err, sender)
		}
	}
	if e, err := first.get(ctx, alice, "old"); err != nil || e.text != "before" {
		t.Errorf("an old message = %v, %v", e, err)
	}
	if _, err := second.get(ctx, alice, "old"); err == nil {
		t.Error("the second account has the messages of the first one")
	}
}

func TestChangeGroup(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	ctx := t.Context()
	change := func(g connector.GroupChange) error {
		g.ConversationID = group.String()
		return w.ChangeGroup(ctx, g)
	}
	for _, g := range []connector.GroupChange{{Rename: strings.Repeat("é", 30)}, {Add: "+33600000001"}, {Remove: "+33600000001"}, {Leave: true}} {
		if err := change(g); err != nil {
			t.Error(err)
		}
	}
	// A group can know a person by the hidden number.
	if _, err := w.conversation(ctx, group, ""); err != nil {
		t.Fatal(err)
	}
	if err := change(connector.GroupChange{Remove: "+33600000001"}); err != nil || len(w.groups) != 0 {
		t.Errorf("remove = %v, %v", err, w.groups)
	}
	want := "name " + strings.Repeat("é", 25) + "|add " + alice.String() + "|remove " + alice.String() + "|leave|remove " + lid.String()
	if got := strings.Join(p.changes, "|"); got != want {
		t.Errorf("changes = %q\nwant      %q", got, want)
	}
	p.fail = errors.New("not an administrator")
	for name, err := range map[string]error{
		"a refused name": change(connector.GroupChange{Rename: "x"}), "a refused person": change(connector.GroupChange{Remove: "+33600000001"}),
		"a person without WhatsApp": change(connector.GroupChange{Add: "+1"}), "a wrong person": change(connector.GroupChange{Add: "a:b:c@x"}),
		"a wrong group": w.ChangeGroup(ctx, connector.GroupChange{ConversationID: "a:b:c@x"}),
	} {
		if err == nil {
			t.Errorf("%s works", name)
		}
	}
	p.fail = nil
	if err := change(connector.GroupChange{Add: carol.String()}); err == nil || !strings.Contains(err.Error(), "WhatsApp refused") {
		t.Errorf("a person who refuses = %v", err)
	}
}

// The phone puts the reactions of an old message in the message itself.
func TestOldReactions(t *testing.T) {
	t.Parallel()
	w, _ := start(t)
	reaction := func(from string, mine bool, emoji string) *waWeb.Reaction {
		return &waWeb.Reaction{Key: &waCommon.MessageKey{Participant: &from, FromMe: &mine}, Text: &emoji, SenderTimestampMS: proto.Int64(5000)}
	}
	read := func(chat types.JID, all ...*waWeb.Reaction) string {
		m := old("a", time.Hour, true)
		m.Message.Reactions = all
		events, _ := w.page(t.Context(), chat, &waHistorySync.Conversation{Messages: []*waHistorySync.HistorySyncMsg{m}})
		var out []string
		for _, e := range events[1:] {
			r := e.(connector.ReactionChanged)
			from := "me"
			if r.From != nil {
				from = r.From.Name
			}
			out = append(out, fmt.Sprint(from, " ", r.Emoji, " ", r.ExternalID, " ", r.At.Unix()))
		}
		return strings.Join(out, ", ")
	}
	if got, want := read(alice, reaction("", false, "👍"), reaction("", true, "🎉")), "Alice 👍 a 5, me 🎉 a 5"; got != want {
		t.Errorf("a direct chat: %q, want %q", got, want)
	}
	if got, want := read(group, reaction(lid.String(), false, "👍"), reaction("", false, "👍"), reaction("", true, "🎉")), "Alice 👍 a 5, me 🎉 a 5"; got != want {
		t.Errorf("a group: %q, want %q", got, want)
	}
}
