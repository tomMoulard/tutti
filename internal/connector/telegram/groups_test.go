package telegram

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	climbing = 77 // A small group.
	office   = 88 // A large group.
	news     = 99 // A channel where only one person writes.
)

func group() *tg.Chat {
	return &tg.Chat{ID: climbing, Title: "Climbing", Photo: &tg.ChatPhotoEmpty{}}
}

func channels() []tg.ChatClass {
	large := &tg.Channel{ID: office, Title: "Office", Megagroup: true, Photo: &tg.ChatPhotoEmpty{}}
	large.SetAccessHash(5)
	return []tg.ChatClass{group(), large, &tg.Channel{ID: news, Title: "News", Broadcast: true, Photo: &tg.ChatPhotoEmpty{}}}
}

// known returns a connector that knows the people and the groups. answer gets
// each request before the server of the other tests.
func known(answer func(bin.Encoder) (bin.Encoder, error)) *Connector {
	s := newServer()
	s.before = answer
	c := newConnector(s.dial)
	c.api, c.self = tg.NewClient(s), me
	c.files = c.api
	c.remember(users(), channels())
	return c
}

func at(m *tg.Message, id int, peer tg.PeerClass, from int64) *tg.Message {
	m.ID, m.PeerID, m.Date = id, peer, int(time.Now().Unix())
	if from != 0 {
		m.SetFromID(&tg.PeerUser{UserID: from})
	}
	return m
}

func TestFindNumber(t *testing.T) {
	boom := errors.New("boom")
	c := known(func(in bin.Encoder) (bin.Encoder, error) {
		r, ok := in.(*tg.ContactsResolvePhoneRequest)
		if !ok {
			return nil, nil
		}
		switch r.Phone {
		case "33600000009":
			u := &tg.User{ID: 900, FirstName: "Zoé"}
			u.SetAccessHash(9)
			return &tg.ContactsResolvedPeer{Peer: &tg.PeerUser{UserID: 900}, Users: []tg.UserClass{u}}, nil
		case "33600000008":
			return &tg.ContactsResolvedPeer{Peer: &tg.PeerChat{ChatID: climbing}}, nil
		case "33600000404":
			return nil, tgerr.New(400, "PHONE_NOT_OCCUPIED")
		}
		return nil, boom
	})
	who, err := c.FindNumber(t.Context(), "+33600000009")
	if err != nil || who.Address != "900" || who.Name != "Zoé" || who.Phone != "+33600000009" {
		t.Errorf("contact = %+v, %v", who, err)
	}
	if _, err := c.peer("user:900"); err != nil {
		t.Errorf("a message cannot leave: %v", err)
	}
	for phone, want := range map[string]string{"+33600000404": "does not use Telegram", "+33600000008": "not a person", "+1": "boom"} {
		if _, err := c.FindNumber(t.Context(), phone); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v", phone, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := newConnector(newServer().dial).FindNumber(ctx, "+33600000009"); err == nil {
		t.Error("it works without a connection")
	}
}

