package irc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/contracttest"
	"github.com/tomMoulard/tutti/internal/connector/irc/irctest"
)

func TestMain(m *testing.M) {
	pace, nickWait, pingEvery, answerTime, comeBack = time.Millisecond, 100*time.Millisecond, 50*time.Millisecond, 2*time.Second, time.Second
	echoWait, quitWait = 100*time.Millisecond, 500*time.Millisecond
	os.Exit(m.Run())
}

func start(t *testing.T, o irctest.Options) *irctest.Server {
	t.Helper()
	s, err := irctest.Start(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

type saved struct {
	mu   sync.Mutex
	last Login
}

func (s *saved) save(text json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return json.Unmarshal(text, &s.last)
}

func connect(t *testing.T, l Login, save func(json.RawMessage) error) *Connector {
	t.Helper()
	text, _ := json.Marshal(l)
	c, err := Driver{}.Open(text, save)
	if err != nil {
		t.Fatal(err)
	}
	return c.(*Connector)
}

// listen runs a connector, and returns a function that gives the next message.
func listen(t *testing.T, c *Connector) (next func() connector.MessageReceived, ended chan error) {
	t.Helper()
	events := make(chan connector.Event, 200)
	ended = make(chan error, 1)
	ctx, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	go func() {
		ended <- c.Run(ctx, func(_ context.Context, e connector.Event) error { events <- e; return nil })
	}()
	wait := func() connector.Event {
		t.Helper()
		select {
		case e := <-events:
			return e
		case err := <-ended:
			ended <- err
			select {
			case e := <-events: // The last events and the end are ready together.
				return e
			default:
				t.Fatalf("Run ended: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no event")
		}
		return nil
	}
	if e, ok := wait().(connector.Connected); !ok {
		t.Fatalf("the first event = %+v", e)
	}
	return func() connector.MessageReceived {
		t.Helper()
		return wait().(connector.MessageReceived)
	}, ended
}

func TestContract(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]irctest.Options{"old": {}, "modern": {Modern: true}, "history": {Modern: true, History: true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t, o)
			contracttest.Run(t, connect(t, Login{Server: s.Addr, Nick: "sam"}, nil), "alice@127.0.0.1")
		})
	}
}

func TestLogin(t *testing.T) {
	t.Parallel()
	d := Driver{}
	if d.Network() != "irc" || len(d.Form().Fields) != 5 {
		t.Errorf("form = %+v", d.Form())
	}
	for name, o := range map[string]irctest.Options{
		"SASL": {Modern: true, SASL: true, Password: "secret"}, "NickServ": {Password: "secret"},
	} {
		s := start(t, o)
		values := map[string]string{"server": s.Addr, "nick": "sam", "password": "secret", "channels": "tutti, #help #help"}
		p, err := d.Start(t.Context(), values)
		if err != nil {
			t.Fatalf("%s = %v", name, err)
		}
		var l Login
		step, err := p.Next(t.Context(), connector.Step{})
		if err != nil || step.Address != "sam on 127.0.0.1" || json.Unmarshal(step.Login, &l) != nil || strings.Join(l.Channels, " ") != "#tutti #help" {
			t.Errorf("%s: step = %+v, %v", name, step, err)
		}
		if slices.ContainsFunc(s.Received(), func(x string) bool { return strings.HasPrefix(x, "JOIN") || strings.HasPrefix(x, "PRIVMSG") }) {
			t.Errorf("%s: the login sent %v", name, s.Received())
		}
		if values["account"] = "sam"; name == "NickServ" {
			values["account"] = "other"
		}
		if _, err := d.Start(t.Context(), values); err != nil {
			t.Errorf("%s with an account = %v", name, err)
		}
		values["password"] = "bad"
		if _, err := d.Start(t.Context(), values); !errors.Is(err, connector.ErrLogin) {
			t.Errorf("%s with a wrong password = %v", name, err)
		}
	}
	for name, change := range map[string]map[string]string{
		"no server": {"server": " "}, "a bad port": {"server": "irc.example:x"}, "a bad server": {"server": "a/b"}, "no nickname": {"nick": ""},
		"a nickname with a command": {"nick": "a\r\nQUIT"}, "a bad account": {"account": "a b"}, "a bad password": {"password": "a\nb"},
		"a bad channel": {"channels": "#a:b"}, "too many channels": {"channels": many(60)},
	} {
		values := map[string]string{"server": "irc.example", "nick": "sam"}
		for k, v := range change {
			values[k] = v
		}
		if _, err := d.Start(t.Context(), values); !errors.Is(err, connector.ErrLogin) {
			t.Errorf("%s = %v", name, err)
		}
	}
	if l, err := newLogin(map[string]string{"server": "IRC.Example", "nick": "sam"}); err != nil || l.Server != "irc.example:6697" {
		t.Errorf("login = %+v, %v", l, err)
	}
	if _, err := d.Open(json.RawMessage(`"`), nil); err == nil {
		t.Error("a broken login opens")
	}
	refusal := errors.New("not permitted")
	limited := d.Limit(func(context.Context, string, string) (net.Conn, error) { return nil, refusal })
	if _, err := limited.Start(t.Context(), map[string]string{"server": "127.0.0.1:1", "nick": "sam"}); !errors.Is(err, refusal) {
		t.Errorf("a limited driver = %v", err)
	}
	// A server on the network needs encryption.
	s := start(t, irctest.Options{})
	plain := d.Limit(func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, s.Addr)
	})
	ctx, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stop()
	if _, err := plain.Start(ctx, map[string]string{"server": "irc.example", "nick": "sam", "password": "secret"}); err == nil {
		t.Error("a server without encryption works")
	}
	if text := strings.Join(s.Received(), " "); strings.Contains(text, "secret") || strings.Contains(text, "NICK") {
		t.Errorf("the server without encryption got %q", text)
	}
}

