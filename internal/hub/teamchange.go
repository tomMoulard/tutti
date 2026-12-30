package hub

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

var errLeft = precondition("you are not in this team now")

// teamChange is one change of a team, in three parts: the messages that the
// user must see first, the change on the network, and the change in Tutti.
type teamChange struct {
	notices []*tuttiv1.TeamNotice
	network func(ctx context.Context) error
	store   func(ctx context.Context, tx pgx.Tx, q *db.Queries) error
}

// ChangeTeam implements the API.
func (h *Hub) ChangeTeam(ctx context.Context, r *tuttiv1.ChangeTeamRequest) (*tuttiv1.ChangeTeamResponse, error) {
	if err := h.guard(ctx, r.TeamId); err != nil {
		return nil, err
	}
	// The group must not arrive as a new one while it changes.
	h.groupMu.Lock()
	defer h.groupMu.Unlock()
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return nil, err
	}
	team := dir.teams[r.TeamId]
	switch {
	case team == nil:
		return nil, found(pgx.ErrNoRows, "team")
	case team.Mail != nil:
		return nil, precondition("an email has no fixed members: select the people of your next email")
	case team.Left:
		return nil, errLeft
	}
	legs, err := h.q.ListTeamLegs(ctx, db.ListTeamLegsParams{OwnerID: h.ownerID, TeamID: team.Id})
	if err != nil {
		return nil, err
	}
	plan := h.changeGroup
	if team.Mode == tuttiv1.TeamMode_TEAM_MODE_RELAY {
		plan = h.changeRelay
	}
	change, err := plan(ctx, team, legs, r)
	if err != nil {
		return nil, err
	}
	if len(change.notices) > 0 && !r.AcceptRelay {
		return &tuttiv1.ChangeTeamResponse{Team: team, Notices: change.notices}, nil
	}
	if change.network != nil {
		if err := change.network(ctx); err != nil {
			return nil, err
		}
	}
	// The network has the change now, so the end of the request must not lose it.
	ctx = context.WithoutCancel(ctx)
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		ctx := onTx(ctx, tx)
		return h.changePeople(ctx, q, team.Id, func() error { return change.store(ctx, tx, q) })
	})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	h.bus.chat("", team.Id)
	if dir, err = h.loadTeams(ctx); err != nil {
		return nil, err
	}
	return &tuttiv1.ChangeTeamResponse{Team: dir.teams[team.Id], Notices: change.notices}, nil
}

// changePeople runs a change of the people of a team. The team can then leave
// its chat or join another one, and no hidden message shows and no old message
// goes away because of that. The context must be on the transaction of q.
func (h *Hub) changePeople(ctx context.Context, q *db.Queries, teamID string, change func() error) error {
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return err
	}
	if err := h.keepPrivate(ctx, q, dir.chatOf(teamID)); err != nil {
		return err
	}
	rules, err := h.keepRules(ctx, nil)
	if err != nil {
		return err
	}
	if err := change(); err != nil {
		return err
	}
	return h.joinTeams(ctx, q, rules)
}

// onNetwork asks the network of a leg for a change of its group.
func (h *Hub) onNetwork(leg db.ListTeamLegsRow, g connector.GroupChange) (func(context.Context) error, error) {
	x, err := h.linkOf(leg.AccountID, leg.Network)
	if err != nil {
		return nil, err
	}
	editor, ok := x.connector.(connector.GroupEditor)
	if !ok || !x.connector.Capabilities().Permits(g) {
		return nil, precondition("Tutti cannot change this in a group on %s", core.Label(leg.Network))
	}
	g.ConversationID = leg.ExternalID
	return func(ctx context.Context) error { return refusedBy(leg.Network, editor.ChangeGroup(ctx, g)) }, nil
}

// refusedBy tells which network refused a change.
func refusedBy(network string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, connector.ErrUnsupported) {
		return precondition("%s does not support this: use its own app", core.Label(network))
	}
	return connect.NewError(connect.CodeUnavailable, fmt.Errorf("%s: %w", core.Label(network), err))
}

