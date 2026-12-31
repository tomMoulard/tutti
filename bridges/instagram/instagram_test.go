package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.mau.fi/mautrix-meta/pkg/instameow"
	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
	"go.mau.fi/mautrix-meta/pkg/messagix/graphql"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/util/jsontime"

	"github.com/tomMoulard/tutti/bridges/internal/meta"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
)

func TestMain(m *testing.M) {
	readWait = time.Millisecond
	// A closed port, so that no test speaks to Instagram.
	_ = os.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	os.Exit(m.Run())
}

const (
	me    = 1
	alice = 20
	group = 300
)

// fakeSite is an Instagram that shows each message that it gets.
type fakeSite struct {
	handle  handler
	mu      sync.Mutex
	n       int
	threads map[string]*slidetypes.ThreadInfo
	next    *slidetypes.MailboxPage
	files   map[string][]byte
	calls   []string
	lost    bool // Instagram accepts a request, but gives no ID.
	owner   int64
	link    error // The problem of the connection.
	err     error
}

func at(age time.Duration) jsontime.UnixMilliString {
	return jsontime.UnixMilliString{Time: time.Now().Add(-age)}
}

func user(id int64, name string) *slidetypes.User {
	return &slidetypes.User{InteropMessagingUserFBID: id, ID: fmt.Sprint("web", id), Username: strings.ToLower(name), FullName: name}
}

func direct() *slidetypes.ThreadInfo {
	return &slidetypes.ThreadInfo{ID: "short", ThreadID: "long", ThreadKey: alice, Viewer: user(me, "Me"), Users: []*slidetypes.User{user(alice, "Alice")}, LastActivityTimestampMS: at(0)}
}

func message(id string, from int64, body string) *slidetypes.Message {
	return &slidetypes.Message{ID: id, SenderFBID: from, ThreadFBID: "short", TimestampMS: at(0), Content: slidetypes.MessageContentWrapper{Content: &slidetypes.MessageContentText{TextBody: body}}}
}

func start(change func(*fakeSite)) (*instagram, *fakeSite) {
	s := &fakeSite{threads: map[string]*slidetypes.ThreadInfo{"short": direct()}, files: map[string][]byte{}, owner: me}
	if change != nil {
		change(s)
	}
	return newConnector(me, func(h handler) site { s.handle = h; return s }), s
}

// ready returns a connector that has the chats, without a connection.
func ready(change func(*fakeSite)) (*instagram, *fakeSite) {
	g, s := start(change)
	g.keepAll(s.page())
	close(g.ready)
	return g, s
}

func (s *fakeSite) called(format string, args ...any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, fmt.Sprintf(format, args...))
	return s.err
}

func (s *fakeSite) page() threadPage {
	var p threadPage
	for _, t := range s.threads {
		p.Edges = append(p.Edges, slidetypes.Node[slidetypes.WrappedThreadInfo]{Node: slidetypes.WrappedThreadInfo{AsIGDirectThread: t}})
	}
	p.PageInfo.HasNextPage = s.next != nil
	return p
}

func (s *fakeSite) LoadIndex(context.Context) (*types.PolarisViewer, *slidetypes.Mailbox, error) {
	v := &types.PolarisViewer{}
	v.Data.Username = "ada"
	return v, &slidetypes.Mailbox{ThreadsByFolder: s.page()}, s.err
}

func (s *fakeSite) GetOwnFBID() int64 { return s.owner }

func (s *fakeSite) Connect(ctx context.Context) {
	if s.link != nil {
		_ = s.handle(ctx, &slidetypes.Disconnected{Error: s.link, FailureCount: 1})
		return
	}
	_ = s.handle(ctx, &slidetypes.Connected{})
	_ = s.handle(ctx, &slidetypes.Disconnected{Error: errors.New("a short problem"), FailureCount: 1})
	_ = s.handle(ctx, &slidetypes.Connected{})
	<-ctx.Done()
}
func (*fakeSite) Disconnect() {}

func (s *fakeSite) PaginateMailbox(context.Context, *slidetypes.PaginateMailboxRequest) (*slidetypes.PaginateMailboxResponse, error) {
	next := s.next
	s.next = nil
	return &slidetypes.PaginateMailboxResponse{Mailbox: next}, s.called("next page")
}

func (s *fakeSite) PaginateMessages(_ context.Context, r *slidetypes.PaginateMessagesRequest) (*slidetypes.PaginateMessagesResponse, error) {
	out := &slidetypes.PaginateMessagesResponse{}
	id := ""
	switch {
	case r.AfterCursor != nil:
		id = *r.AfterCursor
	case r.OlderThanMessageID != nil:
		id = *r.OlderThanMessageID
	}
	if t := s.threads[r.ThreadID]; t != nil {
		out.ThreadInfo.AsIGDirectThread = &slidetypes.MessagesOnlyThread{Messages: t.SlideMessages}
	}
	return out, s.called("older than %q", id)
}

func (s *fakeSite) GetThread(_ context.Context, r *slidetypes.GetThreadInfoRequest) (*slidetypes.ThreadInfoResponse, error) {
	return &slidetypes.ThreadInfoResponse{ThreadInfo: slidetypes.WrappedThreadInfo{AsIGDirectThread: s.threads[r.ThreadFBID]}}, s.called("thread %s", r.ThreadFBID)
}

func (s *fakeSite) FetchThreadID(_ context.Context, key int64) (*instameow.ThreadIGIDs, error) {
	if err := s.called("find %d", key); err != nil {
		return nil, err
	}
	if key == 404 {
		return nil, fmt.Errorf("x: %w", instameow.ErrThreadNotFound)
	}
	return &instameow.ThreadIGIDs{ShortID: fmt.Sprint(key), LongID: fmt.Sprint("long", key)}, nil
}

func (s *fakeSite) GetUserForNewDM(_ context.Context, id int64) (*slidetypes.UserInfoResponse, error) {
	if s.lost {
		return &slidetypes.UserInfoResponse{}, nil
	}
	return &slidetypes.UserInfoResponse{Data: &slidetypes.User{ID: fmt.Sprint("web", id)}}, s.err
}