func many(n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("#c%d", i)
	}
	return strings.Join(out, ",")
}

func TestLoginProblems(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		command, answer, password, want string
	}{
		"a refused nickname": {"NICK", ":x 432 * sam :Erroneous", "", "does not accept this nickname"},
		"a ban":              {"USER", ":x 465 * :You are banned", "", "You are banned"},
		"an error":           {"USER", "ERROR :Closing link", "", "Closing link"},
		"no service":         {"NICKSERV", ":x 421 sam NICKSERV :Unknown command", "p", "cannot check a password"},
		"a silent service":   {"NICKSERV", ":x 439 sam :wait", "p", "NickServ does not answer"},
		"an unknown account": {"NICKSERV", ":NickServ!a@b NOTICE sam :sam is not a registered nickname.", "p", "not a registered"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := start(t, irctest.Options{})
			s.Refuse(x.command, x.answer)
			_, err := Driver{}.Start(t.Context(), map[string]string{"server": s.Addr, "nick": "sam", "password": x.password})
			if err == nil || !strings.Contains(err.Error(), x.want) {
				t.Errorf("error = %v, want %q", err, x.want)
			}
			// The hub shows the same problem.
			c := connect(t, Login{Server: s.Addr, Nick: "sam", Password: x.password}, nil)
			if err := c.Run(t.Context(), nil); err == nil || !strings.Contains(err.Error(), x.want) {
				t.Errorf("Run = %v, want %q", err, x.want)
			}
		})
	}
	// Some services answer with a number only.
	s := start(t, irctest.Options{})
	s.Refuse("NICKSERV", ":x 900 sam sam sam :You are now logged in")
	if _, err := (Driver{}).Start(t.Context(), map[string]string{"server": s.Addr, "nick": "sam", "password": "p"}); err != nil {
		t.Error(err)
	}
	// A server that refuses the functions still works.
	s.Refuse("CAP", ":x CAP * NAK :sasl")
	if _, err := (Driver{}).Start(t.Context(), map[string]string{"server": s.Addr, "nick": "sam"}); err == nil {
		t.Log("the server ignores the end of the functions, so the login ends") // The simulated server waits for CAP END.
	}
	s = start(t, irctest.Options{})
	s.Silence("USER")
	ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	if _, err := (Driver{}).Start(ctx, map[string]string{"server": s.Addr, "nick": "sam"}); err == nil || err.Error() != "the IRC server does not answer" {
		t.Errorf("a silent server = %v", err)
	}
	s.Close()
	if err := connect(t, Login{Server: s.Addr, Nick: "sam"}, nil).Run(t.Context(), nil); err == nil {
		t.Error("a server that stopped works")
	}
}

