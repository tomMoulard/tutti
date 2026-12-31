package irc

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	maxMembers = 50 // A large channel has thousands of people.
	maxLines   = 20
	maxParts   = 500
	// At each start, Tutti reads the last messages again, when the server has
	// them. The second number is for a longer period.
	lastMessages, longMessages = 100, 500
	olderPage                  = 100
	maxPeople                  = 50
	// lineSize is the limit of the protocol, and maskSize is the longest name
	// that the server can put before a message.
	lineSize, maskSize = 510, 80
)

// The times of a send. A server removes a person who writes too fast. A test
// changes them.
var (
	burst      = 4
	pace       = time.Second
	answerTime = 30 * time.Second
	// echoWait is the time for the copies of a message after the answer to PING.
	echoWait = 5 * time.Second
	// comeBack is the time that a message waits for a new connection.
	comeBack = 5 * time.Second
)

var (
	errClosed = errors.New("Tutti is not connected to the IRC server")                                                                //nolint:staticcheck // Tutti is a name.
	errUnsure = errors.New("the IRC server did not confirm the message, so it is possibly sent: look at it before you send it again") //nolint:staticcheck // It is a sentence for the user.
)

// channel is a channel that the user is in.
type channel struct {
	name    string
	members map[string]string // The nicknames, by their simple form.
	known   bool              // Tutti has a chat for it.
}

// sending is the message that leaves now. The server answers in the order of
// the commands, so its answer to a PING comes after an error.
type sending struct {
	target, token string
	lines         []string
	ids           []string
	at            time.Time
	answered      bool // The answer to the PING came.
	problem       error
	done          chan struct{}
}

// request is a request for the history.
type request struct {
	kind   string // The kind of its batch.
	batch  string
	lines  []line
	err    error
	closed bool
	done   chan struct{}
}

// Connector is one IRC account.
type Connector struct {
	connector.Period

	login Login
	dial  connector.Dial
	save  func(json.RawMessage) error
	wake  chan struct{}

	sendMu, historyMu sync.Mutex // One of each at a time.

	mu       sync.Mutex
	session  *session
	channels map[string]*channel
	waiting  []connector.Event
	sending  *sending
	request  *request
	n        int
	history  bool
}

var (
	_ connector.Connector = (*Connector)(nil)
	_ connector.Historian = (*Connector)(nil)
)

func newConnector(l Login, dial connector.Dial, save func(json.RawMessage) error) *Connector {
	return &Connector{login: l, dial: dial, save: save, wake: make(chan struct{}, 1), channels: map[string]*channel{}}
}

// Network implements connector.Connector.
func (*Connector) Network() string { return "irc" }

// Capabilities implements connector.Connector. IRC has only text.
func (c *Connector) Capabilities() connector.Capabilities {
	c.mu.Lock()
	defer c.mu.Unlock()
	return connector.Capabilities{History: c.history}
}

// CreateGroup implements connector.Connector.
func (*Connector) CreateGroup(context.Context, string, []string) (string, error) {
	return "", connector.ErrUnsupported
}

// React implements connector.Connector.
func (*Connector) React(context.Context, connector.Reaction) error { return connector.ErrUnsupported }

// MarkRead implements connector.Connector.
func (*Connector) MarkRead(context.Context, string, string) error { return connector.ErrUnsupported }

// Typing implements connector.Connector.
func (*Connector) Typing(context.Context, string) error { return connector.ErrUnsupported }

// Download implements connector.Connector.
func (*Connector) Download(context.Context, string) ([]byte, error) {
	return nil, connector.ErrUnsupported
}

// PlaceCall implements connector.Connector.
func (*Connector) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

// AnswerCall implements connector.Connector.
func (*Connector) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

// EndCall implements connector.Connector.
func (*Connector) EndCall(context.Context, string) error { return connector.ErrUnsupported }

// contact describes a person. Two servers can have the same nickname, so the
// server is a part of the address.
func (c *Connector) contact(nick string) connector.Contact {
	return connector.Contact{Address: fold(nick) + "@" + c.login.host(), Name: nick}
}

// OpenDirect implements connector.Connector. The ID of a direct conversation is
// the nickname, and the ID of a channel is its name.
func (c *Connector) OpenDirect(_ context.Context, address string) (string, error) {
	nick, ok := strings.CutSuffix(address, "@"+c.login.host())
	if !ok || !goodNick.MatchString(nick) {
		return "", fmt.Errorf("%q is not a person of this IRC server", address)
	}
	return fold(nick), nil
}

func isChannel(name string) bool { return name != "" && strings.ContainsAny(name[:1], "#&+!") }

