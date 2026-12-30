package irc

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

// Run implements connector.Connector. One goroutine reads the connection and
// never waits for the hub, because a send needs the answers of the server.
func (c *Connector) Run(ctx context.Context, sink connector.Sink) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	s, err := c.login.dial(ctx, c.dial)
	if err != nil {
		return err
	}
	defer s.close()
	if err := s.register(c.login, false); err != nil {
		return err
	}
	// From now on, the end of ctx leaves the server with QUIT, see close.
	if !s.stop() {
		return ctx.Err()
	}
	s.stop = context.AfterFunc(ctx, func() { _ = s.conn.SetWriteDeadline(time.Now().Add(quitWait)) })
	c.mu.Lock()
	c.session, c.waiting = s, nil
	clear(c.channels)
	c.history = s.has(historyCap) && s.has("batch") && s.has("server-time") && s.has("message-tags") && s.has("echo-message")
	readsBack := c.history
	c.mu.Unlock()
	defer c.end()
	if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
		return err
	}
	if err := s.join(c.login.Channels); err != nil {
		return err
	}
	ended := make(chan error, 1)
	s.reading = make(chan struct{})
	go func() {
		defer close(s.reading)
		ended <- c.listen(s)
	}()
	if readsBack {
		go c.readHistory(ctx)
	}
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	flush := func() error {
		c.mu.Lock()
		events := c.waiting
		c.waiting = nil
		c.mu.Unlock()
		for _, e := range events {
			if err := connector.Deliver(ctx, sink, e); err != nil {
				return err
			}
			c.told(e)
		}
		return nil
	}
	for {
		if err := flush(); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-ended:
			return cmp.Or(flush(), err) // The server does not give them again.
		case <-c.wake:
		case <-ping.C:
			c.mu.Lock()
			nick := s.nick
			c.mu.Unlock()
			lines := []string{"PING :tutti"}
			if nick != c.login.Nick { // An old connection had the nickname.
				lines = append(lines, "NICK "+c.login.Nick)
			}
			if err := s.write(lines...); err != nil {
				return err
			}
		}
	}
}

// join enters the channels with few lines, because a server closes the
// connection of a client that sends many lines at once.
func (s *session) join(channels []string) error {
	for text := ""; len(channels) > 0 || text != ""; {
		if len(channels) > 0 && len(text)+len(channels[0]) < 400 {
			text += "," + channels[0]
			channels = channels[1:]
			continue
		}
		if err := s.write("JOIN " + text[1:]); err != nil {
			return err
		}
		text = ""
	}
	return nil
}

// end stops everything that waits for the server.
func (c *Connector) end() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.session = nil
	if x := c.sending; x != nil {
		x.finish(errUnsure)
	}
	if r := c.request; r != nil {
		r.finish(errClosed)
	}
}

func (x *sending) finish(problem error) {
	select {
	case <-x.done:
	default:
		if x.problem == nil {
			x.problem = problem
		}
		close(x.done)
	}
}

func (r *request) finish(err error) {
	if !r.closed {
		r.closed, r.err = true, err
		close(r.done)
	}
}

func (c *Connector) listen(s *session) error {
	for {
		m, err := s.read()
		if err != nil {
			return err
		}
		c.mu.Lock()
		c.receive(s, m)
		c.mu.Unlock()
	}
}

// refuses tells if a line is an error for the message that leaves now. Each
// server has its own numbers, so all the errors that name the target count.
func (x *sending) refuses(m line) bool {
	switch code := m.command; {
	case code == "FAIL":
		return m.arg(0) == "PRIVMSG"
	case code == "411" || code == "412" || code == "417":
		return true // They name no target.
	case len(code) != 3 || code >= "431" && code <= "438": // An error of a nickname.
		return false
	case code >= "400" && code <= "599" || code == "707" || code == "716":
		return fold(m.arg(1)) == fold(x.target)
	}
	return false
}

