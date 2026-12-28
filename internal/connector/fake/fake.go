// Package fake simulates a network. It needs no account, so agents and tests
// can use every feature of Tutti.
package fake

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// Sent is a message that left on the network.
type Sent struct {
	Network        string
	ConversationID string
	To             []string
	Body           string
	Group          bool
}

// Log records the messages of all the fake networks in order.
type Log struct {
	mu   sync.Mutex
	sent []Sent
}

func (l *Log) add(s Sent) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sent = append(l.sent, s)
}

// All returns a copy of the log.
func (l *Log) All() []Sent {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Sent(nil), l.sent...)
}

type group struct {
	title   string
	members []connector.Contact
}

// Network is one simulated network.
type Network struct {
	id   string
	caps connector.Capabilities
	log  *Log
	// AnswerAfter is the time before a simulated person answers a call.
	answerAfter time.Duration
	events      chan connector.Event

	mu       sync.Mutex
	sendErr  string
	delay    time.Duration
	groups   map[string]group
	contacts map[string]connector.Contact
	calls    map[string]context.CancelFunc
}

var _ connector.Connector = (*Network)(nil)

// New creates a network. All networks that share a log appear in one order.
func New(id string, caps connector.Capabilities, log *Log, answerAfter time.Duration) *Network {
	return &Network{
		id: id, caps: caps, log: log, answerAfter: answerAfter,
		events:   make(chan connector.Event, 256),
		groups:   map[string]group{},
		contacts: map[string]connector.Contact{},
		calls:    map[string]context.CancelFunc{},
	}
}

// Defaults returns one fake for each network of Tutti.
func Defaults(answerAfter time.Duration) ([]*Network, *Log) {
	log := &Log{}
	caps := map[string]connector.Capabilities{
		"whatsapp": {Groups: true, Calls: true},
		"sms":      {Calls: true},
		"telegram": {Groups: true, Calls: true},
		"email":    {},
		"slack":    {Groups: true},
		"teams":    {Groups: true},
	}
	var out []*Network
	for _, n := range core.Networks {
		out = append(out, New(n.ID, caps[n.ID], log, answerAfter))
	}
	return out, log
}

// Network implements connector.Connector.
func (n *Network) Network() string { return n.id }

// Capabilities implements connector.Connector.
func (n *Network) Capabilities() connector.Capabilities { return n.caps }

// Run implements connector.Connector.
func (n *Network) Run(ctx context.Context, sink connector.Sink) error {
	if err := sink(ctx, connector.Connected{}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e := <-n.events:
			for sink(ctx, e) != nil {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(50 * time.Millisecond):
				}
			}
		}
	}
}

func directID(address string) string { return "direct:" + address }

// OpenDirect implements connector.Connector.
func (n *Network) OpenDirect(_ context.Context, address string) (string, error) {
	return directID(address), nil
}

// SetBehavior makes later sends fail (when sendErr is not empty) or wait.
func (n *Network) SetBehavior(sendErr string, delay time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sendErr, n.delay = sendErr, delay
}

// Send implements connector.Connector. Like many real networks, it echoes the
// message back as an event.
func (n *Network) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	n.mu.Lock()
	sendErr, delay := n.sendErr, n.delay
	g, isGroup := n.groups[m.ConversationID]
	n.mu.Unlock()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(delay):
	}
	if sendErr != "" {
		return "", errors.New(sendErr)
	}
	sent := Sent{Network: n.id, ConversationID: m.ConversationID, Body: m.Body, Group: isGroup}
	conv := connector.Conversation{ID: m.ConversationID}
	if isGroup {
		conv.Title, conv.Members = g.title, g.members
		for _, c := range g.members {
			sent.To = append(sent.To, c.Address)
		}
	} else {
		address, ok := strings.CutPrefix(m.ConversationID, "direct:")
		if !ok {
			return "", fmt.Errorf("unknown conversation %q", m.ConversationID)
		}
		peer := n.contact(address)
		conv.Peer, sent.To = &peer, []string{address}
	}
	n.log.add(sent)
	id := uuid.NewString()
	n.events <- connector.MessageReceived{
		Conversation: conv, ExternalID: id, Ref: m.Ref, Body: m.Body, At: time.Now(),
	}
	return id, nil
}

