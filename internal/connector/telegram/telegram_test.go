package telegram

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/core"
)

const me, alice, bob = 1, 2, 3

// server answers the requests of the connector as Telegram does. Each request
// and each answer goes through the binary format of the protocol.
type server struct {
	bobVoted bool // In each poll, for the first answer.
	mu       sync.Mutex
	handler  telegram.UpdateHandler
	pts, id  int
	messages []*tg.Message // Newest first.
	parts    map[int64][]byte
	requests []any
	files    map[int64][]byte
	flood    bool
	name     string // The new name of the owner.
	about    string
	picture  int // The size of the new photo of the owner.
	status   tg.UserStatusClass
	blocked  int // The people that the owner blocked.
	// before answers a request in place of the server. Nil gives the request to
	// the server.
	before func(bin.Encoder) (bin.Encoder, error)
}

func user(id int64, name string) *tg.User {
	u := &tg.User{ID: id, FirstName: name, AccessHash: id * 10, Self: id == me}
	u.SetFlags()
	return u
}

func users() []tg.UserClass {
	service := user(serviceUser, "Telegram")
	return []tg.UserClass{user(me, "Tom"), user(alice, "Alice"), user(bob, "Bob"), service}
}

func (s *server) dial(ctx context.Context, h telegram.UpdateHandler, fn func(context.Context, *tg.Client, downloader.Client) error) error {
	s.mu.Lock()
	s.handler = h
	s.mu.Unlock()
	api := tg.NewClient(s)
	return fn(ctx, api, api)
}

// add stores a message and tells the connector.
func (s *server) add(m *tg.Message) int {
	s.mu.Lock()
	s.id++
	s.pts++
	m.ID, m.Date = s.id, int(time.Now().Unix())
	s.messages = append([]*tg.Message{m}, s.messages...)
	u := &tg.UpdateNewMessage{Message: m, Pts: s.pts, PtsCount: 1}
	s.mu.Unlock()
	s.push(u)
	return m.ID
}

// step counts a change of the messages.
func (s *server) step() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pts++
	return s.pts
}

func (s *server) push(u ...tg.UpdateClass) {
	s.mu.Lock()
	h := s.handler
	s.mu.Unlock()
	var news tg.Updates
	if err := s.carry(&tg.Updates{Updates: u, Users: users()}, &news); err != nil {
		panic(err)
	}
	go func() { _ = h.Handle(context.Background(), &news) }()
}

// carry copies a value as the network does, so that the connector never shares
// a message with the server. An encoder writes the flags of its value.
func (s *server) carry(from bin.Encoder, to bin.Decoder) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b bin.Buffer
	if err := from.Encode(&b); err != nil {
		return err
	}
	return to.Decode(&b)
}

func (s *server) Invoke(_ context.Context, in bin.Encoder, out bin.Decoder) error {
	answer, err := s.answer(in)
	if err != nil {
		return err
	}
	return s.carry(answer, out)
}