func (s *fakeSite) emit(data slidetypes.DeltaEvent) {
	go func() { _ = s.handle(context.Background(), &slidetypes.Delta{ThreadIGID: "short", Data: data}) }()
}

func (s *fakeSite) sent(m *slidetypes.Message, clientID string, question *string) slidetypes.SentMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lost || s.err != nil {
		return slidetypes.SentMessage{}
	}
	s.n++
	m.ID, m.OfflineThreadingID = fmt.Sprint("mid", s.n), clientID
	if question != nil {
		m.RepliedToMessageID = *question
	}
	s.emit(&slidetypes.NewMessageEvent{Message: m})
	return slidetypes.SentMessage{ID: m.ID}
}

func (s *fakeSite) SendMessage(_ context.Context, r *slidetypes.SendTextRequest) (*slidetypes.SendTextResponse, error) {
	to := strings.Join(r.RecipientIGIDs, ",")
	if r.IGThreadIGID != nil {
		to = *r.IGThreadIGID
	}
	err := s.called("text to %s", to)
	m := message("", me, r.Text.Value)
	for _, x := range r.Mentions {
		m.Mentions = append(m.Mentions, &slidetypes.Mention{Offset: x.Offset, Length: x.Length, UserFBID: x.FBID, ProfileRangeType: slidetypes.ProfileRangeTypeProfile})
	}
	for _, x := range r.Commands {
		m.Mentions = append(m.Mentions, &slidetypes.Mention{Offset: x.Offset, Length: x.Length, UserFBID: x.UserOrThreadFBID, ProfileRangeType: slidetypes.ProfileRangeTypeThread})
	}
	return &slidetypes.SendTextResponse{Message: s.sent(m, r.OfflineThreadingID, r.ReplyToMessageID)}, err
}

func (s *fakeSite) SendMedia(_ context.Context, r *slidetypes.SendMediaRequest) (*slidetypes.SendMediaResponse, error) {
	err := s.called("media to %s", r.ThreadID)
	m := message("", me, "")
	m.Content.Content = &slidetypes.MessageContentImage{Attachments: []*slidetypes.Attachment{{AttachmentCDNURL: "https://x/" + r.AttachmentFBID + "/contract.png"}}}
	return &slidetypes.SendMediaResponse{Message: s.sent(m, r.OfflineThreadingID, r.ReplyToMessageID)}, err
}

func (s *fakeSite) SendReaction(_ context.Context, r *slidetypes.CreateReactionRequest) (*slidetypes.SendReactionResponse, error) {
	s.emit(&slidetypes.CreateReactionEvent{MessageID: r.Input.MessageID, Reaction: slidetypes.Reaction{Reaction: r.Input.Emoji, SenderFBID: me}})
	return nil, s.called("%s %s in %s", r.Input.ReactionStatus, r.Input.Emoji, r.Input.ThreadID)
}

func (s *fakeSite) EditMessage(_ context.Context, r *slidetypes.EditMessageRequest) (*slidetypes.EditMessageResponse, error) {
	e := &slidetypes.EditMessageEvent{MessageID: r.TargetMessageID, TextBody: r.Body.Value}
	e.SlideEditHistoryEntry.TimestampMS = at(0)
	s.emit(e)
	return nil, s.called("edit %s in %s", r.TargetMessageID, r.ThreadID)
}

func (s *fakeSite) UnsendMessage(_ context.Context, r *slidetypes.UnsendMessageRequest) (*slidetypes.UnsendMessageResponse, error) {
	s.emit(&slidetypes.DeleteMessageEvent{MessageID: r.MessageID})
	return nil, s.called("unsend %s in %s", r.MessageID, r.SendData.ThreadID)
}

func (s *fakeSite) MarkRead(_ context.Context, r *slidetypes.MarkReadRequest) (*slidetypes.MarkReadResponse, error) {
	return nil, s.called("read %s in %s", r.Data.MessageID, r.Metadata.IGThreadIGID)
}

func (s *fakeSite) SetTyping(_ context.Context, thread string, _ bool) error {
	return s.called("typing in %s", thread)
}

func (s *fakeSite) AcceptMessageRequest(_ context.Context, r *slidetypes.AcceptMessageRequestRequest) (*slidetypes.AcceptMessageRequestResponse, error) {
	return nil, s.called("accept %s", r.ThreadID)
}

func (s *fakeSite) CreateGroup(_ context.Context, r *slidetypes.CreateGroupRequest) (*slidetypes.CreateGroupResponse, error) {
	res := &slidetypes.CreateGroupResponse{}
	if !s.lost {
		res.Data.ID = strconv.Itoa(group)
	}
	return res, s.called("group with %s", strings.Join(r.RecipientFBIDs, ","))
}

func (s *fakeSite) EditGroupTitle(_ context.Context, thread, title string) error {
	_ = s.called("%s is %s", thread, title)
	return s.link
}

func (s *fakeSite) AddMembers(_ context.Context, r *slidetypes.AddMembersRequest) (*slidetypes.AddMembersResponse, error) {
	return nil, s.called("add %s to %s", strings.Join(r.UserIGIDs, ","), r.ThreadID)
}

func (s *fakeSite) RemoveMember(_ context.Context, r *slidetypes.RemoveMemberRequest) (*slidetypes.RemoveMemberResponse, error) {
	return nil, s.called("remove %s from %s", r.UserIGID, r.ThreadID)
}

func (s *fakeSite) LeaveGroup(_ context.Context, r *slidetypes.LeaveThreadRequest) (*slidetypes.LeaveThreadResponse, error) {
	return nil, s.called("leave %s", r.ThreadID)
}

func (s *fakeSite) Upload(_ context.Context, _ int64, f connector.File) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files["https://x/77/contract.png"] = f.Data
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

