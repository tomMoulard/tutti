package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const maxMentions = 100

// mention is a stored mention. IdentityID is empty for the user, for all the
// members, for a group, and for a person that Tutti does not know.
type mention struct {
	Start      int    `json:"start"`
	Length     int    `json:"length"`
	IdentityID string `json:"identity_id,omitempty"`
	Everyone   bool   `json:"everyone,omitempty"`
	Me         bool   `json:"me,omitempty"`
	Group      string `json:"group,omitempty"`
}

func (m mention) part() core.Part { return core.Part{Start: m.Start, Length: m.Length} }

func partsOf(all []mention) []core.Part {
	out := make([]core.Part, len(all))
	for i, m := range all {
		out[i] = m.part()
	}
	return out
}

// storeMentions keeps only the mentions that have a place in the text.
func storeMentions(all []mention) []byte {
	all = slices.DeleteFunc(all, func(m mention) bool { return m.Length == 0 })
	if len(all) == 0 {
		return nil
	}
	data, _ := json.Marshal(all) // It has no type that can fail.
	return data
}

func storedMentions(data []byte) []mention {
	var out []mention
	if len(data) > 0 {
		_ = json.Unmarshal(data, &out) // storeMentions wrote it.
	}
	return out
}

// moveMentions finds the mentions again after a change of the text.
func moveMentions(before, after string, data []byte) []byte {
	all := storedMentions(data)
	for i, p := range core.MoveParts(before, after, partsOf(all)) {
		all[i].Start, all[i].Length = p.Start, p.Length
	}
	return storeMentions(all)
}

func showMentions(data []byte) []*tuttiv1.Mention {
	var out []*tuttiv1.Mention
	for _, m := range storedMentions(data) {
		out = append(out, &tuttiv1.Mention{
			Start: int32(m.Start), Length: int32(m.Length), IdentityId: m.IdentityID, Everyone: m.Everyone, Me: m.Me, GroupId: m.Group, //nolint:gosec // A text has 64 KB at most.
		})
	}
	return out
}

// readBack is the inverse of showMentions.
func readBack(all []*tuttiv1.Mention) []mention {
	out := make([]mention, len(all))
	for i, m := range all {
		out[i] = mention{Start: int(m.Start), Length: int(m.Length), IdentityID: m.IdentityId, Everyone: m.Everyone, Me: m.Me, Group: m.GroupId}
	}
	return out
}

// checkMentions makes sure that a message names only the members of its team.
func (h *Hub) checkMentions(ctx context.Context, teamID string, legs []db.ListTeamLegsRow, body string, in []*tuttiv1.Mention) ([]byte, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if len(in) > maxMentions {
		return nil, invalid("a message can name %d persons", maxMentions)
	}
	members, err := h.q.ListTeamIdentities(ctx, db.ListTeamIdentitiesParams{OwnerID: h.ownerID, TeamID: teamID})
	if err != nil {
		return nil, err
	}
	all := make([]mention, len(in))
	for i, m := range in {
		all[i] = mention{Start: int(m.Start), Length: int(m.Length), IdentityID: m.IdentityId, Everyone: m.Everyone, Group: m.GroupId}
		switch {
		case m.Everyone:
			all[i].IdentityID = ""
			if !slices.ContainsFunc(legs, func(l db.ListTeamLegsRow) bool { return l.IsGroup && h.capabilities(l.Network).Everyone }) {
				return nil, invalid("no network of this team can tell all the members")
			}
		case m.GroupId != "":
			all[i].IdentityID = ""
			if !slices.ContainsFunc(legs, func(l db.ListTeamLegsRow) bool { return l.IsGroup && h.capabilities(l.Network).NamedGroups }) {
				return nil, invalid("no network of this team has named groups")
			}
		case !slices.ContainsFunc(members, func(r db.ListTeamIdentitiesRow) bool { return r.ID == m.IdentityId }):
			return nil, invalid("a mention is not for a member of this team")
		}
	}
	if err := core.CheckMentions(body, partsOf(all)); err != nil {
		return nil, invalid("%w", err)
	}
	return storeMentions(all), nil
}