// push gives an event to Run. The caller holds the lock.
func (c *Connector) push(events ...connector.Event) {
	c.waiting = append(c.waiting, events...)
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// Send implements connector.Connector. Each line of the text is one message of
// IRC, and Tutti waits until the server accepted all of them.
func (c *Connector) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	target := m.ConversationID
	if !goodNick.MatchString(target) && !goodChannel.MatchString(target) {
		return "", errors.New("this is not a conversation of IRC")
	}
	if len(m.Files) > 0 {
		return "", connector.ErrUnsupported
	}
	lines := writeText(m.Body, lineSize-maskSize-len(":  PRIVMSG  :")-len(target)-len(action)-1)
	switch {
	case len(lines) == 0:
		return "", errors.New("the message is empty")
	case len(lines) > maxLines:
		return "", fmt.Errorf("IRC sends a text line by line, and this one has %d lines: %d is the maximum", len(lines), maxLines)
	}
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	c.await(ctx)
	c.mu.Lock()
	s := c.session
	c.n++
	x := &sending{target: target, token: fmt.Sprintf("tutti-%d", c.n), lines: lines, done: make(chan struct{})}
	if s != nil {
		c.sending = x
	}
	c.mu.Unlock()
	if s == nil {
		return "", connector.NotSent(errClosed)
	}
	defer func() {
		c.mu.Lock()
		c.sending = nil
		c.mu.Unlock()
	}()
	for i, text := range lines {
		if i >= burst {
			select {
			case <-x.done: // The connection ended.
			case <-ctx.Done():
				return "", errUnsure
			case <-time.After(pace):
			}
		}
		if err := s.write("PRIVMSG " + target + " :" + text); err != nil {
			return "", errUnsure
		}
	}
	if err := s.write("PING :" + x.token); err != nil {
		return "", errUnsure
	}
	select {
	case <-x.done:
	case <-ctx.Done():
		return "", errUnsure
	case <-time.After(answerTime):
		return "", errUnsure
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if x.problem != nil {
		return "", x.problem
	}
	if len(x.ids) == 0 { // The server does not repeat the message.
		x.at = time.Now()
		sent := line{nick: s.nick, params: []string{target, lines[0]}, tags: map[string]string{"time": x.at.Format(time.RFC3339Nano)}}
		x.ids = []string{sent.id()}
	}
	c.push(connector.MessageReceived{Conversation: c.conversation(target, target), ExternalID: x.ids[0], Ref: m.Ref, Body: m.Body, At: x.at, Seen: true})
	c.keepParts(x.ids[1:])
	return x.ids[0], nil
}

// await waits for a connection for a short time. Nothing leaves before it.
func (c *Connector) await(ctx context.Context) {
	for end := time.Now().Add(comeBack); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(20 * time.Millisecond) {
		c.mu.Lock()
		s := c.session
		c.mu.Unlock()
		if s != nil {
			return
		}
	}
}

// keepParts stores the IDs of the other lines of a message. Without them, the
// history gives each line one more time. The caller holds the lock.
func (c *Connector) keepParts(ids []string) {
	if len(ids) == 0 {
		return
	}
	c.login.Parts = append(slices.Clone(c.login.Parts), ids...)
	c.login.Parts = c.login.Parts[max(0, len(c.login.Parts)-maxParts):]
	c.keep()
}

// keep stores the login. The caller holds the lock.
func (c *Connector) keep() {
	if text, err := json.Marshal(c.login); err == nil && c.save != nil { //nolint:gosec // The hub encrypts the login.
		// The worst result of a problem here is a message that comes two times.
		_ = c.save(text)
	}
}

// conversation describes a conversation. The caller holds the lock.
func (c *Connector) conversation(id, name string) connector.Conversation {
	out := connector.Conversation{ID: fold(id)}
	if !isChannel(id) {
		peer := c.contact(name)
		out.Peer = &peer
		return out
	}
	out.Title = name
	if in := c.channels[out.ID]; in != nil {
		out.Title = in.name
		for _, simple := range slices.Sorted(maps.Keys(in.members)) {
			if simple != fold(c.nick()) && len(out.Members) < maxMembers {
				out.Members = append(out.Members, c.contact(in.members[simple]))
			}
		}
		out.Partial = len(in.members) > maxMembers+1 // The owner is also in the channel.
	}
	return out
}

// nick is the present nickname. The caller holds the lock.
func (c *Connector) nick() string {
	if c.session == nil {
		return c.login.Nick
	}
	return cmp.Or(c.session.nick, c.login.Nick)
}