func TestContract(t *testing.T) {
	t.Parallel()
	g, s := start(func(s *fakeSite) { s.threads["short"].SystemFolder = "PENDING" })
	contracttest.Run(t, g, strconv.Itoa(alice))
	s.mu.Lock()
	defer s.mu.Unlock()
	// The bridge also reads the old messages at this time.
	calls := slices.DeleteFunc(slices.Clone(s.calls), func(c string) bool { return strings.HasPrefix(c, "thread ") })
	if all := strings.Join(calls, " | "); strings.Count(all, "accept short | text to short") != 1 || strings.Count(all, "accept") != 1 || !strings.Contains(all, "group with 20 | 300 is Contract") {
		t.Errorf("calls = %s", all)
	}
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
			line := fmt.Sprintf("%s to %s: %s %t", who(e.Sender), title, e.Body, e.Seen)
			if e.Mentioned {
				line += " mentioned"
			}
			out = append(out, line)
		case connector.MessageEdited:
			out = append(out, "edited "+e.Body)
		case connector.MessageDeleted:
			out = append(out, "deleted "+e.ExternalID)
		case connector.ReactionChanged:
			out = append(out, fmt.Sprint(who(e.From), " ", e.Emoji, " ", !e.Removed, " on ", e.ExternalID))
		case connector.MessagesRead:
			out = append(out, fmt.Sprint("read ", e.ExternalID, " by ", e.From.Name, " ", e.ByOwner))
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
	g, _ := ready(func(s *fakeSite) {
		s.threads["300"] = &slidetypes.ThreadInfo{ID: "300", ThreadKey: group, IsGroup: true, Users: []*slidetypes.User{user(alice, "Alice"), {InteropMessagingUserFBID: 21, Username: "bob"}}}
	})
	in := func(thread string, data slidetypes.DeltaEvent) *slidetypes.Delta {
		return &slidetypes.Delta{ThreadIGID: thread, Data: data}
	}
	received := func(m *slidetypes.Message, change func(*slidetypes.Message)) *slidetypes.NewMessageEvent {
		if change != nil {
			change(m)
		}
		return &slidetypes.NewMessageEvent{Message: m}
	}
	edited := &slidetypes.EditMessageEvent{MessageID: "a", TextBody: "hello"}
	like := slidetypes.Reaction{LogMessageID: "log", Reaction: "❤", SenderFBID: alice}
	newPeople := &slidetypes.ParticipantJoinEvent{}
	newPeople.Thread.AsIGDirectThread = &slidetypes.ParticipantsOnlyThread{Users: []*slidetypes.User{user(alice, "Alice")}}
	newPeople.Thread.AsIGDirectThread.ThreadTitle = "Trip"
	receipt := func(id int64, age time.Duration) *slidetypes.ReadReceiptEvent {
		return &slidetypes.ReadReceiptEvent{ReadReceipt: slidetypes.ReadReceipt{ParticipantFBID: id, WatermarkTimestampMS: at(age)}}
	}
	for i, tt := range []struct {
		event slidetypes.ClientEvent
		want  string
	}{
		{in("short", received(message("a", alice, "hi"), nil)), "Alice to Alice: hi false"},
		{in("", received(message("b", me, "yes"), nil)), "me to Alice: yes false"}, // The thread is only in the message.
		{in("short", &slidetypes.NewMessageEvent{}), ""},
		{in("short", received(message("", alice, "no ID"), nil)), ""},
		{in("none", received(message("c", alice, "x"), nil)), ""},
		{in("none", edited), ""},
		{in("short", edited), "edited hello"},
		{in("short", received(message("d", alice, "new"), func(m *slidetypes.Message) {
			m.SlideEditHistory = []slidetypes.MessageEditHistoryEntry{{TimestampMS: at(0)}}
			m.Reactions = []*slidetypes.Reaction{&like}
		})), "Alice to Alice: new false | edited new | Alice ❤️ true on d"},
		{in("short", &slidetypes.DeleteReactionEvent{MessageID: "d", Reaction: slidetypes.Reaction{LogMessageID: "log"}}), "Alice ❤️ false on d"},
		{in("short", &slidetypes.DeleteReactionEvent{MessageID: "d", Reaction: slidetypes.Reaction{SenderFBID: alice}}), "Alice ❤️ false on d"},
		{in("short", &slidetypes.DeleteReactionEvent{MessageID: "none"}), ""},
		{in("short", &slidetypes.CreateReactionEvent{MessageID: "a", Reaction: slidetypes.Reaction{Reaction: "👍", SenderFBID: me, ReactionTimestampMS: at(0)}}), "me 👍 true on a"},
		{in("short", &slidetypes.DeleteMessageEvent{MessageID: "a"}), "deleted a"},
		{in("short", receipt(alice, 0)), "read d by Alice false"},
		{in("short", receipt(me, 0)), "read d by Me true"},
		{in("short", receipt(alice, time.Hour)), ""},
		{in("short", &slidetypes.MarkReadEvent{ReadTimestampMS: at(0)}), "read d by Me true"},
		{in("short", &slidetypes.AdminMessageEvent{}), ""},
		{in("short", &slidetypes.AdminMessageEvent{Message: &slidetypes.Message{ID: "e", Content: slidetypes.MessageContentWrapper{Content: &slidetypes.MessageContentAdminText{}}}}), ""},
		{in("300", received(message("f", 21, "x"), func(m *slidetypes.Message) { m.Mentions = slidetypes.MentionList{{UserFBID: me}} })), "@bob to Instagram group of 2: x false mentioned"},
		{in("300", newPeople), ""},
		{in("300", received(message("g", 22, "x"), func(m *slidetypes.Message) {
			m.Sender = &slidetypes.MessageSender{UserDict: *user(22, "Carol")}
			m.RepliedToMessage = message("q", me, "")
		})), "Carol to Trip of 1: x false mentioned"},
		{in("300", &slidetypes.UpdateThreadNameEvent{ThreadName: "Paris"}), ""},
		{in("300", &slidetypes.UpdateThreadImageEvent{}), "new photo of 300"},
		{in("short", &slidetypes.UpdateThreadImageEvent{}), ""}, // A direct chat shows the photo of the person.
		{in("300", &slidetypes.ParticipantLeaveEvent{LeftParticipantFBID: alice}), ""},
		{in("300", received(message("h", 99, "x"), nil)), "Instagram user to Paris of 0: x false"},
		{&slidetypes.TypingNotification{ThreadID: "long", ActivityStatus: 1, SenderID: 5}, ""},
		{&slidetypes.TypingNotification{ThreadID: "long"}, ""},
		{in("short", &slidetypes.UpdateThreadFolderEvent{Folder: "SPAM"}), ""},
		{in("short", received(message("i", alice, "buy"), nil)), ""},
	} {
		got, err := g.translate(t.Context(), tt.event)
		if text(got) != tt.want || err != nil {
			t.Errorf("%d = %q, %v, want %q", i, text(got), err, tt.want)
		}
	}
	g.people[alice] = person{contact: g.people[alice].contact, web: "5"}
	if got, _ := g.translate(t.Context(), &slidetypes.TypingNotification{ThreadID: "long", ActivityStatus: 1, SenderID: 5}); text(got) != "Alice types in 20" {
		t.Errorf("typing = %q", text(got))
	}
	if _, err := g.translate(t.Context(), &slidetypes.Connected{}); err == nil {
		t.Error("an unknown event works")
	}
}

