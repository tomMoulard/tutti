package hub

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const defaultLimit = 200

// ListNetworks implements the API.
func (h *Hub) ListNetworks(context.Context, *tuttiv1.ListNetworksRequest) (*tuttiv1.ListNetworksResponse, error) {
	res := &tuttiv1.ListNetworksResponse{}
	for _, id := range h.links.networks() {
		info, _ := core.FindNetwork(id)
		c, err := h.connector(id)
		if err != nil {
			continue // It disconnected just now.
		}
		caps := c.Capabilities()
		res.Networks = append(res.Networks, &tuttiv1.Network{
			Id: id, Label: core.Label(id), CanCreateGroup: caps.Groups, CanCall: caps.Calls, Work: info.Work,
		})
	}
	return res, nil
}

// persons loads persons with their identities, in the order of ids.
func (h *Hub) persons(ctx context.Context, ids []string) (map[string]*tuttiv1.Person, error) {
	identities, err := h.q.ListPersonIdentities(ctx, db.ListPersonIdentitiesParams{OwnerID: ownerID, PersonIds: ids})
	if err != nil {
		return nil, err
	}
	out := map[string]*tuttiv1.Person{}
	for _, id := range ids {
		p, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: ownerID, ID: id})
		if err != nil {
			return nil, found(err, "person")
		}
		out[id] = &tuttiv1.Person{Id: id, Name: p.Name}
	}
	for _, i := range identities {
		p := out[i.PersonID]
		p.Identities = append(p.Identities, &tuttiv1.Identity{
			Id: i.ID, Network: i.Network, Address: i.Address, DisplayName: i.DisplayName,
		})
	}
	return out, nil
}

func (h *Hub) personNetworks(p *tuttiv1.Person) []string {
	var out []string
	for _, n := range h.links.networks() {
		if slices.ContainsFunc(p.Identities, func(i *tuttiv1.Identity) bool { return i.Network == n }) {
			out = append(out, n)
		}
	}
	return out
}

func protoFlags(flags map[string]db.ChatFlag, ids ...string) *tuttiv1.ChatFlags {
	out := &tuttiv1.ChatFlags{}
	for _, id := range ids {
		f := flags[id]
		out.Pinned = out.Pinned || f.Pinned
		out.Archived = out.Archived || f.Archived
		out.Hidden = out.Hidden || f.Hidden
	}
	return out
}

// ListChats implements the API.
func (h *Hub) ListChats(ctx context.Context, _ *tuttiv1.ListChatsRequest) (*tuttiv1.ListChatsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListChatsResponse, error) { return h.listChats(ctx) })
}

