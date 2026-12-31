package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/whatsmeow"
	armadillo "go.mau.fi/whatsmeow/proto"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/proto/waMediaTransport"
	"go.mau.fi/whatsmeow/proto/waMsgApplication"
	waStore "go.mau.fi/whatsmeow/store"
	watypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/tomMoulard/tutti/bridges/internal/files"
	"github.com/tomMoulard/tutti/bridges/internal/meta"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
)

func TestMain(m *testing.M) {
	silence()
	readWait, answerWait, secretWait, lateWait = time.Millisecond, 50*time.Millisecond, 2*time.Second, time.Millisecond
	// A closed port, so that no test speaks to Messenger.
	_ = os.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	os.Exit(m.Run())
}

const (
	me     = 1
	alice  = 20 // An encrypted chat.
	bob    = 21 // A chat without encryption.
	carol  = 22
	group  = 300
	hidden = 301 // The encrypted form of the group 300.
)

// fakeSite is a Messenger that shows each message that it gets.
type fakeSite struct {
	handle  handler
	mu      sync.Mutex
	n       int
	first   *table.LSTable
	next    *table.LSTable
	pages   map[int64]*table.LSTable // The answer about a thread or a person.
	apart   bool                     // The page of a thread arrives after the answer.
	files   map[string][]byte
	calls   []string
	quiet   bool   // Messenger accepts a message, but gives no ID.
	refuses string // The reason of a refusal.
	closed  int64  // Messenger refuses to open this chat.
	keyless error  // The answer to a new device.
	edited  string // The text in the first answer to an edit.
	owner   int64
	device  *waStore.Device
	number  uint16 // The number of the next device.
	secret  *fakeSecret
	link    error // The problem of the connection.
	err     error
}

// fakeSecret is the server of the encrypted chats.
type fakeSecret struct {
	site  *fakeSite
	emit  whatsmeow.EventHandlerWithSuccessStatus
	files map[string][]byte
	down  bool // It never connects.
	ends  any  // It answers a connection with this event.
	cut   bool // The connection ends after a message, and works again.
	err   error
}

func ms(age time.Duration) int64 { return time.Now().Add(-age).UnixMilli() }

func person1(id int64, name string) *table.LSDeleteThenInsertContact {
	return &table.LSDeleteThenInsertContact{Id: id, Name: name, ProfilePictureUrl: "https://x/" + strings.ToLower(name) + ".jpg?time=1"}
}

func thread1(id int64, kind table.ThreadType, title string) *table.LSDeleteThenInsertThread {
	return &table.LSDeleteThenInsertThread{ThreadKey: id, ThreadType: kind, ThreadName: title, FolderName: "inbox"}
}

func member(who int64) *table.LSAddParticipantIdToGroupThread {
	return &table.LSAddParticipantIdToGroupThread{ThreadKey: group, ContactId: who}
}

// line is a message without encryption.
func line(id string, thread, from int64, body string) *table.LSInsertMessage {
	return &table.LSInsertMessage{MessageId: "mid." + id, ThreadKey: thread, SenderId: from, Text: body, TimestampMs: ms(0)}
}

func said(all ...*table.LSInsertMessage) *table.LSTable { return &table.LSTable{LSInsertMessage: all} }

// inbox has the encrypted chat with Alice, the chat with Bob, and a group.
func inbox() *table.LSTable {
	return &table.LSTable{
		LSDeleteThenInsertContact:       []*table.LSDeleteThenInsertContact{person1(me, "Ada"), person1(alice, "Alice"), person1(bob, "Bob")},
		LSDeleteThenInsertThread:        []*table.LSDeleteThenInsertThread{thread1(alice, table.ENCRYPTED_OVER_WA_ONE_TO_ONE, ""), thread1(bob, table.ONE_TO_ONE, ""), thread1(group, table.GROUP_THREAD, "Trip")},
		LSAddParticipantIdToGroupThread: []*table.LSAddParticipantIdToGroupThread{member(me), member(alice), member(bob)},
	}
}

func openStore(t *testing.T, folder string) *store {
	t.Helper()
	db, err := files.Database(t.Context(), folder, "1.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	k, err := newStore(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func start(t *testing.T, folder string, change func(*fakeSite)) (*messenger, *fakeSite) {
	t.Helper()
	s := &fakeSite{first: inbox(), pages: map[int64]*table.LSTable{}, owner: me, number: 7}
	s.files = map[string][]byte{"https://x/alice.jpg?time=1": []byte("jpeg"), "https://x/bob.jpg?time=1": []byte("jpeg")}
	s.secret = &fakeSecret{site: s, files: map[string][]byte{}}
	if change != nil {
		change(s)
	}
	g, err := newConnector(t.Context(), me, openStore(t, folder), func(h handler) site { s.handle = h; return s })
	if err != nil {
		t.Fatal(err)
	}
	return g, s
}

// ready returns a connector that has the chats, without a connection.
func ready(t *testing.T, change func(*fakeSite)) (*messenger, *fakeSite) {
	t.Helper()
	g, s := start(t, t.TempDir(), change)
	if _, err := g.table(t.Context(), s.first, false); err != nil {
		t.Fatal(err)
	}
	close(g.ready)
	g.secret = s.secret
	close(g.secretUp)
	return g, s
}

func (s *fakeSite) called(format string, args ...any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, fmt.Sprintf(format, args...))
	return s.err
}

// did returns the calls since the last time.
func (s *fakeSite) did() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := strings.Join(s.calls, " | ")
	s.calls = nil
	return out
}

type fakeUser struct{ id int64 }

func (fakeUser) GetUsername() string  { return "" }
func (fakeUser) GetName() string      { return "Ada" }
func (fakeUser) GetAvatarURL() string { return "" }
func (u fakeUser) GetFBID() int64     { return u.id }

func (s *fakeSite) LoadMessagesPage(context.Context) (types.UserInfo, *table.LSTable, error) {
	return fakeUser{s.owner}, s.first, s.called("page")
}

func (s *fakeSite) Connect(ctx context.Context) error {
	if s.link != nil {
		go s.handle(ctx, &messagix.TransientDisconnectEvent{Err: s.link, ConnectionAttempts: 1})
		return nil
	}
	go func() {
		s.handle(ctx, &messagix.ConnectedEvent{})
		s.handle(ctx, &messagix.TransientDisconnectEvent{Err: errors.New("a short problem"), ConnectionAttempts: 1})
		s.handle(ctx, &messagix.ReconnectedEvent{})
	}()
	return nil
}
func (*fakeSite) Disconnect() {}

func (*fakeSite) WaitUntilCanSendMessages(context.Context, time.Duration) error { return nil }

func (*fakeSite) PostHandlePublishResponse(*table.LSTable) {}

func (*fakeSite) GetCursor(int64) string { return "cursor" }

func (s *fakeSite) FetchMoreThreads(context.Context, int64) (*socket.KeyStoreData, *table.LSTable, error) {
	next := s.next
	s.next = nil
	return nil, next, s.called("more")
}

func (s *fakeSite) show(t *table.LSTable) { go s.handle(context.Background(), t) }

func (s *fakeSite) ExecuteStatelessTask(_ context.Context, x socket.Task) error {
	t := x.(*socket.UpdatePresenceTask)
	return s.called("typing in %d %d", t.ThreadKey, t.IsGroupThread)
}

func (s *fakeSite) ExecuteTasks(_ context.Context, tasks ...socket.Task) (*table.LSTable, error) {
	out := &table.LSTable{}
	if s.refuses != "" {
		out.LSIssueNewError = []*table.LSIssueNewError{{ErrorMessage: s.refuses}}
	}
	var err error
	page := func(id int64) {
		s.mu.Lock()
		p := s.pages[id]
		s.mu.Unlock()
		switch {
		case p == nil:
		case s.apart:
			s.show(p)
		default:
			out = p
		}
	}
	for _, x := range tasks {
		switch x := x.(type) {
		case *socket.CreateThreadTask:
			err = s.called("open %d", x.ThreadFBID)
			if x.ThreadFBID == s.closed {
				out.LSIssueNewError = []*table.LSIssueNewError{{ErrorMessage: "this chat is not available"}}
			}
			page(x.ThreadFBID)
		case *socket.GetContactsFullTask:
			err = s.called("who is %d", x.ContactID)
			page(x.ContactID)
		case *socket.FetchMessagesTask:
			err = s.called("%d before %s", x.ThreadKey, x.ReferenceMessageId)
			page(x.ThreadKey)
		case *socket.SendMessageTask:
			err = s.called("%q to %d", x.Text, x.ThreadId)
			s.message(x, out)
		case *socket.SendReactionTask:
			err = s.called("%q on %s in %d", x.Reaction, x.MessageID, x.ThreadKey)
			s.show(&table.LSTable{LSUpsertReaction: []*table.LSUpsertReaction{{ThreadKey: x.ThreadKey, MessageId: x.MessageID, ActorId: me, Reaction: x.Reaction, TimestampMs: ms(0)}}})
		case *socket.EditMessageTask:
			err = s.called("edit %s", x.MessageID)
			text := x.Text
			if s.edited != "" {
				text = s.edited
			}
			out.LSEditMessage = []*table.LSEditMessage{{MessageID: x.MessageID, Text: text}}
			if s.edited == "" {
				s.show(&table.LSTable{LSEditMessage: out.LSEditMessage})
			}
		case *socket.DeleteMessageTask:
			err = s.called("delete %s", x.MessageId)
			s.show(&table.LSTable{LSDeleteMessage: []*table.LSDeleteMessage{{ThreadKey: bob, MessageId: x.MessageId}}})
		case *socket.ThreadMarkReadTask:
			err = s.called("read %d group %d", x.ThreadId, x.SyncGroup)
		case *socket.AcceptMessageRequestTask:
			err = s.called("accept %d group %d", x.ThreadKey, x.SyncGroup)
		case *socket.RenameThreadTask:
			err = s.called("%d is %s", x.ThreadKey, x.ThreadName)
		case *socket.AddParticipantsTask:
			err = s.called("add %v to %d", x.ContactIDs, x.ThreadKey)
		case *socket.RemoveParticipantTask:
			err = s.called("remove %d from %d", x.ContactID, x.ThreadID)
		case *socket.CreateGroupTask:
			err = s.called("group with %v", x.Participants)
			if !s.quiet {
				out.LSReplaceOptimisticThread = []*table.LSReplaceOptimisticThread{{ThreadKey1: x.SendPayload.ThreadID, ThreadKey2: 400}}
			}
		}
	}
	return out, err
}