// A message of a new chat gives also the chat.
func TestNewChat(t *testing.T) {
	t.Parallel()
	g, s := ready(func(s *fakeSite) { s.threads = map[string]*slidetypes.ThreadInfo{} })
	s.threads["short"] = direct()
	event := &slidetypes.Delta{ThreadIGID: "short", Data: &slidetypes.NewMessageEvent{Message: message("a", alice, "hi")}}
	if got, err := g.translate(t.Context(), event); text(got) != "Alice to Alice: hi false" || err != nil {
		t.Errorf("new chat = %q, %v", text(got), err)
	}
	g, s = ready(func(s *fakeSite) { s.threads = map[string]*slidetypes.ThreadInfo{} })
	s.err = errors.New("problem")
	if _, err := g.translate(t.Context(), event); !errors.Is(err, s.err) {
		t.Errorf("a chat with a problem = %v", err)
	}
}

func TestContent(t *testing.T) {
	t.Parallel()
	picture := &slidetypes.Attachment{AttachmentCDNURL: "https://x/v/a.png?oe=1"}
	song := &slidetypes.MessageContentMusicSticker{AttributionLink: "https://x/song"}
	song.AudioTrack.DisplayArtist, song.AudioTrack.Title = "Ada", "Loops"
	post := &slidetypes.MessageContentXMA{XMATextBody: "look", XMA: &slidetypes.XMAContent{HeaderTitleText: "ada", TitleText: "look", TargetURL: "https://l.facebook.com/l.php?u=https%3A%2F%2Fexample.com%2Fa"}}
	for i, tt := range []struct {
		content slidetypes.MessageContent
		want    string
	}{
		{&slidetypes.MessageContentText{TextBody: "hi"}, "hi"},
		{&slidetypes.MessageContentImage{Attachments: []*slidetypes.Attachment{picture, {PreviewCDNURL: "https://x/small"}}}, "a.png image/png https://x/v/a.png?oe=1;picture.jpg image/jpeg https://x/small;"},
		{&slidetypes.MessageContentImage{Attachments: []*slidetypes.Attachment{{}}}, "[A file that is only on Instagram]"},
		{&slidetypes.MessageContentVideo{Videos: []*slidetypes.Attachment{{AttachmentCDNURL: "https://x/v"}}}, "video.mp4 video/mp4 https://x/v;"},
		{&slidetypes.MessageContentMultiMedia{Attachments: []*slidetypes.Attachment{picture, {AttachmentCDNURL: "https://x/b.mp4"}}}, "a.png image/png https://x/v/a.png?oe=1;b.mp4 video/mp4 https://x/b.mp4;"},
		{&slidetypes.MessageContentRavenImage{Attachment: picture, ViewMode: slidetypes.RavenViewModeKeepInChat}, "a.png image/png https://x/v/a.png?oe=1;"},
		{&slidetypes.MessageContentRavenImage{Attachment: picture}, "picture.jpg image/jpeg https://x/v/a.png?oe=1 once;"},
		{&slidetypes.MessageContentRavenImage{Attachment: &slidetypes.Attachment{PreviewCDNFallbackURL: "https://x/small"}, ViewMode: slidetypes.RavenViewModeViewTwice}, "picture.jpg image/jpeg https://x/small once;"},
		{&slidetypes.MessageContentRavenVideo{Attachment: &slidetypes.Attachment{AttachmentCDNFallbackURL: "https://x/v", PreviewCDNURL: "https://x/small"}}, "video.mp4 video/mp4 https://x/v once;"},
		{&slidetypes.MessageContentRavenVideo{Attachment: &slidetypes.Attachment{PreviewCDNURL: "https://x/small"}}, "video.mp4 video/mp4  once;"},
		{&slidetypes.MessageContentRavenVideo{}, "video.mp4 video/mp4  once;"},
		{&slidetypes.MessageContentRavenImage{ViewMode: slidetypes.RavenViewModeKeepInChat}, "[A file that is only on Instagram]"},
		{&slidetypes.MessageContentAudio{AudioAttachments: []*slidetypes.AudioAttachment{{AttachmentCDNURL: "https://x/s.mp4", PlayableDurationMS: 2000}}}, "s.mp4 audio/mp4 https://x/s.mp4 2s;"},
		{&slidetypes.MessageContentAudio{AudioAttachments: []*slidetypes.AudioAttachment{{}}}, "[A file that is only on Instagram]"},
		{&slidetypes.MessageContentAnimatedMedia{AnimatedMedia: []*slidetypes.AnimatedAttachment{{AttachmentWebpURL: "https://x/g"}, {AttachmentMP4URL: "https://x/g"}}}, "animation.webp image/webp https://x/g;animation.mp4 video/mp4 https://x/g;"},
		{&slidetypes.MessageContentSticker{PreviewURL: "https://x/k"}, "sticker.webp image/webp https://x/k;"},
		{song, "Ada: Loops\nhttps://x/song"},
		{post, "look\nada\nhttps://example.com/a"},
		{&slidetypes.MessageContentXMA{XMA: &slidetypes.XMAContent{TargetURL: "javascript:x"}}, onlyThere},
		{&slidetypes.MessageContentAIRichResponse{UnifiedResponse: "robot"}, "robot"},
		{&slidetypes.MessageContentAISearchResponse{MessageTextBody: "found"}, "found"},
		{nil, onlyThere},
	} {
		got, files := content(&slidetypes.Message{Content: slidetypes.MessageContentWrapper{Content: tt.content}}, false)
		for _, f := range files {
			got += fmt.Sprint(f.Name, " ", f.MediaType, " ", f.Remote)
			if f.Voice {
				got += fmt.Sprint(" ", f.Duration)
			}
			if f.Once {
				got += " once"
			}
			got += ";"
		}
		if got != tt.want {
			t.Errorf("%d = %q, want %q", i, got, tt.want)
		}
	}
	call := &slidetypes.Message{ContentType: "IG_VIDEO_CALL_XMAT", IGDSnippet: "Missed call", Content: slidetypes.MessageContentWrapper{Content: &slidetypes.MessageContentAdminText{}}}
	if got, _ := content(call, false); got != "Missed call" {
		t.Errorf("call = %q", got)
	}
	// The sender cannot open it, so it is a text.
	for _, own := range []slidetypes.MessageContent{&slidetypes.MessageContentRavenImage{Attachment: picture}, &slidetypes.MessageContentRavenVideo{}} {
		if got, files := content(&slidetypes.Message{Content: slidetypes.MessageContentWrapper{Content: own}}, true); got != ownOnce || len(files) != 0 {
			t.Errorf("own picture for one time = %q, %v", got, files)
		}
	}
	if f := meta.Describe("%", "a", "b"); f.Name != "a" {
		t.Errorf("file = %+v", f)
	}
}

