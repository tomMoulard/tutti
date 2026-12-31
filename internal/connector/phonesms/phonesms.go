// Package phonesms connects the SMS of an Android phone that runs the app of
// Tutti. The app reads and sends them, and keeps a connection to the hub for it.
package phonesms

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

var (
	errAway    = errors.New("the phone does not answer: make sure that it has a connection, and that Android permits the SMS of Tutti")
	errUnknown = errors.New("the phone did not tell if the SMS left, so it is possibly sent")
)

// olderPage is the number of messages of one answer to Older.
const olderPage = 50

// Connector is one phone.
type Connector struct {
	connector.Period

	phones *Phones
	key    string

	mu sync.Mutex
	// line is the connection of the phone, or nil.
	line *line
	// arrived closes when the phone connects.
	arrived chan struct{}
	// missed counts the runs that waited in vain since the last connection.
	missed int
	// sink is set while the connector runs with a phone.
	sink connector.Sink
	// waiting are the jobs that the phone did not take, and taken the other ones.
	waiting []*job
	taken   map[string]*job

	// telling gives one message at a time to the sink.
	telling sync.Mutex
}

// job is one order with its answer.
type job struct {
	order

	taken  chan struct{}
	answer chan result
}

var (
	_ connector.Connector = (*Connector)(nil)
	_ connector.Finder    = (*Connector)(nil)
	_ connector.Historian = (*Connector)(nil)
	_ connector.Forgetter = (*Connector)(nil)
)

// Network implements connector.Connector.
func (*Connector) Network() string { return "sms" }

// Capabilities implements connector.Connector.
func (*Connector) Capabilities() connector.Capabilities {
	return connector.Capabilities{Numbers: true, History: true}
}

// Run implements connector.Connector. The state of the account tells after two
// runs that the phone is away. The next run then waits until it comes back.
func (c *Connector) Run(ctx context.Context, sink connector.Sink) error {
	limit := c.phones.times.Away
	if c.missed >= 2 {
		limit = 0
	}
	l := c.await(ctx, limit)
	if l == nil {
		c.missed++
		return cmp.Or(ctx.Err(), errAway)
	}
	c.missed = 0
	if err := sink(ctx, connector.Connected{}); err != nil {
		return err
	}
	c.listenWith(sink)
	defer c.listenWith(nil)
	// A phone that changes its network has a new connection some seconds later.
	for ; l != nil; l = c.await(ctx, c.phones.times.Change) {
		l.wake()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-l.ctx.Done():
		}
	}
	return cmp.Or(ctx.Err(), errAway)
}

// await returns the open connection of the phone. It returns nil after the
// limit, and zero is no limit.
func (c *Connector) await(ctx context.Context, limit time.Duration) *line {
	if limit > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	for {
		c.mu.Lock()
		l, arrived := c.line, c.arrived
		c.mu.Unlock()
		if l != nil && l.ctx.Err() == nil {
			return l
		}
		select {
		case <-arrived:
		case <-ctx.Done():
			return nil
		}
	}
}

func (c *Connector) listenWith(sink connector.Sink) {
	c.telling.Lock() // The sink of a run gets nothing after its end.
	defer c.telling.Unlock()
	c.sink = sink
}

// tell gives the messages of the phone to the hub. After an error, the phone
// gives them again.
func (c *Connector) tell(ctx context.Context, r report) error {
	c.telling.Lock()
	defer c.telling.Unlock()
	if c.sink == nil {
		return errors.New("the hub does not listen now")
	}
	for _, m := range r.Messages {
		if err := c.sink(ctx, m.event(r.Region)); err != nil {
			return err
		}
	}
	return nil
}

// ask gives an order to the phone. When the phone does not take it, it is
// certain that nothing occurs. Nobody gives an order two times.
func (c *Connector) ask(ctx context.Context, o order) (result, error) {
	j := &job{order: o, taken: make(chan struct{}), answer: make(chan result, 1)}
	c.offer(j)
	defer c.forget(j)
	if !c.isTaken(ctx, j) && c.withdraw(j) {
		return result{}, connector.NotSent(cmp.Or(ctx.Err(), errAway))
	}
	select {
	case r := <-j.answer:
		return r, nil
	case <-ctx.Done():
		return result{}, ctx.Err()
	case <-time.After(c.phones.times.Answer):
		return result{}, errUnknown
	}
}