func (h *Hub) listChats(ctx context.Context) (*tuttiv1.ListChatsResponse, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListPersonChats(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	persons, err := h.persons(ctx, ids)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.ListChatsResponse{}
	for _, r := range rows {
		if hidden[r.ID] {
			continue
		}
		c := &tuttiv1.Chat{
			Target: &tuttiv1.Chat_PersonId{PersonId: r.ID}, Title: r.Name, Networks: h.personNetworks(persons[r.ID]),
			LastBody: r.Body, LastNetwork: r.Network, Flags: protoFlags(flags, r.ID),
		}
		if r.HasMessages {
			c.LastAt = timestamppb.New(r.LastAt)
		}
		res.Chats = append(res.Chats, c)
	}
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return nil, err
	}
	last, err := h.q.ListTeamChats(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	for _, chat := range dir.chats {
		if hidden[chat[0]] {
			continue
		}
		c := &tuttiv1.Chat{
			Target: &tuttiv1.Chat_TeamId{TeamId: chat[0]}, Title: dir.teams[chat[0]].Name, Flags: protoFlags(flags, chat...),
		}
		var lastAt time.Time
		for _, r := range last {
			if slices.Contains(chat, r.ID) && r.LastAt.After(lastAt) {
				lastAt, c.LastBody, c.LastNetwork, c.LastAt = r.LastAt, r.Body, r.Network, timestamppb.New(r.LastAt)
			}
		}
		for _, id := range chat {
			for _, m := range dir.teams[id].Members {
				if !slices.Contains(c.Networks, m.Network) {
					c.Networks = append(c.Networks, m.Network)
				}
			}
		}
		res.Chats = append(res.Chats, c)
	}
	slices.SortStableFunc(res.Chats, func(a, b *tuttiv1.Chat) int {
		if a.Flags.Pinned != b.Flags.Pinned {
			if a.Flags.Pinned {
				return -1
			}
			return 1
		}
		return b.LastAt.AsTime().Compare(a.LastAt.AsTime())
	})
	return res, nil
}

// page returns the limit of a request, plus one row to know if there is more.
func page(limit int32) int32 {
	if limit <= 0 || limit > 5000 {
		limit = defaultLimit
	}
	return limit + 1
}

// oldestFirst removes the extra row of page and changes the order.
func oldestFirst(messages []*tuttiv1.Message, maxRows int32) ([]*tuttiv1.Message, bool) {
	more := len(messages) == int(maxRows)
	if more {
		messages = messages[:maxRows-1]
	}
	slices.Reverse(messages)
	return messages, more
}

// addDeliveries fills the deliveries of messages.
func (h *Hub) addDeliveries(ctx context.Context, messages ...*tuttiv1.Message) error {
	byID := make(map[string]*tuttiv1.Message, len(messages))
	ids := make([]string, len(messages))
	for i, m := range messages {
		byID[m.Id], ids[i] = m, m.Id
	}
	rows, err := h.q.ListDeliveries(ctx, db.ListDeliveriesParams{OwnerID: ownerID, MessageIds: ids})
	if err != nil {
		return err
	}
	status := map[string]tuttiv1.DeliveryStatus{
		"queued": tuttiv1.DeliveryStatus_DELIVERY_STATUS_QUEUED, "sending": tuttiv1.DeliveryStatus_DELIVERY_STATUS_SENDING,
		"sent": tuttiv1.DeliveryStatus_DELIVERY_STATUS_SENT, "failed": tuttiv1.DeliveryStatus_DELIVERY_STATUS_FAILED,
	}
	for _, r := range rows {
		m := byID[r.MessageID]
		m.Deliveries = append(m.Deliveries, &tuttiv1.Delivery{
			Id: r.ID, Network: r.Network, Recipient: r.Recipient, Status: status[r.Status], Error: r.Error,
		})
	}
	return nil
}

func (h *Hub) personMessages(ctx context.Context, p db.ListPersonMessagesParams) ([]*tuttiv1.Message, error) {
	p.OwnerID = ownerID
	if p.Networks == nil {
		p.Networks = []string{}
	}
	rows, err := h.q.ListPersonMessages(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]*tuttiv1.Message, len(rows))
	for i, r := range rows {
		out[i] = &tuttiv1.Message{
			Id: r.ID, Network: r.Network, FromMe: r.SenderIdentityID == nil, SenderName: r.SenderName, Body: r.Body,
			TopicId: r.TopicID, TopicIsManual: r.TopicIsManual, SentAt: timestamppb.New(r.SentAt), Notice: r.Notice,
			Edited: r.EditedAt != nil, Deleted: r.DeletedAt != nil, ScheduledAt: timestamp(r.ScheduledAt), Automated: r.Automated,
		}
	}
	return out, nil
}

// GetPersonChat implements the API.
func (h *Hub) GetPersonChat(ctx context.Context, r *tuttiv1.GetPersonChatRequest) (*tuttiv1.GetPersonChatResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.GetPersonChatResponse, error) { return h.getPersonChat(ctx, r) })
}