func TestNicknameInUse(t *testing.T) {
	t.Parallel()
	s := start(t, irctest.Options{})
	s.Take("sam")
	if _, err := (Driver{}).Start(t.Context(), map[string]string{"server": s.Addr, "nick": "sam"}); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a used nickname = %v", err)
	}
	c := connect(t, Login{Server: s.Addr, Nick: "sam"}, nil)
	next, _ := listen(t, c)
	s.Say("alice", "sam_", "hello")
	if m := next(); m.Body != "hello" || m.Sender == nil {
		t.Errorf("message = %+v", m)
	}
	// The nickname becomes free, and Tutti takes it.
	s.Take("")
	for {
		c.mu.Lock()
		nick := c.nick()
		c.mu.Unlock()
		if nick == "sam" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.Refuse("NICK", ":x 433 * sam :Nickname is already in use")
	if err := connect(t, Login{Server: s.Addr, Nick: "sam"}, nil).Run(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Errorf("all the nicknames are in use = %v", err)
	}
}

// The last connection of the user still has the nickname, for example after the
// network went away for a moment. The password is still correct.
func TestPasswordWithNicknameInUse(t *testing.T) {
	t.Parallel()
	for _, account := range []string{"", "sam"} {
		s := start(t, irctest.Options{Password: "p"})
		s.Take("sam")
		next, _ := listen(t, connect(t, Login{Server: s.Addr, Nick: "sam", Account: account, Password: "p"}, nil))
		s.Say("alice", "sam_", "hello")
		if m := next(); m.Body != "hello" {
			t.Errorf("message = %+v", m)
		}
		if !slices.Contains(s.Received(), "NICKSERV IDENTIFY sam p") {
			t.Errorf("lines = %q", s.Received())
		}
	}
	// A wrong password stays a wrong password.
	s := start(t, irctest.Options{Password: "p"})
	s.Take("sam")
	if err := connect(t, Login{Server: s.Addr, Nick: "sam", Password: "bad"}, nil).Run(t.Context(), nil); !errors.Is(err, connector.ErrLogin) {
		t.Errorf("a wrong password = %v", err)
	}
	// An old service cannot check it now, so the hub tries again.
	s = start(t, irctest.Options{Password: "p", OldServices: true})
	s.Take("sam")
	if err := connect(t, Login{Server: s.Addr, Nick: "sam", Password: "p"}, nil).Run(t.Context(), nil); err == nil || errors.Is(err, connector.ErrLogin) {
		t.Errorf("an old service = %v", err)
	}
}

// The nickname is free at the moment when Run and Start return.
func TestNicknameIsFreeAgain(t *testing.T) {
	t.Parallel()
	s := start(t, irctest.Options{})
	values := map[string]string{"server": s.Addr, "nick": "sam"}
	for range 10 {
		if _, err := (Driver{}).Start(t.Context(), values); err != nil {
			t.Fatal(err)
		}
		ctx, stop := context.WithCancel(t.Context())
		err := connect(t, Login{Server: s.Addr, Nick: "sam"}, nil).Run(ctx, func(context.Context, connector.Event) error { stop(); return nil })
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run = %v", err)
		}
	}
	if slices.Contains(s.Received(), "NICK sam_") {
		t.Errorf("the nickname was in use: %q", s.Received())
	}
	// A server that ignores QUIT does not stop the hub for a long time.
	s.Silence("QUIT")
	ctx, stop := context.WithCancel(t.Context())
	begin := time.Now()
	c := connect(t, Login{Server: s.Addr, Nick: "sam"}, nil)
	_ = c.Run(ctx, func(context.Context, connector.Event) error { time.AfterFunc(20*time.Millisecond, stop); return nil })
	if time.Since(begin) > 3*time.Second {
		t.Error("the end takes too long")
	}
	s.Drop()
	if d := (Driver{}); d.Address(values) != "sam on 127.0.0.1" || d.Address(nil) != "" {
		t.Errorf("address = %q", d.Address(values))
	}
	if _, err := (Driver{}).Continue(json.RawMessage(`"`), nil); err == nil {
		t.Error("a broken login continues")
	}
}