func (s *server) answer(in bin.Encoder) (bin.Encoder, error) {
	s.mu.Lock()
	s.requests = append(s.requests, in)
	s.mu.Unlock()
	if s.before != nil {
		if out, err := s.before(in); out != nil || err != nil {
			return out, err
		}
	}
	switch r := in.(type) {
	case *tg.UsersGetUsersRequest:
		if _, self := r.ID[0].(*tg.InputUserSelf); !self {
			u := user(alice, "Alice")
			if s.status != nil {
				u.SetStatus(s.status)
			}
			return &tg.UserClassVector{Elems: []tg.UserClass{u}}, nil
		}
		return &tg.UserClassVector{Elems: users()[:1]}, nil
	case *tg.MessagesSetHistoryTTLRequest:
		u := &tg.UpdatePeerHistoryTTL{Peer: peerOf(r.Peer)}
		u.SetTTLPeriod(r.Period)
		s.push(u)
		return &tg.Updates{}, nil
	case *tg.ContactsBlockRequest:
		s.blocked = 1
		s.push(&tg.UpdatePeerBlocked{Blocked: true, PeerID: peerOf(r.ID)})
		return &tg.BoolBox{Bool: &tg.BoolTrue{}}, nil
	case *tg.ContactsUnblockRequest:
		s.blocked = 0
		return &tg.BoolBox{Bool: &tg.BoolTrue{}}, nil
	case *tg.ContactsGetBlockedRequest:
		out := &tg.ContactsBlocked{Users: users()}
		for range min(r.Limit, s.blocked-r.Offset) {
			out.Blocked = append(out.Blocked, tg.PeerBlocked{PeerID: &tg.PeerUser{UserID: alice}})
		}
		return out, nil
	case *tg.UsersGetFullUserRequest:
		full := tg.UserFull{ID: me, Settings: tg.PeerSettings{}, NotifySettings: tg.PeerNotifySettings{}}
		full.SetAbout(s.about)
		return &tg.UsersUserFull{FullUser: full, Users: []tg.UserClass{user(me, s.name)}}, nil
	case *tg.AccountUpdateProfileRequest:
		if name, ok := r.GetFirstName(); ok {
			s.name = name + " " + r.LastName
		}
		if about, ok := r.GetAbout(); ok {
			s.about = about
		}
		return user(me, s.name), nil
	case *tg.PhotosUploadProfilePhotoRequest:
		s.picture = len(s.parts[r.File.(*tg.InputFile).ID])
		return &tg.PhotosPhoto{Photo: &tg.PhotoEmpty{}}, nil
	case *tg.PhotosUpdateProfilePhotoRequest:
		s.picture = 0
		return &tg.PhotosPhoto{Photo: &tg.PhotoEmpty{}}, nil
	case *tg.ContactsResolvePhoneRequest:
		return &tg.ContactsResolvedPeer{Peer: &tg.PeerUser{UserID: alice}, Users: users()}, nil
	case *tg.ContactsGetContactsRequest:
		return &tg.ContactsContacts{Users: users()[1:3]}, nil
	case *tg.UpdatesGetStateRequest:
		s.mu.Lock()
		defer s.mu.Unlock()
		return &tg.UpdatesState{Pts: s.pts, Date: int(time.Now().Unix()), Seq: 0}, nil
	case *tg.UpdatesGetDifferenceRequest:
		return &tg.UpdatesDifferenceEmpty{Date: int(time.Now().Unix())}, nil
	case *tg.MessagesGetDialogsRequest:
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.flood {
			s.flood = false
			return nil, tgerr.New(420, "FLOOD_WAIT_0")
		}
		read := 1 // Alice read nothing after the first message.
		return &tg.MessagesDialogs{Dialogs: []tg.DialogClass{
			&tg.Dialog{Peer: &tg.PeerUser{UserID: alice}, ReadInboxMaxID: read}, &tg.Dialog{Peer: &tg.PeerUser{UserID: serviceUser}},
		}, Users: users()}, nil
	case *tg.MessagesGetHistoryRequest:
		return s.find(func(m *tg.Message) bool {
			return conversationID(m.PeerID) == userPrefix+strconv.FormatInt(r.Peer.(*tg.InputPeerUser).UserID, 10)
		}), nil
	case *tg.MessagesGetMessagesRequest:
		return s.find(func(m *tg.Message) bool { return m.ID == r.ID[0].(*tg.InputMessageID).ID }), nil
	case *tg.MessagesSendMessageRequest:
		m := &tg.Message{Out: true, PeerID: peerOf(r.Peer), Message: r.Message}
		named(m, r.Entities)
		if q, ok := r.ReplyTo.(*tg.InputReplyToMessage); ok {
			m.SetReplyTo(&tg.MessageReplyHeader{ReplyToMsgID: q.ReplyToMsgID})
		}
		return &tg.UpdateShortSentMessage{Out: true, ID: s.add(m), Pts: s.pts, PtsCount: 1}, nil
	case *tg.UploadSaveFilePartRequest:
		s.mu.Lock()
		defer s.mu.Unlock()
		s.parts[r.FileID] = append(s.parts[r.FileID], r.Bytes...)
		return &tg.BoolBox{Bool: &tg.BoolTrue{}}, nil
	case *tg.MessagesSendMediaRequest:
		media, ok := r.Media.(*tg.InputMediaUploadedDocument)
		if !ok {
			m := &tg.Message{Out: true, PeerID: peerOf(r.Peer), Date: int(time.Now().Unix())}
			m.SetMedia(shown(r.Media))
			return &tg.Updates{Updates: []tg.UpdateClass{&tg.UpdateMessageID{ID: s.add(m), RandomID: r.RandomID}}}, nil
		}
		id := media.File.(*tg.InputFile).ID
		s.mu.Lock()
		s.files[id] = s.parts[id]
		s.mu.Unlock()
		doc := &tg.MessageMediaDocument{}
		doc.SetDocument(&tg.Document{ID: id, MimeType: media.MimeType, Size: int64(len(s.files[id])), Attributes: media.Attributes})
		m := &tg.Message{Out: true, PeerID: peerOf(r.Peer), Message: r.Message}
		named(m, r.Entities)
		m.SetMedia(doc)
		if q, ok := r.ReplyTo.(*tg.InputReplyToMessage); ok {
			m.SetReplyTo(&tg.MessageReplyHeader{ReplyToMsgID: q.ReplyToMsgID})
		}
		n := s.add(m)
		return &tg.Updates{Updates: []tg.UpdateClass{&tg.UpdateMessageID{ID: n, RandomID: r.RandomID}}}, nil
	case *tg.UploadGetFileRequest:
		s.mu.Lock()
		defer s.mu.Unlock()
		data := s.files[r.Location.(*tg.InputDocumentFileLocation).ID]
		return &tg.UploadFile{Type: &tg.StorageFileUnknown{}, Bytes: data[min(int(r.Offset), len(data)):]}, nil
	case *tg.MessagesSendVoteRequest:
		m := s.find(func(m *tg.Message) bool { return m.ID == r.MsgID }).Messages[0].(*tg.Message)
		return &tg.Updates{Users: users(), Updates: []tg.UpdateClass{&tg.UpdateMessagePoll{PollID: m.Media.(*tg.MessageMediaPoll).Poll.ID, Results: s.votes(r.Options)}}}, nil
	case *tg.MessagesSendReactionRequest:
		list := tg.MessageReactions{}
		var recent []tg.MessagePeerReaction
		for _, x := range r.Reaction {
			recent = append(recent, tg.MessagePeerReaction{My: true, PeerID: &tg.PeerUser{UserID: me}, Reaction: x})
		}
		list.SetRecentReactions(recent)
		s.push(&tg.UpdateMessageReactions{Peer: peerOf(r.Peer), MsgID: r.MsgID, Reactions: list})
		return &tg.Updates{}, nil
	case *tg.MessagesEditMessageRequest:
		m := &tg.Message{Out: true, ID: r.ID, PeerID: peerOf(r.Peer), Message: r.Message, Date: int(time.Now().Unix()), EditDate: int(time.Now().Unix())}
		if r.Media != nil {
			m.SetMedia(shown(r.Media))
		}
		named(m, r.Entities)
		s.push(&tg.UpdateEditMessage{Message: m, Pts: s.step(), PtsCount: 1})
		return &tg.Updates{}, nil
	case *tg.MessagesDeleteMessagesRequest:
		s.push(&tg.UpdateDeleteMessages{Messages: r.ID, Pts: s.step(), PtsCount: 1})
		return &tg.MessagesAffectedMessages{Pts: s.pts}, nil
	case *tg.ChannelsDeleteMessagesRequest:
		return &tg.MessagesAffectedMessages{Pts: s.pts}, nil
	case *tg.MessagesReadHistoryRequest:
		return &tg.MessagesAffectedMessages{Pts: s.pts}, nil
	case *tg.MessagesSetTypingRequest:
		return &tg.BoolBox{Bool: &tg.BoolTrue{}}, nil
	case *tg.MessagesCreateChatRequest:
		return &tg.MessagesInvitedUsers{Updates: &tg.Updates{Chats: []tg.ChatClass{
			&tg.Chat{ID: 77, Title: r.Title, Photo: &tg.ChatPhotoEmpty{}},
		}}}, nil
	case *tg.MessagesEditChatTitleRequest, *tg.MessagesDeleteChatUserRequest:
		return &tg.Updates{}, nil
	case *tg.MessagesAddChatUserRequest:
		return &tg.MessagesInvitedUsers{Updates: &tg.Updates{}}, nil
	case *tg.MessagesGetFullChatRequest:
		return &tg.MessagesChatFull{Users: users(), FullChat: &tg.ChatFull{ID: 77, Participants: &tg.ChatParticipants{
			ChatID: 77, Participants: []tg.ChatParticipantClass{&tg.ChatParticipant{UserID: me}, &tg.ChatParticipant{UserID: alice}, &tg.ChatParticipant{UserID: bob}},
		}}}, nil
	}
	return nil, errors.New("the test server does not know this request")
}