// joinErrors are the numbers of a channel that does not accept the user. After
// 470, the server put the user in a different channel.
var joinErrors = []string{"403", "405", "437", "470", "471", "473", "474", "475", "476", "477", "489"}

// receive changes the state after one line. The caller holds the lock.
func (c *Connector) receive(s *session, m line) {
	if c.record(m) {
		return
	}
	mine := fold(m.nick) == fold(s.nick)
	name := fold(m.arg(0))
	switch m.command {
	case "PRIVMSG", "NOTICE":
		c.message(s, m)
	case "PONG":
		if x := c.sending; x != nil && m.arg(-1) == x.token {
			x.answered = true
			if !s.has("echo-message") || len(x.ids) == len(x.lines) || x.problem != nil {
				x.finish(nil)
				return
			}
			// A program between Tutti and the server can answer before the
			// server repeats the message.
			time.AfterFunc(echoWait, func() {
				c.mu.Lock()
				defer c.mu.Unlock()
				problem := errUnsure
				if len(x.ids) > 0 {
					problem = fmt.Errorf("the IRC server confirmed only %d of the %d lines of the message: look at it before you send it again", len(x.ids), len(x.lines))
				}
				x.finish(problem)
			})
		}
	case "NICK":
		if mine {
			s.nick = m.arg(0)
		}
		for _, in := range c.channels {
			if _, ok := in.members[fold(m.nick)]; ok {
				delete(in.members, fold(m.nick))
				in.members[name] = m.arg(0)
			}
		}
	case "JOIN":
		if mine {
			c.channels[name] = &channel{name: m.arg(0), members: map[string]string{}}
		}
		if in := c.channels[name]; in != nil {
			in.members[fold(m.nick)] = m.nick
		}
	case "PART":
		c.leave(name, fold(m.nick), mine)
	case "KICK":
		c.leave(name, fold(m.arg(1)), fold(m.arg(1)) == fold(s.nick))
	case "QUIT":
		for _, in := range c.channels {
			delete(in.members, fold(m.nick))
		}
	case "353": // The people of a channel, with the marks of their rights.
		if in := c.channels[fold(m.arg(2))]; in != nil {
			for nick := range strings.FieldsSeq(m.arg(3)) {
				nick = strings.TrimLeft(nick, "~&@%+!")
				in.members[fold(nick)] = nick
			}
		}
	case "366":
		c.joined(fold(m.arg(1)))
	default:
		if x := c.sending; x != nil && x.problem == nil && x.refuses(m) {
			x.problem = fmt.Errorf("the IRC server refused the message: %s", m.arg(-1))
			if len(x.ids) > 0 {
				x.problem = fmt.Errorf("the IRC server refused a part of the message, and sent the lines before it: %s", m.arg(-1))
			}
			if x.answered {
				x.finish(nil)
			}
		} else if name := fold(m.arg(1)); slices.Contains(joinErrors, m.command) && c.channels[name] == nil {
			c.refused(name, m)
		}
	}
}

func (c *Connector) leave(name, nick string, mine bool) {
	if mine {
		delete(c.channels, name)
	} else if in := c.channels[name]; in != nil {
		delete(in.members, nick)
	}
}

// refused tells the user, in the chat of the channel, why it stays empty. The
// hub keeps one message for each reason.
func (c *Connector) refused(name string, m line) {
	i := slices.IndexFunc(c.login.Channels, func(x string) bool { return fold(x) == name })
	if i < 0 {
		return
	}
	text, _ := readText(m.arg(-1))
	c.push(connector.MessageReceived{
		Conversation: c.conversation(name, c.login.Channels[i]), ExternalID: own + "refused-" + m.command + "-" + name,
		Body: "[You are not in this channel. The server answered: " + text + "]", At: time.Now(), Seen: true, Notice: true,
	})
}

const joinedID = own + "joined-"