func (s *fakeSite) message(x *socket.SendMessageTask, out *table.LSTable) {
	if s.err != nil || s.quiet {
		return
	}
	if s.refuses != "" {
		out.LSMarkOptimisticMessageFailed = []*table.LSMarkOptimisticMessageFailed{{Message: s.refuses}}
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	m := line(fmt.Sprint("sent", s.n), x.ThreadId, me, x.Text)
	m.OfflineThreadingId = number(x.Otid)
	if x.ReplyMetaData != nil {
		m.ReplySourceId = x.ReplyMetaData.ReplyMessageId
	}
	if d := x.MentionData; d != nil {
		m.MentionIds, m.MentionOffsets, m.MentionLengths, m.MentionTypes = d.MentionIDs, d.MentionOffsets, d.MentionLengths, d.MentionTypes
	}
	t := said(m)
	for _, id := range x.AttachmentFBIds {
		t.LSInsertBlobAttachment = append(t.LSInsertBlobAttachment, &table.LSInsertBlobAttachment{ThreadKey: x.ThreadId, MessageId: m.MessageId, AttachmentFbid: number(id), Filename: "a.pdf", PlayableUrl: "https://x/77", AttachmentType: table.AttachmentTypeFile})
	}
	out.LSReplaceOptimsiticMessage = []*table.LSReplaceOptimsiticMessage{{OfflineThreadingId: m.OfflineThreadingId, MessageId: m.MessageId}}
	s.show(t)
}

func (s *fakeSite) SetDevice(d *waStore.Device) { s.device = d }

// RegisterE2EE gives the device what the library gives it.
func (s *fakeSite) RegisterE2EE(_ context.Context, id int64) error {
	if s.keyless != nil {
		return errors.Join(s.called("register"), s.keyless)
	}
	jid := watypes.JID{User: number(id), Device: s.number, Server: watypes.MessengerServer}
	s.device.ID = &jid
	s.device.Account = &waAdv.ADVSignedDeviceIdentity{Details: []byte{}, AccountSignatureKey: make([]byte, 32), AccountSignature: make([]byte, 64), DeviceSignature: make([]byte, 64)}
	return s.called("register")
}

func (s *fakeSite) Secret() (secret, error) {
	return s.secret, s.called("device %d", s.device.ID.Device)
}

func (s *fakeSite) FetchReceiverFetchMedia(_ context.Context, id string) (*messagix.ReceiverFetchMedia, error) {
	return &messagix.ReceiverFetchMedia{URL: "https://x/" + id}, s.err
}

func (s *fakeSite) Upload(_ context.Context, _ int64, f connector.File) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files["https://x/77"] = f.Data
	return 77, s.link
}

func (s *fakeSite) Download(_ context.Context, address string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.files[address] == nil {
		return nil, errors.New("404")
	}
	return s.files[address], nil
}

func (x *fakeSecret) AddEventHandlerWithSuccessStatus(h whatsmeow.EventHandlerWithSuccessStatus) uint32 {
	x.emit = h
	return 1
}

func (x *fakeSecret) Connect() error {
	switch {
	case x.ends != nil:
		go x.emit(x.ends)
	case !x.down:
		go x.emit(&events.Connected{})
	}
	return x.err
}
func (*fakeSecret) Disconnect() {}

// SendFBMessage shows the message on all the devices, as Messenger does.
func (x *fakeSecret) SendFBMessage(ctx context.Context, to watypes.JID, m armadillo.RealMessageApplicationSub, about *waMsgApplication.MessageApplication_Metadata, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	_ = x.site.called("secret to %s", to)
	if x.cut { // The library sends the message again after the new connection.
		x.emit(&events.Disconnected{})
		select {
		case <-ctx.Done():
			return whatsmeow.SendResponse{}, whatsmeow.ErrNotConnected
		case <-time.After(time.Second):
			_ = x.site.called("secret again to %s", to)
		}
	}
	if x.err == nil && x.emit != nil {
		from := watypes.NewJID("1", watypes.MessengerServer)
		go x.emit(&events.FBMessage{
			Info:    watypes.MessageInfo{ID: extra[0].ID, Timestamp: time.Now(), MessageSource: watypes.MessageSource{Chat: to, Sender: from, IsFromMe: true}},
			Message: m, FBApplication: &waMsgApplication.MessageApplication{Metadata: about},
		})
	}
	return whatsmeow.SendResponse{Timestamp: time.Now()}, x.err
}

func (x *fakeSecret) Upload(_ context.Context, data []byte, _ whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
	x.site.mu.Lock()
	defer x.site.mu.Unlock()
	path := fmt.Sprint("/file", len(x.files))
	x.files[path] = data
	return whatsmeow.UploadResponse{DirectPath: path, MediaKey: []byte("key")}, x.site.link
}

func (x *fakeSecret) DownloadFB(_ context.Context, f *waMediaTransport.WAMediaTransport_Integral, _ whatsmeow.MediaType) ([]byte, error) {
	x.site.mu.Lock()
	defer x.site.mu.Unlock()
	return x.files[f.GetDirectPath()], x.err
}

func (x *fakeSecret) MarkRead(_ context.Context, ids []string, _ time.Time, chat, sender watypes.JID, _ ...watypes.ReceiptType) error {
	_ = x.site.called("secret read %s of %s in %s", strings.Join(ids, ","), sender, chat)
	return x.err
}

func (x *fakeSecret) SendChatPresence(_ context.Context, chat watypes.JID, _ watypes.ChatPresence, _ watypes.ChatPresenceMedia) error {
	_ = x.site.called("secret typing in %s", chat)
	return x.err
}

func (x *fakeSecret) UpdateGroupParticipants(_ context.Context, chat watypes.JID, who []watypes.JID, action whatsmeow.ParticipantChange) ([]watypes.GroupParticipant, error) {
	_ = x.site.called("secret %s %s in %s", action, who[0], chat)
	return []watypes.GroupParticipant{{JID: who[0], Error: map[bool]int{true: 403}[x.site.quiet]}}, x.err
}

func (x *fakeSecret) LeaveGroup(_ context.Context, chat watypes.JID) error {
	_ = x.site.called("secret leave %s", chat)
	return x.err
}

func TestContract(t *testing.T) {
	t.Parallel()
	t.Run("encrypted", func(t *testing.T) {
		t.Parallel()
		g, s := start(t, t.TempDir(), nil)
		contracttest.Run(t, g, strconv.Itoa(alice))
		if all := s.did(); !strings.Contains(all, "secret to 20@msgr | secret to 20@msgr") || !strings.Contains(all, "group with [20] | 400 is Contract") || strings.Contains(all, "to 20 |") {
			t.Errorf("calls = %s", all)
		}
	})
	t.Run("open", func(t *testing.T) {
		t.Parallel()
		g, s := start(t, t.TempDir(), func(s *fakeSite) { s.first.LSDeleteThenInsertThread[1].FolderName = "pending" })
		// The simulated site names each file "a.pdf", so this account sends no file here.
		contracttest.Run(t, noFiles{g}, strconv.Itoa(bob))
		if all := s.did(); strings.Count(all, "accept 21 group 1 | \"hello\" to 21") != 1 || strings.Contains(all, "secret to") {
			t.Errorf("calls = %s", all)
		}
	})
}

type noFiles struct{ *messenger }

func (n noFiles) Capabilities() connector.Capabilities {
	c := n.messenger.Capabilities()
	c.Files = false
	return c
}