// changeGroup plans the change of a group that is on one network.
func (h *Hub) changeGroup(ctx context.Context, team *tuttiv1.Team, legs []db.ListTeamLegsRow, r *tuttiv1.ChangeTeamRequest) (c teamChange, err error) {
	leg := legs[0]
	var g connector.GroupChange
	switch x := r.Change.(type) {
	case *tuttiv1.ChangeTeamRequest_Name:
		if g.Rename, err = teamName(x.Name); err != nil {
			return c, err
		}
		c.store = h.rename(team, g.Rename)
	case *tuttiv1.ChangeTeamRequest_Add:
		m, err := h.newMember(ctx, team, &tuttiv1.TeamMemberInput{PersonId: x.Add.GetPersonId(), Network: leg.Network})
		if err != nil {
			return c, err
		}
		g.Add = m.Address.Address
		c.store = func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
			return q.AddTeamMember(ctx, db.AddTeamMemberParams{OwnerID: h.ownerID, TeamID: team.Id, IdentityID: m.Address.IdentityID})
		}
	case *tuttiv1.ChangeTeamRequest_RemoveIdentityId:
		m, err := memberOf(team, x.RemoveIdentityId)
		if err != nil {
			return c, err
		}
		g.Remove = m.Address
		c.store = func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
			return q.RemoveTeamMember(ctx, db.RemoveTeamMemberParams{OwnerID: h.ownerID, TeamID: team.Id, IdentityID: m.IdentityId})
		}
	default:
		if g.Leave = r.GetLeave(); !g.Leave {
			return c, invalid("the change is missing")
		}
		if err := h.nothingWaits(ctx, team); err != nil {
			return c, err
		}
		c.store = func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
			return q.DeleteTeamLegs(ctx, db.DeleteTeamLegsParams{OwnerID: h.ownerID, TeamID: team.Id})
		}
	}
	c.network, err = h.onNetwork(leg, g)
	return c, err
}

// changeRelay plans the change of a team that is on many networks.
func (h *Hub) changeRelay(ctx context.Context, team *tuttiv1.Team, legs []db.ListTeamLegsRow, r *tuttiv1.ChangeTeamRequest) (c teamChange, err error) {
	switch x := r.Change.(type) {
	case *tuttiv1.ChangeTeamRequest_Name:
		name, err := teamName(x.Name)
		if err != nil {
			return c, err
		}
		c.store = h.rename(team, name) // Each network keeps the old name.
		return c, nil
	case *tuttiv1.ChangeTeamRequest_Add:
		m, err := h.newMember(ctx, team, x.Add)
		if err != nil {
			return c, err
		}
		return h.addToRelay(ctx, team, legs, m)
	case *tuttiv1.ChangeTeamRequest_RemoveIdentityId:
		return h.removeFromRelay(ctx, team, legs, x.RemoveIdentityId)
	}
	if !r.GetLeave() {
		return c, invalid("the change is missing")
	}
	if err := h.nothingWaits(ctx, team); err != nil {
		return c, err
	}
	news := h.relayNews(team, "You stopped this team. Tutti told all the members.")
	for _, leg := range legs {
		c.tell(&news, team, leg, core.Stopped(h.name(), team.Name, team.Tag, leg.IsGroup))
	}
	c.store = func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		if _, err := h.queue(ctx, tx, q, news, "", nil); err != nil {
			return err
		}
		return q.DeleteTeamLegs(ctx, db.DeleteTeamLegsParams{OwnerID: h.ownerID, TeamID: team.Id})
	}
	return c, nil
}

// relayNews is a note in the chat that also goes to the members.
func (h *Hub) relayNews(team *tuttiv1.Team, body string) draft {
	return draft{msg: db.CreateMessageParams{ID: newID(), OwnerID: h.ownerID, TeamID: &team.Id, Notice: true, Body: body}}
}