// told remembers that the user has the first message of a channel. Without this,
// it comes again after the user deleted the old messages.
func (c *Connector) told(e connector.Event) {
	m, ok := e.(connector.MessageReceived)
	if !ok || !strings.HasPrefix(m.ExternalID, joinedID) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.login.Joined = append(slices.Clone(c.login.Joined), m.Conversation.ID)
	c.keep()
}

// joined gives a chat to a new channel. Without this message, the user cannot
// write in a channel where nobody writes.
func (c *Connector) joined(name string) {
	in := c.channels[name]
	if in == nil || in.known {
		return
	}
	in.known = true
	if slices.Contains(c.login.Joined, name) {
		return
	}
	c.push(connector.MessageReceived{
		Conversation: c.conversation(name, name), ExternalID: joinedID + name, Body: "[You joined this channel]", At: time.Now(), Seen: true, Notice: true,
	})
}

// services are the programs of a server. Their answers are not for a chat.
var services = []string{"nickserv", "chanserv", "memoserv", "operserv", "hostserv", "botserv", "saslserv", "global"}

// message handles a message from now, or the echo of a message of the user.
func (c *Connector) message(s *session, m line) {
	if x := c.sending; x != nil && m.tags["batch"] == "" && fold(m.nick) == fold(s.nick) && fold(m.arg(0)) == fold(x.target) && len(x.ids) < len(x.lines) && m.command == "PRIVMSG" {
		if len(x.ids) == 0 {
			x.at = m.at()
		}
		if x.ids = append(x.ids, m.id()); x.answered && len(x.ids) == len(x.lines) {
			x.finish(nil)
		}
		return
	}
	if e, ok := c.event(s, m); ok {
		c.push(e)
	}
}

// event changes a line to a message of Tutti.
func (c *Connector) event(s *session, m line) (connector.MessageReceived, bool) {
	var none connector.MessageReceived
	text, ok := readText(m.arg(1))
	id := m.id()
	if !ok || !strings.Contains(m.mask, "!") || slices.Contains(services, fold(m.nick)) || slices.Contains(c.login.Parts, id) || text == "" {
		return none, false // The server itself has no "!" in its name.
	}
	mine := fold(m.nick) == fold(s.nick)
	place, name := m.arg(0), m.arg(0)
	// A message for the people with a right in a channel, for example "@#tutti".
	if rest := strings.TrimLeft(place, "~&@%+"); isChannel(rest) && rest != place {
		place, name = rest, rest
	}
	if !isChannel(place) {
		if !mine && (fold(place) != fold(s.nick)) {
			return none, false // For example "$$*", a message to all the server.
		}
		if !mine {
			place, name = m.nick, m.nick
		}
	}
	at := m.at()
	e := connector.MessageReceived{Conversation: c.conversation(place, name), ExternalID: id, Body: text, At: at}
	if !mine {
		sender := c.contact(m.nick)
		e.Sender = &sender
		e.Mentioned = isChannel(place) && names(text, s.nick)
	}
	return e, true
}

// record keeps the lines of the history, which come in a batch.
func (c *Connector) record(m line) bool {
	r := c.request
	switch batch, in := m.tags["batch"]; {
	case m.command == "BATCH" && strings.HasPrefix(m.arg(0), "+"):
		if r != nil && r.batch == "" && (m.arg(1) == r.kind || m.arg(1) == "draft/"+r.kind) {
			r.batch = m.arg(0)[1:]
		}
		return true
	case m.command == "BATCH":
		if r != nil && r.batch != "" && m.arg(0) == "-"+r.batch {
			r.finish(nil)
		}
		return true
	case m.command == "FAIL" && m.arg(0) == "CHATHISTORY":
		if r != nil {
			r.finish(fmt.Errorf("the IRC server refused its history: %s", m.arg(-1)))
		}
		return true
	case in && r != nil && r.batch == batch:
		r.lines = append(r.lines, m)
		return true
	}
	return false // A batch of a different kind has news from now.
}

