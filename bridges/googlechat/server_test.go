package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow/pblite"
	pb "github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow/proto"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

func TestMain(m *testing.M) {
	readWait, pollWait, idle = time.Millisecond, time.Millisecond, 500*time.Millisecond
	os.Exit(m.Run())
}

const (
	me    = "1"
	alice = "20"
	bob   = "21"
	space = "space:climbing"
	dm    = "dm:alice"
)

// server is a Google Chat for one account. It speaks the protocol of the page,
// and it shows each message that it gets.
type server struct {
	*httptest.Server

	mu       sync.Mutex
	users    map[string]*pb.User
	chats    map[string]*chat
	files    map[string][]byte
	calls    []string       // The API methods, in their order.
	status   map[string]int // The next answer to a request, by the end of its address. -1 closes the connection.
	left     int            // The number of requests until one fails.
	cookies  string         // The cookies of the last request.
	set      []string       // The next new cookies.
	page     string
	source   string // The file of the library.
	store    string // The site that takes the content of a file.
	sessions int
	requests int // The requests of the last session.
	clock    int64

	mute   atomic.Bool // It sends no sign of life.
	events chan *pb.Event
	cut    chan string // Ends the answer that waits: "end", "break", or "forget".
}

type chat struct {
	group   *pb.Group
	members []string
	topics  []*pb.Topic
	read    int64
	hidden  bool
}

func start(t *testing.T) *server {
	t.Helper()
	s := &server{
		users: map[string]*pb.User{}, files: map[string][]byte{"face": []byte("face")}, status: map[string]int{}, chats: map[string]*chat{},
		page:  `<script nonce="a">window.WIZ_global_data = {"qwAQke":"Dynamite","SMqcke":"token"};</script>`,
		store: site,
		clock: time.Now().Add(-time.Hour).UnixMicro(), events: make(chan *pb.Event, 100), cut: make(chan string, 1),
	}
	for id, name := range map[string]string{me: "Ada", alice: "Alice Martin", bob: "Bob"} {
		s.users[id] = &pb.User{UserId: user(id), Name: &name, Email: proto.String(strings.ToLower(name[:3]) + "@example.com"), AvatarUrl: proto.String("//lh3.googleusercontent.com/face/" + id)}
	}
	s.chats[dm] = &chat{group: &pb.Group{GroupId: groupID(dm)}, members: []string{me, alice}}
	s.chats[space] = &chat{group: &pb.Group{GroupId: groupID(space), Name: proto.String("Climbing")}, members: []string{me, alice, bob}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET chat.google.com/u/0/mole/world", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, _ = io.WriteString(w, s.page)
	})
	mux.HandleFunc("GET raw.githubusercontent.com/", func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, _ = io.WriteString(w, s.source)
	})
	mux.HandleFunc("GET chat.google.com/u/0/webchannel/register", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/u/0/webchannel/events", s.channel)
	mux.HandleFunc("POST chat.google.com/u/0/api/{method}", s.api)
	mux.HandleFunc("chat.google.com/uploads", s.upload)
	mux.HandleFunc("PUT drive.googleusercontent.com/uploads", s.upload)
	mux.HandleFunc("GET chat.google.com/api/get_attachment_url", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://drive.googleusercontent.com/file/"+r.FormValue("attachment_token"), http.StatusFound)
	})
	mux.HandleFunc("GET lh3.googleusercontent.com/face/{id}", s.file("face"))
	mux.HandleFunc("GET drive.googleusercontent.com/file/{id}", func(w http.ResponseWriter, r *http.Request) { s.file(r.PathValue("id"))(w, r) })
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookies := r.Header.Get("Cookie")
		s.mu.Lock()
		if r.Host == host {
			s.cookies = cookies
			for _, k := range s.set {
				w.Header().Add("Set-Cookie", k)
			}
			s.set = nil
		}
		what := path.Base(r.URL.Path)
		status := s.status[what]
		delete(s.status, what)
		if s.left--; s.left == 0 {
			status = 500
		}
		if strings.Contains(r.URL.Path, "/api/") {
			s.calls = append(s.calls, what)
		}
		s.mu.Unlock()
		if ours := strings.Contains(cookies, "__Secure-1PSIDTS=") && r.UserAgent() == "Firefox"; ours != (r.Host == host) {
			http.Error(w, "the wrong cookies", http.StatusTeapot)
			return
		}
		if r.Host != host && r.Header.Get(tokenHeader) != "" {
			http.Error(w, "the token leaves the site", http.StatusTeapot)
			return
		}
		if status == -1 {
			panic(http.ErrAbortHandler)
		}
		if status > 0 {
			http.Error(w, "no", status)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}