// text is the events in one line.
func text(all []connector.Event) string {
	who := func(c *connector.Contact) string {
		if c == nil {
			return "me"
		}
		return c.Name
	}
	var out []string
	for _, e := range all {
		switch e := e.(type) {
		case connector.MessageReceived:
			title := fmt.Sprint(e.Conversation.Title, " of ", len(e.Conversation.Members))
			if e.Conversation.Peer != nil {
				title = e.Conversation.Peer.Name
			}
			l := fmt.Sprintf("%s to %s: %s %t", who(e.Sender), title, e.Body, e.Seen)
			if e.Mentioned {
				l += " mentioned"
			}
			for _, f := range e.Files {
				l += " " + f.Name
			}
			out = append(out, l)
		case connector.MessageEdited:
			out = append(out, "edited "+e.ExternalID+" "+e.Body)
		case connector.MessageDeleted:
			out = append(out, "deleted "+e.ExternalID)
		case connector.ReactionChanged:
			out = append(out, fmt.Sprint(who(e.From), " ", e.Emoji, " ", !e.Removed, " on ", e.ExternalID))
		case connector.MessagesArrived:
			out = append(out, fmt.Sprint("arrived ", e.ExternalID, " for ", who(e.From), " ", e.Only))
		case connector.MessagesRead:
			out = append(out, fmt.Sprint("read ", e.ExternalID, " ", e.ByOwner))
		case connector.Typing:
			out = append(out, e.From.Name+" types in "+e.ConversationID)
		case connector.PhotoChanged:
			out = append(out, "new photo of "+e.Address+e.ConversationID)
		}
	}
	return strings.Join(out, " | ")
}

func TestEvents(t *testing.T) {
	t.Parallel()
	g, _ := ready(t, nil)
	mentioned := line("f", group, bob, "@Ada @Alice @everyone")
	mentioned.MentionIds, mentioned.MentionOffsets, mentioned.MentionLengths, mentioned.MentionTypes = "1,20,300", "0,5,12", "4,6,9", "p,s,t"
	answer := line("g", group, bob, "yes")
	answer.ReplySourceId, answer.ReplyToUserId = "mid.f", me
	admin := line("x", bob, bob, "Bob changed the color")
	admin.IsAdminMessage = true
	for i, tt := range []struct {
		event *table.LSTable
		want  string
	}{
		{said(line("a", bob, bob, "hi")), "Bob to Bob: hi false"},
		{said(line("b", bob, me, "yes"), line("b", bob, me, "yes")), "me to Bob: yes false"},
		{said(admin), ""},
		{said(line("", 0, bob, "no chat")), ""},
		{&table.LSTable{LSEditMessage: []*table.LSEditMessage{{MessageID: "mid.a", Text: "hello"}, {MessageID: "mid.none"}}}, "edited mid.a hello"},
		{&table.LSTable{LSUpsertReaction: []*table.LSUpsertReaction{{ThreadKey: bob, MessageId: "mid.a", ActorId: bob, Reaction: "❤", TimestampMs: ms(0)}}}, "Bob ❤️ true on mid.a"},
		{&table.LSTable{LSDeleteReaction: []*table.LSDeleteReaction{{ThreadKey: bob, MessageId: "mid.a", ActorId: bob}}}, "Bob ❤️ false on mid.a"},
		{&table.LSTable{LSDeleteReaction: []*table.LSDeleteReaction{{ThreadKey: 5}}, LSDeleteMessage: []*table.LSDeleteMessage{{ThreadKey: 5}}, LSUpsertReaction: []*table.LSUpsertReaction{{ThreadKey: 5}}}, ""},
		{&table.LSTable{LSUpdateReadReceipt: []*table.LSUpdateReadReceipt{{ThreadKey: bob, ContactId: bob, ReadWatermarkTimestampMs: ms(-time.Second)}, {ThreadKey: bob, ContactId: bob, ReadWatermarkTimestampMs: ms(time.Hour)}, {ThreadKey: 5}}}, "read mid.b false"},
		{&table.LSTable{LSUpdateDeliveryReceipt: []*table.LSUpdateDeliveryReceipt{{ThreadKey: bob, ContactId: bob, DeliveredWatermarkTimestampMs: ms(-time.Second)}, {ThreadKey: bob, ContactId: me, DeliveredWatermarkTimestampMs: ms(-time.Second)}, {ThreadKey: 5}}}, "arrived mid.b for Bob false"},
		{&table.LSTable{LSMarkThreadReadV2: []*table.LSMarkThreadReadV2{{ThreadKey: bob, LastReadWatermarkTimestampMs: ms(-time.Second)}}}, "read mid.b true"},
		{&table.LSTable{LSUpdateTypingIndicator: []*table.LSUpdateTypingIndicator{{ThreadKey: bob, SenderId: bob, IsTyping: true}, {ThreadKey: bob, SenderId: bob}, {ThreadKey: bob, SenderId: me, IsTyping: true}}}, "Bob types in 21"},
		{&table.LSTable{LSDeleteMessage: []*table.LSDeleteMessage{{ThreadKey: bob, MessageId: "mid.a"}}, LSDeleteThenInsertMessage: []*table.LSDeleteThenInsertMessage{{ThreadKey: bob, MessageId: "mid.b", IsUnsent: true}, {ThreadKey: bob, MessageId: "mid.c"}}}, "deleted mid.a | deleted mid.b"},
		{said(mentioned), "Bob to Trip of 2: @Ada @Alice @everyone false mentioned"},
		{said(answer), "Bob to Trip of 2: yes false mentioned"},
		{&table.LSTable{LSSetThreadImageURL: []*table.LSSetThreadImageURL{{ThreadKey: group, ImageURL: "https://x/trip.jpg"}, {ThreadKey: bob}}}, "new photo of 300"},
		{&table.LSTable{
			LSSyncUpdateThreadName:        []*table.LSSyncUpdateThreadName{{ThreadKey: group, ThreadName: "Paris"}},
			LSRemoveParticipantFromThread: []*table.LSRemoveParticipantFromThread{{ThreadKey: group, ParticipantId: alice}},
			LSInsertMessage:               []*table.LSInsertMessage{line("h", group, bob, "x")},
		}, "Bob to Paris of 1: x false"},
		{&table.LSTable{LSVerifyThreadExists: []*table.LSVerifyThreadExists{{ThreadKey: bob, ThreadType: table.ONE_TO_ONE, FolderName: "spam"}, {ThreadKey: 9, ThreadType: table.FOLDER}}, LSInsertMessage: []*table.LSInsertMessage{line("i", bob, bob, "buy")}}, ""},
		{nil, ""},
	} {
		got, err := g.table(t.Context(), tt.event, true)
		if text(got) != tt.want || err != nil {
			t.Errorf("%d = %q, %v, want %q", i, text(got), err, tt.want)
		}
	}
	if _, err := g.translate(t.Context(), 5); err == nil {
		t.Error("an unknown event works")
	}
	// The owner leaves the group, and comes back.
	for _, tt := range []struct {
		event *table.LSTable
		left  bool
	}{
		{&table.LSTable{LSRemoveParticipantFromThread: []*table.LSRemoveParticipantFromThread{{ThreadKey: group, ParticipantId: me}}}, true},
		{&table.LSTable{LSAddParticipantIdToGroupThread: []*table.LSAddParticipantIdToGroupThread{member(me), member(carol)}}, false},
	} {
		if _, err := g.table(t.Context(), tt.event, true); err != nil {
			t.Fatal(err)
		}
		if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "300", Body: "x"}); (err != nil) != tt.left {
			t.Errorf("a message to the group = %v", err)
		}
	}
}

// A message of a new chat gives also the chat and the person.
func TestNewChat(t *testing.T) {
	t.Parallel()
	g, s := ready(t, func(s *fakeSite) {
		s.pages[carol] = &table.LSTable{LSVerifyContactRowExists: []*table.LSVerifyContactRowExists{{ContactId: carol, Name: "Carol"}}, LSDeleteThenInsertThread: []*table.LSDeleteThenInsertThread{thread1(carol, table.ONE_TO_ONE, "")}}
	})
	s.did()
	for range 2 {
		if got, err := g.table(t.Context(), said(line("a", carol, carol, "hi")), true); text(got) != "Carol to Carol: hi false" || err != nil {
			t.Errorf("new chat = %q, %v", text(got), err)
		}
	}
	if got := s.did(); got != "open 22 | who is 22" && got != "who is 22 | open 22" && got != "open 22" && got != "who is 22" {
		t.Errorf("calls = %s", got)
	}
	s.err = errors.New("problem")
	if _, err := g.table(t.Context(), said(line("a", 55, 55, "hi")), true); !errors.Is(err, s.err) {
		t.Errorf("no answer = %v", err)
	}
	if _, err := g.secretEvent(t.Context(), received(56, 56, "1", nil)); !errors.Is(err, s.err) {
		t.Errorf("no answer about an encrypted chat = %v", err)
	}
}