// shown returns the place of a request as Telegram shows it. The end of a live
// location makes its time shorter.
func shown(in tg.InputMediaClass) tg.MessageMediaClass {
	point := func(p tg.InputGeoPointClass) tg.GeoPointClass {
		if p, ok := p.(*tg.InputGeoPoint); ok {
			return &tg.GeoPoint{Lat: p.Lat, Long: p.Long, AccuracyRadius: p.AccuracyRadius}
		}
		return &tg.GeoPointEmpty{}
	}
	switch in := in.(type) {
	case *tg.InputMediaPoll:
		for i, a := range in.Poll.Answers {
			in.Poll.Answers[i] = &tg.PollAnswer{Text: a.GetText(), Option: []byte{'a' + byte(i)}}
		}
		in.Poll.ID = 7
		return &tg.MessageMediaPoll{Poll: in.Poll}
	case *tg.InputMediaVenue:
		return &tg.MessageMediaVenue{Geo: point(in.GeoPoint), Title: in.Title, Address: in.Address}
	case *tg.InputMediaGeoLive:
		if in.Stopped {
			return &tg.MessageMediaGeoLive{Geo: &tg.GeoPoint{}}
		}
		return &tg.MessageMediaGeoLive{Geo: point(in.GeoPoint), Period: max(in.Period, 60)}
	}
	return &tg.MessageMediaGeo{Geo: point(in.(*tg.InputMediaGeoPoint).GeoPoint)}
}

