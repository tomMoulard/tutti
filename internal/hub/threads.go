package hub

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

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
	if err := h.guard(ctx, m.personID, m.TeamId); err != nil {
		return m, err
	}
	return m, h.guardSpace(ctx, m.AccountId)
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

// ListThreads implements the API. Each thread shows its first message and its
// last two answers. The work does not grow with the number of the threads.
func (h *Hub) ListThreads(ctx context.Context, r *tuttiv1.ListThreadsRequest) (*tuttiv1.ListThreadsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListThreadsResponse, error) {
		chats, err := h.onlyChats(ctx, r.PersonId, r.TeamId)
		if err != nil {
			return nil, err
		}
		ids, targets, err := h.listThreads(ctx, r.OnlyUnread, r.OnlyMine || r.OnlyUnread, chats)
		if err != nil {
			return nil, err
		}
		threads := make([]string, len(ids))
		for i, id := range ids {
			threads[i] = cmp.Or(value(targets[id].ThreadID), id)
		}
		ends, err := h.q.ListThreadEnds(ctx, db.ListThreadEndsParams{OwnerID: h.ownerID, Ids: list(threads)})
		if err != nil {
			return nil, err
		}
		shown, all := map[string][]string{}, slices.Clone(threads)
		for _, e := range ends { // The newest first.
			shown[e.ThreadID] = append([]string{e.ID}, shown[e.ThreadID]...)
			all = append(all, e.ID)
		}
		messages, err := h.loadMessages(ctx, all)
		if err != nil {
			return nil, err
		}
		byID := make(map[string]*tuttiv1.Message, len(messages))
		for _, m := range messages {
			byID[m.Id] = m
		}
		res := &tuttiv1.ListThreadsResponse{}
		for i, id := range ids {
			target := targets[id]
			t := &tuttiv1.GetThreadResponse{Chat: &tuttiv1.GetThreadResponse_PersonId{PersonId: target.PersonID}, Title: target.Title}
			if target.TeamID != nil {
				t.Chat = &tuttiv1.GetThreadResponse_TeamId{TeamId: *target.TeamID}
			}
			for _, id := range append([]string{threads[i]}, shown[threads[i]]...) {
				if m := byID[id]; m != nil {
					t.Messages = append(t.Messages, m)
				}
			}
			res.Threads = append(res.Threads, t)
		}
		return res, nil
	})
}