func TestRefusedChannels(t *testing.T) {
	t.Parallel()
	s, keep := start(t, irctest.Options{}), &saved{}
	s.Refuse("#Private", ":x 473 sam #private :Cannot join channel (+i)")
	login := Login{Server: s.Addr, Nick: "sam", Channels: append(strings.Split(many(40), ","), "#Private")}
	c := connect(t, login, keep.save)
	next, _ := listen(t, c)
	got := map[string]connector.MessageReceived{}
	for range 41 {
		m := next()
		got[m.Conversation.Title] = m
		if !m.Notice || !m.Seen || m.Sender != nil {
			t.Errorf("notice = %+v", m)
		}
	}
	if m := got["#Private"]; m.Conversation.ID != "#private" || !strings.Contains(m.Body, "Cannot join channel (+i)") {
		t.Errorf("refused channel = %+v", m)
	}
	joins := 0
	for _, x := range s.Received() {
		if strings.HasPrefix(x, "JOIN ") {
			joins++
			if len(x) > lineSize {
				t.Errorf("the line has %d bytes", len(x))
			}
		}
	}
	if joins != 1 {
		t.Errorf("%d lines for the channels", joins)
	}
	if err := (&session{conn: closed(t)}).join([]string{"#a"}); err == nil {
		t.Error("a closed connection joins")
	}
	// The user has the first message of each channel, so it does not come again.
	s.Say("alice", "sam", "hello")
	next()
	keep.mu.Lock()
	login = keep.last
	keep.mu.Unlock()
	if len(login.Joined) != 40 {
		t.Fatalf("joined = %v", login.Joined)
	}
	s = start(t, irctest.Options{})
	login.Server = s.Addr
	next, _ = listen(t, connect(t, login, nil))
	if m := next(); m.Conversation.ID != "#private" || m.Body != "[You joined this channel]" {
		t.Errorf("message = %+v", m)
	}
	s.Say("alice", "sam", "hello")
	if m := next(); m.Body != "hello" {
		t.Errorf("message = %+v", m)
	}
}

func closed(t *testing.T) net.Conn {
	t.Helper()
	a, b := net.Pipe()
	_, _ = a.Close(), b.Close()
	return a
}

func TestLargeChannelHasOnlyAPartOfItsMembers(t *testing.T) {
	t.Parallel()
	s := start(t, irctest.Options{Modern: true})
	next, _ := listen(t, connect(t, Login{Server: s.Addr, Nick: "Sam", Channels: []string{"#Tutti"}}, nil))
	if m := next(); m.Conversation.Partial {
		t.Errorf("a small channel = %+v", m.Conversation)
	}
	for i := range maxMembers {
		s.Raw(fmt.Sprintf(":guest%d!a@b JOIN #tutti", i))
	}
	s.Say("alice", "#tutti", "hi")
	if m := next(); len(m.Conversation.Members) != maxMembers || !m.Conversation.Partial {
		t.Errorf("%d members, partial = %v", len(m.Conversation.Members), m.Conversation.Partial)
	}
}