func TestContent(t *testing.T) {
	t.Parallel()
	blob := func(kind table.AttachmentType, address, name string) *table.LSInsertBlobAttachment {
		return &table.LSInsertBlobAttachment{AttachmentType: kind, PlayableUrl: address, Filename: name, AttachmentFbid: address + name}
	}
	once := func(kind table.AttachmentType, address string) *table.LSInsertAttachment {
		return &table.LSInsertAttachment{AttachmentType: kind, PreviewUrl: address}
	}
	xma := func(title, address string) *table.WrappedXMA {
		return &table.WrappedXMA{LSInsertXmaAttachment: &table.LSInsertXmaAttachment{TitleText: title}, CTA: &table.LSInsertAttachmentCta{ActionUrl: address}}
	}
	for i, tt := range []struct {
		m    table.WrappedMessage
		mine bool
		want string
	}{
		{table.WrappedMessage{}, false, onlyThere},
		{table.WrappedMessage{BlobAttachments: []*table.LSInsertBlobAttachment{blob(table.AttachmentTypeImage, "https://x/a.png?k=1", ""), blob(table.AttachmentTypeImage, "https://x/a.png?k=1", "")}}, false, " +a.png image/png"},
		{table.WrappedMessage{BlobAttachments: []*table.LSInsertBlobAttachment{blob(table.AttachmentTypeAudio, "https://x/a.mp4", ""), blob(table.AttachmentTypeFile, "https://x/1", "plan.pdf"), blob(table.AttachmentTypeVideo, "", "")}}, false, noFile + " +a.mp4 audio/mp4 voice +plan.pdf application/octet-stream"},
		{table.WrappedMessage{BlobAttachments: []*table.LSInsertBlobAttachment{{AttachmentType: table.AttachmentTypeImage, PreviewUrl: "https://x/b", PreviewUrlMimeType: "image/webp"}}}, false, " +picture.jpg image/webp"},
		{table.WrappedMessage{Attachments: []*table.LSInsertAttachment{once(table.AttachmentTypeEphemeralImage, "https://x/a")}}, false, " +picture.jpg image/jpeg once"},
		{table.WrappedMessage{Attachments: []*table.LSInsertAttachment{once(table.AttachmentTypeEphemeralImage, "https://x/a")}}, true, ownOnce},
		{table.WrappedMessage{Attachments: []*table.LSInsertAttachment{once(table.AttachmentTypeEphemeralVideo, "https://x/a")}}, false, " +video.mp4 video/mp4 once"},
		{table.WrappedMessage{LSInsertMessage: &table.LSInsertMessage{StickerId: thumbs[0]}, Stickers: []*table.LSInsertStickerAttachment{{}}}, false, "👍"},
		{table.WrappedMessage{Stickers: []*table.LSInsertStickerAttachment{{PreviewUrl: "https://x/s", PreviewUrlMimeType: "image/png"}}}, false, " +sticker.webp image/png"},
		{table.WrappedMessage{XMAAttachments: []*table.WrappedXMA{xma("A post", "https://l.facebook.com/l.php?u=https%3A%2F%2Fx.org%2F")}}, false, "A post\nhttps://x.org/"},
		{table.WrappedMessage{LSInsertMessage: &table.LSInsertMessage{Text: "see https://x.org/"}, XMAAttachments: []*table.WrappedXMA{xma("A post", "https://x.org/")}}, false, "see https://x.org/"},
		{table.WrappedMessage{LSInsertMessage: &table.LSInsertMessage{Text: "nice", ReplySnippet: "Bob replied to your story"}, XMAAttachments: []*table.WrappedXMA{{LSInsertXmaAttachment: &table.LSInsertXmaAttachment{ActionUrl: "https://x.org/s"}}}}, false, "Bob replied to your story\nnice\nhttps://x.org/s"},
	} {
		if tt.m.LSInsertMessage == nil {
			tt.m.LSInsertMessage = &table.LSInsertMessage{}
		}
		got, all := content(&tt.m, tt.mine)
		if got += shown(all); got != tt.want {
			t.Errorf("%d = %q, want %q", i, got, tt.want)
		}
	}
}

func shown(all []connector.File) string {
	out := ""
	for _, f := range all {
		out += " +" + f.Name + " " + f.MediaType
		if f.Voice {
			out += " voice"
		}
		if f.Once {
			out += " once"
		}
	}
	return out
}

// run operates the connector until the hub got a text, and returns the events.
func run(t *testing.T, g *messenger, until string) (string, error) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	var got []connector.Event
	err := g.Run(ctx, func(_ context.Context, e connector.Event) error {
		if _, first := e.(connector.Connected); !first {
			got = append(got, e)
		}
		if until != "" && strings.Contains(text(got), until) {
			stop()
		}
		return nil
	})
	if errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%q did not arrive", until)
	}
	return text(got), err
}

func upsert(more bool, all ...*table.LSUpsertMessage) *table.LSTable {
	return &table.LSTable{LSUpsertMessage: all, LSInsertNewMessageRange: []*table.LSInsertNewMessageRange{{
		ThreadKey: bob, MinTimestampMs: all[0].TimestampMs, MinMessageId: all[0].MessageId, MaxTimestampMs: ms(0), HasMoreBefore: more,
	}}}
}

func old(id string, from int64, age time.Duration) *table.LSUpsertMessage {
	return &table.LSUpsertMessage{MessageId: "mid." + id, ThreadKey: bob, SenderId: from, Text: id, TimestampMs: ms(age)}
}