// web sends each request to the server, for each name.
func (s *server) web() http.RoundTripper {
	to := s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	return &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: to, ServerName: "example.com"}, ForceAttemptHTTP2: true,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, s.Listener.Addr().String())
		},
	}
}

func (s *server) file(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, _ = w.Write(s.files[name])
	}
}

func browser() session {
	return session{Cookies: map[string]string{"SID": "a", "__Secure-1PSIDTS": "old"}, Browser: "Firefox", Key: "key"}
}

func (s *server) connector() *googleChat {
	c := newConnector(me, newClient(browser(), func(session) error { return nil }, s.web()))
	c.token.Store("token")
	return c
}

// run runs a connector, and gives what the hub gets.
func (s *server) run(t *testing.T, g *googleChat) (<-chan connector.Event, <-chan error) {
	t.Helper()
	out, end := make(chan connector.Event, 100), make(chan error, 1)
	ctx, stop := context.WithCancel(t.Context())
	go func() {
		end <- g.Run(ctx, func(_ context.Context, e connector.Event) error {
			out <- e
			return nil
		})
	}()
	t.Cleanup(stop)
	if _, ok := next(t, out).(connector.Connected); !ok {
		t.Fatal("the first event is not Connected")
	}
	for s.called("paginated_world") == 0 { // It has only the older messages then.
		time.Sleep(time.Millisecond)
	}
	return out, end
}

func next[T any](t *testing.T, from <-chan T) T {
	t.Helper()
	select {
	case x := <-from:
		return x
	case <-time.After(5 * time.Second):
		t.Fatal("nothing arrives")
		panic("not here")
	}
}

func user(id string) *pb.UserId { return &pb.UserId{Id: &id} }

func (s *server) now() *int64 {
	s.clock += int64(time.Second / time.Microsecond)
	at := s.clock
	return &at
}

// say puts a message in a chat. Without a topic, it starts one.
func (s *server) say(to, topic, from, text string, change func(*pb.Message)) *pb.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.add(to, topic, from, text, change)
}

func (s *server) add(to, topic, from, text string, change func(*pb.Message)) *pb.Message {
	m := s.put(to, topic, from, text, change)
	s.show(to, &pb.Event_EventBody{Type: &pb.Event_EventBody_MessagePosted{MessagePosted: &pb.MessageEvent{Message: m}}})
	return m
}

// put adds a message that Google tells to nobody.
func (s *server) put(to, topic, from, text string, change func(*pb.Message)) *pb.Message {
	at := s.now()
	id := fmt.Sprint("m", *at)
	first := topic == ""
	if first {
		topic = id
	}
	m := &pb.Message{
		Id: messageID(to, topic+"/"+id), Creator: &pb.User{UserId: user(from)}, CreateTime: at, TextBody: &text, MessageType: pb.Message_USER_MESSAGE.Enum(),
	}
	if change != nil {
		change(m)
	}
	c := s.chats[to]
	if first {
		c.topics = append([]*pb.Topic{{Id: parentOf(to, topic).GetTopicId(), CreateTimeUsec: at}}, c.topics...)
	}
	for _, x := range c.topics {
		if x.GetId().GetTopicId() == topic {
			x.Replies = append(x.Replies, m)
		}
	}
	return m
}

func (s *server) show(to string, body *pb.Event_EventBody) {
	s.events <- &pb.Event{GroupId: groupID(to), Body: body}
}

func (s *server) message(id *pb.MessageId) *pb.Message {
	for _, c := range s.chats {
		for _, t := range c.topics {
			for _, m := range t.Replies {
				if m.GetId().GetMessageId() == id.GetMessageId() {
					return m
				}
			}
		}
	}
	return nil
}

func (s *server) called(method string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls {
		if c == method {
			n++
		}
	}
	return n
}

func (s *server) fail(method string, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status[method] = status
}