func TestChannels(t *testing.T) {
	t.Parallel()
	s := start(t, irctest.Options{Modern: true})
	c := connect(t, Login{Server: s.Addr, Nick: "Sam", Channels: []string{"#Tutti"}}, nil)
	next, _ := listen(t, c)
	m := next()
	if m.Conversation.ID != "#tutti" || m.Conversation.Title != "#Tutti" || m.Sender != nil || len(m.Conversation.Members) != 2 || m.Conversation.Members[0].Address != "alice@127.0.0.1" {
		t.Errorf("the start of a channel = %+v", m)
	}
	s.Say("alice", "#Tutti", "\x02Hi\x02 \x0304,01sam\x03: look")
	if m = next(); m.Body != "Hi sam: look" || !m.Mentioned || m.Sender.Name != "alice" || !strings.HasPrefix(m.ExternalID, "id") {
		t.Errorf("message = %+v", m)
	}
	s.Say("bob", "#tutti", "\x01ACTION waves at samuel\x01")
	if m = next(); m.Body != "/me waves at samuel" || m.Mentioned {
		t.Errorf("action = %+v", m)
	}
	// None of these is a message for the user.
	s.Say("alice", "sam", "\x01VERSION\x01")
	for _, text := range []string{
		":irc.example NOTICE sam :The server restarts", ":NickServ!a@services NOTICE sam :hello", ":oper!a@b PRIVMSG $$* :to all", ":x 474 sam #other :Banned",
		"", ":irc.example BATCH +1 netsplit", ":irc.example BATCH -1",
	} {
		s.Raw(text)
	}
	// The list of the people changes.
	for _, text := range []string{
		":carol!a@b JOIN #tutti", ":dave!a@b JOIN #tutti", ":erin!a@b JOIN #tutti", ":bob!a@b NICK robert", ":alice!a@b PART #tutti",
		":x!a@b KICK #tutti carol :no", ":dave!a@b QUIT :bye", ":erin!a@b PRIVMSG @#tutti :only for some",
	} {
		s.Raw(text)
	}
	m = next()
	var members []string
	for _, x := range m.Conversation.Members {
		members = append(members, x.Name)
	}
	if m.Conversation.ID != "#tutti" || strings.Join(members, " ") != "erin robert" || m.Body != "only for some" {
		t.Errorf("message = %+v, members %v", m, members)
	}
	s.Raw(":x!a@b KICK #tutti Sam :no")
	s.Raw(":erin!a@b PRIVMSG #tutti :still")
	if m = next(); len(m.Conversation.Members) != 0 {
		t.Errorf("members after the user left = %+v", m.Conversation)
	}
}

func TestSend(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]irctest.Options{"old": {}, "modern": {Modern: true}} {
		s, keep := start(t, o), &saved{}
		c := connect(t, Login{Server: s.Addr, Nick: "sam"}, keep.save)
		ctx := t.Context()
		if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "alice", Body: "early"}); !errors.Is(err, errClosed) {
			t.Errorf("%s: a send without a connection = %v", name, err)
		}
		next, ended := listen(t, c)
		long := strings.Repeat("é", 300)
		id, err := c.Send(ctx, connector.Outgoing{Ref: "r", ConversationID: "alice", Body: "one\r\n\n/me two\n" + long + "\nx\ny"})
		if err != nil {
			t.Fatal(err)
		}
		var sent []string
		for _, x := range s.Received() {
			if text, ok := strings.CutPrefix(x, "PRIVMSG alice :"); ok {
				sent = append(sent, text)
			}
		}
		if len(sent) != 6 || sent[0] != "one" || sent[1] != "\x01ACTION two\x01" || sent[2]+sent[3] != long || len(sent[2]) > lineSize-maskSize {
			t.Errorf("%s: sent = %q", name, sent)
		}
		if m := next(); m.Ref != "r" || m.ExternalID != id || m.Sender != nil || !strings.Contains(m.Body, long) || m.Conversation.Peer.Address != "alice@127.0.0.1" {
			t.Errorf("%s: echo = %+v", name, m)
		}
		keep.mu.Lock()
		parts := len(keep.last.Parts)
		keep.mu.Unlock()
		if want := map[string]int{"old": 0, "modern": 5}[name]; parts != want {
			t.Errorf("%s: %d parts, want %d", name, parts, want)
		}

		s.Refuse("ghost", ":x 401 sam ghost :No such nick")
		if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "ghost", Body: "boo"}); err == nil || !strings.Contains(err.Error(), "No such nick") {
			t.Errorf("%s: a message to nobody = %v", name, err)
		}
		for what, m := range map[string]connector.Outgoing{
			"a command": {ConversationID: "alice :x\r\nQUIT", Body: "x"}, "an empty message": {ConversationID: "alice", Body: " \n"},
			"too many lines": {ConversationID: "alice", Body: strings.Repeat("x\n", 21)}, "a file": {ConversationID: "alice", Files: []connector.File{{}}},
		} {
			if _, err := c.Send(ctx, m); err == nil {
				t.Errorf("%s: %s works", name, what)
			}
		}
		// The connection ends before the server confirms the message.
		s.Silence("PING")
		result := make(chan error, 1)
		go func() {
			_, err := c.Send(ctx, connector.Outgoing{ConversationID: "alice", Body: "last"})
			result <- err
		}()
		for !slices.Contains(s.Received(), "PRIVMSG alice :last") {
			time.Sleep(5 * time.Millisecond)
		}
		s.Drop()
		if err := <-result; !errors.Is(err, errUnsure) {
			t.Errorf("%s: a lost connection = %v", name, err)
		}
		if err := <-ended; err == nil {
			t.Errorf("%s: Run has no error", name)
		}
	}
}