func TestHistory(t *testing.T) {
	t.Parallel()
	g, s := start(func(s *fakeSite) {
		c := direct()
		c.SlideReadReceipts = []slidetypes.ReadReceipt{{ParticipantFBID: me, WatermarkTimestampMS: at(time.Hour)}, {ParticipantFBID: alice, WatermarkTimestampMS: at(time.Hour)}}
		c.SlideMessages = &slidetypes.SlideMessages{}
		for i, age := range []time.Duration{time.Minute, 2 * time.Hour, 60 * 24 * time.Hour} {
			m := message(fmt.Sprint(i), alice, fmt.Sprint(i))
			m.TimestampMS = at(age)
			c.SlideMessages.Edges = append(c.SlideMessages.Edges, slidetypes.Node[*slidetypes.Message]{Node: m})
		}
		s.threads["short"] = c
		old := direct()
		old.ID, old.ThreadKey, old.LastActivityTimestampMS = "old", 9, at(60*24*time.Hour)
		s.next = &slidetypes.MailboxPage{ThreadsByFolder: s.page()}
		s.threads["old"] = old
	})
	saved := 0
	g.save = func() error {
		if saved++; saved == 2 {
			return errors.New("no disk")
		}
		return nil
	}
	var got []connector.Event
	err := g.Run(t.Context(), func(_ context.Context, e connector.Event) error {
		if _, first := e.(connector.Connected); !first {
			got = append(got, e)
		}
		return nil
	})
	one := "Alice to Alice: 1 true | Alice to Alice: 0 false | read 1 by Alice false"
	if text(got) != one+" | "+one || err == nil || err.Error() != "no disk" || strings.Contains(strings.Join(s.calls, " "), "old") {
		t.Errorf("history = %q, %v, calls %v", text(got), err, s.calls)
	}
}

func TestConnectionProblems(t *testing.T) {
	t.Parallel()
	problem := errors.New("problem")
	run := func(change func(*fakeSite), event slidetypes.ClientEvent) error {
		g, s := start(change)
		return g.Run(t.Context(), func(ctx context.Context, _ connector.Event) error {
			go func() { _ = s.handle(ctx, event) }()
			return nil
		})
	}
	for i, tt := range []struct {
		change func(*fakeSite)
		event  slidetypes.ClientEvent
		login  bool
		want   string
	}{
		{func(s *fakeSite) { s.link = problem }, nil, false, "no connection to Instagram: problem"},
		{func(s *fakeSite) { s.err = problem }, nil, false, "problem"},
		{func(s *fakeSite) { s.err = httpclient.ErrChallengeRequired }, nil, true, "has a question for you"},
		{nil, &slidetypes.Disconnected{Error: problem, FailureCount: 5}, false, "no connection to Instagram"},
		{nil, &slidetypes.Disconnected{Error: dgw.ErrUnauthorized}, false, "no connection to Instagram"},
		{nil, &slidetypes.Disconnected{Error: websocket.CloseError{Code: dgw.CloseStatusUnauthorized}}, false, "no connection to Instagram"},
		{nil, &slidetypes.ResnapshotRequired{}, false, "reads the chats again"},
		{nil, &slidetypes.AuthError{Error: httpclient.ErrTokenInvalidatedRedirect}, true, "closed the session"},
		{nil, &slidetypes.AuthError{Error: httpclient.ErrAccountSuspended}, true, "suspended this account"},
	} {
		if err := run(tt.change, tt.event); err == nil || !strings.Contains(err.Error(), tt.want) || errors.Is(err, connector.ErrLogin) != tt.login {
			t.Errorf("%d = %v, want %q", i, err, tt.want)
		}
	}

	g, s := start(nil)
	g.queue = make(chan slidetypes.ClientEvent)
	var why error
	g.stop = func(err error) { why = err }
	_ = s.handle(t.Context(), &slidetypes.Delta{})
	if why == nil || !strings.Contains(why.Error(), "too many events") {
		t.Errorf("a full queue = %v", why)
	}
}