func TestGroupsAndChannels(t *testing.T) {
	c := known(nil)
	ctx := t.Context()
	small, large := &tg.PeerChat{ChatID: climbing}, &tg.PeerChannel{ChannelID: office}
	e, ok := c.received(ctx, at(&tg.Message{Message: "Sunday?"}, 1, small, alice))
	if !ok || e.Conversation.Title != "Climbing" || len(e.Conversation.Members) != 2 || e.Sender.Name != "Alice" {
		t.Errorf("group = %+v, %v", e, ok)
	}
	e, ok = c.received(ctx, at(&tg.Message{Message: "Hello"}, 2, large, bob))
	if !ok || e.Conversation.ID != "channel:88" || e.Conversation.Title != "Office" || e.Sender.Name != "Bob" {
		t.Errorf("large group = %+v, %v", e, ok)
	}
	// An administrator can write in the name of the group.
	if e, ok = c.received(ctx, at(&tg.Message{Message: "Rules"}, 3, large, 0)); !ok || e.Sender.Name != "Office" {
		t.Errorf("message of the group = %+v, %v", e, ok)
	}
	// A person that the network did not describe.
	if e, ok = c.received(ctx, at(&tg.Message{Message: "Who?"}, 4, large, 500)); !ok || e.Sender.Name != "Telegram user" {
		t.Errorf("message of an unknown person = %+v, %v", e, ok)
	}
	for _, p := range []tg.PeerClass{&tg.PeerChannel{ChannelID: news}, &tg.PeerChannel{ChannelID: 1}, &tg.PeerChat{ChatID: 1}, &tg.PeerUser{UserID: serviceUser}, nil} {
		if _, ok := c.received(ctx, at(&tg.Message{Message: "x"}, 5, p, alice)); ok {
			t.Errorf("%v is a chat", p)
		}
	}
	if _, ok := c.received(ctx, at(&tg.Message{Message: "x", FromID: &tg.PeerChannel{ChannelID: 1}}, 6, small, 0)); ok {
		t.Error("a message without an author works")
	}

	// The author of a forwarded message, when it has no name.
	for id, want := range map[int64]string{alice: "Alice", 0: "Telegram user"} {
		m, h := at(&tg.Message{Message: "look"}, 7, small, bob), tg.MessageFwdHeader{}
		if id != 0 {
			h.SetFromID(&tg.PeerUser{UserID: id})
		}
		m.SetFwdFrom(h)
		if e, _ := c.received(ctx, m); e.ForwardedFrom != want {
			t.Errorf("forwarded from %q, want %q", e.ForwardedFrom, want)
		}
	}
	if e, _ := c.received(ctx, at(&tg.Message{Media: &tg.MessageMediaGeo{Geo: &tg.GeoPointEmpty{}}}, 8, small, bob)); e.Body != "[This message is only in Telegram]" {
		t.Errorf("a place without a point = %q", e.Body)
	}

	// The names of a person.
	u := &tg.User{ID: 9, Username: "ines", Phone: "33600000009"}
	if x := contact(u); x.Name != "ines" || x.Phone != "+33600000009" {
		t.Errorf("contact = %+v", x)
	}
}

func TestMembersOfAGroup(t *testing.T) {
	for name, full := range map[string]*tg.MessagesChatFull{
		"a different kind": {FullChat: &tg.ChannelFull{ChatPhoto: &tg.PhotoEmpty{}, ExportedInvite: &tg.ChatInvitePublicJoinRequests{}}},
		"a closed list":    {FullChat: &tg.ChatFull{Participants: &tg.ChatParticipantsForbidden{}}},
		"an error":         nil,
	} {
		c := known(func(in bin.Encoder) (bin.Encoder, error) {
			if _, ok := in.(*tg.MessagesGetFullChatRequest); !ok {
				return nil, nil
			}
			if full == nil {
				return nil, tgerr.New(400, "CHAT_ID_INVALID")
			}
			return full, nil
		})
		if e, ok := c.received(t.Context(), at(&tg.Message{Message: "x"}, 1, &tg.PeerChat{ChatID: climbing}, alice)); !ok || e.Conversation.Members != nil {
			t.Errorf("%s: %+v, %v", name, e, ok)
		}
	}
}

func photoMedia() *tg.MessageMediaPhoto {
	m := &tg.MessageMediaPhoto{}
	m.SetPhoto(&tg.Photo{ID: 5, FileReference: []byte("x"), Sizes: []tg.PhotoSizeClass{
		&tg.PhotoSize{Type: "m", Size: 10}, &tg.PhotoSizeProgressive{Type: "y", Sizes: []int{5, 30}}, &tg.PhotoSizeEmpty{Type: "s"},
	}})
	return m
}

