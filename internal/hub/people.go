package hub

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// ListTopics implements the API.
func (h *Hub) ListTopics(ctx context.Context, _ *tuttiv1.ListTopicsRequest) (*tuttiv1.ListTopicsResponse, error) {
	rows, err := h.q.ListTopics(ctx, ownerID)
	res := &tuttiv1.ListTopicsResponse{}
	for _, r := range rows {
		res.Topics = append(res.Topics, &tuttiv1.Topic{Id: r.ID, Name: r.Name})
	}
	return res, err
}

// CreateTopic implements the API. A name that exists returns the same topic.
func (h *Hub) CreateTopic(ctx context.Context, r *tuttiv1.CreateTopicRequest) (*tuttiv1.CreateTopicResponse, error) {
	name := strings.TrimSpace(r.Name)
	if name == "" || len(name) > 100 {
		return nil, invalid("the topic name must have 1 to 100 characters")
	}
	t, err := h.q.CreateTopic(ctx, db.CreateTopicParams{ID: newID(), OwnerID: ownerID, Name: name})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.CreateTopicResponse{Topic: &tuttiv1.Topic{Id: t.ID, Name: t.Name}}, nil
}

// SetTopicRule implements the API.
func (h *Hub) SetTopicRule(ctx context.Context, r *tuttiv1.SetTopicRuleRequest) (*tuttiv1.SetTopicRuleResponse, error) {
	if _, err := h.connector(r.Network); err != nil {
		return nil, err
	}
	if _, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: ownerID, ID: r.PersonId}); err != nil {
		return nil, found(err, "person")
	}
	var err error
	if r.TopicId == "" {
		err = h.q.DeleteTopicRule(ctx, db.DeleteTopicRuleParams{OwnerID: ownerID, PersonID: r.PersonId, Network: r.Network})
	} else {
		if _, err := h.q.GetTopic(ctx, db.GetTopicParams{OwnerID: ownerID, ID: r.TopicId}); err != nil {
			return nil, found(err, "topic")
		}
		err = h.q.SetTopicRule(ctx, db.SetTopicRuleParams{OwnerID: ownerID, PersonID: r.PersonId, Network: r.Network, TopicID: r.TopicId})
	}
	if err != nil {
		return nil, err
	}
	h.bus.chat(r.PersonId, "")
	return &tuttiv1.SetTopicRuleResponse{}, nil
}

// SetMessageTopic implements the API.
func (h *Hub) SetMessageTopic(ctx context.Context, r *tuttiv1.SetMessageTopicRequest) (*tuttiv1.SetMessageTopicResponse, error) {
	p := db.SetMessageTopicParams{OwnerID: ownerID, ID: r.MessageId}
	if !r.UseRule {
		p.TopicIsManual, p.TopicID = true, optional(r.TopicId)
		if r.TopicId != "" {
			if _, err := h.q.GetTopic(ctx, db.GetTopicParams{OwnerID: ownerID, ID: r.TopicId}); err != nil {
				return nil, found(err, "topic")
			}
		}
	}
	if _, err := h.q.SetMessageTopic(ctx, p); err != nil {
		return nil, found(err, "message")
	}
	h.messageChanged(ctx, r.MessageId)
	return &tuttiv1.SetMessageTopicResponse{}, nil
}

// ListMergeSuggestions implements the API.
func (h *Hub) ListMergeSuggestions(ctx context.Context, _ *tuttiv1.ListMergeSuggestionsRequest) (*tuttiv1.ListMergeSuggestionsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListMergeSuggestionsResponse, error) {
		return h.listMergeSuggestions(ctx)
	})
}