// named gives a message the mentions of its request, as Telegram does.
func named(m *tg.Message, entities []tg.MessageEntityClass) {
	var out []tg.MessageEntityClass
	for _, e := range entities {
		if e, ok := e.(*tg.InputMessageEntityMentionName); ok {
			out = append(out, &tg.MessageEntityMentionName{Offset: e.Offset, Length: e.Length, UserID: e.UserID.(*tg.InputUser).UserID})
		}
	}
	if len(out) > 0 {
		m.SetEntities(out)
	}
}

func (s *server) find(ok func(*tg.Message) bool) *tg.MessagesMessages {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := &tg.MessagesMessages{Users: users()}
	for _, m := range s.messages {
		if ok(m) {
			out.Messages = append(out.Messages, m)
		}
	}
	return out
}

func peerOf(p tg.InputPeerClass) tg.PeerClass {
	switch p := p.(type) {
	case *tg.InputPeerUser:
		return &tg.PeerUser{UserID: p.UserID}
	case *tg.InputPeerChat:
		return &tg.PeerChat{ChatID: p.ChatID}
	}
	return nil
}

func newServer() *server {
	return &server{parts: map[int64][]byte{}, files: map[int64][]byte{}, handler: telegram.UpdateHandlerFunc(func(context.Context, tg.UpdatesClass) error { return nil })}
}

// listen runs a connector and returns its events.
func listen(t *testing.T, c *Connector) func() connector.Event {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	events, done := make(chan connector.Event, 64), make(chan struct{})
	go func() {
		defer close(done)
		_ = c.Run(ctx, func(_ context.Context, e connector.Event) error { events <- e; return nil })
	}()
	t.Cleanup(func() { stop(); <-done })
	return func() connector.Event {
		t.Helper()
		for {
			select {
			case e := <-events:
				if x, ok := e.(connector.TimerChanged); ok && x.Timer == 0 {
					continue // Each chat gives its timer at the start.
				}
				return e
			case <-time.After(10 * time.Second):
				t.Fatal("no event")
				return nil
			}
		}
	}
}

func from(id int64, text string) *tg.Message {
	return &tg.Message{PeerID: &tg.PeerUser{UserID: id}, Message: text}
}

func TestContract(t *testing.T) {
	contracttest.Run(t, newConnector(newServer().dial), strconv.Itoa(alice))
}