func TestFiles(t *testing.T) {
	var sent tg.InputMediaClass
	var uploaded []byte
	var message *tg.Message
	c := known(func(in bin.Encoder) (bin.Encoder, error) {
		switch r := in.(type) {
		case *tg.UploadSaveFilePartRequest:
			uploaded = r.Bytes
			return &tg.BoolTrue{}, nil
		case *tg.MessagesSendMediaRequest:
			sent = r.Media
			return &tg.Updates{}, nil
		case *tg.ChannelsGetMessagesRequest, *tg.MessagesGetMessagesRequest:
			if message == nil {
				return &tg.MessagesMessages{}, nil
			}
			return &tg.MessagesMessages{Messages: []tg.MessageClass{message}}, nil
		case *tg.UploadGetFileRequest:
			if l, ok := r.Location.(*tg.InputPhotoFileLocation); !ok || l.ThumbSize != "y" {
				t.Errorf("location = %#v", r.Location)
			}
			return &tg.UploadFile{Type: &tg.StorageFileJpeg{}, Bytes: []byte("picture")[min(7, int(r.Offset)):]}, nil
		}
		return nil, nil
	})
	ctx := t.Context()
	id, err := c.Send(ctx, connector.Outgoing{ConversationID: "user:2", Files: []connector.File{{Name: "a.png", MediaType: "image/png", Data: []byte("x")}}})
	if _, ok := sent.(*tg.InputMediaUploadedPhoto); !ok || id != "" || err != nil {
		t.Errorf("a photo is %T with the number %q, %v", sent, id, err)
	}
	var clear bytes.Buffer
	if err := png.Encode(&clear, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "user:2", Files: []connector.File{{Name: "b.png", MediaType: "image/png", Data: clear.Bytes()}}}); err != nil {
		t.Fatal(err)
	}
	if m, err := png.Decode(bytes.NewReader(uploaded)); err != nil || color.NRGBAModel.Convert(m.At(1, 1)) != (color.NRGBA{255, 255, 255, 255}) {
		t.Errorf("a clear background leaves as %v, %v", m, err)
	}
	_, err = c.Send(ctx, connector.Outgoing{ConversationID: "user:2", Files: []connector.File{{Name: "v.ogg", MediaType: "audio/ogg", Data: []byte("x"), Voice: true, Duration: 3 * time.Second}}})
	if d, ok := sent.(*tg.InputMediaUploadedDocument); !ok || err != nil || len(d.Attributes) != 2 {
		t.Errorf("a voice message is %#v, %v", sent, err)
	}

	large := &tg.PeerChannel{ChannelID: office}
	message = at(&tg.Message{Media: photoMedia()}, 9, large, bob)
	e, ok := c.received(ctx, message)
	if !ok || len(e.Files) != 1 || e.Files[0].Size != 30 || e.Files[0].Name != "photo-9.jpg" {
		t.Fatalf("a photo = %+v, %v", e, ok)
	}
	if data, err := c.Download(ctx, e.Files[0].Remote); err != nil || string(data) != "picture" {
		t.Errorf("download = %q, %v", data, err)
	}
	for _, media := range []tg.MessageMediaClass{&tg.MessageMediaPhoto{}, &tg.MessageMediaDocument{}, &tg.MessageMediaEmpty{}} {
		message = at(&tg.Message{Media: media}, 9, large, bob)
		if _, ok := fileOf(message); ok {
			t.Errorf("%T is a file", media)
		}
		if _, err := c.Download(ctx, e.Files[0].Remote); err == nil {
			t.Errorf("download of %T works", media)
		}
	}
	for _, place := range []string{"[", `{"Conversation":"channel:1"}`, `{"Conversation":"channel:x"}`} {
		if _, err := c.Download(ctx, place); err == nil {
			t.Errorf("download of %s works", place)
		}
	}
}

// Telegram refuses a request. The user must see it, and nothing can look sent.
func TestRefusedRequests(t *testing.T) {
	refused := tgerr.New(400, "TEST")
	c := known(func(bin.Encoder) (bin.Encoder, error) { return nil, refused })
	message := connector.Outgoing{ConversationID: "user:2", Body: "x"}
	file := connector.Outgoing{ConversationID: "user:2", Files: []connector.File{{Name: "a", Data: []byte("x")}}}
	calls := func(c *Connector) map[string]func(context.Context) error {
		return map[string]func(context.Context) error{
			"send": func(ctx context.Context) error { _, err := c.Send(ctx, message); return err },
			"file": func(ctx context.Context) error { _, err := c.Send(ctx, file); return err },
			"react": func(ctx context.Context) error {
				return c.React(ctx, connector.Reaction{ConversationID: "user:2", ExternalID: "1", Emoji: "x"})
			},
			"edit": func(ctx context.Context) error {
				return c.Edit(ctx, connector.Edit{ConversationID: "user:2", ExternalID: "1", Body: "x"})
			},
			"delete":        func(ctx context.Context) error { return c.Delete(ctx, "user:2", "1") },
			"delete in one": func(ctx context.Context) error { return c.Delete(ctx, "channel:88", "1") },
			"group":         func(ctx context.Context) error { _, err := c.CreateGroup(ctx, "x", []string{"2"}); return err },
			"rename": func(ctx context.Context) error {
				return c.ChangeGroup(ctx, connector.GroupChange{ConversationID: "chat:77", Rename: "x"})
			},
			"read":     func(ctx context.Context) error { return c.MarkRead(ctx, "user:2", "1") },
			"read all": func(ctx context.Context) error { return c.MarkRead(ctx, "channel:88", "1") },
			"typing":   func(ctx context.Context) error { return c.Typing(ctx, "user:2") },
			"download": func(ctx context.Context) error {
				_, err := c.Download(ctx, `{"Conversation":"user:2","Message":1}`)
				return err
			},
			"photo": func(ctx context.Context) error {
				_, err := c.Download(ctx, `{"Conversation":"channel:88","Message":1}`)
				return err
			},
		}
	}
	for name, call := range calls(c) {
		if err := call(t.Context()); !tgerr.Is(err, "TEST") {
			t.Errorf("%s = %v", name, err)
		}
	}
	away := newConnector(nil) // Without a connection.
	short, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	for name, call := range calls(away) {
		if err := call(short); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s without a connection = %v", name, err)
		}
	}
	for _, err := range []error{c.PlaceCall(short, "", ""), c.AnswerCall(short, ""), c.EndCall(short, "")} {
		if !errors.Is(err, connector.ErrUnsupported) {
			t.Errorf("a call = %v", err)
		}
	}
}