func (c *Connector) offer(j *job) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waiting = append(c.waiting, j)
	if c.line != nil {
		c.line.wake()
	}
}

// isTaken waits until the phone takes the order. A phone that is too slow has a
// dead connection. When it does not come back, the run ends too, so the hub
// knows that the network is away and keeps the message.
func (c *Connector) isTaken(ctx context.Context, j *job) bool {
	for _, limit := range []time.Duration{c.phones.times.Take, 2 * c.phones.times.Change} {
		select {
		case <-j.taken:
			return true
		case <-ctx.Done():
			return false
		case <-time.After(limit):
			c.hangUp()
		}
	}
	return false
}

func (c *Connector) hangUp() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.line != nil {
		c.line.end()
	}
}

// withdraw returns false when the phone has the order already.
func (c *Connector) withdraw(j *job) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := slices.Index(c.waiting, j)
	if i < 0 {
		return false
	}
	c.waiting = slices.Delete(c.waiting, i, i+1)
	return true
}

func (c *Connector) forget(j *job) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.taken, j.ID)
}

// take gives the orders that wait to the phone.
func (c *Connector) take() []order {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]order, len(c.waiting))
	for i, j := range c.waiting {
		out[i] = j.order
		c.taken[j.ID] = j
		close(j.taken)
	}
	c.waiting = nil
	return out
}

func (c *Connector) finish(from report) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range from.Results {
		r.region = from.Region
		if j := c.taken[r.ID]; j != nil { // Nobody waits for a late answer.
			j.answer <- r
			delete(c.taken, r.ID)
		}
	}
}

// OpenDirect implements connector.Connector. A number is its own conversation.
func (*Connector) OpenDirect(_ context.Context, address string) (string, error) {
	return cmp.Or(core.NormalizePhone(address), address), nil
}

// FindNumber implements connector.Finder. Each phone gets SMS.
func (*Connector) FindNumber(_ context.Context, phone string) (connector.Contact, error) {
	return connector.Contact{Address: phone, Phone: phone}, nil
}

// Send implements connector.Connector.
func (c *Connector) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	r, err := c.ask(ctx, order{ID: m.Ref, To: m.ConversationID, Body: m.Body})
	if err != nil {
		return "", err
	}
	if r.Error != "" {
		err := errors.New(r.Error)
		if r.Unsure {
			return "", err
		}
		return "", connector.NotSent(err)
	}
	if r.Message == nil { // The phone sent it, but does not find it in its list.
		return m.Ref, nil
	}
	return r.Message.id(), nil
}

// Older implements connector.Historian.
func (c *Connector) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	r, err := c.ask(ctx, order{ID: rand.Text(), To: conversationID, Before: before.At.UnixMilli(), Limit: olderPage})
	if err != nil {
		return connector.Page{}, err
	}
	var page connector.Page
	for _, m := range slices.Backward(r.Messages) {
		// The phone compares only the last digits of two numbers.
		if e := m.event(r.region); e.Conversation.ID == conversationID {
			page.Events = append(page.Events, e)
		}
	}
	if len(r.Messages) == olderPage {
		oldest := r.Messages[olderPage-1]
		page.Next = &connector.Place{ID: oldest.id(), At: time.UnixMilli(oldest.At)}
	}
	return page, nil
}

// Forget implements connector.Forgetter. The phone then stops too.
func (c *Connector) Forget(context.Context) error {
	c.phones.remove(c)
	return nil
}

// React implements connector.Connector.
func (*Connector) React(context.Context, connector.Reaction) error { return connector.ErrUnsupported }

// MarkRead implements connector.Connector. Android permits it only to its own app for SMS.
func (*Connector) MarkRead(context.Context, string, string) error { return connector.ErrUnsupported }

// Typing implements connector.Connector.
func (*Connector) Typing(context.Context, string) error { return connector.ErrUnsupported }

// Download implements connector.Connector.
func (*Connector) Download(context.Context, string) ([]byte, error) {
	return nil, connector.ErrUnsupported
}

// CreateGroup implements connector.Connector.
func (*Connector) CreateGroup(context.Context, string, []string) (string, error) {
	return "", connector.ErrUnsupported
}

// PlaceCall implements connector.Connector.
func (*Connector) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

// AnswerCall implements connector.Connector.
func (*Connector) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

// EndCall implements connector.Connector.
func (*Connector) EndCall(context.Context, string) error { return connector.ErrUnsupported }
