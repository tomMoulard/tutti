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

// persons loads persons with their identities, in the order of ids.
func (h *Hub) persons(ctx context.Context, ids []string) (map[string]*tuttiv1.Person, error) {
	identities, err := h.q.ListPersonIdentities(ctx, db.ListPersonIdentitiesParams{OwnerID: h.ownerID, PersonIds: ids})
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListPersons(ctx, db.ListPersonsParams{OwnerID: h.ownerID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[string]*tuttiv1.Person, len(rows))
	for _, p := range rows {
		out[p.ID] = &tuttiv1.Person{Id: p.ID, Name: p.Name}
	}
	for _, id := range ids {
		if out[id] == nil {
			return nil, found(pgx.ErrNoRows, "person")
		}
	}
	for _, i := range identities {
		p := out[i.PersonID]
		p.Identities = append(p.Identities, protoIdentity(i))
	}
	return out, nil
}

func protoIdentity(i db.Identity) *tuttiv1.Identity {
	return &tuttiv1.Identity{
		Id: i.ID, Network: i.Network, Address: i.Address, DisplayName: i.DisplayName, Phone: i.Phone, Email: i.Email,
		NoReply: !core.CanReply(i.Network, i.Address), Blocked: i.Blocked,
	}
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

// answerable returns a person with only the addresses that take an answer.
func answerable(p *tuttiv1.Person) *tuttiv1.Person {
	out := &tuttiv1.Person{}
	for _, i := range p.Identities {
		if !i.NoReply {
			out.Identities = append(out.Identities, i)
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
		out.Muted = out.Muted || f.Muted
	}
	return out
}

// ListChats implements the API.
func (h *Hub) ListChats(ctx context.Context, r *tuttiv1.ListChatsRequest) (*tuttiv1.ListChatsResponse, error) {
	return snapshot(lookWhere(ctx, r), h, func(ctx context.Context) (*tuttiv1.ListChatsResponse, error) {
		if r.AllSpaces {
			return h.listAllChats(ctx, r.Files)
		}
		return h.listChats(ctx, r.Files)
	})
}

// listAllChats returns the chats of all the spaces, each one with its space.
func (h *Hub) listAllChats(ctx context.Context, files bool) (*tuttiv1.ListChatsResponse, error) {
	res, err := h.listChats(everywhere(ctx), files)
	if err != nil {
		return nil, err
	}
	spaces, err := h.q.ListSpaces(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	spaceOf := map[string]string{}
	for _, s := range slices.Backward(spaces) { // The first space wins.
		in, err := h.listChats(lookIn(ctx, s.ID), false)
		if err != nil {
			return nil, err
		}
		for _, c := range in.Chats {
			spaceOf[c.GetPersonId()+c.GetTeamId()] = s.ID
		}
	}
	for _, c := range res.Chats {
		c.SpaceId = spaceOf[c.GetPersonId()+c.GetTeamId()]
	}
	return res, nil
}

// listChats returns the chats of the space of the context. files adds the time of
// the last file of each one.
func (h *Hub) listChats(ctx context.Context, files bool) (*tuttiv1.ListChatsResponse, error) {
	unseen, err := h.unseen(ctx)
	if err != nil {
		return nil, err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListPersonChats(ctx, db.ListPersonChatsParams{OwnerID: h.ownerID, Closed: unseen.closed})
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
	if err := h.withoutClosed(ctx, persons, ""); err != nil {
		return nil, err
	}
	extras, err := h.chatExtras(ctx, flags, unseen.closed)
	if err != nil {
		return nil, err
	}
	if files {
		if err := h.addLastFiles(ctx, extras, unseen.closed); err != nil {
			return nil, err
		}
	}
	space, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.ListChatsResponse{SpaceId: space}
	for _, r := range rows {
		inOtherSpace := len(unseen.closed) > 0 && len(persons[r.ID].Identities) == 0
		if unseen.chats[r.ID] || inOtherSpace {
			continue
		}
		c := &tuttiv1.Chat{
			Target: &tuttiv1.Chat_PersonId{PersonId: r.ID}, Title: r.Name, Networks: h.personNetworks(persons[r.ID]),
			LastBody: r.Body, LastIsGif: r.IsGif, LastNetwork: r.Network, Flags: protoFlags(flags, r.ID), Identities: persons[r.ID].Identities,
		}
		for _, i := range persons[r.ID].Identities {
			if core.IsMail(i.Network) && c.Email == "" {
				c.Email = i.Address
			}
		}
		if r.HasMessages {
			c.LastAt = timestamppb.New(r.LastAt)
			if r.FromMe {
				c.LastSender = ownSender(r.Notice)
			}
		}
		if err := extras.fill(c, r.ID); err != nil {
			return nil, err
		}
		res.Chats = append(res.Chats, c)
	}
	dir, err := h.openTeams(ctx)
	if err != nil {
		return nil, err
	}
	last, err := h.q.ListTeamChats(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	for _, chat := range dir.chats {
		if unseen.chats[chat[0]] {
			continue
		}
		c := &tuttiv1.Chat{
			Target: &tuttiv1.Chat_TeamId{TeamId: chat[0]}, Title: dir.title(chat), Flags: protoFlags(flags, chat...),
		}
		c.People, c.PeopleIds = dir.mailPeople(chat)
		_, members := dir.people(chat)
		c.Members = int32(len(members)) //nolint:gosec // A team is small.
		var lastAt time.Time
		for _, r := range last {
			if slices.Contains(chat, r.ID) && r.LastAt.After(lastAt) {
				if c.People != nil {
					c.Subject = dir.teams[r.ID].Name
				}
				lastAt, c.LastBody, c.LastIsGif, c.LastNetwork, c.LastAt = r.LastAt, r.Body, r.IsGif, r.Network, timestamppb.New(r.LastAt)
				c.LastSender = r.Sender
				if r.Sender == "" && r.HasMessages {
					c.LastSender = ownSender(r.Notice)
				}
			}
		}
		c.Networks = dir.networks(chat)
		// Your own message in a team names no network, but here it has only one.
		if c.LastNetwork == "" && len(c.Networks) == 1 {
			c.LastNetwork = c.Networks[0]
		}
		if err := extras.fill(c, chat...); err != nil {
			return nil, err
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

// ownSender tells who wrote a message without a sender.
func ownSender(notice bool) string {
	if notice {
		return "Tutti"
	}
	return "You"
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

func (h *Hub) personMessages(ctx context.Context, p db.ListPersonMessagesParams) ([]*tuttiv1.Message, error) {
	p.OwnerID, p.Networks, p.HiddenTeams = h.ownerID, list(p.Networks), list(p.HiddenTeams)
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	p.Closed = closed.accounts
	ids, err := h.q.ListPersonMessages(ctx, p)
	if err != nil {
		return nil, err
	}
	return h.loadMessages(ctx, ids)
}

func (h *Hub) teamMessages(ctx context.Context, p db.ListTeamMessagesParams) ([]*tuttiv1.Message, error) {
	p.OwnerID, p.TeamIds = h.ownerID, list(p.TeamIds)
	ids, err := h.q.ListTeamMessages(ctx, p)
	if err != nil {
		return nil, err
	}
	return h.loadMessages(ctx, ids)
}

// GetPersonChat implements the API.
func (h *Hub) GetPersonChat(ctx context.Context, r *tuttiv1.GetPersonChatRequest) (*tuttiv1.GetPersonChatResponse, error) {
	return snapshot(lookAt(ctx, r.SpaceId), h, func(ctx context.Context) (*tuttiv1.GetPersonChatResponse, error) { return h.getPersonChat(ctx, r) })
}

// usualNetwork returns the network where a message to a person starts, as the
// user wants it. It is empty for a person without a message.
func (h *Hub) usualNetwork(ctx context.Context, s *tuttiv1.Settings, personID string, networks, closed []string) (string, error) {
	if s.ReplyBy == tuttiv1.ReplyBy_REPLY_BY_MOST_USED {
		most, err := h.q.MostUsedPersonNetwork(ctx, db.MostUsedPersonNetworkParams{OwnerID: h.ownerID, PersonID: personID, Networks: networks, Closed: closed})
		if !errors.Is(err, pgx.ErrNoRows) {
			return most, err
		}
	}
	last, err := h.q.LastPersonNetwork(ctx, db.LastPersonNetworkParams{OwnerID: h.ownerID, PersonID: personID, Networks: networks, Mine: s.ReplyByLastUsed, Closed: closed})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return last, err
}

func (h *Hub) getPersonChat(ctx context.Context, r *tuttiv1.GetPersonChatRequest) (*tuttiv1.GetPersonChatResponse, error) {
	if err := h.guard(ctx, r.PersonId); err != nil {
		return nil, err
	}
	persons, err := h.persons(ctx, []string{r.PersonId})
	if err != nil {
		return nil, err
	}
	if err := h.withoutClosed(ctx, persons, r.PersonId); err != nil {
		return nil, err
	}
	res := &tuttiv1.GetPersonChatResponse{Person: persons[r.PersonId]}
	if res.Elsewhere, err = h.elsewhere(ctx, r.PersonId); err != nil {
		return nil, err
	}
	settings, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	if res.Options, err = h.chatOptions(ctx, r.PersonId); err != nil {
		return nil, err
	}
	unseen, err := h.unseen(ctx)
	if err != nil {
		return nil, err
	}
	params := db.ListPersonMessagesParams{
		Private: true, HiddenTeams: unseen.list(),
		PersonID: r.PersonId, Networks: r.Networks, TopicID: r.TopicId, NoTopic: r.WithoutTopic, MaxRows: page(r.Limit), Replies: settings.RepliesInChat, Quotes: settings.QuotesInChat,
	}
	messages, err := h.personMessages(ctx, params)
	if err != nil {
		return nil, err
	}
	res.Messages, res.HasMore = oldestFirst(messages, params.MaxRows)
	waiting, err := h.q.ListPersonScheduled(ctx, db.ListPersonScheduledParams{
		OwnerID: h.ownerID, PersonID: r.PersonId, Networks: list(r.Networks), TopicID: r.TopicId, NoTopic: r.WithoutTopic, HiddenTeams: params.HiddenTeams, MaxRows: page(0), Closed: unseen.closed,
	})
	if err != nil {
		return nil, err
	}
	scheduled, err := h.loadMessages(ctx, waiting)
	if err != nil {
		return nil, err
	}
	res.Scheduled, _ = oldestFirst(scheduled, page(0))

	if res.Pinned, err = h.pinned(ctx, r.PersonId, nil); err != nil {
		return nil, err
	}
	rules, err := h.q.ListTopicRules(ctx, db.ListTopicRulesParams{OwnerID: h.ownerID, PersonID: r.PersonId})
	if err != nil {
		return nil, err
	}
	topics, err := h.q.ListPersonTopics(ctx, db.ListPersonTopicsParams{OwnerID: h.ownerID, PersonID: r.PersonId, Closed: unseen.closed})
	if err != nil {
		return nil, err
	}
	for _, t := range topics {
		res.Topics = append(res.Topics, protoTopic(t))
	}
	var topicNetworks []string
	for _, rule := range rules {
		res.TopicRules = append(res.TopicRules, &tuttiv1.TopicRule{Network: rule.Network, TopicId: rule.TopicID})
		if r.TopicId != "" && rule.TopicID == r.TopicId {
			topicNetworks = append(topicNetworks, rule.Network)
		}
	}
	available := core.OrderNetworks(h.personNetworks(answerable(res.Person)), settings.NetworkOrder)
	limit := r.Networks
	if len(limit) == 0 {
		limit = topicNetworks
	}
	if len(limit) == 0 {
		limit = available
	}
	usual, err := h.usualNetwork(ctx, settings, r.PersonId, limit, unseen.closed)
	if err != nil {
		return nil, err
	}
	offered := available
	if len(r.Networks) == 0 && len(topicNetworks) == 0 {
		offered = offeredNetworks(settings, available)
	}
	res.DefaultNetwork = core.DefaultNetwork(offered, r.Networks, topicNetworks, usual)
	if by := res.Options.ReplyBy; len(r.Networks) == 0 && len(topicNetworks) == 0 && slices.Contains(available, by) {
		res.DefaultNetwork = by
	}
	if res.DefaultNetwork != "" {
		to, err := h.pickIdentity(ctx, r.PersonId, res.DefaultNetwork, "")
		if err != nil {
			return nil, err
		}
		res.DefaultIdentityId = to.ID
	}
	if res.DefaultAccounts, err = h.lastAccounts(ctx, r.PersonId); err != nil {
		return nil, err
	}
	if !res.HasMore && r.TopicId == "" && !r.WithoutTopic {
		res.HasOlder, err = h.hasOlder(ctx, olderChat{personID: r.PersonId, networks: r.Networks})
		if err != nil {
			return nil, err
		}
	}
	if res.MailThreads, err = h.mailThreads(ctx, r.PersonId, unseen.closed); err != nil {
		return nil, err
	}
	if res.Timers, err = h.personTimers(ctx, settings, r.PersonId); err != nil {
		return nil, err
	}
	if res.CallOptions, err = h.callOptions(ctx, res.Person); err != nil {
		return nil, err
	}
	used, err := h.q.ListUsedNetworks(ctx, db.ListUsedNetworksParams{OwnerID: h.ownerID, PersonID: r.PersonId, Closed: unseen.closed})
	if err != nil {
		return nil, err
	}
	for _, n := range available {
		if !slices.Contains(used, n) {
			res.NewNetworks = append(res.NewNetworks, n)
		}
	}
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
	dir, err := h.openTeams(ctx)
	if err != nil {
		return nil, err
	}
	chat := dir.chatOf(r.TeamId)
	if chat == nil {
		return nil, found(pgx.ErrNoRows, "team")
	}
	settings, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.GetTeamChatResponse{Title: dir.title(chat)}
	shown := []string{}
	for _, id := range chat {
		res.Teams = append(res.Teams, dir.teams[id])
		if len(r.OnlyTeamIds) == 0 || slices.Contains(r.OnlyTeamIds, id) {
			shown = append(shown, id)
		}
	}
	maxRows := page(r.Limit)
	if res.Timers, err = h.teamTimers(ctx, settings, chat); err != nil {
		return nil, err
	}
	messages, err := h.teamMessages(ctx, db.ListTeamMessagesParams{TeamIds: shown, Private: true, MaxRows: maxRows, Replies: settings.RepliesInChat, Quotes: settings.QuotesInChat})
	if err != nil {
		return nil, err
	}
	res.Messages, res.HasMore = oldestFirst(messages, maxRows)
	if !res.HasMore && len(shown) > 0 {
		if res.HasOlder, err = h.hasOlder(ctx, olderChat{teamIDs: shown}); err != nil {
			return nil, err
		}
	}
	if res.Pinned, err = h.pinned(ctx, "", chat); err != nil {
		return nil, err
	}
	scheduled, err := h.teamMessages(ctx, db.ListTeamMessagesParams{TeamIds: shown, Private: true, Scheduled: true, MaxRows: page(0), Replies: true})
	if err != nil {
		return nil, err
	}
	res.Scheduled, _ = oldestFirst(scheduled, page(0))
	// No message can go to a team that you left.
	open := func(id string) bool { return !dir.teams[id].Left }
	if i := slices.IndexFunc(shown, open); i >= 0 {
		res.DefaultTeamId = shown[i]
	}
	for _, m := range slices.Backward(res.Messages) {
		if open(m.TeamId) {
			res.DefaultTeamId = m.TeamId
			break
		}
	}
	return res, nil
}