func TestHistory(t *testing.T) {
	t.Parallel()
	g, s := start(t, t.TempDir(), func(s *fakeSite) {
		a, b, far := s.first.LSDeleteThenInsertThread[0], s.first.LSDeleteThenInsertThread[1], thread1(9, table.ONE_TO_ONE, "")
		a.LastActivityTimestampMs, b.LastActivityTimestampMs, far.LastActivityTimestampMs = ms(time.Hour), ms(time.Minute), ms(60*24*time.Hour)
		b.LastReadWatermarkTimestampMs = ms(90 * time.Minute)
		s.pages[bob] = upsert(true, old("old", bob, 60*24*time.Hour), old("one", bob, 2*time.Hour), old("two", bob, time.Minute))
		s.next = &table.LSTable{LSDeleteThenInsertThread: []*table.LSDeleteThenInsertThread{far, thread1(8, table.COMMUNITY_GROUP, "")}}
	})
	got, _ := run(t, g, "encryption")
	if want := "Bob to Bob: one true | Bob to Bob: two false | me to Alice: " + noticeText + " true"; got != want {
		t.Errorf("history = %q", got)
	}
	if all := s.did(); !strings.HasPrefix(all, "page | register | device 7 | open 21") {
		t.Errorf("calls = %s", all)
	}

	// The page can arrive after the answer. A chat that has messages asks for the ones before them.
	s.apart, s.next = true, &table.LSTable{}
	if _, err := g.page(t.Context(), bob, connector.Place{ID: "mid.old", At: time.Now()}); err != nil {
		t.Error(err)
	}
	s.pages = map[int64]*table.LSTable{}
	if p, err := g.page(t.Context(), bob, connector.Place{}); err != nil || hasThread(p, bob) {
		t.Errorf("no page = %+v, %v", p, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := g.page(ctx, bob, connector.Place{}); !errors.Is(err, context.Canceled) {
		t.Errorf("the end = %v", err)
	}

	// A chat that Messenger does not open stops nothing.
	refusing, s2 := start(t, t.TempDir(), func(s *fakeSite) {
		a, b := s.first.LSDeleteThenInsertThread[1], s.first.LSDeleteThenInsertThread[2]
		a.LastActivityTimestampMs, b.LastActivityTimestampMs = ms(time.Hour), ms(time.Minute)
		s.closed, s.pages[bob] = group, upsert(false, old("one", bob, 2*time.Hour))
	})
	if got, err := run(t, refusing, "Bob to Bob: one"); !errors.Is(err, context.Canceled) || !strings.Contains(s2.did(), "open 300 | open 21") {
		t.Errorf("after a closed chat = %q, %v", got, err)
	}

	out := make(chan []connector.Event, 100)
	var why error
	s.err = errors.New("problem")
	g.history(t.Context(), time.Now(), out, func(err error) { why = err })
	if !errors.Is(why, s.err) {
		t.Errorf("a problem of the history = %v", why)
	}
	s.err, s.next = nil, inbox()
	g.history(t.Context(), time.Now(), out, func(err error) { t.Error(err) })
	if all := s.did(); strings.Count(all, "more") < 1 {
		t.Errorf("calls = %s", all)
	}
}

func TestConnectionProblems(t *testing.T) {
	t.Parallel()
	problem := errors.New("problem")
	secretly := func(e any) func(*fakeSite) { return func(s *fakeSite) { s.secret.emit(e) } }
	website := func(e any) func(*fakeSite) { return func(s *fakeSite) { s.handle(context.Background(), e) } }
	for i, tt := range []struct {
		change func(*fakeSite)
		event  func(*fakeSite)
		login  bool
		want   string
	}{
		{func(s *fakeSite) { s.link = problem }, nil, false, "no connection to Messenger: problem"},
		{func(s *fakeSite) { s.err = problem }, nil, false, "problem"},
		{func(s *fakeSite) { s.err = &url.Error{URL: "https://x/?key=1", Err: problem} }, nil, false, "no connection to Messenger: problem"},
		{func(s *fakeSite) { s.err = httpclient.ErrCheckpointRequired }, nil, true, "has a question for you"},
		{func(s *fakeSite) { s.err = httpclient.ErrTokenInvalidated }, nil, true, "Messenger closed the session"},
		{func(s *fakeSite) { s.secret.err = problem }, nil, false, "the encrypted chats of Messenger do not open"},
		{nil, website(&messagix.TransientDisconnectEvent{Err: problem, ConnectionAttempts: 5}), false, "no connection to Messenger"},
		{nil, website(&messagix.PermanentErrorEvent{Err: httpclient.ErrTokenInvalidatedRedirect}), true, "closed the session"},
		{nil, website(&messagix.PermanentErrorEvent{Err: messagix.ErrFatalSocketSyncError}), false, messagix.ErrFatalSocketSyncError.Error()},
		{nil, secretly(&events.StreamReplaced{}), true, "another program uses"},
		{nil, secretly(&events.CATRefreshError{Error: problem}), false, "closed the connection of the encrypted chats"},
	} {
		g, s := start(t, t.TempDir(), tt.change)
		ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
		if tt.event != nil {
			go func() {
				<-g.waitUp(ctx)
				tt.event(s)
			}()
		}
		err := g.Run(ctx, func(context.Context, connector.Event) error { return nil })
		stop()
		if err == nil || !strings.Contains(err.Error(), tt.want) || errors.Is(err, connector.ErrLogin) != tt.login || strings.Contains(err.Error(), "key=") {
			t.Errorf("%d = %v, want %q", i, err, tt.want)
		}
	}
	g, s := start(t, t.TempDir(), nil)
	g.queue = make(chan job)
	var why error
	g.stop = func(err error) { why = err }
	s.handle(t.Context(), &table.LSTable{})
	if why == nil || !strings.Contains(why.Error(), "too many events") {
		t.Errorf("a full queue = %v", why)
	}
	g.save = func() error { return problem }
	g.queue = make(chan job, 9)
	go func() {
		<-g.waitUp(t.Context())
		s.handle(t.Context(), &table.LSTable{})
	}()
	if err := g.Run(t.Context(), func(context.Context, connector.Event) error { return nil }); !errors.Is(err, problem) {
		t.Errorf("no disk = %v", err)
	}
}

// The hub starts a failed account again after one second when it was connected.
// Thus the account is connected only when the encrypted chats work.
func TestNoFastRepetition(t *testing.T) {
	t.Parallel()
	refused, network := errors.New("unexpected status code 401"), &url.Error{Op: "Post", URL: "https://x/?key=1", Err: errors.New("no route")}
	for i, tt := range []struct {
		change func(*fakeSite)
		login  bool
		want   string
	}{
		{func(s *fakeSite) { s.keyless = refused }, true, "did not accept Tutti as a device"},
		{func(s *fakeSite) { s.keyless = network }, false, "no connection to Messenger: no route"},
		{func(s *fakeSite) { s.secret.down = true }, false, "no connection to the encrypted chats"},
		{func(s *fakeSite) { s.secret.ends = &events.TemporaryBan{} }, true, "blocked this account for a time"},
		{func(s *fakeSite) { s.secret.ends = &events.ClientOutdated{} }, true, "Install a new version"},
		{func(s *fakeSite) { s.secret.ends = &events.ConnectFailure{Reason: events.ConnectFailureGeneric} }, false, "closed the connection of the encrypted chats"},
	} {
		g, _ := start(t, t.TempDir(), tt.change)
		connected := false
		err := g.Run(t.Context(), func(_ context.Context, e connector.Event) error {
			_, first := e.(connector.Connected)
			connected = connected || first
			return nil
		})
		if err == nil || !strings.Contains(err.Error(), tt.want) || errors.Is(err, connector.ErrLogin) != tt.login || connected || strings.Contains(err.Error(), "key=") {
			t.Errorf("%d = %v, connected %t, want %q", i, err, connected, tt.want)
		}
	}

	// Tutti does not repeat a refused registration. One that did not arrive does not count.
	folder := t.TempDir()
	for i, tt := range []struct {
		keyless error
		calls   string
	}{{network, "page | register"}, {refused, "page | register"}, {nil, "page"}} {
		g, s := start(t, folder, func(s *fakeSite) { s.keyless = tt.keyless })
		if _, err := run(t, g, ""); err == nil || s.did() != tt.calls {
			t.Errorf("registration %d = %v", i, err)
		}
	}
}

// waitUp closes when the encrypted chats of the Run are connected.
func (g *messenger) waitUp(ctx context.Context) chan struct{} {
	out := make(chan struct{})
	go func() {
		defer close(out)
		for ctx.Err() == nil {
			g.mu.Lock()
			up := g.secretUp
			if g.ctx.Err() != nil { // The last Run ended, and the next one did not start.
				up = nil
			}
			g.mu.Unlock()
			select {
			case <-up:
				return
			case <-time.After(time.Millisecond):
			}
		}
	}()
	return out
}

// The keys and the chats survive a restart. A removed device registers again
// one time, and then the user must act.
func TestRestart(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	moved := &table.LSTable{
		LSCreateOpenToE2EEThreadLink: []*table.LSCreateOpenToE2EEThreadLink{{OpenThreadID: group, ArmadilloThreadID: hidden}},
		LSVerifyHybridThreadExists:   []*table.LSVerifyHybridThreadExists{{ThreadKey: 77, ThreadJID: alice, ThreadType: table.ENCRYPTED_OVER_WA_ONE_TO_ONE}},
	}
	g, s := start(t, folder, nil)
	go func() {
		<-g.waitUp(t.Context())
		s.handle(t.Context(), moved)
		s.secret.emit(received(alice, alice, "100", say("hello")))
	}()
	if _, err := run(t, g, "Alice to Alice: hello false"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}

	again, s := start(t, folder, func(s *fakeSite) { s.first = &table.LSTable{} })
	if c, ok := again.copy(77); !ok || c.key != alice || !c.secret || c.hybrid != 77 {
		t.Errorf("the chat after a restart = %+v, %v", c, ok)
	}
	if c, ok := again.copy(hidden); !ok || c.key != group || !c.group || c.open != group || c.jid.String() != "301@g.us" {
		t.Errorf("the group after a restart = %+v, %v", c, ok)
	}
	go func() {
		<-again.waitUp(t.Context())
		s.secret.emit(received(alice, alice, "101", say("again")))
	}()
	if _, err := run(t, again, "again"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if all := s.did(); strings.Contains(all, "register") || !strings.Contains(all, "device 7") {
		t.Errorf("calls after a restart = %s", all)
	}
	if err := again.MarkRead(t.Context(), "20", "101"); err != nil {
		t.Error(err)
	}
	if all := s.did(); all != "secret read 101,100 of  in 20@msgr | read 77 group 95" {
		t.Errorf("read = %s", all)
	}

	// The registration is old, so a removed device gets a new one.
	remove := func(g *messenger, s *fakeSite) error {
		go func() {
			<-g.waitUp(t.Context())
			s.secret.emit(&events.LoggedOut{})
		}()
		_, err := run(t, g, "")
		return err
	}
	jid, _, _ := again.store.device(t.Context())
	if err := again.store.setDevice(t.Context(), jid, time.Now().Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := remove(again, s); err == nil || errors.Is(err, connector.ErrLogin) {
		t.Errorf("a removed device = %v", err)
	}
	g, s = start(t, folder, nil)
	if err := remove(g, s); err == nil || errors.Is(err, connector.ErrLogin) || !strings.Contains(s.did(), "register") {
		t.Errorf("a removed new device = %v", err)
	}
	g, s = start(t, folder, nil)
	if _, err := run(t, g, ""); !errors.Is(err, connector.ErrLogin) || strings.Contains(s.did(), "register") {
		t.Errorf("a device that is removed two times = %v", err)
	}
	for e, want := range map[events.PermanentDisconnect]bool{
		&events.ConnectFailure{Reason: events.ConnectFailureNotFound}: true, &events.ConnectFailure{Reason: events.ConnectFailureGeneric}: false, &events.StreamReplaced{}: false,
	} {
		if g.removed(e) != want {
			t.Errorf("removed(%T) = %t", e, !want)
		}
	}
}

// Messenger can give the number of an old device again.
func TestSameDeviceNumber(t *testing.T) {
	t.Parallel()
	g, s := ready(t, nil)
	if _, _, err := g.openSecret(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := g.store.setDevice(t.Context(), watypes.JID{}, time.UnixMilli(0)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.openSecret(t.Context()); err != nil {
		t.Error(err)
	}
	if all, err := g.store.devices.GetAllDevices(t.Context()); len(all) != 1 || err != nil {
		t.Errorf("devices = %d, %v", len(all), err)
	}
	s.err = errors.New("problem")
	if _, _, err := g.openSecret(t.Context()); !errors.Is(err, s.err) {
		t.Errorf("no session = %v", err)
	}
	if err := g.store.setDevice(t.Context(), watypes.JID{}, time.UnixMilli(0)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.openSecret(t.Context()); !errors.Is(err, s.err) {
		t.Errorf("no registration = %v", err)
	}
}

func TestSend(t *testing.T) {
	t.Parallel()
	g, s := ready(t, func(s *fakeSite) {
		s.pages[carol] = &table.LSTable{LSVerifyContactRowExists: []*table.LSVerifyContactRowExists{{ContactId: carol, Name: "Carol"}}}
	})
	s.did()
	big := []connector.File{{MediaType: "image/png", Data: make([]byte, maxUpload+1)}}
	for i, tt := range []struct {
		m    connector.Outgoing
		want string
	}{
		{connector.Outgoing{ConversationID: "x"}, "not from Messenger"},
		{connector.Outgoing{ConversationID: "20", Files: big, Body: "x"}, "has one file or one text"},
		{connector.Outgoing{ConversationID: "21", Files: big}, "25 MB"},
		{connector.Outgoing{ConversationID: "20", Body: strings.Repeat("é", maxText+1)}, "20000 characters"},
		{connector.Outgoing{ConversationID: "404", Body: "x"}, "not on Messenger"},
	} {
		if _, err := g.Send(t.Context(), tt.m); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%d = %v, want %q", i, err, tt.want)
		}
	}
	if got := s.did(); got != "open 404 | who is 404" {
		t.Errorf("calls = %s", got)
	}
	// A new chat has encryption. Nobody sees it before the first message.
	for range 2 {
		if id, err := g.OpenDirect(t.Context(), "22"); id != "22" || err != nil {
			t.Errorf("new chat = %q, %v", id, err)
		}
	}
	id, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "22", Body: "hi"})
	if err != nil || !inSecret(id) {
		t.Errorf("a first message = %q, %v", id, err)
	}
	for _, f := range []connector.File{{Name: "a.gif", MediaType: "image/gif"}, {Name: "a.mp4", MediaType: "video/mp4", Duration: time.Second}, {Name: "a.m4a", MediaType: "audio/mp4;codecs=aac", Voice: true}, {Name: "a.png", MediaType: "image/png"}} {
		if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "22", Files: []connector.File{f}, ReplyTo: id}); err != nil {
			t.Error(err)
		}
	}
	if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "21", Files: []connector.File{{Name: "a.pdf", MediaType: "application/pdf"}}, ReplyTo: "mid.a"}); err != nil {
		t.Error(err)
	}
	if got := s.did(); got != "open 22 | who is 22 | "+strings.Repeat("secret to 22@msgr | ", 5)+`"" to 21` {
		t.Errorf("calls = %s", got)
	}
	for _, id := range []string{"21", "300", "20"} {
		if err := g.Typing(t.Context(), id); err != nil {
			t.Error(err)
		}
	}
	if got := s.did(); got != "typing in 21 0 | typing in 300 1 | secret typing in 20@msgr" {
		t.Errorf("typing = %s", got)
	}
}