// tell adds a message for one conversation.
func (c *teamChange) tell(news *draft, team *tuttiv1.Team, leg db.ListTeamLegsRow, body string) {
	var names []string
	for _, m := range team.Members {
		if carries(leg, m) {
			names = append(names, m.Name)
		}
	}
	c.notices = append(c.notices, &tuttiv1.TeamNotice{Network: leg.Network, Recipient: strings.Join(names, ", "), Body: body})
	news.deliveries = append(news.deliveries, draftDelivery{leg.ConversationID, leg.Network, body})
}

// carries tells if a member gets the messages of the team in a conversation.
func carries(leg db.ListTeamLegsRow, m *tuttiv1.TeamMember) bool {
	return leg.Network == m.Network && (leg.IsGroup || leg.IdentityID == m.IdentityId)
}

func (h *Hub) rename(team *tuttiv1.Team, name string) func(context.Context, pgx.Tx, *db.Queries) error {
	return func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		return q.RenameTeam(ctx, db.RenameTeamParams{OwnerID: h.ownerID, ID: team.Id, Name: name})
	}
}

// nothingWaits makes sure that no message for the team leaves later.
func (h *Hub) nothingWaits(ctx context.Context, team *tuttiv1.Team) error {
	waits, err := h.q.TeamHasScheduled(ctx, db.TeamHasScheduledParams{OwnerID: h.ownerID, TeamID: &team.Id})
	if err == nil && waits {
		err = precondition("a scheduled message waits for this team: cancel it first")
	}
	return err
}

func memberOf(team *tuttiv1.Team, identityID string) (*tuttiv1.TeamMember, error) {
	i := slices.IndexFunc(team.Members, func(m *tuttiv1.TeamMember) bool { return m.IdentityId == identityID })
	if i < 0 {
		return nil, invalid("this person is not in the team")
	}
	if len(team.Members) == 1 {
		return nil, precondition("this is the last member of the team")
	}
	return team.Members[i], nil
}

// newMember returns the person with the address that the team uses.
func (h *Hub) newMember(ctx context.Context, team *tuttiv1.Team, in *tuttiv1.TeamMemberInput) (m core.Member, err error) {
	if err := h.guard(ctx, in.GetPersonId()); err != nil {
		return m, err
	}
	if slices.ContainsFunc(team.Members, func(m *tuttiv1.TeamMember) bool { return m.PersonId == in.GetPersonId() }) {
		return m, invalid("this person is in the team already")
	}
	c, err := h.candidate(ctx, in)
	if err != nil {
		return m, err
	}
	for _, a := range c.Addresses {
		if in.Network == "" || a.Network == in.Network {
			return core.Member{PersonID: c.PersonID, Name: c.Name, Address: a}, nil
		}
	}
	if in.Network == "" {
		return m, precondition("%s has no address", c.Name)
	}
	return m, precondition("%s has no %s address", c.Name, core.Label(in.Network))
}