// ask requests a part of the history, and returns its lines.
func (c *Connector) ask(ctx context.Context, kind, command string) ([]line, error) {
	c.historyMu.Lock()
	defer c.historyMu.Unlock()
	r := &request{kind: kind, done: make(chan struct{})}
	c.mu.Lock()
	s := c.session
	if s != nil {
		c.request = r
	}
	c.mu.Unlock()
	if s == nil {
		return nil, errClosed
	}
	defer func() {
		c.mu.Lock()
		c.request = nil
		c.mu.Unlock()
	}()
	if err := s.write("CHATHISTORY " + command); err != nil {
		return nil, errClosed
	}
	select {
	case <-r.done:
		return r.lines, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(answerTime):
		return nil, errors.New("the IRC server does not give its history")
	}
}

func stamp(at time.Time) string { return "timestamp=" + at.UTC().Format("2006-01-02T15:04:05.000Z") }

// events changes the lines of the history to events, the oldest first.
func (c *Connector) events(lines []line) []connector.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []connector.Event
	if c.session == nil {
		return nil
	}
	for _, m := range lines {
		if m.command != "PRIVMSG" && m.command != "NOTICE" {
			continue
		}
		if e, ok := c.event(c.session, m); ok {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b connector.Event) int {
		return a.(connector.MessageReceived).At.Compare(b.(connector.MessageReceived).At)
	})
	return out
}

// readHistory gives the last messages of the channels and of the people.
func (c *Connector) readHistory(ctx context.Context) {
	places := slices.Clone(c.login.Channels)
	now := time.Now()
	people, err := c.ask(ctx, "chathistory-targets", fmt.Sprintf("TARGETS %s %s %d", stamp(now.Add(time.Minute)), stamp(now.Add(-c.Age())), maxPeople))
	if err != nil {
		slog.Warn("read the people of the IRC history", "error", err)
	}
	for _, m := range people {
		if m.arg(0) == "TARGETS" && !isChannel(m.arg(1)) && goodNick.MatchString(m.arg(1)) {
			places = append(places, m.arg(1))
		}
	}
	for _, place := range places {
		c.mu.Lock()
		s := c.session
		c.mu.Unlock()
		if s == nil || ctx.Err() != nil {
			return
		}
		lines, err := c.ask(ctx, "chathistory", fmt.Sprintf("LATEST %s * %d", place, s.limit(c.Limit(lastMessages, longMessages))))
		if err != nil {
			slog.Warn("read the last messages of IRC", "error", err)
			continue
		}
		events := slices.DeleteFunc(c.events(lines), func(e connector.Event) bool { return c.Before(e.(connector.MessageReceived).At) })
		c.mu.Lock()
		c.push(events...)
		c.mu.Unlock()
	}
}

// Older implements connector.Historian.
func (c *Connector) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	c.mu.Lock()
	s, history := c.session, c.history
	c.mu.Unlock()
	switch {
	case s == nil:
		return out, errClosed
	case !history:
		return out, connector.ErrUnsupported
	case !goodNick.MatchString(conversationID) && !goodChannel.MatchString(conversationID):
		return out, errors.New("this is not a conversation of IRC")
	}
	place := stamp(before.At)
	types := s.support["MSGREFTYPES"]
	if before.ID != "" && !strings.HasPrefix(before.ID, own) && (types == "" || slices.Contains(strings.Split(types, ","), "msgid")) {
		place = "msgid=" + before.ID
	}
	lines, err := c.ask(ctx, "chathistory", fmt.Sprintf("BEFORE %s %s %d", conversationID, place, s.limit(olderPage)))
	if err != nil {
		return out, err
	}
	out.Events = c.events(lines)
	if len(out.Events) > 0 {
		first := out.Events[0].(connector.MessageReceived)
		out.Next = &connector.Place{ID: first.ExternalID, At: first.At}
	}
	return out, nil
}