func (s *server) channel(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	id := fmt.Sprint("session", s.sessions)
	if r.FormValue("SID") == "null" {
		if r.FormValue("$req") != "count=1&ofs=0&req0_data=%5B%5D" {
			s.mu.Unlock()
			http.Error(w, "no start", http.StatusBadRequest)
			return
		}
		s.sessions++
		s.requests = 0
		id = fmt.Sprint("session", s.sessions)
		w.Header().Set("X-Http-Initial-Response", fmt.Sprintf(`[[0,["c",%q,"",8,12]]]`, id))
	} else if r.FormValue("SID") != id {
		s.mu.Unlock()
		http.Error(w, "Unknown SID", http.StatusBadRequest)
		return
	}
	s.requests++
	second := s.requests == 2
	s.mu.Unlock()
	if r.Method == http.MethodPost { // The news that a page is open.
		var x pb.StreamEventsRequest
		if err := pblite.Unmarshal([]byte(r.FormValue("req0_data")), &x); err != nil || x.GetPingEvent().GetState() != pb.PingEvent_ACTIVE {
			http.Error(w, "no ping", http.StatusBadRequest)
		}
		return
	}
	if second {
		return // It has no content.
	}
	w.WriteHeader(http.StatusOK)
	_ = http.NewResponseController(w).Flush()
	last, _ := strconv.Atoi(r.FormValue("AID"))
	for {
		data := json.RawMessage(`["noop"]`)
		select {
		case <-r.Context().Done():
			return
		case how := <-s.cut:
			switch how {
			case "break":
				panic(http.ErrAbortHandler)
			case "forget":
				s.mu.Lock()
				s.sessions++
				s.mu.Unlock()
			}
			return
		case e := <-s.events:
			text, err := pblite.Marshal(&pb.StreamEventsResponse{Event: e})
			if err != nil {
				panic(err)
			}
			data, _ = json.Marshal([]json.RawMessage{text})
		case <-time.After(50 * time.Millisecond):
			if s.mute.Load() {
				continue
			}
		}
		last++
		text := fmt.Sprintf("[[%d,%s]]", last, data)
		_, _ = fmt.Fprintf(w, "%d\n%s", core.TextLength(text), text)
		_ = http.NewResponseController(w).Flush()
	}
}

func (s *server) upload(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Header.Get("X-Goog-Upload-Command") == "start" {
		name, kind := r.Header.Get("X-Goog-Upload-File-Name"), r.Header.Get("X-Goog-Upload-Content-Type")
		w.Header().Set("X-Goog-Upload-Url", s.store+"/uploads?name="+name+"&kind="+kind)
		return
	}
	name := r.FormValue("name")
	s.files[name] = data
	answer, _ := proto.Marshal(&pb.UploadMetadata{Payload: &pb.UploadMetadata_AttachmentToken{AttachmentToken: name}, ContentName: &name, ContentType: proto.String(r.FormValue("kind"))})
	_, _ = io.WriteString(w, base64.StdEncoding.EncodeToString(answer))
}

func read[T any, P interface {
	*T
	proto.Message
}](body []byte,
) P {
	x := P(new(T))
	if err := proto.Unmarshal(body, x); err != nil {
		panic(err)
	}
	return x
}

func (s *server) api(w http.ResponseWriter, r *http.Request) {
	method := r.PathValue("method")
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.Header.Get(tokenHeader) != "token":
		http.Error(w, "no token", http.StatusUnauthorized)
		return
	case r.URL.Query().Get("key") != "key":
		http.Error(w, "no key", http.StatusForbidden)
		return
	case method == "update_reaction" && bytes.Contains(body, []byte("\ufe0f")):
		http.Error(w, "an unknown emoji", http.StatusBadRequest)
		return
	}
	answer, err := proto.Marshal(s.answer(method, body))
	if err != nil {
		panic(err)
	}
	_, _ = w.Write(answer)
}

func (s *server) answer(method string, body []byte) proto.Message {
	switch method {
	case "get_self_user_status":
		return &pb.GetSelfUserStatusResponse{UserStatus: &pb.UserStatus{UserId: user(me)}}
	case "get_members":
		out := &pb.GetMembersResponse{}
		for _, id := range read[pb.GetMembersRequest](body).GetMemberIds() {
			if u := s.users[id.GetUserId().GetId()]; u != nil {
				out.Members = append(out.Members, &pb.Member{Profile: &pb.Member_User{User: u}})
			}
		}
		return out
	case "paginated_world":
		out := &pb.PaginatedWorldResponse{}
		for id, c := range s.chats {
			x := &pb.WorldItemLite{GroupId: groupID(id), SortTimestamp: proto.Int64(0), ReadState: &pb.GroupReadState{MembershipState: pb.MembershipState_MEMBER_JOINED.Enum(), LastReadTime: &c.read, Blocked: &c.hidden}}
			for _, t := range c.topics {
				x.SortTimestamp = proto.Int64(max(x.GetSortTimestamp(), t.Replies[len(t.Replies)-1].GetCreateTime()))
			}
			out.WorldItems = append(out.WorldItems, x)
		}
		return out
	case "get_group":
		c := s.chats[chatID(read[pb.GetGroupRequest](body).GetGroupId())]
		out := &pb.GetGroupResponse{Group: c.group}
		for _, id := range c.members {
			out.Memberships = append(out.Memberships, &pb.Membership{Id: &pb.MembershipId{MemberId: &pb.MemberId{Id: &pb.MemberId_UserId{UserId: user(id)}}}, MembershipState: pb.MembershipState_MEMBER_JOINED.Enum()})
		}
		return out
	case "list_topics":
		return &pb.ListTopicsResponse{Topics: s.chats[chatID(read[pb.ListTopicsRequest](body).GetGroupId())].topics}
	case "list_messages":
		in := read[pb.ListMessagesRequest](body).GetParentId().GetTopicId()
		for _, t := range s.chats[chatID(in.GetGroupId())].topics {
			if t.GetId().GetTopicId() == in.GetTopicId() {
				return &pb.ListMessagesResponse{Messages: t.Replies}
			}
		}
		return &pb.ListMessagesResponse{}
	case "create_topic":
		in := read[pb.CreateTopicRequest](body)
		m := s.sent(chatID(in.GetGroupId()), "", in.GetTextBody(), in.GetLocalId(), in.GetAnnotations(), in.GetMessageInfo())
		return &pb.CreateTopicResponse{Topic: &pb.Topic{Id: m.GetId().GetParentId().GetTopicId(), CreateTimeUsec: m.CreateTime}}
	case "create_message":
		in := read[pb.CreateMessageRequest](body)
		t := in.GetParentId().GetTopicId()
		return &pb.CreateMessageResponse{Message: s.sent(chatID(t.GetGroupId()), t.GetTopicId(), in.GetTextBody(), in.GetLocalId(), in.GetAnnotations(), in.GetMessageInfo())}
	case "create_dm":
		for _, u := range read[pb.CreateDmRequest](body).GetMembers() {
			if u.GetId() == alice {
				return &pb.CreateDmResponse{Dm: s.chats[dm].group}
			}
		}
		return &pb.CreateDmResponse{}
	case "create_group":
		s.chats["space:new"] = &chat{group: &pb.Group{GroupId: groupID("space:new"), Name: read[pb.CreateGroupRequest](body).GetSpace().Name}, members: []string{me}}
		return &pb.CreateGroupResponse{Group: s.chats["space:new"].group}
	}
	s.change(method, body)
	return &pb.CreateMembershipResponse{} // The connector does not read the answer of a change.
}

