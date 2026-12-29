package hub

import (
	"context"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// located is a message and its place. personID is empty for a team.
type located struct {
	*tuttiv1.Message
	personID string
}

func (h *Hub) message(ctx context.Context, id string) (located, error) {
	target, err := h.q.GetMessageTarget(ctx, db.GetMessageTargetParams{OwnerID: h.ownerID, ID: id})
	if err != nil {
		return located{}, found(err, "message")
	}
	messages, err := h.loadMessages(ctx, []string{id})
	if err != nil {
		return located{}, err
	}
	if len(messages) == 0 {
		return located{}, found(pgx.ErrNoRows, "message")
	}
	if target.TeamID != nil {
		target.PersonID = ""
	}
	return located{messages[0], target.PersonID}, nil
}

// visibleMessage refuses a message of a hidden chat.
func (h *Hub) visibleMessage(ctx context.Context, id string) (located, error) {
	m, err := h.message(ctx, id)
	if err != nil {
		return m, err
	}
	return m, h.guard(ctx, m.personID, m.TeamId)
}

// chatTitle returns the name of the chat of a message.
func (h *Hub) chatTitle(ctx context.Context, m located) (string, error) {
	if m.TeamId != "" {
		t, err := h.q.GetTeam(ctx, db.GetTeamParams{OwnerID: h.ownerID, ID: m.TeamId})
		return t.Name, err
	}
	p, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: m.personID})
	return p.Name, err
}

// GetThread implements the API.
func (h *Hub) GetThread(ctx context.Context, r *tuttiv1.GetThreadRequest) (*tuttiv1.GetThreadResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.GetThreadResponse, error) { return h.getThread(ctx, r.MessageId) })
}

func (h *Hub) getThread(ctx context.Context, messageID string) (*tuttiv1.GetThreadResponse, error) {
	m, err := h.visibleMessage(ctx, messageID)
	if err != nil {
		return nil, err
	}
	id := m.ThreadId
	if id == "" {
		id = m.Id
	}
	ids, err := h.q.ListThreadMessages(ctx, db.ListThreadMessagesParams{OwnerID: h.ownerID, ThreadID: id})
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.GetThreadResponse{Chat: &tuttiv1.GetThreadResponse_PersonId{PersonId: m.personID}}
	if m.TeamId != "" {
		res.Chat = &tuttiv1.GetThreadResponse_TeamId{TeamId: m.TeamId}
	}
	if res.Title, err = h.chatTitle(ctx, m); err != nil {
		return nil, err
	}
	res.Messages, err = h.loadMessages(ctx, ids)
	return res, err
}

// ListThreads implements the API.
func (h *Hub) ListThreads(ctx context.Context, r *tuttiv1.ListThreadsRequest) (*tuttiv1.ListThreadsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListThreadsResponse, error) {
		ids, err := h.listThreads(ctx, db.ListThreadsParams{OwnerID: h.ownerID, OnlyUnread: r.OnlyUnread, OnlyMine: r.OnlyMine || r.OnlyUnread})
		if err != nil {
			return nil, err
		}
		res := &tuttiv1.ListThreadsResponse{}
		for _, id := range ids {
			t, err := h.getThread(ctx, id)
			if err != nil {
				return nil, err
			}
			if n := len(t.Messages); n > 3 {
				t.Messages = append(t.Messages[:1:1], t.Messages[n-2:]...)
			}
			res.Threads = append(res.Threads, t)
		}
		return res, nil
	})
}

// listThreads returns the threads that this request can see.
func (h *Hub) listThreads(ctx context.Context, which db.ListThreadsParams) ([]string, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := h.q.ListThreads(ctx, which)
	if err != nil || len(hidden) == 0 {
		return ids, err
	}
	out := ids[:0]
	for _, id := range ids {
		m, err := h.message(ctx, id)
		if err != nil {
			return nil, err
		}
		if !hidden[m.personID] && !hidden[m.TeamId] {
			out = append(out, id)
		}
	}
	return out, nil
}

// SearchMessages implements the API.
func (h *Hub) SearchMessages(ctx context.Context, r *tuttiv1.SearchMessagesRequest) (*tuttiv1.SearchMessagesResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.SearchMessagesResponse, error) {
		return h.searchMessages(ctx, r.Query)
	})
}

func (h *Hub) searchMessages(ctx context.Context, query string) (*tuttiv1.SearchMessagesResponse, error) {
	res := &tuttiv1.SearchMessagesResponse{}
	if len(query) > 500 {
		return nil, invalid("the question is too long")
	}
	s := core.ParseSearch(query)
	if s.Empty() {
		return res, nil
	}
	options, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	find := h.hiddenNow
	if options.HiddenNotInSearch {
		find = h.allHidden
	}
	hidden, err := find(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := h.q.SearchMessages(ctx, db.SearchMessagesParams{
		OwnerID: h.ownerID, Patterns: s.Patterns(), Networks: list(s.Networks), FromMe: s.FromMe,
		FromName: s.FromPattern(), HasFile: s.HasFile, Hidden: list(slices.Collect(maps.Keys(hidden))),
	})
	if err != nil {
		return nil, err
	}
	res.Messages, err = h.locate(ctx, ids)
	return res, err
}

// locate returns messages of different chats, with the name of each chat.
func (h *Hub) locate(ctx context.Context, ids []string) ([]*tuttiv1.FoundMessage, error) {
	var out []*tuttiv1.FoundMessage
	for _, id := range ids {
		m, err := h.message(ctx, id)
		if err != nil {
			return nil, err
		}
		f := &tuttiv1.FoundMessage{Message: m.Message, Chat: &tuttiv1.FoundMessage_PersonId{PersonId: m.personID}}
		if m.TeamId != "" {
			f.Chat = &tuttiv1.FoundMessage_TeamId{TeamId: m.TeamId}
		}
		if f.Title, err = h.chatTitle(ctx, m); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}