func (h *Hub) getPersonChat(ctx context.Context, r *tuttiv1.GetPersonChatRequest) (*tuttiv1.GetPersonChatResponse, error) {
	if err := h.guard(ctx, r.PersonId); err != nil {
		return nil, err
	}
	persons, err := h.persons(ctx, []string{r.PersonId})
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.GetPersonChatResponse{Person: persons[r.PersonId]}
	params := db.ListPersonMessagesParams{
		PersonID: r.PersonId, Networks: r.Networks, TopicID: r.TopicId, MaxRows: page(r.Limit),
	}
	messages, err := h.personMessages(ctx, params)
	if err != nil {
		return nil, err
	}
	res.Messages, res.HasMore = oldestFirst(messages, params.MaxRows)
	params.Scheduled, params.MaxRows = true, page(0)
	scheduled, err := h.personMessages(ctx, params)
	if err != nil {
		return nil, err
	}
	res.Scheduled, _ = oldestFirst(scheduled, params.MaxRows)
	if err := h.addDeliveries(ctx, slices.Concat(res.Messages, res.Scheduled)...); err != nil {
		return nil, err
	}

	rules, err := h.q.ListTopicRules(ctx, db.ListTopicRulesParams{OwnerID: ownerID, PersonID: r.PersonId})
	if err != nil {
		return nil, err
	}
	var topicNetworks []string
	for _, rule := range rules {
		res.TopicRules = append(res.TopicRules, &tuttiv1.TopicRule{Network: rule.Network, TopicId: rule.TopicID})
		if r.TopicId != "" && rule.TopicID == r.TopicId {
			topicNetworks = append(topicNetworks, rule.Network)
		}
	}
	available := h.personNetworks(res.Person)
	limit := r.Networks
	if len(limit) == 0 {
		limit = topicNetworks
	}
	if len(limit) == 0 {
		limit = available
	}
	last, err := h.q.LastPersonNetwork(ctx, db.LastPersonNetworkParams{OwnerID: ownerID, PersonID: r.PersonId, Networks: limit})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	res.DefaultNetwork = core.DefaultNetwork(available, r.Networks, topicNetworks, last)
	res.CallOptions = h.callOptions(res.Person)
	return res, nil
}

// GetTeamChat implements the API.
func (h *Hub) GetTeamChat(ctx context.Context, r *tuttiv1.GetTeamChatRequest) (*tuttiv1.GetTeamChatResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.GetTeamChatResponse, error) { return h.getTeamChat(ctx, r) })
}

func (h *Hub) getTeamChat(ctx context.Context, r *tuttiv1.GetTeamChatRequest) (*tuttiv1.GetTeamChatResponse, error) {
	if err := h.guard(ctx, r.TeamId); err != nil {
		return nil, err
	}
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return nil, err
	}
	chat := dir.chatOf(r.TeamId)
	if chat == nil {
		return nil, found(pgx.ErrNoRows, "team")
	}
	res := &tuttiv1.GetTeamChatResponse{Title: dir.teams[chat[0]].Name}
	shown := []string{}
	for _, id := range chat {
		res.Teams = append(res.Teams, dir.teams[id])
		if len(r.OnlyTeamIds) == 0 || slices.Contains(r.OnlyTeamIds, id) {
			shown = append(shown, id)
		}
	}
	maxRows := page(r.Limit)
	messages, err := h.teamMessages(ctx, shown, false, maxRows)
	if err != nil {
		return nil, err
	}
	res.Messages, res.HasMore = oldestFirst(messages, maxRows)
	scheduled, err := h.teamMessages(ctx, shown, true, page(0))
	if err != nil {
		return nil, err
	}
	res.Scheduled, _ = oldestFirst(scheduled, page(0))
	if err := h.addDeliveries(ctx, slices.Concat(res.Messages, res.Scheduled)...); err != nil {
		return nil, err
	}
	if len(shown) > 0 {
		res.DefaultTeamId = shown[0]
	}
	for _, m := range slices.Backward(res.Messages) {
		if !m.FromMe {
			res.DefaultTeamId = m.TeamId
			break
		}
	}
	return res, nil
}

func (h *Hub) teamMessages(ctx context.Context, teamIDs []string, scheduled bool, maxRows int32) ([]*tuttiv1.Message, error) {
	rows, err := h.q.ListTeamMessages(ctx, db.ListTeamMessagesParams{
		OwnerID: ownerID, TeamIds: teamIDs, Scheduled: scheduled, MaxRows: maxRows,
	})
	if err != nil {
		return nil, err
	}
	out := make([]*tuttiv1.Message, len(rows))
	for i, r := range rows {
		out[i] = &tuttiv1.Message{
			Id: r.ID, Network: r.Network, FromMe: r.SenderIdentityID == nil, SenderName: r.SenderName, Body: r.Body,
			SentAt: timestamppb.New(r.SentAt), Notice: r.Notice, Edited: r.EditedAt != nil, Deleted: r.DeletedAt != nil,
			TeamId: value(r.TeamID), ScheduledAt: timestamp(r.ScheduledAt), Automated: r.Automated,
		}
	}
	return out, nil
}