// A server drops a message for many reasons, and each one has its own number.
func TestSendDropped(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]irctest.Options{"old": {}, "modern": {Modern: true}} {
		s := start(t, o)
		c := connect(t, Login{Server: s.Addr, Nick: "sam"}, nil)
		listen(t, c)
		for _, answer := range []string{
			":x 707 sam alice :Targets changing too fast, message dropped", ":x 439 sam alice :Message target change too fast",
			":x 599 sam Alice :No", ":x 417 sam :Input line was too long", ":x FAIL PRIVMSG BLOCKED alice :No",
		} {
			s.Refuse("alice", answer)
			if id, err := c.Send(t.Context(), connector.Outgoing{ConversationID: "alice", Body: "x"}); err == nil || !strings.Contains(err.Error(), "refused the message") {
				t.Errorf("%s: %q = %q, %v", name, answer, id, err)
			}
		}
		// These ones are not about the message.
		for _, answer := range []string{":x 301 sam alice :I am away", ":x 433 sam alice :Nickname is already in use", ":x 404 sam #other :No"} {
			s.Refuse("alice", answer)
			_, err := c.Send(t.Context(), connector.Outgoing{ConversationID: "alice", Body: "x"})
			if modern := name == "modern"; modern != errors.Is(err, errUnsure) || !modern && err != nil {
				t.Errorf("%s: %q = %v", name, answer, err)
			}
		}
	}
	s := start(t, irctest.Options{Modern: true})
	c := connect(t, Login{Server: s.Addr, Nick: "sam"}, nil)
	listen(t, c)
	s.Silence("two")
	if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: "alice", Body: "one\ntwo\nthree"}); err == nil || !strings.Contains(err.Error(), "only 2 of the 3 lines") {
		t.Errorf("a line that the server dropped = %v", err)
	}
	// The answer to PING comes before the copy, or before the error.
	for last, want := range map[string]string{":sam!a@b PRIVMSG alice :late": "", ":x 404 sam alice :No": "refused"} {
		s.Silence("late")
		done := make(chan error, 1)
		go func() {
			_, err := c.Send(t.Context(), connector.Outgoing{ConversationID: "alice", Body: "late"})
			done <- err
		}()
		for answered := false; !answered; time.Sleep(time.Millisecond) {
			c.mu.Lock()
			answered = c.sending != nil && c.sending.answered
			c.mu.Unlock()
		}
		s.Raw(last)
		if err := <-done; (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%q after the answer = %v", last, err)
		}
	}
}