func (s *server) sent(to, topic, text, ref string, notes []*pb.Annotation, info *pb.MessageInfo) *pb.Message {
	return s.add(to, topic, me, text, func(m *pb.Message) {
		m.LocalId, m.Annotations = &ref, notes
		if q := info.GetReplyTo(); q != nil {
			m.ReplyTo = &pb.ReplyToMessage{Id: q.Id, CreateTime: q.CreateTime, SenderId: s.message(q.Id).GetCreator().GetUserId()}
		}
	})
}

func (s *server) change(method string, body []byte) {
	switch method {
	case "edit_message":
		in := read[pb.EditMessageRequest](body)
		m := s.message(in.GetMessageId())
		m.TextBody, m.Annotations, m.LastEditTime = in.TextBody, in.GetAnnotations(), s.now()
		s.show(chatID(in.GetMessageId().GetParentId().GetTopicId().GetGroupId()), &pb.Event_EventBody{Type: &pb.Event_EventBody_MessagePosted{MessagePosted: &pb.MessageEvent{Message: m}}})
	case "delete_message":
		in := read[pb.DeleteMessageRequest](body)
		s.show(chatID(in.GetMessageId().GetParentId().GetTopicId().GetGroupId()), &pb.Event_EventBody{Type: &pb.Event_EventBody_MessageDeleted{MessageDeleted: &pb.MessageDeletedEvent{MessageId: in.MessageId, Timestamp: s.now()}}})
	case "update_reaction":
		in := read[pb.UpdateReactionRequest](body)
		s.show(chatID(in.GetMessageId().GetParentId().GetTopicId().GetGroupId()), &pb.Event_EventBody{Type: &pb.Event_EventBody_MessageReaction{MessageReaction: &pb.MessageReactionEvent{
			MessageId: in.MessageId, Emoji: in.Emoji, UserId: user(me), Timestamp: s.now(), Type: pb.MessageReactionEvent_ReactionEventType(in.GetType()).Enum(),
		}}})
	case "mark_group_readstate":
		in := read[pb.MarkGroupReadstateRequest](body)
		s.chats[chatID(in.GetId())].read = in.GetLastReadTime()
	case "create_membership":
		in := read[pb.CreateMembershipRequest](body)
		c := s.chats[chatID(in.GetGroupId())]
		for _, x := range in.GetInviteeMemberInfos() {
			c.members = append(c.members, x.GetInviteeInfo().GetUserId().GetId())
		}
	case "remove_memberships":
		in := read[pb.RemoveMembershipsRequest](body)
		c := s.chats[chatID(in.GetGroupId())]
		for _, x := range in.GetMemberIds() {
			c.members = slices.DeleteFunc(c.members, func(id string) bool { return id == x.GetUserId().GetId() })
		}
	case "update_group":
		in := read[pb.UpdateGroupRequest](body)
		s.chats[spaceKind+in.GetSpaceId().GetSpaceId()].group.Name = in.Name
	}
}