// addToRelay plans a new member. The networks that have no conversation for
// this member get a new one, and all the members see who joined.
func (h *Hub) addToRelay(ctx context.Context, team *tuttiv1.Team, legs []db.ListTeamLegsRow, m core.Member) (c teamChange, err error) {
	p := core.Plan{Mode: core.Relay}
	for _, old := range team.Members {
		p.Members = append(p.Members, core.Member{PersonID: old.PersonId, Name: old.Name, Address: core.Address{
			IdentityID: old.IdentityId, Network: old.Network, Address: old.Address, Name: old.NetworkName,
		}})
	}
	p.Members = append(p.Members, m)
	news := h.relayNews(team, fmt.Sprintf("%s is in the team now. Tutti told all the members.", m.Name))
	isGroup := h.hasGroups(m.Address.Network)
	joins := false
	for _, leg := range legs {
		if isGroup && leg.IsGroup && leg.Network == m.Address.Network {
			joins = true
			if c.network, err = h.onNetwork(leg, connector.GroupChange{Add: m.Address.Address}); err != nil {
				return c, err
			}
		}
		c.tell(&news, team, leg, p.Joined(h.name(), team.Name, team.Tag, leg.IsGroup))
	}
	member := db.AddTeamMemberParams{OwnerID: h.ownerID, TeamID: team.Id, IdentityID: m.Address.IdentityID}
	if joins {
		c.store = func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
			if err := q.AddTeamMember(ctx, member); err != nil {
				return err
			}
			_, err := h.queue(ctx, tx, q, news, "", nil)
			return err
		}
		return c, nil
	}
	x, err := h.pickLink(ctx, m.PersonID, m.Address.Network, "")
	if err != nil {
		return c, err
	}
	leg := core.Leg{Network: m.Address.Network, Group: isGroup, Members: []core.Member{m}}
	notice := p.Notice(h.name(), team.Name, team.Tag, leg)
	c.notices = append(c.notices, &tuttiv1.TeamNotice{Network: leg.Network, Recipient: m.Name, Body: notice})
	params := db.UpsertConversationParams{ID: newID(), OwnerID: h.ownerID, AccountID: x.accountID, Network: leg.Network}
	c.network = func(ctx context.Context) (err error) {
		if isGroup {
			params.ExternalID, err = x.connector.CreateGroup(ctx, team.Name, []string{m.Address.Address})
		} else {
			params.IdentityID = &m.Address.IdentityID
			params.ExternalID, err = x.connector.OpenDirect(ctx, m.Address.Address)
		}
		return refusedBy(leg.Network, err)
	}
	c.store = func(ctx context.Context, tx pgx.Tx, q *db.Queries) error {
		conv, err := q.UpsertConversation(ctx, params)
		if err != nil {
			return err
		}
		if err := q.AddTeamLeg(ctx, db.AddTeamLegParams{OwnerID: h.ownerID, TeamID: team.Id, ConversationID: conv.ID}); err != nil {
			return err
		}
		if err := q.AddTeamMember(ctx, member); err != nil {
			return err
		}
		news.deliveries = append(news.deliveries, draftDelivery{conv.ID, leg.Network, notice})
		_, err = h.queue(ctx, tx, q, news, "", nil)
		return err
	}
	return c, nil
}

// removeFromRelay plans the end of a member. Tutti tells nobody.
func (h *Hub) removeFromRelay(ctx context.Context, team *tuttiv1.Team, legs []db.ListTeamLegsRow, identityID string) (c teamChange, err error) {
	m, err := memberOf(team, identityID)
	if err != nil {
		return c, err
	}
	if err := h.nothingWaits(ctx, team); err != nil {
		return c, err
	}
	i := slices.IndexFunc(legs, func(leg db.ListTeamLegsRow) bool { return carries(leg, m) })
	if i < 0 {
		return c, errors.New("the team has no conversation for this person")
	}
	leg := legs[i]
	// A conversation that has other members stays.
	shared := slices.ContainsFunc(team.Members, func(o *tuttiv1.TeamMember) bool { return o != m && carries(leg, o) })
	if shared {
		if c.network, err = h.onNetwork(leg, connector.GroupChange{Remove: m.Address}); err != nil {
			return c, err
		}
	}
	c.store = func(ctx context.Context, _ pgx.Tx, q *db.Queries) error {
		if !shared {
			if err := q.DeleteTeamLeg(ctx, db.DeleteTeamLegParams{OwnerID: h.ownerID, TeamID: team.Id, ConversationID: leg.ConversationID}); err != nil {
				return err
			}
		}
		return q.RemoveTeamMember(ctx, db.RemoveTeamMemberParams{OwnerID: h.ownerID, TeamID: team.Id, IdentityID: m.IdentityId})
	}
	return c, nil
}