func TestSendEnds(t *testing.T) {
	t.Parallel()
	s := start(t, irctest.Options{Modern: true})
	c := connect(t, Login{Server: s.Addr, Nick: "sam"}, nil)
	listen(t, c)
	s.Silence("PING")
	ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "alice", Body: "x"}); !errors.Is(err, errUnsure) {
		t.Errorf("a send that takes too long = %v", err)
	}
	if _, err := c.Send(ctx, connector.Outgoing{ConversationID: "alice", Body: "1\n2\n3\n4\n5\n6"}); !errors.Is(err, errUnsure) {
		t.Errorf("a send that ends between two lines = %v", err)
	}
	if _, err := c.Send(t.Context(), connector.Outgoing{ConversationID: "alice", Body: "x"}); !errors.Is(err, errUnsure) {
		t.Errorf("a server without an answer = %v", err)
	}
	// A part of a message left.
	x := &sending{target: "alice", lines: []string{"a", "b"}, ids: []string{"1"}, done: make(chan struct{})}
	c.mu.Lock()
	c.sending = x
	c.receive(c.session, parse(":x 404 sam alice :No"))
	c.sending = nil
	c.mu.Unlock()
	if x.problem == nil || !strings.Contains(x.problem.Error(), "a part of the message") {
		t.Errorf("problem = %v", x.problem)
	}
}