// targets returns the chat of each message, with one query for all of them.
// The person is empty for a message of a team.
func (h *Hub) targets(ctx context.Context, ids []string) (map[string]db.ListMessageTargetsRow, error) {
	out := make(map[string]db.ListMessageTargetsRow, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := h.q.ListMessageTargets(ctx, db.ListMessageTargetsParams{OwnerID: h.ownerID, Ids: ids})
	for _, r := range rows {
		if r.TeamID != nil {
			r.PersonID = ""
		}
		out[r.ID] = r
	}
	return out, err
}

// listThreads returns the threads that this request can see, the newest
// first, and their chats. Without a chat, the threads are of all of them.
func (h *Hub) listThreads(ctx context.Context, onlyUnread, onlyMine bool, onlyChats []string) ([]string, map[string]db.ListMessageTargetsRow, error) {
	unseen, err := h.unseen(ctx)
	if err != nil {
		return nil, nil, err
	}
	// The queries remove the hidden chats, so their limit counts only the
	// threads that the user sees.
	hidden := unseen.list()
	var ids []string
	if onlyUnread {
		ids, err = h.q.ListUnreadThreads(ctx, db.ListUnreadThreadsParams{OwnerID: h.ownerID, OnlyChats: onlyChats, Hidden: hidden, Closed: unseen.closed})
	} else {
		ids, err = h.q.ListThreads(ctx, db.ListThreadsParams{OwnerID: h.ownerID, OnlyMine: onlyMine, OnlyChats: onlyChats, Hidden: hidden, Closed: unseen.closed})
	}
	if err != nil {
		return nil, nil, err
	}
	targets, err := h.targets(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	out := ids[:0]
	for _, id := range ids {
		if t, ok := targets[id]; ok && !unseen.chats[t.PersonID] && !unseen.chats[value(t.TeamID)] {
			out = append(out, id)
		}
	}
	return out, targets, nil
}

// SearchMessages implements the API.
func (h *Hub) SearchMessages(ctx context.Context, r *tuttiv1.SearchMessagesRequest) (*tuttiv1.SearchMessagesResponse, error) {
	return snapshot(lookWhere(ctx, r), h, func(ctx context.Context) (*tuttiv1.SearchMessagesResponse, error) {
		return h.searchMessages(ctx, r)
	})
}

func (h *Hub) searchMessages(ctx context.Context, r *tuttiv1.SearchMessagesRequest) (*tuttiv1.SearchMessagesResponse, error) {
	if len(r.Query) > 500 {
		return nil, invalid("the question is too long")
	}
	options, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	s := core.ParseSearch(r.Query, time.Now().In(location(options)))
	res := &tuttiv1.SearchMessagesResponse{Words: s.Words}
	if s.Empty() {
		return res, nil
	}
	unseen, err := h.unseen(ctx)
	if err != nil {
		return nil, err
	}
	chats, err := h.onlyChats(ctx, r.PersonId, r.TeamId)
	if err != nil {
		return nil, err
	}
	if options.HiddenNotInSearch && len(chats) == 0 {
		hidden, err := h.allHidden(ctx)
		if err != nil {
			return nil, err
		}
		maps.Copy(unseen.chats, hidden)
	}
	limit := min(r.Limit, 1000)
	if limit <= 0 {
		limit = 50
	}
	params := db.SearchMessagesParams{
		OwnerID: h.ownerID, Patterns: s.Patterns(), Networks: list(s.Networks), FromMe: s.FromMe, FromName: s.FromPattern(),
		HasFile: s.HasFile, Since: s.Since, OnlyChats: chats, Hidden: unseen.list(), Closed: unseen.closed, MaxRows: limit,
	}
	var rows []db.SearchMessagesRow
	if word := s.IndexPattern(); word != "" {
		var byWord []db.SearchMessagesByWordRow
		byWord, err = h.q.SearchMessagesByWord(ctx, db.SearchMessagesByWordParams{
			OwnerID: h.ownerID, Word: word, Patterns: params.Patterns, Networks: params.Networks, FromMe: params.FromMe, FromName: params.FromName,
			HasFile: params.HasFile, Since: params.Since, OnlyChats: chats, Hidden: params.Hidden, Closed: params.Closed, MaxRows: limit,
		})
		for _, row := range byWord {
			rows = append(rows, db.SearchMessagesRow(row))
		}
	} else {
		rows, err = h.q.SearchMessages(ctx, params)
	}
	if err != nil {
		return nil, err
	}
	files, err := h.q.SearchFiles(ctx, db.SearchFilesParams{
		OwnerID: h.ownerID, Patterns: params.Patterns, Networks: params.Networks, FromMe: params.FromMe, FromName: params.FromName,
		Since: params.Since, OnlyChats: chats, Hidden: params.Hidden, Closed: params.Closed, MaxRows: limit,
	})
	if err != nil {
		return nil, err
	}
	if len(rows)+len(files) == 0 {
		return res, h.explainNothing(ctx, options, chats, unseen, res)
	}
	var ids []string
	for _, row := range rows {
		ids, res.MessagesTotal = append(ids, row.ID), row.Total
	}
	for _, f := range files {
		ids, res.FilesTotal = append(ids, f.MessageID), f.Total
	}
	slices.Sort(ids)
	all, err := h.locate(ctx, slices.Compact(ids))
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*tuttiv1.FoundMessage, len(all))
	for _, m := range all {
		byID[m.Message.Id] = m
	}
	for _, row := range rows {
		res.Messages = append(res.Messages, byID[row.ID])
	}
	for _, f := range files {
		res.Files = append(res.Files, &tuttiv1.FoundFile{FileId: f.ID, Found: byID[f.MessageID]})
	}
	return res, nil
}

// explainNothing tells how far back a search without a result went, and which
// networks still give their old messages.
func (h *Hub) explainNothing(ctx context.Context, s *tuttiv1.Settings, chats []string, without unseen, res *tuttiv1.SearchMessagesResponse) error {
	oldest, err := h.q.OldestMessage(ctx, db.OldestMessageParams{OwnerID: h.ownerID, OnlyChats: chats, Hidden: without.list(), Closed: without.closed})
	if err != nil {
		return err
	}
	for _, at := range oldest {
		res.Oldest = timestamppb.New(at)
	}
	links, err := h.linksOf(ctx, chats)
	for _, x := range links {
		running := h.importState(s, x) == tuttiv1.ImportState_IMPORT_STATE_RUNNING
		if running && !slices.Contains(res.Importing, x.network) {
			res.Importing = append(res.Importing, x.network)
		}
	}
	return err
}

// linksOf returns the accounts of openLinks on the networks of these chats. No
// chat keeps all of them.
func (h *Hub) linksOf(ctx context.Context, chats []string) ([]*link, error) {
	links, err := h.openLinks(ctx)
	if err != nil || len(chats) == 0 {
		return links, err
	}
	networks, err := h.q.ListChatNetworks(ctx, db.ListChatNetworksParams{OwnerID: h.ownerID, Chats: chats, Closed: []string{}})
	return slices.DeleteFunc(links, func(x *link) bool {
		return !slices.ContainsFunc(networks, func(n db.ListChatNetworksRow) bool { return n.Network == x.network })
	}), err
}

// locate returns messages of different chats, with the name of each chat. One
// query gives the chats and one load gives all the messages: each message
// alone needs about 9 queries.
func (h *Hub) locate(ctx context.Context, ids []string) ([]*tuttiv1.FoundMessage, error) {
	chats, err := h.targets(ctx, ids)
	if err != nil {
		return nil, err
	}
	messages, err := h.loadMessages(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []*tuttiv1.FoundMessage
	for _, m := range messages {
		chat := chats[m.Id]
		f := &tuttiv1.FoundMessage{Message: m, Chat: &tuttiv1.FoundMessage_PersonId{PersonId: chat.PersonID}, Title: chat.Title}
		if chat.TeamID != nil {
			f.Chat = &tuttiv1.FoundMessage_TeamId{TeamId: *chat.TeamID}
		}
		out = append(out, f)
	}
	return out, nil
}