// After an unknown result, the message fails, and nothing sends it again.
func TestSendProblems(t *testing.T) {
	t.Parallel()
	for i, tt := range []struct {
		err  error
		lost bool
	}{
		{errors.New("strange"), true},
		{context.DeadlineExceeded, true},
		{httpclient.ErrRateLimited, false},
		{&types.ErrorResponse{ErrorCode: 7}, false},
	} {
		g, s := ready(t, nil)
		s.did()
		s.err = tt.err
		if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "21", Body: "x"}); err == nil || errors.Is(err, meta.ErrLost) != tt.lost || s.did() != `"x" to 21` {
			t.Errorf("%d = %v", i, err)
		}
	}
	for i, tt := range []struct {
		err  error
		lost bool
	}{{whatsmeow.ErrMessageTimedOut, true}, {whatsmeow.ErrNotConnected, false}, {fmt.Errorf("x: %w 479", whatsmeow.ErrServerReturnedError), false}} {
		g, s := ready(t, nil)
		s.did()
		s.secret.err = tt.err
		if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "20", Body: "x"}); err == nil || errors.Is(err, meta.ErrLost) != tt.lost || s.did() != "secret to 20@msgr" {
			t.Errorf("encrypted %d = %v", i, err)
		}
	}
	// The connection ends before the answer, so the first copy can have left.
	g, s := ready(t, nil)
	s.did()
	s.secret.emit, s.secret.cut = g.handleSecret, true
	if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "20", Body: "x"}); !errors.Is(err, meta.ErrLost) || s.did() != "secret to 20@msgr" {
		t.Errorf("a lost connection = %v", err)
	}
	s.secret.cut = false
	if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "20", Body: "x"}); err != nil {
		t.Errorf("after a new connection = %v", err)
	}
	g, s = ready(t, nil)
	s.quiet = true
	if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "21"}); !errors.Is(err, meta.ErrLost) {
		t.Errorf("no ID = %v", err)
	}
	if _, err := g.CreateGroup(t.Context(), "", []string{"20"}); err == nil {
		t.Error("a group without an ID works")
	}
	s.quiet, s.refuses = false, "you cannot do this"
	for name, err := range map[string]error{
		"send": second(g.Send(t.Context(), connector.Outgoing{ConversationID: "21"})), "group": second(g.CreateGroup(t.Context(), "", nil)), "delete": g.Delete(t.Context(), "21", "mid.a"),
	} {
		if err == nil || !strings.Contains(err.Error(), s.refuses) || errors.Is(err, meta.ErrLost) {
			t.Errorf("a refused %s = %v", name, err)
		}
	}
	s.refuses, s.link = "", errors.New("no file")
	for _, id := range []string{"20", "21"} {
		if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: id, Files: []connector.File{{MediaType: "image/png"}}}); !errors.Is(err, s.link) || errors.Is(err, meta.ErrLost) {
			t.Errorf("upload to %s = %v", id, err)
		}
	}
	// Without the encrypted connection, nothing leaves by the other way.
	g, s = ready(t, nil)
	g.secretUp = make(chan struct{})
	s.did()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for name, err := range map[string]error{
		"send": second(g.Send(t.Context(), connector.Outgoing{ConversationID: "20", Body: "x"})), "stop": second(g.Send(ctx, connector.Outgoing{ConversationID: "20", Body: "x"})), "typing": g.Typing(t.Context(), "20"),
		"file": second(g.Download(t.Context(), secretFile+"image:")),
	} {
		if err == nil || errors.Is(err, meta.ErrLost) || s.did() != "" {
			t.Errorf("%s without a connection = %v", name, err)
		}
	}
	g, _ = start(t, t.TempDir(), nil)
	if _, err := g.OpenDirect(ctx, "20"); !errors.Is(err, context.Canceled) {
		t.Errorf("no list = %v", err)
	}
}

func second[T any](_ T, err error) error { return err }

// A change goes to the form of the chat that has the message.
func TestChanges(t *testing.T) {
	t.Parallel()
	g, s := ready(t, func(s *fakeSite) { s.edited = "old" })
	if _, err := g.table(t.Context(), said(line("a", bob, bob, "hi"), line("$c123", bob, bob, "hi")), true); err != nil {
		t.Fatal(err)
	}
	// The chat with Bob moves to encryption after these messages.
	moved := &table.LSTable{LSMoveThreadToE2EECutoverFolder: []*table.LSMoveThreadToE2EECutoverFolder{{ThreadKey: bob}, {ThreadKey: 5}}}
	if _, err := g.table(t.Context(), moved, true); err != nil {
		t.Fatal(err)
	}
	if got, err := g.secretEvent(t.Context(), received(bob, bob, "50", say("now encrypted"))); err != nil || text(got) != "Bob to Bob: now encrypted false" {
		t.Fatalf("after the move = %q, %v", text(got), err)
	}
	s.did()
	const id = "21"
	for _, tt := range []struct {
		do   func() error
		want string
	}{
		{func() error {
			return second(g.Send(t.Context(), connector.Outgoing{ConversationID: id, Body: "x", ReplyTo: "mid.a"}))
		}, "secret to 21@msgr"},
		{func() error {
			return g.React(t.Context(), connector.Reaction{ConversationID: id, ExternalID: "mid.a", Emoji: "❤️"})
		}, `"❤" on mid.a in 21`},
		{func() error {
			return g.React(t.Context(), connector.Reaction{ConversationID: id, ExternalID: "50", Emoji: "❤️", Remove: true})
		}, "secret to 21@msgr"},
		{func() error { return g.Delete(t.Context(), id, "mid.a") }, "delete mid.a"},
		{func() error { return g.Delete(t.Context(), id, "50") }, "secret to 21@msgr"},
		{func() error {
			return g.Edit(t.Context(), connector.Edit{ConversationID: id, ExternalID: "50", Body: "x"})
		}, "secret to 21@msgr"},
		{func() error { return g.MarkRead(t.Context(), id, "50") }, "read 21 group 1 | secret read 50 of  in 21@msgr"},
		{func() error { return g.MarkRead(t.Context(), id, "50") }, ""},
	} {
		if err := tt.do(); err != nil {
			t.Error(err)
		}
		if got := s.did(); got != tt.want {
			t.Errorf("calls = %s, want %s", got, tt.want)
		}
	}
	// The first answer to an edit can be the old text.
	edit := connector.Edit{ConversationID: id, ExternalID: "mid.a", Body: "new"}
	if err := g.Edit(t.Context(), edit); err == nil || !strings.Contains(err.Error(), "refused the new text") {
		t.Errorf("a refused edit = %v", err)
	}
	go func() {
		for range 20 {
			s.handle(t.Context(), &table.LSTable{LSEditMessage: []*table.LSEditMessage{{MessageID: "mid.a", Text: "new"}}})
			time.Sleep(time.Millisecond)
		}
	}()
	if err := g.Edit(t.Context(), edit); err != nil {
		t.Errorf("a late edit = %v", err)
	}
	s.edited = ""
	if err := g.Edit(t.Context(), edit); err != nil {
		t.Error(err)
	}
	for name, err := range map[string]error{
		"notice": g.Delete(t.Context(), id, noticePrefix+"1"), "unknown": g.Delete(t.Context(), id, "999"), "no chat": g.React(t.Context(), connector.Reaction{ConversationID: "x"}),
		"old": g.MarkRead(t.Context(), id, "mid.none"), "long": g.Edit(t.Context(), connector.Edit{ConversationID: id, Body: strings.Repeat("x", maxText+1)}),
		"no edit": g.Edit(t.Context(), connector.Edit{ConversationID: id, ExternalID: "999"}), "no typing": g.Typing(t.Context(), "x"),
	} {
		if err == nil {
			t.Errorf("%s works", name)
		}
	}
	// An older message has its time in its ID.
	if err := g.MarkRead(t.Context(), id, "mid.$cAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"); err != nil && !errors.Is(err, errUnknown) {
		t.Error(err)
	}
	s.secret.err = errors.New("problem")
	if err := g.Delete(t.Context(), id, "50"); !errors.Is(err, s.secret.err) {
		t.Errorf("a deletion = %v", err)
	}
}