func TestWrongAddresses(t *testing.T) {
	c := known(nil)
	ctx := t.Context()
	for _, id := range []string{"user:x", "user:500", "channel:500", "other:1"} {
		_, send := c.Send(ctx, connector.Outgoing{ConversationID: id, Body: "x"})
		for name, err := range map[string]error{
			"send": send, "react": c.React(ctx, connector.Reaction{ConversationID: id, ExternalID: "1"}),
			"read": c.MarkRead(ctx, id, "1"), "typing": c.Typing(ctx, id),
			"edit": c.Edit(ctx, connector.Edit{ConversationID: id, ExternalID: "1"}), "delete": c.Delete(ctx, id, "1"),
		} {
			if err == nil {
				t.Errorf("%s to %s works", name, id)
			}
		}
	}
	_, reply := c.Send(ctx, connector.Outgoing{ConversationID: "user:2", Body: "x", ReplyTo: "x"})
	_, files := c.Send(ctx, connector.Outgoing{ConversationID: "user:2", Files: make([]connector.File, 2)})
	_, direct := c.OpenDirect(ctx, "alice")
	_, group := c.CreateGroup(ctx, "x", []string{"500"})
	for name, err := range map[string]error{
		"answer": reply, "two files": files, "direct": direct, "group": group,
		"react": c.React(ctx, connector.Reaction{ConversationID: "user:2", ExternalID: "x"}), "read": c.MarkRead(ctx, "user:2", "x"),
	} {
		if err == nil {
			t.Errorf("%s works", name)
		}
	}
	if id := conversationID(nil); id != "" {
		t.Errorf("no place = %q", id)
	}
	same := known(func(bin.Encoder) (bin.Encoder, error) { return nil, tgerr.New(400, "MESSAGE_NOT_MODIFIED") })
	if err := same.Edit(ctx, connector.Edit{ConversationID: "user:2", ExternalID: "1", Body: "x"}); err != nil {
		t.Errorf("the same text = %v", err)
	}
	if err := c.MarkRead(ctx, "chat:77", "1"); err != nil {
		t.Errorf("a small group = %v", err)
	}
}

func TestSpecialAnswers(t *testing.T) {
	var answer bin.Encoder
	var problem error
	c := known(func(bin.Encoder) (bin.Encoder, error) { return answer, problem })
	ctx := t.Context()
	problem = tgerr.New(400, "REACTION_INVALID")
	if err := c.React(ctx, connector.Reaction{ConversationID: "user:2", ExternalID: "1", Emoji: "x"}); err == nil || !strings.Contains(err.Error(), "does not have this reaction") {
		t.Errorf("reaction = %v", err)
	}
	problem = nil
	for _, x := range []*tg.MessagesInvitedUsers{
		{Updates: &tg.Updates{}, MissingInvitees: []tg.MissingInvitee{{UserID: 2}}},
		{Updates: &tg.Updates{}},
	} {
		answer = x
		if _, err := c.CreateGroup(ctx, "x", []string{"2"}); err == nil {
			t.Errorf("%v is a group", x)
		}
	}
	answer = &tg.MessagesAffectedMessages{}
	if err := c.MarkRead(ctx, "user:2", "1"); err != nil {
		t.Error(err)
	}
	if out, err := polite(ctx, func() (int, error) { return 0, tgerr.New(420, "FLOOD_WAIT_9999") }); err == nil {
		t.Errorf("a very long wait = %d", out)
	}
	short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if _, err := polite(short, func() (int, error) { return 0, tgerr.New(420, "FLOOD_WAIT_5") }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a wait after the end = %v", err)
	}
	for code, want := range map[error]string{
		tgerr.New(420, "FLOOD_WAIT_7"):          "wait 7s",
		tgerr.New(401, "AUTH_KEY_UNREGISTERED"): "closed this session",
	} {
		if err := explain(code); !errors.Is(err, connector.ErrLogin) || !strings.Contains(err.Error(), want) {
			t.Errorf("%v = %v", code, err)
		}
	}
}