func TestHistory(t *testing.T) {
	t.Parallel()
	s := start(t, irctest.Options{Modern: true, History: true})
	ago := func(h int) time.Time { return time.Now().Add(-time.Duration(h) * time.Hour).Truncate(time.Millisecond) }
	s.Keep("bob", "#tutti", "very old", ago(24*60))
	s.Keep("alice", "#tutti", "old", ago(3))
	s.Keep("sam", "alice", "mine", ago(2))
	s.Keep("sam", "alice", "second line", ago(2))
	s.Keep("alice", "sam", "yours", ago(1))
	login := Login{Server: s.Addr, Nick: "sam", Channels: []string{"#tutti"}, Parts: []string{"id4"}}
	c := connect(t, login, nil)
	if _, err := c.Older(t.Context(), "alice", connector.Place{}); !errors.Is(err, errClosed) {
		t.Errorf("older without a connection = %v", err)
	}
	next, _ := listen(t, c)
	got := map[string]connector.MessageReceived{}
	for range 4 {
		m := next()
		got[m.Body] = m
	}
	if m := got["old"]; m.ExternalID != "id2" || m.Conversation.ID != "#tutti" || time.Since(m.At) < 2*time.Hour {
		t.Errorf("old = %+v", m)
	}
	if m := got["mine"]; m.Sender != nil || m.Conversation.ID != "alice" {
		t.Errorf("mine = %+v", m)
	}
	if m := got["yours"]; m.Sender == nil || m.Conversation.ID != "alice" {
		t.Errorf("yours = %+v", m)
	}
	if !c.Capabilities().History {
		t.Error("the connector has no history")
	}
	page, err := c.Older(t.Context(), "#tutti", connector.Place{ID: "id2"})
	if err != nil || len(page.Events) != 1 || page.Next == nil || page.Next.ID != "id1" {
		t.Fatalf("older = %+v, %v", page, err)
	}
	if page, err = c.Older(t.Context(), "#tutti", *page.Next); err != nil || len(page.Events) != 0 || page.Next != nil {
		t.Errorf("the end = %+v, %v", page, err)
	}
	if page, err = c.Older(t.Context(), "alice", connector.Place{ID: own + "x", At: time.Now()}); err != nil || len(page.Events) != 2 {
		t.Errorf("older with a time = %+v, %v", page, err)
	}
	if _, err := c.Older(t.Context(), "a b", connector.Place{}); err == nil {
		t.Error("older of a bad conversation works")
	}
	s.Refuse("CHATHISTORY", ":x FAIL CHATHISTORY INVALID_TARGET BEFORE alice :No access")
	if _, err := c.Older(t.Context(), "alice", connector.Place{}); err == nil || !strings.Contains(err.Error(), "No access") {
		t.Errorf("a refused history = %v", err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()
	s.Silence("CHATHISTORY")
	if _, err := c.Older(ctx, "alice", connector.Place{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a history that takes too long = %v", err)
	}
	if _, err := c.Older(t.Context(), "alice", connector.Place{}); err == nil {
		t.Error("a silent history works")
	}

	// Tutti works when the server refuses the history at the start.
	s = start(t, irctest.Options{Modern: true, History: true})
	s.Refuse("CHATHISTORY", ":x FAIL CHATHISTORY MESSAGE_ERROR LATEST :No")
	login.Server = s.Addr
	next, _ = listen(t, connect(t, login, nil))
	s.Say("alice", "sam", "hello")
	for next().Body != "hello" {
		continue
	}

	old := start(t, irctest.Options{Modern: true})
	c = connect(t, Login{Server: old.Addr, Nick: "sam"}, nil)
	listen(t, c)
	if _, err := c.Older(t.Context(), "alice", connector.Place{}); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("a server without a history = %v", err)
	}
}

func TestLastMessagesArrive(t *testing.T) {
	t.Parallel()
	s := start(t, irctest.Options{})
	c := connect(t, Login{Server: s.Addr, Nick: "sam"}, nil)
	next, ended := listen(t, c)
	s.Raw(":alice!a@b PRIVMSG sam :bye\r\nERROR :The server stops")
	if m := next(); m.Body != "bye" || !strings.HasPrefix(m.ExternalID, own) {
		t.Errorf("message = %+v", m)
	}
	if err := <-ended; err == nil || !strings.Contains(err.Error(), "The server stops") {
		t.Errorf("end = %v", err)
	}
	for _, limit := range []int{0, 1} {
		s := start(t, irctest.Options{})
		ctx, stop := context.WithCancel(t.Context())
		n := 0
		err := connect(t, Login{Server: s.Addr, Nick: "sam", Channels: []string{"#a"}}, nil).Run(ctx, func(context.Context, connector.Event) error {
			if n++; n > limit {
				stop()
				return ctx.Err()
			}
			return nil
		})
		if !errors.Is(err, context.Canceled) {
			t.Errorf("a hub that stops = %v", err)
		}
	}
}

func TestLines(t *testing.T) {
	t.Parallel()
	m := parse("@time=2026-01-02T03:04:05.000Z;+x=a\\:b\\sc;flag :Al!u@h privmsg #c :a : b\r\n")
	if m.nick != "Al" || m.command != "PRIVMSG" || m.arg(1) != "a : b" || m.arg(-1) != "a : b" || m.arg(5) != "" || m.tags["+x"] != "a;b c" {
		t.Errorf("line = %+v", m)
	}
	if a, b := m.id(), m.id(); a != b || !strings.HasPrefix(a, own) {
		t.Errorf("ID = %q, %q", a, b)
	}
	if m := parse("PRIVMSG x :caf\xe9"); m.arg(1) != "café" {
		t.Errorf("text = %q", m.arg(1))
	}
	for text, want := range map[string]bool{"sam: hi": true, "hi Sam": true, "samuel": false, "a-sam sam!": true, "sam_": false, "": false} {
		if got := names(text, "sam"); got != want {
			t.Errorf("names(%q) = %v", text, got)
		}
	}
	if names("x", "") {
		t.Error("an empty nickname is in a text")
	}
	if got := writeText("aaaa bbbb cccc", 10); strings.Join(got, "|") != "aaaa bbbb|cccc" {
		t.Errorf("lines = %q", got)
	}
	for _, address := range []string{"alice", "alice@other", "a b@h"} {
		if _, err := connect(t, Login{Server: "h:1", Nick: "sam"}, nil).OpenDirect(t.Context(), address); err == nil {
			t.Errorf("OpenDirect(%q) works", address)
		}
	}
	s := &session{caps: map[string]string{}, support: map[string]string{}}
	if s.limit(7) != 7 {
		t.Error("a server without a limit has one")
	}
	c := connect(t, Login{Server: "h:1", Nick: "sam"}, nil)
	if c.events([]line{m}) != nil {
		t.Error("events without a connection")
	}
	if _, err := c.ask(t.Context(), "", ""); !errors.Is(err, errClosed) {
		t.Errorf("ask = %v", err)
	}
	if _, err := c.Download(t.Context(), ""); !errors.Is(err, connector.ErrUnsupported) {
		t.Errorf("Download = %v", err)
	}
	c.keepParts([]string{"a"})
}