// Both forms of a group are one chat, and its ID does not change.
func TestGroupMoves(t *testing.T) {
	t.Parallel()
	link := &table.LSTable{LSCreateOpenToE2EEThreadLink: []*table.LSCreateOpenToE2EEThreadLink{{OpenThreadID: group, ArmadilloThreadID: hidden}, {}}}
	g, s := ready(t, func(s *fakeSite) { s.first.LSDeleteThenInsertThread[2].FolderName = "e2ee_cutover" })
	if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "300", Body: "x"}); err == nil {
		t.Error("a message to an unknown encrypted group works")
	}
	if _, err := g.table(t.Context(), link, true); err != nil {
		t.Fatal(err)
	}
	if got, err := g.secretEvent(t.Context(), received(hidden, bob, "50", say("hi"))); err != nil || text(got) != "Bob to Trip of 2: hi false" || got[0].(connector.MessageReceived).Conversation.ID != "300" {
		t.Errorf("in the group = %q, %v", text(got), err)
	}
	s.did()
	for _, x := range []connector.GroupChange{{Rename: "Paris"}, {Add: "22"}, {Remove: "22"}, {Leave: true}} {
		x.ConversationID = "300"
		if err := g.ChangeGroup(t.Context(), x); err != nil {
			t.Error(err)
		}
	}
	if err := g.MarkRead(t.Context(), "300", "50"); err != nil {
		t.Error(err)
	}
	if err := g.React(t.Context(), connector.Reaction{ConversationID: "300", ExternalID: "50", Emoji: "👍"}); err != nil {
		t.Error(err)
	}
	if got := s.did(); got != "301 is Paris | secret add 22@msgr in 301@g.us | secret remove 22@msgr in 301@g.us | secret leave 301@g.us | secret read 50 of 21@msgr in 301@g.us | secret to 301@g.us" {
		t.Errorf("calls = %s", got)
	}
	s.quiet = true
	if err := g.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: "300", Add: "22"}); err == nil {
		t.Error("a refused member works")
	}
	if got, err := g.secretEvent(t.Context(), &events.GroupInfo{JID: watypes.NewJID("301", watypes.GroupServer), Join: []watypes.JID{jid(carol), jid(me)}, Leave: []watypes.JID{jid(alice), jid(bob)}}); err != nil || len(got) != 0 {
		t.Error(err)
	}
	if c, _ := g.copy(group); !slices.Equal(c.members, []int64{carol}) {
		t.Errorf("members = %v", c.members)
	}

	// The hub knows the encrypted form first, so this ID stays.
	g, _ = ready(t, func(s *fakeSite) { s.first.LSDeleteThenInsertThread = s.first.LSDeleteThenInsertThread[:2] })
	if _, err := g.secretEvent(t.Context(), received(hidden, bob, "50", say("hi"))); err != nil {
		t.Fatal(err)
	}
	if _, err := g.table(t.Context(), link, true); err != nil {
		t.Fatal(err)
	}
	got, err := g.table(t.Context(), said(line("a", group, bob, "old")), true)
	if err != nil || len(got) != 1 || got[0].(connector.MessageReceived).Conversation.ID != "301" {
		t.Errorf("the open form = %q, %v", text(got), err)
	}

	// A change of a group without encryption.
	g, s = ready(t, nil)
	s.did()
	for _, x := range []connector.GroupChange{{Rename: "Paris"}, {Add: "22"}, {Remove: "22"}, {Leave: true}} {
		x.ConversationID = "300"
		if err := g.ChangeGroup(t.Context(), x); err != nil {
			t.Error(err)
		}
	}
	if got := s.did(); got != "300 is Paris | add [22] to 300 | remove 22 from 300 | remove 1 from 300" {
		t.Errorf("calls = %s", got)
	}
	for _, x := range []connector.GroupChange{{ConversationID: "x"}, {ConversationID: "20", Leave: true}, {ConversationID: "300", Add: "x"}} {
		if err := g.ChangeGroup(t.Context(), x); err == nil {
			t.Errorf("%+v works", x)
		}
	}
	if _, err := g.CreateGroup(t.Context(), "", []string{"x"}); err == nil {
		t.Error("a group with an unknown person works")
	}
}

func TestPhotoAndFiles(t *testing.T) {
	t.Parallel()
	g, s := ready(t, func(s *fakeSite) { s.first.LSDeleteThenInsertThread[2].ThreadPictureUrl = "https://x/trip.jpg?time=1" })
	s.files["https://x/alice.jpg?time=1"], s.files["https://x/trip.jpg?time=1"], s.files["https://x/5"] = []byte("jpeg"), []byte("group"), []byte("sticker")
	for r, want := range map[connector.PhotoRequest]string{
		{Address: "20"}: "jpeg /alice.jpg", {Address: "20", Version: "/alice.jpg"}: " /alice.jpg", {ConversationID: "300"}: "group /trip.jpg", {ConversationID: "21"}: " ",
	} {
		if p, err := g.Photo(t.Context(), r); err != nil || string(p.Data)+" "+p.Version != want {
			t.Errorf("%+v = %q %s, %v", r, p.Data, p.Version, err)
		}
	}
	for _, r := range []connector.PhotoRequest{{Address: "999"}, {Address: "x"}, {ConversationID: "999"}} {
		if _, err := g.Photo(t.Context(), r); err == nil {
			t.Errorf("%+v gives no error", r)
		}
	}
	if data, err := g.Download(t.Context(), stickerFile+"5"); err != nil || string(data) != "sticker" {
		t.Errorf("sticker = %q, %v", data, err)
	}
	s.err, s.secret.err = errors.New("problem"), errors.New("problem")
	for _, remote := range []string{"http://x/f", "https://x/none", secretFile + "image:!", secretFile + "none:", secretFile + "image:", stickerFile + "5"} {
		if _, err := g.Download(t.Context(), remote); err == nil {
			t.Errorf("%s works", remote)
		}
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	g, s := ready(t, func(s *fakeSite) {
		s.pages[bob] = upsert(true, old("1", bob, 50*24*time.Hour), old("2", me, 40*24*time.Hour))
		s.pages[bob].LSUpsertReaction = []*table.LSUpsertReaction{{ThreadKey: bob, MessageId: "mid.1", ActorId: me, Reaction: "👍", TimestampMs: ms(0)}}
		s.pages[bob].LSInsertMessage = []*table.LSInsertMessage{line("9", bob, bob, "9"), line("x", alice, alice, "x")}
	})
	s.did()
	page, err := g.Older(t.Context(), "21", connector.Place{ID: "mid.9", At: time.Now()})
	if err != nil || text(page.Events) != "Bob to Bob: 1 true | me 👍 true on mid.1 | me to Bob: 2 true" || page.Next == nil || page.Next.ID != "mid.1" {
		t.Fatalf("page = %q, %v, %v", text(page.Events), page.Next, err)
	}
	if page, err := g.Older(t.Context(), "21", *page.Next); err != nil || page.Next != nil {
		t.Errorf("the last page = %+v, %v", page, err)
	}
	// A device has no key for the older encrypted messages.
	if page, err := g.Older(t.Context(), "20", connector.Place{ID: "50"}); err != nil || len(page.Events) != 0 || page.Next != nil {
		t.Errorf("an encrypted chat = %+v, %v", page, err)
	}
	s.pages[bob] = nil
	if page, err := g.Older(t.Context(), "21", connector.Place{ID: "50"}); err != nil || len(page.Events) != 0 {
		t.Errorf("an empty page = %+v, %v", page, err)
	}
	if got := s.did(); got != "21 before mid.9 | 21 before mid.1 | open 21" {
		t.Errorf("calls = %s", got)
	}
	s.err = errors.New("no network")
	for _, id := range []string{"21", "99"} {
		if _, err := g.Older(t.Context(), id, connector.Place{}); err == nil {
			t.Errorf("%s is not an error", id)
		}
	}
}

var good = map[string]string{"c_user": "1", "xs": ` "a%3Ab" `, "datr": "d"}

func TestLogin(t *testing.T) {
	t.Parallel()
	d := driver{t.TempDir()}
	if d.Network() != "messenger" || d.Form().Action != "" {
		t.Error("driver")
	}
	for _, fields := range []map[string]string{{}, {"xs": "a"}, {"c_user": "1", "xs": "a; b=c", "datr": "x"}} {
		if _, err := d.Start(t.Context(), fields); err == nil {
			t.Errorf("%v works", fields)
		}
	}
	jar, err := meta.ReadCookies(types.Facebook, good, cookies.FBRequiredCookies...)
	if err != nil || jar.Get("xs") != "a%3Ab" {
		t.Fatalf("cookies = %v", err)
	}
	_, s := start(t, t.TempDir(), nil)
	// The cookies are from messenger.com, so facebook.com refuses and removes them.
	var used *cookies.Cookies
	step, err := d.connect(t.Context(), jar, func(x *cookies.Cookies) site {
		s.err, used = nil, x
		if !x.IsLoggedIn() || x.Platform == types.Facebook {
			s.err = httpclient.ErrTokenInvalidated
			x.UpdateValues(nil)
		}
		return s
	})
	if err != nil || step.Address != "Ada" || used.Platform != types.Messenger {
		t.Fatalf("step = %+v, %v", step, err)
	}
	for want, change := range map[string]func(){
		"copy the cookies again": func() { s.err, s.owner = nil, 0 }, "gave no cookies": func() { s.err = errors.New("gave no cookies") },
		"has a question": func() { s.err = httpclient.ErrCheckpointRequired }, "closed the session": func() { s.err = httpclient.ErrTokenInvalidated },
	} {
		change()
		if _, err := d.connect(t.Context(), jar, func(*cookies.Cookies) site { return s }); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v", want, err)
		}
	}
	s.err, s.owner = nil, me
	if _, err := (driver{"/none"}).connect(t.Context(), jar, func(*cookies.Cookies) site { return s }); err == nil {
		t.Error("a login without a folder works")
	}
	if _, err := (driver{"/none"}).Open(step.Login, nil); err == nil {
		t.Error("a login without a folder opens")
	}

	c, err := d.Open(step.Login, func(json.RawMessage) error { return nil })
	if err != nil || c.Network() != "messenger" {
		t.Fatal(err)
	}
	g := c.(*messenger)
	if p := g.site.(client).GetCookies().Platform; p != types.Messenger {
		t.Errorf("the website after a restart = %v", p)
	}
	g.site.(client).GetCookies().Set("fr", "new")
	if err := g.save(); err != nil {
		t.Error(err)
	}
	if err := errors.Join(g.PlaceCall(t.Context(), "", ""), g.AnswerCall(t.Context(), ""), g.EndCall(t.Context(), "")); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("call = %v", err)
	}
	for _, wrong := range []string{"[", "{}"} {
		if _, err := d.Open(json.RawMessage(wrong), nil); err == nil {
			t.Errorf("%s opens", wrong)
		}
		if err := d.Forget(json.RawMessage(wrong)); err == nil {
			t.Errorf("%s is forgotten", wrong)
		}
	}

	// A new login of the same account keeps the keys. A disconnection removes them.
	again, err := d.connect(t.Context(), jar, func(*cookies.Cookies) site { return s })
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		login json.RawMessage
		files bool
	}{{step.Login, true}, {again.Login, false}, {again.Login, false}} {
		if err := d.Forget(tt.login); err != nil {
			t.Error(err)
		}
		if all, err := os.ReadDir(d.data); (len(all) > 0) != tt.files || err != nil {
			t.Errorf("files = %v, %v", all, err)
		}
	}
}