// TestUpdates gives each update to the connector, as the library does.
func TestUpdates(t *testing.T) {
	c := known(nil)
	ctx := t.Context()
	var got []connector.Event
	var problem error
	d := tg.NewUpdateDispatcher()
	c.listen(d, func(_ context.Context, e connector.Event) error { got = append(got, e); return problem })
	give := func(u tg.UpdateClass) error {
		return d.Handle(ctx, &tg.Updates{Updates: []tg.UpdateClass{u}, Users: users(), Chats: channels()})
	}
	small, large, person := &tg.PeerChat{ChatID: climbing}, &tg.PeerChannel{ChannelID: office}, &tg.PeerUser{UserID: alice}
	text := func(id int, p tg.PeerClass) *tg.Message {
		return at(&tg.Message{Message: "x", EditDate: 5}, id, p, alice)
	}
	quiet := text(1, small)
	quiet.EditHide = true
	reactions := tg.MessageReactions{}
	reactions.SetRecentReactions([]tg.MessagePeerReaction{
		{PeerID: person, Reaction: &tg.ReactionEmoji{Emoticon: "👍"}},
		{PeerID: &tg.PeerUser{UserID: me}, Reaction: &tg.ReactionEmoji{Emoticon: "🎉"}},
		{PeerID: person, Reaction: &tg.ReactionPaid{}},
	})
	typing := &tg.SendMessageTypingAction{}
	steps := []struct {
		update tg.UpdateClass
		events int
	}{
		{&tg.UpdateNewMessage{Message: text(1, small)}, 1},
		{&tg.UpdateNewChannelMessage{Message: text(2, large)}, 1},
		{&tg.UpdateNewMessage{Message: text(3, &tg.PeerChat{ChatID: 1})}, 0},
		{&tg.UpdateNewMessage{Message: &tg.MessageEmpty{ID: 4}}, 0},
		{&tg.UpdateNewMessage{Message: &tg.MessageService{ID: 5, PeerID: small, Action: &tg.MessageActionChatEditTitle{Title: "x"}}}, 0},
		{&tg.UpdateNewMessage{Message: &tg.MessageService{ID: 6, PeerID: small, Action: &tg.MessageActionChatEditPhoto{}}}, 1},
		{&tg.UpdateNewChannelMessage{Message: &tg.MessageService{ID: 7, PeerID: large, Action: &tg.MessageActionChatDeletePhoto{}}}, 1},
		{&tg.UpdateEditMessage{Message: text(1, small)}, 1},
		{&tg.UpdateEditMessage{Message: quiet}, 0},
		{&tg.UpdateEditChannelMessage{Message: text(2, large)}, 1},
		{&tg.UpdateReadHistoryInbox{Peer: small, MaxID: 1}, 1},
		{&tg.UpdateReadHistoryOutbox{Peer: small, MaxID: 1}, 1},
		{&tg.UpdateReadHistoryOutbox{Peer: person, MaxID: 1}, 0},
		{&tg.UpdateReadChannelInbox{ChannelID: office, MaxID: 2}, 1},
		{&tg.UpdateReadChannelOutbox{ChannelID: office, MaxID: 2}, 1},
		{&tg.UpdateChatUserTyping{ChatID: climbing, FromID: person, Action: typing}, 1},
		{&tg.UpdateChannelUserTyping{ChannelID: office, FromID: person, Action: typing}, 1},
		{&tg.UpdateChannelUserTyping{ChannelID: office, FromID: &tg.PeerChannel{ChannelID: 1}, Action: typing}, 0},
		{&tg.UpdateUserTyping{UserID: alice, Action: &tg.SendMessageCancelAction{}}, 0},
		{&tg.UpdateMessageReactions{Peer: small, MsgID: 1, Reactions: reactions}, 3},
		{&tg.UpdateMessageReactions{Peer: small, MsgID: 1}, 3},
		{&tg.UpdateDeleteChannelMessages{ChannelID: office, Messages: []int{2}}, 1},
		{&tg.UpdateDeleteMessages{Messages: []int{1, 900}}, 1},
	}
	for _, x := range steps {
		got = nil
		if err := give(x.update); err != nil || len(got) != x.events {
			t.Errorf("%T: %d events, want %d (%v)", x.update, len(got), x.events, err)
		}
	}
	// The hub refuses an event, so the library must know it.
	problem = connector.ErrLogin
	short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	ctx = short
	for _, x := range steps {
		if _, deletion := x.update.(*tg.UpdateDeleteMessages); x.events > 0 && !deletion {
			if m, ok := x.update.(*tg.UpdateMessageReactions); ok && len(m.Reactions.RecentReactions) == 0 {
				continue // Nobody has a reaction, because the hub never got one.
			}
			if err := give(x.update); err == nil {
				t.Errorf("%T hides the problem", x.update)
			}
		}
	}
}

