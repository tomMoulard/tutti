package hub

import (
	"context"
	"sync"

	"connectrpc.com/connect"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
)

// bus tells the connected clients what changed. It holds no data, so a lost
// event is repaired by a new subscription.
type bus struct {
	mu   sync.Mutex
	subs map[chan *tuttiv1.SubscribeResponse]struct{}
}

func (b *bus) subscribe() (chan *tuttiv1.SubscribeResponse, func()) {
	ch := make(chan *tuttiv1.SubscribeResponse, 64)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.subs == nil {
		b.subs = map[chan *tuttiv1.SubscribeResponse]struct{}{}
	}
	b.subs[ch] = struct{}{}
	return ch, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
	}
}

// publish never blocks. A client that is too slow loses its subscription, and
// then loads everything again.
func (b *bus) publish(e *tuttiv1.SubscribeResponse) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- e:
		default:
			delete(b.subs, ch)
			close(ch)
		}
	}
}

func (b *bus) chat(personID, teamID string) {
	b.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_CHAT, PersonId: personID, TeamId: teamID})
}

// typingEnds tells that a message arrived, so its author does not write now.
func (b *bus) typingEnds(personID, teamID string) {
	b.publish(&tuttiv1.SubscribeResponse{
		Kind: tuttiv1.ChangeKind_CHANGE_KIND_TYPING, PersonId: personID, TeamId: teamID, Typing: &tuttiv1.Typing{},
	})
}

func (b *bus) directory() {
	b.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_DIRECTORY})
}

// Subscribe implements the API.
func (h *Hub) Subscribe(ctx context.Context, _ *tuttiv1.SubscribeRequest, stream *connect.ServerStream[tuttiv1.SubscribeResponse]) error {
	ch, stop := h.bus.subscribe()
	defer stop()
	if err := stream.Send(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_READY}); err != nil {
		return err
	}
	// This device can have a picture that a different device waits for.
	for _, id := range h.pictures.wanted() {
		if err := stream.Send(&tuttiv1.SubscribeResponse{PictureWanted: id}); err != nil {
			return err
		}
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case e, ok := <-ch:
			if !ok {
				return connect.NewError(connect.CodeUnavailable, context.DeadlineExceeded)
			}
			if err := stream.Send(e); err != nil {
				return err
			}
		}
	}
}

func (b *bus) account() {
	b.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_ACCOUNT})
}

func (b *bus) photo() {
	b.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_PHOTO})
}

func (b *bus) activity() {
	b.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_ACTIVITY})
}