func (n *Network) contact(address string) connector.Contact {
	n.mu.Lock()
	defer n.mu.Unlock()
	if c, ok := n.contacts[address]; ok {
		return c
	}
	return connector.Contact{Address: address, Name: address}
}

func (n *Network) remember(c connector.Contact) connector.Contact {
	n.mu.Lock()
	defer n.mu.Unlock()
	if c.Name == "" {
		c.Name = c.Address
		if old, ok := n.contacts[c.Address]; ok {
			return old
		}
	}
	n.contacts[c.Address] = c
	return c
}

// CreateGroup implements connector.Connector.
func (n *Network) CreateGroup(_ context.Context, title string, addresses []string) (string, error) {
	members := make([]connector.Contact, len(addresses))
	for i, a := range addresses {
		members[i] = n.contact(a)
	}
	return n.AddGroup(title, members)
}

// AddGroup simulates a group that exists already.
func (n *Network) AddGroup(title string, members []connector.Contact) (string, error) {
	if !n.caps.Groups {
		return "", connector.ErrUnsupported
	}
	for i := range members {
		members[i] = n.remember(members[i])
	}
	id := "group:" + uuid.NewString()
	n.mu.Lock()
	defer n.mu.Unlock()
	n.groups[id] = group{title: title, members: members}
	return id, nil
}

// Receive simulates a message from another person. An empty groupID means the
// direct conversation.
func (n *Network) Receive(from connector.Contact, groupID, body string) (connector.MessageReceived, error) {
	from = n.remember(from)
	conv := connector.Conversation{ID: directID(from.Address), Peer: &from}
	if groupID != "" {
		n.mu.Lock()
		g, ok := n.groups[groupID]
		n.mu.Unlock()
		if !ok {
			return connector.MessageReceived{}, fmt.Errorf("unknown group %q", groupID)
		}
		conv = connector.Conversation{ID: groupID, Title: g.title, Members: g.members}
	}
	e := connector.MessageReceived{
		Conversation: conv, Sender: &from, ExternalID: uuid.NewString(), Body: body, At: time.Now(),
	}
	n.events <- e
	return e, nil
}

// Emit delivers any event, for example to repeat one.
func (n *Network) Emit(e connector.Event) { n.events <- e }

// PlaceCall implements connector.Connector. The person answers after a delay.
func (n *Network) PlaceCall(_ context.Context, callID, _ string) error {
	if !n.caps.Calls {
		return connector.ErrUnsupported
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.sendErr != "" {
		return errors.New(n.sendErr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	n.calls[callID] = cancel
	go func() {
		select {
		case <-ctx.Done():
		case <-time.After(n.answerAfter):
			n.events <- connector.CallChanged{CallID: callID, State: core.Connected, At: time.Now()}
		}
	}()
	return nil
}

// ReceiveCall simulates an incoming call.
func (n *Network) ReceiveCall(from connector.Contact) (string, error) {
	if !n.caps.Calls {
		return "", connector.ErrUnsupported
	}
	from = n.remember(from)
	id := uuid.NewString()
	n.mu.Lock()
	n.calls[id] = func() {}
	n.mu.Unlock()
	n.events <- connector.CallReceived{CallID: id, From: from, At: time.Now()}
	return id, nil
}

// AnswerCall implements connector.Connector.
func (n *Network) AnswerCall(_ context.Context, callID string) error {
	n.mu.Lock()
	_, ok := n.calls[callID]
	n.mu.Unlock()
	if !ok {
		return fmt.Errorf("unknown call %q", callID)
	}
	n.events <- connector.CallChanged{CallID: callID, State: core.Connected, At: time.Now()}
	return nil
}

// EndCall implements connector.Connector.
func (n *Network) EndCall(_ context.Context, callID string) error {
	n.mu.Lock()
	cancel, ok := n.calls[callID]
	delete(n.calls, callID)
	n.mu.Unlock()
	if !ok {
		return fmt.Errorf("unknown call %q", callID)
	}
	cancel()
	n.events <- connector.CallChanged{CallID: callID, State: core.Ended, At: time.Now()}
	return nil
}