// addMentions gives a network the mentions of its own members. The other names
// stay a text. In a direct conversation of a relay team, all of them do.
func (h *Hub) addMentions(ctx context.Context, out *connector.Outgoing, d db.GetDeliveryRow, caps connector.Capabilities) error {
	all := storedMentions(d.Mentions)
	if len(all) == 0 || !d.IsGroup || d.TeamID == nil || !caps.Mentions {
		return nil
	}
	// The network can have more text, for example "Alice: ".
	parts, ok := core.Shift(strings.TrimRight(d.MessageBody, " \n\t"), d.Body, partsOf(all))
	if !ok {
		return nil
	}
	members, err := h.q.ListTeamIdentities(ctx, db.ListTeamIdentitiesParams{OwnerID: h.ownerID, TeamID: *d.TeamID})
	if err != nil {
		return err
	}
	for i, m := range all {
		x := connector.Mention{Part: parts[i]}
		if m.Everyone {
			// Another person can call only the members of the own group.
			x.Everyone = caps.Everyone && d.FromMe
		} else if m.Group != "" {
			if caps.NamedGroups && d.FromMe {
				x.Group = m.Group
			}
		} else if n := slices.IndexFunc(members, func(r db.ListTeamIdentitiesRow) bool { return r.ID == m.IdentityID && r.Network == d.Network }); n >= 0 {
			x.Address = members[n].Address
		}
		if x.Everyone || x.Group != "" || x.Address != "" {
			out.Mentions = append(out.Mentions, x)
		}
	}
	return nil
}

// readMentions writes the names of the user and of the known persons in a text
// from a network. It also returns the mentions to store.
func (h *Hub) readMentions(ctx context.Context, q *db.Queries, network, text string, in []connector.Mention) (string, []byte, error) {
	if len(in) == 0 {
		return text, nil, nil
	}
	in = slices.Clone(in[:min(len(in), maxMentions)]) // The connector can give the same event again.
	slices.SortStableFunc(in, func(a, b connector.Mention) int { return cmp.Compare(a.Start, b.Start) })
	all, names := make([]mention, len(in)), make([]string, len(in))
	for i, m := range in {
		all[i] = mention{Everyone: m.Everyone, Me: m.Owner, Group: m.Group}
		if m.Owner {
			names[i] = h.name()
		}
		if m.Owner || m.Everyone || m.Group != "" {
			continue
		}
		identity, err := q.FindIdentity(ctx, db.FindIdentityParams{OwnerID: h.ownerID, Network: network, Address: m.Address})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return "", nil, err
		}
		all[i].IdentityID = identity.ID
		// The text can leave again in a relay or a forward, so it never has the
		// private name of a contact.
		if n := identity.DisplayName; n != m.Address && !core.IsNumber(n) {
			names[i] = n
		}
	}
	text, parts := core.ReplaceParts(text, connector.Parts(in), func(i int, old string) string {
		if names[i] == "" {
			return old
		}
		return "@" + names[i]
	})
	for i, p := range parts {
		all[i].Start, all[i].Length = p.Start, p.Length
	}
	return text, storeMentions(all), nil
}

// nameMentions is readMentions for a new message. Its text can be a part of
// the text of the network, without the tag of a team.
func (h *Hub) nameMentions(ctx context.Context, q *db.Queries, network string, e connector.MessageReceived, msg *db.CreateMessageParams) (err error) {
	in := e.Mentions
	if msg.Body != e.Body {
		in = slices.Clone(in)
		for i, p := range core.MoveParts(e.Body, msg.Body, connector.Parts(in)) {
			in[i].Part = p
		}
	}
	msg.Body, msg.Mentions, err = h.readMentions(ctx, q, network, msg.Body, in)
	return err
}

// GetMention implements the API.
func (h *Hub) GetMention(ctx context.Context, r *tuttiv1.GetMentionRequest) (*tuttiv1.GetMentionResponse, error) {
	m, err := h.visibleMessage(ctx, r.MessageId)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(m.Mentions, func(x *tuttiv1.Mention) bool { return x.Start == r.Start })
	if i < 0 {
		return nil, invalid("the message has no name at this place")
	}
	res, err := h.named(ctx, m, m.Mentions[i])
	if err != nil || len(res.People) == 0 {
		return res, err
	}
	res.Accounts, err = h.accountsFor(ctx, m, res.People[0].PersonId)
	return res, err
}