// The start reads the last messages. Each problem ends it, so that the hub
// tries again.
func TestStartProblems(t *testing.T) {
	refused := tgerr.New(400, "TEST")
	dialogs := &tg.MessagesDialogs{Users: users(), Chats: channels(), Dialogs: []tg.DialogClass{
		&tg.DialogFolder{Peer: &tg.PeerUser{UserID: alice}}, &tg.Dialog{Peer: &tg.PeerChannel{ChannelID: news}}, &tg.Dialog{Peer: &tg.PeerChat{ChatID: climbing}, ReadOutboxMaxID: 2},
	}}
	mine := at(&tg.Message{Message: "x"}, 2, &tg.PeerChat{ChatID: climbing}, alice)
	list := tg.MessageReactions{}
	list.SetRecentReactions([]tg.MessagePeerReaction{{PeerID: &tg.PeerUser{UserID: alice}, Reaction: &tg.ReactionEmoji{Emoticon: "👍"}}})
	mine.SetReactions(list)
	old := at(&tg.Message{Message: "old"}, 1, &tg.PeerChat{ChatID: climbing}, alice)
	old.Date = 5
	normal := func(in bin.Encoder) bin.Encoder {
		switch in.(type) {
		case *tg.MessagesGetDialogsRequest:
			return dialogs
		case *tg.MessagesGetHistoryRequest:
			return &tg.MessagesMessages{Messages: []tg.MessageClass{mine, old}, Users: users(), Chats: channels()}
		}
		return nil
	}
	var slept []time.Duration // The waits of the last run.
	run := func(answer func(bin.Encoder) (bin.Encoder, error), stop int) (events []connector.Event, err error) {
		s := newServer()
		s.before = answer
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		end := errors.New("the end")
		c := newConnector(s.dial)
		c.sleep = func(_ context.Context, d time.Duration) { slept = append(slept, d) }
		slept = nil
		err = c.Run(ctx, func(_ context.Context, e connector.Event) error {
			if events = append(events, e); len(events) == stop {
				cancel()
				return end
			}
			return nil
		})
		return events, err
	}
	good := func(in bin.Encoder) (bin.Encoder, error) { return normal(in), nil }
	// Connected, the message, its reaction, their number, and the receipt.
	for stop := 1; stop <= 5; stop++ {
		events, err := run(good, stop)
		if err == nil || len(events) != stop {
			t.Errorf("stop at %d: %d events, %v", stop, len(events), err)
		}
	}
	for name, is := range map[string]func(bin.Encoder) bool{
		"me":       func(in bin.Encoder) bool { _, ok := in.(*tg.UsersGetUsersRequest); return ok },
		"contacts": func(in bin.Encoder) bool { _, ok := in.(*tg.ContactsGetContactsRequest); return ok },
		"dialogs":  func(in bin.Encoder) bool { _, ok := in.(*tg.MessagesGetDialogsRequest); return ok },
		"history":  func(in bin.Encoder) bool { _, ok := in.(*tg.MessagesGetHistoryRequest); return ok },
	} {
		if _, err := run(func(in bin.Encoder) (bin.Encoder, error) {
			if is(in) {
				return nil, refused
			}
			return normal(in), nil
		}, 0); !tgerr.Is(err, "TEST") {
			t.Errorf("%s = %v", name, err)
		}
	}
	// Telegram asks to wait. The session is good, so the hub must try again:
	// this is not a problem of the login. The hub starts again after one
	// second when the account was connected, so Run itself obeys the wait, one
	// time, before it returns.
	for name, is := range map[string]func(bin.Encoder) bool{
		"me":      func(in bin.Encoder) bool { _, ok := in.(*tg.UsersGetUsersRequest); return ok },
		"history": func(in bin.Encoder) bool { _, ok := in.(*tg.MessagesGetHistoryRequest); return ok },
	} {
		_, err := run(func(in bin.Encoder) (bin.Encoder, error) {
			if is(in) {
				return nil, tgerr.New(420, "FLOOD_WAIT_600")
			}
			return normal(in), nil
		}, 0)
		if err == nil || errors.Is(err, connector.ErrLogin) || !strings.Contains(err.Error(), "wait 10m0s") {
			t.Errorf("a wait at %s = %v, want an error that is not of the login", name, err)
		}
		if len(slept) != 1 || slept[0] < 10*time.Minute {
			t.Errorf("a wait at %s: Run waited %v before the return, want 10 minutes or more", name, slept)
		}
	}
	// The hub stops while Run waits.
	gone, cancel := context.WithCancel(t.Context())
	s := newServer()
	s.before = func(in bin.Encoder) (bin.Encoder, error) {
		if _, ok := in.(*tg.MessagesGetHistoryRequest); ok {
			return nil, tgerr.New(420, "FLOOD_WAIT_600")
		}
		return normal(in), nil
	}
	c := newConnector(s.dial)
	c.sleep = func(ctx context.Context, _ time.Duration) {
		cancel()
		sleep(ctx, time.Minute)
	}
	if err := c.Run(gone, func(context.Context, connector.Event) error { return nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("a stop in the wait = %v", err)
	}
	began := time.Now()
	if sleep(t.Context(), time.Millisecond); time.Since(began) < time.Millisecond {
		t.Error("sleep did not wait")
	}
	if _, err := run(func(in bin.Encoder) (bin.Encoder, error) {
		if _, ok := in.(*tg.UsersGetUsersRequest); ok {
			return &tg.UserClassVector{}, nil
		}
		return normal(in), nil
	}, 0); err == nil {
		t.Error("an account without a person works")
	}
}

func TestPhoto(t *testing.T) {
	var place *tg.InputPeerPhotoFileLocation
	c := known(func(in bin.Encoder) (bin.Encoder, error) {
		if r, ok := in.(*tg.UploadGetFileRequest); ok {
			place, _ = r.Location.(*tg.InputPeerPhotoFileLocation)
			return &tg.UploadFile{Type: &tg.StorageFileJpeg{}, Bytes: []byte("picture")[min(7, int(r.Offset)):]}, nil
		}
		return nil, nil
	})
	c.users[alice].Photo = &tg.UserProfilePhoto{PhotoID: 41}
	c.chats[climbing].Photo = &tg.ChatPhoto{PhotoID: 42}
	c.channels[office].Photo = &tg.ChatPhoto{PhotoID: 43}
	for want, r := range map[string]connector.PhotoRequest{
		"41": {Address: strconv.Itoa(alice)}, "42": {ConversationID: "chat:77"}, "43": {ConversationID: "channel:88"},
		"": {Address: strconv.Itoa(bob)},
	} {
		place = nil
		p, err := c.Photo(t.Context(), r)
		if err != nil || p.Version != want || (len(p.Data) > 0) != (want != "") {
			t.Errorf("%+v: %+v, %v", r, p, err)
		}
		if want != "" && (place == nil || !place.Big || strconv.FormatInt(place.PhotoID, 10) != want) {
			t.Errorf("%+v: place = %+v", r, place)
		}
		r.Version = want
		if p, err := c.Photo(t.Context(), r); err != nil || p.Version != want || p.Data != nil {
			t.Errorf("%+v again: %+v, %v", r, p, err)
		}
	}
	if _, err := c.Photo(t.Context(), connector.PhotoRequest{ConversationID: "chat:1"}); err == nil {
		t.Error("no error for a group that is not known")
	}
	if _, err := c.Photo(t.Context(), connector.PhotoRequest{Address: "12345"}); err == nil {
		t.Error("no error for a person that is not known")
	}
	c.api = nil
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer stop()
	if _, err := c.Photo(ctx, connector.PhotoRequest{Address: strconv.Itoa(alice)}); err == nil {
		t.Error("no error without a connection")
	}
}

// A channel counts its messages apart. The deletion of a message of another
// chat with the same number must not remove the message of the channel.
func TestDeletionWithTheNumberOfAChannelMessage(t *testing.T) {
	c := known(nil)
	var got []connector.Event
	d := tg.NewUpdateDispatcher()
	c.listen(d, func(_ context.Context, e connector.Event) error { got = append(got, e); return nil })
	give := func(u tg.UpdateClass) {
		t.Helper()
		if err := d.Handle(t.Context(), &tg.Updates{Updates: []tg.UpdateClass{u}, Users: users(), Chats: channels()}); err != nil {
			t.Fatal(err)
		}
	}
	person, large := &tg.PeerUser{UserID: alice}, &tg.PeerChannel{ChannelID: office}
	give(&tg.UpdateNewMessage{Message: at(&tg.Message{Message: "private"}, 7, person, alice)})
	give(&tg.UpdateNewChannelMessage{Message: at(&tg.Message{Message: "office"}, 7, large, alice)})
	give(&tg.UpdateNewChannelMessage{Message: at(&tg.Message{Message: "office"}, 8, large, alice)})
	got = nil
	// Number 8 is a private message that Tutti never read.
	give(&tg.UpdateDeleteMessages{Messages: []int{7, 8}})
	if len(got) != 1 {
		t.Fatalf("events = %+v, want one deletion", got)
	}
	if e, ok := got[0].(connector.MessageDeleted); !ok || e.ConversationID != "user:2" || e.ExternalID != "7" {
		t.Errorf("deletion = %+v, want the private message", got[0])
	}
	got = nil
	give(&tg.UpdateDeleteChannelMessages{ChannelID: office, Messages: []int{7}})
	if e, ok := got[0].(connector.MessageDeleted); !ok || len(got) != 1 || e.ConversationID != "channel:88" {
		t.Errorf("deletion in the channel = %+v", got)
	}
	// A receipt of the channel still finds the message.
	got = nil
	give(&tg.UpdateReadChannelOutbox{ChannelID: office, MaxID: 8})
	if e, ok := got[0].(connector.MessagesRead); !ok || e.ExternalID != "8" {
		t.Errorf("receipt = %+v", got)
	}
}

func TestChangeGroup(t *testing.T) {
	var asked []string
	var answer bin.Encoder
	var problem error
	c := known(func(in bin.Encoder) (bin.Encoder, error) {
		switch r := in.(type) {
		case *tg.MessagesEditChatTitleRequest:
			asked = append(asked, fmt.Sprint("name ", r.ChatID, " ", r.Title))
		case *tg.MessagesAddChatUserRequest:
			asked = append(asked, fmt.Sprint("add ", r.ChatID, " ", r.UserID.(*tg.InputUser).UserID))
			return cmp.Or[bin.Encoder](answer, &tg.MessagesInvitedUsers{Updates: &tg.Updates{}}), problem
		case *tg.MessagesDeleteChatUserRequest:
			_, self := r.UserID.(*tg.InputUserSelf)
			asked = append(asked, fmt.Sprint("remove ", r.ChatID, " ", self))
		case *tg.ChannelsEditTitleRequest:
			asked = append(asked, "large name "+r.Title)
		case *tg.ChannelsInviteToChannelRequest:
			asked = append(asked, "large add")
			return &tg.MessagesInvitedUsers{Updates: &tg.Updates{}}, problem
		case *tg.ChannelsEditBannedRequest:
			asked = append(asked, fmt.Sprint("large remove ", r.BannedRights.ViewMessages))
		case *tg.ChannelsLeaveChannelRequest:
			asked = append(asked, "large leave")
		}
		return &tg.Updates{}, problem
	})
	change := func(id string, g connector.GroupChange) error {
		g.ConversationID = id
		return c.ChangeGroup(t.Context(), g)
	}
	for _, id := range []string{"chat:77", "channel:88"} {
		for _, g := range []connector.GroupChange{{Rename: "Trip"}, {Add: "2"}, {Remove: "2"}, {Leave: true}} {
			if err := change(id, g); err != nil {
				t.Errorf("%s %+v = %v", id, g, err)
			}
		}
	}
	want := "name 77 Trip|add 77 2|remove 77 false|remove 77 true|large name Trip|large add|large remove true|large remove false|large leave"
	if got := strings.Join(asked, "|"); got != want {
		t.Errorf("requests = %q", got)
	}
	answer = &tg.MessagesInvitedUsers{Updates: &tg.Updates{}, MissingInvitees: []tg.MissingInvitee{{UserID: 2}}}
	if err := change("chat:77", connector.GroupChange{Add: "2"}); err == nil || !strings.Contains(err.Error(), "does not permit") {
		t.Errorf("a person who refuses = %v", err)
	}
	problem = tgerr.New(400, "CHAT_ADMIN_REQUIRED")
	for id, g := range map[string]connector.GroupChange{"chat:77": {Rename: "x"}, "user:2": {Rename: "x"}, "channel:500": {Leave: true}, "chat:1": {Add: "500"}} {
		if err := change(id, g); err == nil {
			t.Errorf("%s works", id)
		}
	}
}
