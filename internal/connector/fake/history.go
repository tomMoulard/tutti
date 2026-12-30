package fake

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/tomMoulard/tutti/internal/connector"
)

// pageSize is small, so that a test sees more than one page.
const pageSize = 3

// ReceiveOld puts a message in the history of a conversation. Tutti finds it
// only when it reads the history.
func (n *Network) ReceiveOld(from connector.Contact, groupID string, e connector.MessageReceived) (connector.MessageReceived, error) {
	e, err := n.complete(from, groupID, e)
	if err != nil {
		return e, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.old = append(n.old, e)
	slices.SortStableFunc(n.old, func(a, b connector.MessageReceived) int { return a.At.Compare(b.At) })
	return e, nil
}

// complete gives a message its conversation, its sender, and its ID.
func (n *Network) complete(from connector.Contact, groupID string, e connector.MessageReceived) (connector.MessageReceived, error) {
	from = n.remember(from)
	conv, err := n.conversation(from, groupID)
	if err != nil {
		return e, err
	}
	e.Conversation, e.Sender, e.ExternalID = conv, &from, uuid.NewString()
	if e.Timer == 0 {
		e.Timer = n.timer(conv.ID)
	}
	for i := range e.Files {
		if e.Files[i].Once && len(e.Files[i].Data) == 0 {
			continue // The network does not give the content of this file.
		}
		e.Files[i] = n.store(e.Files[i])
	}
	return e, nil
}

// recent returns the part of the history that Run reads by itself.
func (n *Network) recent() []connector.Event {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []connector.Event
	for _, e := range n.old {
		if !n.Before(e.At) {
			out = append(out, e)
		}
	}
	return out
}

// Older implements connector.Historian.
func (n *Network) Older(_ context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.caps.History {
		return connector.Page{}, connector.ErrUnsupported
	}
	if n.broken != nil {
		return connector.Page{}, n.broken
	}
	var found []connector.MessageReceived
	for _, e := range n.old {
		if e.Conversation.ID == conversationID && e.At.Before(before.At) {
			found = append(found, e)
		}
	}
	page := found[max(0, len(found)-pageSize):]
	var out connector.Page
	for _, e := range page {
		out.Events = append(out.Events, e)
	}
	if len(found) > len(page) {
		out.Next = &connector.Place{ID: page[0].ExternalID, At: page[0].At}
	}
	return out, nil
}

// Break ends the connection with a problem, until the next call with nil.
func (n *Network) Break(problem error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.broken = problem
	close(n.changed)
	n.changed = make(chan struct{})
}

func (n *Network) health() (changed <-chan struct{}, problem error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.changed, n.broken
}

// deliver repeats an event until the hub accepts it.
func deliver(ctx context.Context, sink connector.Sink, e connector.Event) error {
	for sink(ctx, e) != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return nil
}