func TestHistoryAndNews(t *testing.T) {
	s := newServer()
	s.flood = true
	s.add(from(alice, "old"))
	s.add(from(alice, "new"))
	s.add(from(serviceUser, "Your login code is 12345"))
	next := listen(t, newConnector(s.dial))
	if _, ok := next().(connector.Connected); !ok {
		t.Fatal("the first event is not Connected")
	}
	old, unread := next().(connector.MessageReceived), next().(connector.MessageReceived)
	if old.Body != "old" || !old.Seen || old.Sender.Name != "Alice" || unread.Body != "new" || unread.Seen {
		t.Errorf("history = %+v, %+v", old, unread)
	}
	time.Sleep(100 * time.Millisecond) // The manager starts after the history.
	forwarded := from(alice, "look")
	forwarded.SetFwdFrom(tg.MessageFwdHeader{FromName: "Ines"})
	id := s.add(forwarded)
	if m := next().(connector.MessageReceived); m.ForwardedFrom != "Ines" || m.ExternalID != strconv.Itoa(id) {
		t.Errorf("message = %+v", m)
	}
	s.push(&tg.UpdateDeleteMessages{Messages: []int{id}, Pts: s.pts, PtsCount: 0})
	if m, ok := next().(connector.MessageDeleted); !ok || m.ConversationID != "user:2" || m.ExternalID != strconv.Itoa(id) {
		t.Errorf("deletion = %+v", m)
	}
}

func TestReceiptsAndTyping(t *testing.T) {
	s := newServer()
	next := listen(t, newConnector(s.dial))
	next() // Connected.
	time.Sleep(100 * time.Millisecond)
	mine := from(alice, "hello")
	mine.Out = true
	id := s.add(mine)
	next()
	// The number is of a later message that Tutti does not have.
	s.push(&tg.UpdateReadHistoryOutbox{Peer: &tg.PeerUser{UserID: alice}, MaxID: id + 5, Pts: s.pts, PtsCount: 0})
	if r, ok := next().(connector.MessagesRead); !ok || r.ConversationID != "user:2" || r.ExternalID != strconv.Itoa(id) || r.ByOwner {
		t.Errorf("receipt = %+v", r)
	}
	s.push(&tg.UpdateUserTyping{UserID: alice, Action: &tg.SendMessageTypingAction{}})
	if e, ok := next().(connector.Typing); !ok || e.From.Name != "Alice" || e.ConversationID != "user:2" {
		t.Errorf("typing = %+v", e)
	}
}

func TestReactions(t *testing.T) {
	c := newConnector(newServer().dial)
	c.remember(users(), nil)
	var got []connector.ReactionChanged
	sink := func(_ context.Context, e connector.Event) error {
		if r, ok := e.(connector.ReactionChanged); ok {
			got = append(got, r)
		}
		return nil
	}
	set := func(emoji ...string) {
		list := tg.MessageReactions{}
		var recent []tg.MessagePeerReaction
		for _, e := range emoji {
			recent = append(recent, tg.MessagePeerReaction{PeerID: &tg.PeerUser{UserID: alice}, Reaction: &tg.ReactionEmoji{Emoticon: e}})
		}
		list.SetRecentReactions(recent)
		if err := c.react(t.Context(), sink, "user:2", 5, list); err != nil {
			t.Fatal(err)
		}
	}
	set("👍")
	set("👍")
	set("🎉")
	set()
	want := []string{"👍 false", "🎉 false", "👍 true", "🎉 true"}
	var text []string
	for _, e := range got {
		if e.From == nil || e.From.Address != "2" {
			t.Errorf("from = %+v", e.From)
		}
		text = append(text, e.Emoji+" "+strconv.FormatBool(e.Removed))
	}
	if !slices.Equal(text, want) {
		t.Errorf("events = %v, want %v", text, want)
	}
}