func TestSend(t *testing.T) {
	t.Parallel()
	g, s := ready(nil)
	picture := []connector.File{{Name: "a.png", MediaType: "image/png"}}
	for i, tt := range []struct {
		m    connector.Outgoing
		want string
	}{
		{connector.Outgoing{ConversationID: "x"}, "not from Instagram"},
		{connector.Outgoing{ConversationID: "20", Files: picture, Body: "x"}, "has one file or one text"},
		{connector.Outgoing{ConversationID: "20", Files: []connector.File{{MediaType: "audio/webm;codecs=opus"}}}, "this type of file (audio/webm)"},
		{connector.Outgoing{ConversationID: "20", Files: []connector.File{{MediaType: "image/png", Data: make([]byte, maxUpload+1)}}}, "25 MB"},
		{connector.Outgoing{ConversationID: "20", Body: strings.Repeat("é", maxText+1)}, "1000 characters"},
		{connector.Outgoing{ConversationID: "404", Files: picture}, "send a text first"},
	} {
		if _, err := g.Send(t.Context(), tt.m); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%d = %v, want %q", i, err, tt.want)
		}
	}
	if err := g.Typing(t.Context(), "404"); err != nil {
		t.Error(err)
	}
	if err := g.MarkRead(t.Context(), "404", "a"); err == nil {
		t.Error("a chat that does not exist is read")
	}
	s.calls = nil
	for range 2 {
		if id, err := g.OpenDirect(t.Context(), "404"); id != "404" || err != nil {
			t.Errorf("new chat = %q, %v", id, err)
		}
	}
	if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "404", Body: "hi"}); err != nil {
		t.Error(err)
	}
	if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "55", Body: "hi"}); err != nil {
		t.Error(err)
	}
	if err := g.React(t.Context(), connector.Reaction{ConversationID: "55", ExternalID: "a", Emoji: "❤️", Remove: true}); err != nil {
		t.Error(err)
	}
	if got := strings.Join(s.calls, " | "); got != "find 404 | find 404 | find 404 | text to web404 | find 55 | text to 55 | "+string(slidetypes.ReactionStatusDeleted)+" ❤ in 55" {
		t.Errorf("calls = %s", got)
	}

	s.lost = true
	if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "20"}); !errors.Is(err, meta.ErrLost) {
		t.Errorf("no ID = %v", err)
	}
	if _, err := g.CreateGroup(t.Context(), "", []string{"20"}); err == nil {
		t.Error("a group without an ID works")
	}
	if _, err := g.OpenDirect(t.Context(), "404"); err != nil { // Tutti knows this person.
		t.Error(err)
	}
	delete(g.people, 404)
	if _, err := g.OpenDirect(t.Context(), "404"); err == nil {
		t.Error("an unknown person works")
	}
	if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "404", Body: "hi"}); err == nil {
		t.Error("a message to an unknown person works")
	}
	s.lost = false
	s.link = errors.New("no title")
	if id, err := g.CreateGroup(t.Context(), "Trip", []string{"20"}); id != "300" || err != nil {
		t.Errorf("a group without a title = %q, %v", id, err)
	}
	if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "20", Files: picture}); !errors.Is(err, s.link) {
		t.Errorf("upload = %v", err)
	}
	s.link = nil
}

func TestSendProblems(t *testing.T) {
	t.Parallel()
	for i, tt := range []struct {
		err  error
		lost bool
	}{
		{httpclient.ErrRequestFailed, true},
		{errors.New("strange"), true},
		{httpclient.ErrRateLimited, false},
		{&types.ErrorResponse{ErrorCode: 7}, false},
	} {
		g, s := ready(nil)
		s.err = tt.err
		for _, files := range [][]connector.File{nil, {{MediaType: "image/png"}}} {
			if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "20", Files: files}); err == nil || errors.Is(err, meta.ErrLost) != tt.lost {
				t.Errorf("%d = %v", i, err)
			}
		}
	}
	g, s := ready(func(s *fakeSite) { s.threads["short"].SystemFolder = "PENDING" })
	s.err = errors.New("problem")
	for name, err := range map[string]error{
		"request": second(g.Send(t.Context(), connector.Outgoing{ConversationID: "20"})), "find": second(g.Send(t.Context(), connector.Outgoing{ConversationID: "55"})),
		"open": second(g.OpenDirect(t.Context(), "55")), "react": g.React(t.Context(), connector.Reaction{ConversationID: "55"}), "group": second(g.CreateGroup(t.Context(), "", nil)),
		"person": second(g.profile(t.Context(), 55)), "edit": g.Edit(t.Context(), connector.Edit{ConversationID: "55"}), "delete": g.Delete(t.Context(), "55", "m"),
	} {
		if !errors.Is(err, s.err) {
			t.Errorf("%s = %v", name, err)
		}
	}
	if err := g.Edit(t.Context(), connector.Edit{ConversationID: "20", Body: strings.Repeat("x", maxText+1)}); err == nil {
		t.Error("a long text works")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	g, _ = start(nil)
	if _, err := g.OpenDirect(ctx, "20"); !errors.Is(err, context.Canceled) {
		t.Errorf("no list = %v", err)
	}
	for _, address := range []string{"http://x/f", "file:///etc/passwd", "https://x/none", "%"} {
		if _, err := g.Download(t.Context(), address); err == nil {
			t.Errorf("%s works", address)
		}
	}
}

func second[T any](_ T, err error) error { return err }

var good = map[string]string{"request": `curl 'https://www.instagram.com/' -b 'sessionid=a%3Ab; csrftoken=c; ds_user_id=1; mid=m; other=x'`}