// Without a network, the login must end when the user stops it.
func TestLoginWithoutANetwork(t *testing.T) {
	t.Parallel()
	p, err := driver{t.TempDir()}.Start(t.Context(), good)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	short, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	if step, err := p.Next(short, connector.Step{}); err == nil {
		t.Errorf("step = %+v", step)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The real library must use the normal connection, and send a message one time.
func TestClient(t *testing.T) {
	t.Parallel()
	jar, err := meta.ReadCookies(types.Facebook, good, cookies.FBRequiredCookies...)
	if err != nil {
		t.Fatal(err)
	}
	body := `for (;;);{"payload":{"metadata":{"0":{"image_id":77}}}}`
	asked := 0
	c := newClient(jar, func(context.Context, any) {}, transport(func(r *http.Request) (*http.Response, error) {
		asked++
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}))
	if id, err := c.Upload(t.Context(), bob, connector.File{Name: "a.png", MediaType: "image/png"}); id != 77 || err != nil || asked != 1 {
		t.Errorf("upload = %d, %v after %d requests", id, err, asked)
	}
	body = `for (;;);{"error":1357004}` // The keys are too old, and the page has no session.
	if _, err := c.Upload(t.Context(), bob, connector.File{Name: "a.png", MediaType: "image/png"}); err == nil {
		t.Error("an upload with old keys works")
	}
	if _, _, err := c.LoadMessagesPage(t.Context()); err == nil {
		t.Error("a page without a session works")
	}
	if _, err := c.Secret(); err == nil {
		t.Error("the encrypted chats open without a device")
	}
}

func TestStoreProblems(t *testing.T) {
	t.Parallel()
	g, _ := ready(t, nil)
	if err := g.store.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := newStore(t.Context(), g.store.db); err == nil {
		t.Error("a closed database opens")
	}
	if _, err := newConnector(t.Context(), me, g.store, nil); err == nil {
		t.Error("a connector without its chats starts")
	}
	for name, err := range map[string]error{
		"message": second(g.table(t.Context(), said(line("a", bob, bob, "x")), true)), "edit": second(g.table(t.Context(), &table.LSTable{LSEditMessage: []*table.LSEditMessage{{MessageID: "mid.a"}}}, true)),
		"read":    second(g.table(t.Context(), &table.LSTable{LSMarkThreadReadV2: []*table.LSMarkThreadReadV2{{ThreadKey: bob, LastReadWatermarkTimestampMs: 5}}}, true)),
		"move":    second(g.table(t.Context(), &table.LSTable{LSMoveThreadToE2EECutoverFolder: []*table.LSMoveThreadToE2EECutoverFolder{{ThreadKey: bob}}}, true)),
		"arrival": second(g.secretEvent(t.Context(), &events.Receipt{MessageIDs: []string{"1"}})), "receipt": second(g.secretEvent(t.Context(), &events.Receipt{Type: watypes.ReceiptTypeRead, MessageIDs: []string{"1"}})), "secret": second(g.secretEvent(t.Context(), received(alice, alice, "1", say("x")))),
		"late": g.store.addLate(t.Context(), "1"), "is late": second(g.store.isLate(t.Context(), "1")), "register": g.register(t.Context(), time.Time{}), "device": g.forgetDevice(t.Context()), "keys": func() error { _, _, err := g.openSecret(t.Context()); return err }(), "seen": g.MarkRead(t.Context(), "21", "mid.$cAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"),
		"load": func() error { _, _, err := g.store.load(t.Context()); return err }(),
	} {
		if err == nil {
			t.Errorf("%s works without a database", name)
		}
	}
}

func jid(id int64) watypes.JID { return watypes.NewJID(number(id), watypes.MessengerServer) }

// The store reports each problem.
func TestBrokenStore(t *testing.T) {
	t.Parallel()
	for _, change := range []string{
		`INSERT INTO tutti_chat VALUES (5, 0, 0, 1, 'a:b:c@d', 0)`, `DROP TABLE tutti_alias`, `ALTER TABLE tutti_chat RENAME COLUMN key TO other`,
	} {
		k := openStore(t, t.TempDir())
		if _, err := k.db.ExecContext(t.Context(), change); err != nil {
			t.Fatal(err)
		}
		if _, _, err := k.load(t.Context()); err == nil {
			t.Errorf("after %s, the chats load", change)
		}
	}
	if _, err := (driver{"/none"}).Open(json.RawMessage(`{"Me":1,"Platform":4,"Cookies":{"xs":"a"}}`), nil); err == nil || errors.Is(err, connector.ErrLogin) {
		t.Errorf("no folder = %v", err)
	}
}

// Without the encrypted connection, no change leaves, and nothing takes the
// other way.
func TestChangesWithoutConnection(t *testing.T) {
	t.Parallel()
	g, s := ready(t, nil)
	link := &table.LSTable{LSCreateOpenToE2EEThreadLink: []*table.LSCreateOpenToE2EEThreadLink{{OpenThreadID: group, ArmadilloThreadID: hidden}}}
	if _, err := g.table(t.Context(), link, true); err != nil {
		t.Fatal(err)
	}
	if _, err := g.secretEvent(t.Context(), received(hidden, bob, "50", say("hi"))); err != nil {
		t.Fatal(err)
	}
	s.did()
	try := func(want error) {
		t.Helper()
		for name, err := range map[string]error{
			"delete": g.Delete(t.Context(), "300", "50"), "read": g.MarkRead(t.Context(), "300", "50"), "add": g.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: "300", Add: "22"}),
			"leave": g.ChangeGroup(t.Context(), connector.GroupChange{ConversationID: "300", Leave: true}),
		} {
			if err == nil || want != nil && !errors.Is(err, want) {
				t.Errorf("%s = %v", name, err)
			}
		}
	}
	s.secret.err = errors.New("problem")
	try(s.secret.err)
	s.did()
	g.secretUp = make(chan struct{})
	try(nil)
	if got := s.did(); got != "" {
		t.Errorf("calls = %s", got)
	}
	// The website has a problem too.
	g, s = ready(t, func(s *fakeSite) { s.first.LSDeleteThenInsertThread[1].FolderName = "pending" })
	if _, err := g.table(t.Context(), said(line("a", bob, bob, "hi")), true); err != nil {
		t.Fatal(err)
	}
	s.err = errors.New("problem")
	for name, err := range map[string]error{
		"accept": second(g.Send(t.Context(), connector.Outgoing{ConversationID: "21", Body: "x"})), "read": g.MarkRead(t.Context(), "21", "mid.a"), "edit": g.Edit(t.Context(), connector.Edit{ConversationID: "21", ExternalID: "mid.a"}),
	} {
		if !errors.Is(err, s.err) {
			t.Errorf("%s = %v", name, err)
		}
	}
}