// In a group, Telegram tells only the last people of the reactions. A person
// that left this list still has a reaction.
func TestReactionsOfManyPeople(t *testing.T) {
	c := newConnector(newServer().dial)
	c.remember(users(), nil)
	var got []string
	sink := func(_ context.Context, e connector.Event) error {
		switch e := e.(type) {
		case connector.ReactionChanged:
			got = append(got, e.From.Address+" "+strconv.FormatBool(e.Removed))
		case connector.ReactionsCounted:
			got = append(got, fmt.Sprint(e.Counts))
		}
		return nil
	}
	set := func(count int, people ...int64) {
		t.Helper()
		list := tg.MessageReactions{Results: []tg.ReactionCount{{Reaction: &tg.ReactionEmoji{Emoticon: "👍"}, Count: count}}}
		var recent []tg.MessagePeerReaction
		for _, id := range people {
			recent = append(recent, tg.MessagePeerReaction{PeerID: &tg.PeerUser{UserID: id}, Reaction: &tg.ReactionEmoji{Emoticon: "👍"}})
		}
		list.SetRecentReactions(recent)
		if err := c.react(t.Context(), sink, "chat:77", 5, list); err != nil {
			t.Fatal(err)
		}
	}
	set(1, alice)
	// Two people react, and the list holds only the last one.
	set(2, bob)
	if want := []string{"2 false", "map[👍:1]", "3 false", "map[👍:2]"}; !slices.Equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	// The list is complete again, and Alice is not in it.
	got = nil
	set(1, bob)
	if want := []string{"2 true", "map[👍:1]"}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	// In a channel, the list is empty.
	got = nil
	set(40)
	if want := []string{"map[👍:40]"}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

// A person that is in the short list with a different reaction changed it, so
// the old one is gone. A person with Premium can have the two.
func TestReactionChangedInShortList(t *testing.T) {
	c := newConnector(newServer().dial)
	c.self = me
	people := users()
	people[2].(*tg.User).Premium = true // Bob.
	c.remember(people, nil)
	var got []string
	sink := func(_ context.Context, e connector.Event) error {
		r, ok := e.(connector.ReactionChanged)
		if !ok {
			return nil
		}
		from := "me"
		if r.From != nil {
			from = r.From.Address
		}
		got = append(got, from+" "+r.Emoji+" "+strconv.FormatBool(r.Removed))
		return nil
	}
	type one struct {
		person int64
		emoji  string
	}
	set := func(count int, list ...one) {
		t.Helper()
		r := tg.MessageReactions{Results: []tg.ReactionCount{{Reaction: &tg.ReactionEmoji{Emoticon: "👍"}, Count: count}}}
		var recent []tg.MessagePeerReaction
		for _, x := range list {
			recent = append(recent, tg.MessagePeerReaction{PeerID: &tg.PeerUser{UserID: x.person}, Reaction: &tg.ReactionEmoji{Emoticon: x.emoji}})
		}
		r.SetRecentReactions(recent)
		got = nil
		if err := c.react(t.Context(), sink, "chat:77", 5, r); err != nil {
			t.Fatal(err)
		}
		slices.Sort(got)
	}
	set(3, one{alice, "👍"}, one{bob, "👍"}, one{me, "👍"})
	// Five reactions, and the list holds three people. Each one changed.
	set(5, one{alice, "🎉"}, one{bob, "🎉"}, one{me, "🎉"})
	if want := []string{"2 🎉 false", "2 👍 true", "3 🎉 false", "me 🎉 false", "me 👍 true"}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	// Alice is not in the list now, so her reaction stays.
	set(5, one{me, "🎉"})
	if len(got) != 0 {
		t.Errorf("events = %v, want none", got)
	}
	// The list is complete: only the user is left.
	set(1, one{me, "🎉"})
	if want := []string{"2 🎉 true", "3 🎉 true", "3 👍 true"}; !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func TestMentions(t *testing.T) {
	c := newConnector(newServer().dial)
	c.self = me
	c.remember(users(), nil)
	c.users[bob].Username = "Bobby"
	m := &tg.Message{Message: "🎉 @bobby, Tom and @nobody"}
	m.SetEntities([]tg.MessageEntityClass{
		&tg.MessageEntityBold{Offset: 0, Length: 2}, &tg.MessageEntityMention{Offset: 3, Length: 6},
		&tg.MessageEntityMentionName{Offset: 11, Length: 3, UserID: me}, &tg.MessageEntityMention{Offset: 19, Length: 7},
	})
	got := c.readMentions(m)
	if len(got) != 2 || got[0].Address != strconv.Itoa(bob) || got[0].Owner || !got[1].Owner || got[1].Start != 11 {
		t.Errorf("mentions = %+v", got)
	}
	// The key of the second person is not known, so the name stays a text.
	out := c.writeMentions([]connector.Mention{{Part: core.Part{Start: 1, Length: 4}, Address: strconv.Itoa(bob)}, {Address: "999"}})
	if e, ok := out[0].(*tg.InputMessageEntityMentionName); !ok || len(out) != 1 || e.Offset != 1 || e.Length != 4 {
		t.Errorf("entities = %+v", out)
	}
	s := newServer()
	c = newConnector(s.dial)
	listen(t, c)() // Connected.
	c.remember(users(), nil)
	file := connector.File{Name: "a.txt", MediaType: "text/plain", Data: []byte("x")}
	mention := connector.Mention{Part: core.Part{Length: 4}, Address: strconv.Itoa(bob)}
	if _, err := c.Send(t.Context(), connector.Outgoing{Ref: "f", ConversationID: "user:2", Body: "@Bob", Files: []connector.File{file}, Mentions: []connector.Mention{mention}}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.messages[0].Entities) != 1 {
		t.Errorf("the text of a file = %+v", s.messages[0])
	}
}

func TestExplain(t *testing.T) {
	if err := explain(tgerr.New(400, "PHONE_CODE_INVALID")); !errors.Is(err, connector.ErrLogin) || err.Error() != "the network refused the login: the code is wrong" {
		t.Errorf("error = %v", err)
	}
	if err := explain(errors.New("no route")); errors.Is(err, connector.ErrLogin) {
		t.Error("a network problem is not a login problem")
	}
	for _, l := range []Login{{}, {App: App{APIID: 1, APIHash: "x"}, Phone: "0600000000"}} {
		if _, err := Start(t.Context(), l); !errors.Is(err, connector.ErrLogin) {
			t.Errorf("%+v: %v", l, err)
		}
	}
}

func TestOlder(t *testing.T) {
	s := newServer()
	c := newConnector(s.dial)
	loved := from(alice, "old")
	reactions := tg.MessageReactions{}
	reactions.SetRecentReactions([]tg.MessagePeerReaction{{PeerID: &tg.PeerUser{UserID: alice}, Reaction: &tg.ReactionEmoji{Emoticon: "👍"}}})
	loved.SetReactions(reactions)
	loved.ID, loved.Date = 7, 1000
	var asked *tg.MessagesGetHistoryRequest
	var once sync.Once
	var started atomic.Bool
	ready := make(chan struct{})
	s.before = func(in bin.Encoder) (bin.Encoder, error) {
		if _, ok := in.(*tg.UpdatesGetStateRequest); ok { // Run comes here after its own read of the history.
			once.Do(func() { started.Store(true); close(ready) })
		}
		r, ok := in.(*tg.MessagesGetHistoryRequest)
		if !ok || !started.Load() {
			return nil, nil
		}
		if asked = r; r.OffsetID == 5 {
			return &tg.MessagesMessages{}, nil
		}
		if r.OffsetID == 4 {
			return nil, errors.New("no network")
		}
		joined := &tg.MessageService{ID: 5, Date: 900, PeerID: &tg.PeerUser{UserID: alice}, Action: &tg.MessageActionPinMessage{}}
		return &tg.MessagesMessages{Messages: []tg.MessageClass{loved, joined}, Users: users()}, nil
	}
	listen(t, c)
	<-ready
	page, err := c.Older(t.Context(), "user:2", connector.Place{ID: "9", At: time.Now()})
	if err != nil || len(page.Events) != 3 || asked.OffsetID != 9 || page.Next == nil || page.Next.ID != "5" || page.Next.At.Unix() != 900 {
		t.Fatalf("page = %+v, %v, %+v", page, err, asked)
	}
	if again, err := c.Older(t.Context(), "user:2", connector.Place{ID: "9", At: time.Now()}); err != nil || len(again.Events) != 3 {
		t.Errorf("the same page again = %+v, %v", again, err)
	}
	if m := page.Events[0].(connector.MessageReceived); m.Body != "old" || !m.Seen {
		t.Errorf("message = %+v", m)
	}
	if page, err := c.Older(t.Context(), "user:2", *page.Next); err != nil || page.Next != nil || len(page.Events) != 0 {
		t.Errorf("the last page = %+v, %v", page, err)
	}
	if _, err := c.Older(t.Context(), "user:2", connector.Place{At: time.Unix(5000, 0)}); err != nil || asked.OffsetID != 0 || asked.OffsetDate != 5000 {
		t.Errorf("a place without an ID = %+v, %v", asked, err)
	}
	for conv, id := range map[string]string{"user:2": "4", "user:99": "9"} {
		if _, err := c.Older(t.Context(), conv, connector.Place{ID: id, At: time.Now()}); err == nil {
			t.Errorf("%s before %s is not an error", conv, id)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := newConnector(s.dial).Older(ctx, "user:2", connector.Place{}); err == nil {
		t.Error("without a connection, there is no error")
	}
}