func TestLogin(t *testing.T) {
	t.Parallel()
	if (driver{}).Network() != "instagram" || (driver{}).Form().Action != "" {
		t.Error("driver")
	}
	for _, request := range []string{"", "sessionid=a", "curl 'https://example.com/' -b 'sessionid=a; csrftoken=c; ds_user_id=1'"} {
		if _, err := (driver{}).Start(t.Context(), map[string]string{"request": request}); err == nil {
			t.Errorf("%q works", request)
		}
	}
	jar, err := readCookies(good)
	if err != nil || jar.Get("sessionid") != "a%3Ab" || jar.Get("mid") != "m" || jar.Get("other") != "" {
		t.Fatalf("cookies = %v", err)
	}
	_, s := start(nil)
	step, err := connect(t.Context(), jar, s)
	if err != nil || step.Address != "@ada" {
		t.Fatalf("step = %+v, %v", step, err)
	}
	s.owner = 0
	if _, err := connect(t.Context(), jar, s); err == nil {
		t.Error("a login without a person works")
	}
	s.err = httpclient.ErrTokenInvalidated
	if _, err := connect(t.Context(), jar, s); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("wrong cookies = %v", err)
	}

	var saved []string
	var problem error
	c, err := driver{}.Open(step.Login, func(text json.RawMessage) error { saved = append(saved, string(text)); return problem })
	if err != nil || c.Network() != "instagram" {
		t.Fatal(err)
	}
	g := c.(*instagram)
	if err := g.save(); err != nil || len(saved) != 0 {
		t.Errorf("save = %v, %v without a change", err, saved)
	}
	jar = g.site.(client).GetCookies()
	jar.Set("rur", "new")
	problem = errors.New("no disk")
	if err := g.save(); !errors.Is(err, problem) {
		t.Errorf("save = %v", err)
	}
	problem = nil
	for range 2 {
		if err := g.save(); err != nil {
			t.Error(err)
		}
	}
	if len(saved) != 2 || !strings.Contains(saved[1], "new") {
		t.Errorf("saved = %v", saved)
	}
	for _, wrong := range []string{"[", "{}"} {
		if _, err := (driver{}).Open(json.RawMessage(wrong), nil); err == nil {
			t.Errorf("%s opens", wrong)
		}
	}
}

// Without a network, the login must end when the user stops it.
func TestLoginWithoutANetwork(t *testing.T) {
	t.Parallel()
	p, err := driver{}.Start(t.Context(), good)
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
	jar, err := readCookies(good)
	if err != nil {
		t.Fatal(err)
	}
	status, body := http.StatusOK, ""
	var broken error
	var asked []*http.Request
	c := newClient(jar, nil, transport(func(r *http.Request) (*http.Response, error) {
		asked = append(asked, r)
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, broken
	}))

	broken = errors.New("the answer is lost")
	g := newConnector(me, func(handler) site { return c })
	g.keep(direct())
	close(g.ready)
	if _, err := g.Send(t.Context(), connector.Outgoing{ConversationID: "20", Body: "hi"}); !errors.Is(err, meta.ErrLost) || len(asked) != 1 {
		t.Errorf("send = %v after %d requests", err, len(asked))
	}
	if _, err := c.SendMedia(t.Context(), &slidetypes.SendMediaRequest{}); err == nil || len(asked) != 2 {
		t.Errorf("send a file = %v after %d requests", err, len(asked))
	}
	if _, err := c.CreateGroup(t.Context(), &slidetypes.CreateGroupRequest{}); err == nil || len(asked) != 3 {
		t.Errorf("create a group = %v after %d requests", err, len(asked))
	}
	if !graphql.GraphQLDocs["IGDirectTextSendMutation"].NoRetry {
		t.Error("the library repeats a message")
	}
	if _, err := c.Download(t.Context(), "https://x/a"); err == nil {
		t.Error("a file without an answer works")
	}

	broken, body = nil, "data"
	if data, err := c.Download(t.Context(), "https://x/a"); err != nil || string(data) != "data" || asked[len(asked)-1].Header.Get("Cookie") != "" {
		t.Errorf("download = %q, %v", data, err)
	}
	if _, err := c.Download(t.Context(), ":"); err == nil {
		t.Error("a wrong address works")
	}
	status = http.StatusForbidden
	if _, err := c.Download(t.Context(), "https://x/a"); err == nil {
		t.Error("an old address works")
	}

	status = http.StatusOK
	file := connector.File{Name: "é a.png", MediaType: "image/png", Data: []byte("data")}
	for answer, want := range map[string]int64{
		`for (;;);{"payload":{"metadata":{"0":{"image_id":77}}}}`: 77,
		`for (;;);{"payload":{"metadata":{"0":{}}}}`:              0,
	} {
		body = answer
		if id, err := c.Upload(t.Context(), alice, file); id != want || (err == nil) != (want != 0) {
			t.Errorf("upload of %s = %d, %v", answer, id, err)
		}
	}
	// The keys are too old, and Instagram closed the session.
	body = `for (;;);{"error":1357004}`
	if _, err := c.Upload(t.Context(), alice, file); err == nil {
		t.Error("an upload with old keys works")
	}
}