func (h *Hub) listMergeSuggestions(ctx context.Context) (*tuttiv1.ListMergeSuggestionsResponse, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListMergeCandidates(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	fromContacts, err := h.q.ListContactCandidates(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	type candidate struct {
		pair   [2]string
		reason string
	}
	// The best reasons come first: the same address, the same contact, and
	// then only the same name.
	var strong, medium, weak []candidate
	for _, r := range rows {
		pair := [2]string{r.KeepID, r.MergeID}
		switch {
		case r.Phone != "":
			strong = append(strong, candidate{pair, "same phone number: " + r.Phone})
		case r.Email != "":
			strong = append(strong, candidate{pair, "same email address: " + r.Email})
		default:
			weak = append(weak, candidate{pair, "same name"})
		}
	}
	for _, r := range fromContacts {
		medium = append(medium, candidate{[2]string{r.KeepID, r.MergeID}, "one person in your contacts: " + r.Name})
	}
	res := &tuttiv1.ListMergeSuggestionsResponse{}
	seen := map[[2]string]bool{}
	for _, c := range slices.Concat(strong, medium, weak) {
		pair := c.pair
		if seen[pair] || hidden[pair[0]] || hidden[pair[1]] {
			continue
		}
		seen[pair] = true
		persons, err := h.persons(ctx, pair[:])
		if err != nil {
			return nil, err
		}
		res.Suggestions = append(res.Suggestions, &tuttiv1.MergeSuggestion{
			Keep: persons[pair[0]], Merge: persons[pair[1]], Reason: c.reason,
		})
	}
	return res, nil
}

// DismissMergeSuggestion implements the API.
func (h *Hub) DismissMergeSuggestion(ctx context.Context, r *tuttiv1.DismissMergeSuggestionRequest) (*tuttiv1.DismissMergeSuggestionResponse, error) {
	if _, err := h.persons(ctx, []string{r.PersonId, r.OtherPersonId}); err != nil {
		return nil, err
	}
	err := h.q.DismissMerge(ctx, db.DismissMergeParams{OwnerID: ownerID, A: r.PersonId, B: r.OtherPersonId})
	h.bus.directory()
	return &tuttiv1.DismissMergeSuggestionResponse{}, err
}

// MergePersons implements the API.
func (h *Hub) MergePersons(ctx context.Context, r *tuttiv1.MergePersonsRequest) (*tuttiv1.MergePersonsResponse, error) {
	if r.KeepPersonId == r.MergePersonId {
		return nil, invalid("select two different persons")
	}
	if err := h.guard(ctx, r.KeepPersonId, r.MergePersonId); err != nil {
		return nil, err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return nil, err
	}
	id := newID()
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		locked, err := q.LockPersons(ctx, db.LockPersonsParams{OwnerID: ownerID, Ids: []string{r.KeepPersonId, r.MergePersonId}})
		if err != nil {
			return err
		}
		if len(locked) != 2 {
			return found(pgx.ErrNoRows, "person")
		}
		moved, err := q.MoveIdentities(ctx, db.MoveIdentitiesParams{ToPersonID: r.KeepPersonId, OwnerID: ownerID, FromPersonID: r.MergePersonId})
		if err != nil {
			return err
		}
		if err := q.CopyTopicRules(ctx, db.CopyTopicRulesParams{ToPersonID: r.KeepPersonId, OwnerID: ownerID, FromPersonID: r.MergePersonId}); err != nil {
			return err
		}
		// A merge must never show a hidden chat.
		if flags[r.MergePersonId].Hidden && !flags[r.KeepPersonId].Hidden {
			keep := flags[r.KeepPersonId]
			err := q.SetChatFlags(ctx, db.SetChatFlagsParams{
				OwnerID: ownerID, ChatID: r.KeepPersonId, Pinned: keep.Pinned, Archived: keep.Archived, Hidden: true,
			})
			if err != nil {
				return err
			}
		}
		if err := q.SetMergedInto(ctx, db.SetMergedIntoParams{OwnerID: ownerID, ID: r.MergePersonId, MergedInto: &r.KeepPersonId}); err != nil {
			return err
		}
		return q.CreateMerge(ctx, db.CreateMergeParams{
			ID: id, OwnerID: ownerID, KeptPersonID: r.KeepPersonId, MergedPersonID: r.MergePersonId, IdentityIds: moved,
		})
	})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.MergePersonsResponse{MergeId: id}, nil
}

// ListMerges implements the API.
func (h *Hub) ListMerges(ctx context.Context, _ *tuttiv1.ListMergesRequest) (*tuttiv1.ListMergesResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListMergesResponse, error) { return h.listMerges(ctx) })
}

func (h *Hub) listMerges(ctx context.Context) (*tuttiv1.ListMergesResponse, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListMerges(ctx, ownerID)
	res := &tuttiv1.ListMergesResponse{}
	for _, r := range rows {
		if !hidden[r.KeptPersonID] {
			res.Merges = append(res.Merges, &tuttiv1.Merge{
				Id: r.ID, KeptPersonId: r.KeptPersonID, KeptName: r.KeptName, MergedName: r.MergedName,
			})
		}
	}
	return res, err
}

// UndoMerge implements the API.
func (h *Hub) UndoMerge(ctx context.Context, r *tuttiv1.UndoMergeRequest) (*tuttiv1.UndoMergeResponse, error) {
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return nil, err
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		m, err := q.LockMerge(ctx, db.LockMergeParams{OwnerID: ownerID, ID: r.MergeId})
		if err != nil {
			return found(err, "merge")
		}
		if err := h.guard(ctx, m.KeptPersonID); err != nil {
			return err
		}
		kept, err := q.LockPersons(ctx, db.LockPersonsParams{OwnerID: ownerID, Ids: []string{m.KeptPersonID}})
		if err != nil {
			return err
		}
		if len(kept) == 0 {
			return precondition("undo the later merge first")
		}
		// The two chats were hidden as one, so both stay hidden.
		if flags[m.KeptPersonID].Hidden {
			f := flags[m.MergedPersonID]
			err := q.SetChatFlags(ctx, db.SetChatFlagsParams{
				OwnerID: ownerID, ChatID: m.MergedPersonID, Pinned: f.Pinned, Archived: f.Archived, Hidden: true,
			})
			if err != nil {
				return err
			}
		}
		if err := q.MoveIdentitiesByID(ctx, db.MoveIdentitiesByIDParams{ToPersonID: m.MergedPersonID, OwnerID: ownerID, Ids: m.IdentityIds}); err != nil {
			return err
		}
		if err := q.SetMergedInto(ctx, db.SetMergedIntoParams{OwnerID: ownerID, ID: m.MergedPersonID}); err != nil {
			return err
		}
		return q.MarkMergeUndone(ctx, db.MarkMergeUndoneParams{OwnerID: ownerID, ID: m.ID})
	})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.UndoMergeResponse{}, nil
}