func (h *Hub) named(ctx context.Context, m located, name *tuttiv1.Mention) (*tuttiv1.GetMentionResponse, error) {
	switch {
	case name.Everyone:
		return h.everyoneIn(ctx, m)
	case name.GroupId != "":
		return h.peopleOfGroup(ctx, m, name.GroupId)
	case name.IdentityId != "":
		people, err := h.namedPeople(ctx, []string{name.IdentityId})
		return &tuttiv1.GetMentionResponse{People: people, Count: 1}, err
	}
	return &tuttiv1.GetMentionResponse{}, nil
}

// accountsFor returns the account of each network for a message to the people
// that a message names. An address can be unknown to a different account, so the
// accounts of the chat come first.
func (h *Hub) accountsFor(ctx context.Context, m located, personID string) (map[string]string, error) {
	accounts, err := h.lastAccounts(ctx, personID)
	if err != nil {
		return nil, err
	}
	legs, err := h.q.ListTeamLegs(ctx, db.ListTeamLegsParams{OwnerID: h.ownerID, TeamID: m.TeamId})
	if err != nil {
		return nil, err
	}
	for _, leg := range legs {
		accounts[leg.Network] = leg.AccountID
	}
	if m.AccountId != "" {
		accounts[m.Network] = m.AccountId
	}
	return accounts, nil
}

// everyoneIn returns the members of the team of a message.
func (h *Hub) everyoneIn(ctx context.Context, m located) (*tuttiv1.GetMentionResponse, error) {
	d, err := h.loadTeams(ctx)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.GetMentionResponse{}
	t := d.teams[m.TeamId]
	if t == nil {
		return res, nil
	}
	res.People = t.Members
	if t.MembersKnown || t.Mode == tuttiv1.TeamMode_TEAM_MODE_RELAY {
		res.Count = int32(len(t.Members) + 1) //nolint:gosec // The owner is a member too, and a group is small.
	}
	return res, nil
}

// peopleOfGroup asks the network for the members of a named group. They become
// persons that the user can write to, as the members of a conversation do.
func (h *Hub) peopleOfGroup(ctx context.Context, m located, group string) (*tuttiv1.GetMentionResponse, error) {
	res := &tuttiv1.GetMentionResponse{}
	x, err := h.linkOfGroup(ctx, m)
	if err != nil || x == nil {
		return res, err
	}
	grouper, ok := x.connector.(connector.Grouper)
	if !ok {
		return res, nil
	}
	members, count, err := grouper.NamedGroup(ctx, group)
	if errors.Is(err, connector.ErrUnsupported) {
		return res, nil
	}
	if err != nil {
		return nil, refusedBy(x.network, err)
	}
	ids, isNew := make([]string, len(members)), false
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		for i, c := range members {
			known, err := q.HasIdentity(ctx, db.HasIdentityParams{OwnerID: h.ownerID, Network: x.network, Address: c.Address})
			if err != nil {
				return err
			}
			isNew = isNew || !known
			identity, err := h.findIdentity(onTx(ctx, tx), q, x.network, c)
			if err != nil {
				return err
			}
			ids[i] = identity.ID
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if isNew {
		h.bus.directory()
	}
	res.Count = int32(count) //nolint:gosec // The network counts the members.
	res.People, err = h.namedPeople(ctx, ids)
	return res, err
}

// linkOfGroup returns the account whose network knows the groups of a message. A
// message that the user wrote to a team has no account.
func (h *Hub) linkOfGroup(ctx context.Context, m located) (*link, error) {
	if m.AccountId != "" {
		return h.links.get(m.AccountId), nil
	}
	legs, err := h.q.ListTeamLegs(ctx, db.ListTeamLegsParams{OwnerID: h.ownerID, TeamID: m.TeamId})
	for _, leg := range legs {
		if h.capabilities(leg.Network).NamedGroups {
			return h.links.get(leg.AccountID), nil
		}
	}
	return nil, err
}

func (h *Hub) namedPeople(ctx context.Context, identityIDs []string) ([]*tuttiv1.TeamMember, error) {
	rows, err := h.q.ListNamedPeople(ctx, db.ListNamedPeopleParams{OwnerID: h.ownerID, Ids: identityIDs})
	people := make([]*tuttiv1.TeamMember, len(rows))
	for i, p := range rows {
		people[i] = &tuttiv1.TeamMember{PersonId: p.PersonID, Name: p.Name, Network: p.Network, Address: p.Address, IdentityId: p.ID, NetworkName: p.DisplayName}
	}
	return people, err
}