func TestOlder(t *testing.T) {
	t.Parallel()
	c := direct()
	g, s := ready(func(s *fakeSite) { s.threads["short"] = c })
	c.SlideMessages = &slidetypes.SlideMessages{}
	for i, age := range []time.Duration{40, 50} {
		m := message(fmt.Sprint(i), alice, fmt.Sprint(i))
		m.TimestampMS = at(age * 24 * time.Hour)
		c.SlideMessages.Edges = append(c.SlideMessages.Edges, slidetypes.Node[*slidetypes.Message]{Node: m})
	}
	c.SlideMessages.PageInfo = slidetypes.PageInfo{HasNextPage: true, EndCursor: "here"}
	first, err := g.Older(t.Context(), "20", connector.Place{ID: "9", At: time.Now()})
	if err != nil || text(first.Events) != "Alice to Alice: 1 true | Alice to Alice: 0 true" || first.Next == nil {
		t.Fatalf("page = %q, %v, %v", text(first.Events), first.Next, err)
	}
	c.SlideMessages.PageInfo.HasNextPage = false
	if page, err := g.Older(t.Context(), "20", *first.Next); err != nil || page.Next != nil {
		t.Errorf("the last page = %+v, %v", page, err)
	}
	if got := strings.Join(s.calls, " "); got != `older than "9" older than "here"` {
		t.Errorf("calls = %s", got)
	}
	c.SlideMessages = nil
	if page, err := g.Older(t.Context(), "20", connector.Place{}); err != nil || len(page.Events) != 0 {
		t.Errorf("an empty page = %+v, %v", page, err)
	}
	s.err = errors.New("no network")
	for _, id := range []string{"20", "99"} {
		if _, err := g.Older(t.Context(), id, connector.Place{}); err == nil {
			t.Errorf("%s is not an error", id)
		}
	}
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	g, s := ready(func(s *fakeSite) {
		s.threads["300"] = &slidetypes.ThreadInfo{ID: "300", ThreadKey: group, IsGroup: true, Users: []*slidetypes.User{user(alice, "Alice"), user(21, "Bob")}}
	})
	const address = "https://cdn.example/alice.jpg?time=1"
	s.files[address] = []byte("jpeg")
	photo := func(r connector.PhotoRequest) connector.Photo {
		t.Helper()
		p, err := g.Photo(t.Context(), r)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	who := connector.PhotoRequest{Address: strconv.Itoa(alice)}
	if p := photo(who); p.Version != "" {
		t.Errorf("no photo = %+v", p)
	}
	with := user(alice, "Alice")
	with.ProfilePicURL = address
	g.mu.Lock()
	g.meet(with)
	g.mu.Unlock()
	p := photo(who)
	if string(p.Data) != "jpeg" || p.Version != "/alice.jpg" {
		t.Errorf("photo = %+v", p)
	}
	if again := photo(connector.PhotoRequest{Address: who.Address, Version: p.Version}); again.Data != nil || again.Version != p.Version {
		t.Errorf("the same photo = %+v", again)
	}
	// A group has the picture that a member gave it, and a direct chat has none.
	const trip = "https://cdn.example/trip.jpg?time=1"
	s.files[trip] = []byte("group")
	where := connector.PhotoRequest{ConversationID: strconv.Itoa(group)}
	if p := photo(where); p.Version != "" {
		t.Errorf("a group without a picture = %+v", p)
	}
	change := &slidetypes.UpdateThreadImageEvent{}
	change.ThreadImage.URI = trip
	if got, err := g.translate(t.Context(), &slidetypes.Delta{ThreadIGID: "300", Data: change}); err != nil || text(got) != "new photo of 300" {
		t.Errorf("a new picture = %q, %v", text(got), err)
	}
	p = photo(where)
	if string(p.Data) != "group" || p.Version != "/trip.jpg" {
		t.Errorf("photo of a group = %+v", p)
	}
	if again := photo(connector.PhotoRequest{ConversationID: where.ConversationID, Version: p.Version}); again.Data != nil || again.Version != p.Version {
		t.Errorf("the same photo of a group = %+v", again)
	}
	if p := photo(connector.PhotoRequest{ConversationID: strconv.Itoa(alice)}); p.Version != "" {
		t.Errorf("photo of a direct chat = %+v", p)
	}
	// The list of the chats has the picture too, also after a restart.
	g.mu.Lock()
	g.keep(&slidetypes.ThreadInfo{ID: "300", ThreadKey: group, IsGroup: true, ThreadImageURL: "https://cdn.example/sea.jpg"})
	g.mu.Unlock()
	if p := photo(connector.PhotoRequest{ConversationID: where.ConversationID, Version: "/sea.jpg"}); p.Data != nil || p.Version != "/sea.jpg" {
		t.Errorf("photo from the list = %+v", p)
	}
	delete(s.files, address)
	for _, r := range []connector.PhotoRequest{who, {Address: "999"}, {Address: "x"}, {ConversationID: "999"}} {
		if _, err := g.Photo(t.Context(), r); err == nil {
			t.Errorf("%+v gives no error", r)
		}
	}
}

func TestChangeGroup(t *testing.T) {
	t.Parallel()
	g, s := ready(nil)
	id := strconv.Itoa(group)
	s.calls = nil
	for _, x := range []connector.GroupChange{{Rename: "Trip"}, {Add: "55"}, {Remove: "55"}, {Leave: true}} {
		x.ConversationID = id
		if err := g.ChangeGroup(t.Context(), x); err != nil {
			t.Error(err)
		}
	}
	got := slices.DeleteFunc(s.calls, func(c string) bool { return strings.HasPrefix(c, "find") })
	if want := "300 is Trip|add web55 to 300|remove web55 from 300|leave 300"; strings.Join(got, "|") != want {
		t.Errorf("calls = %q", got)
	}
	s.lost = true
	for name, x := range map[string]connector.GroupChange{"no chat": {ConversationID: "x"}, "no person": {ConversationID: id, Add: "x"}, "an unknown person": {ConversationID: id, Add: "56"}} {
		if err := g.ChangeGroup(t.Context(), x); err == nil {
			t.Errorf("%s works", name)
		}
	}
}

func (s *fakeSite) SetUserBlocked(_ context.Context, user string, blocked bool) error {
	return s.called("block %s: %v", user, blocked)
}

func TestBlock(t *testing.T) {
	t.Parallel()
	g, s := ready(nil)
	address := strconv.Itoa(alice)
	if err := g.SetBlocked(t.Context(), address, true); err != nil {
		t.Fatal(err)
	}
	if err := g.SetBlocked(t.Context(), address, false); err != nil {
		t.Fatal(err)
	}
	if want := []string{"block web" + address + ": true", "block web" + address + ": false"}; !slices.Equal(s.calls, want) {
		t.Errorf("calls = %q, want %q", s.calls, want)
	}
	if err := g.SetBlocked(t.Context(), "x", true); err == nil {
		t.Error("a wrong address works")
	}
	s.err = errors.New("no answer")
	if err := g.SetBlocked(t.Context(), "99", true); err == nil {
		t.Error("a problem of Instagram is lost")
	}
}
