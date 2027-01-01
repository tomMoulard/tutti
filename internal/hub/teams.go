package hub

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// teamDirectory holds all the teams, and the chats that they form. Teams with
// the same people are one chat. This follows merges, because it is computed
// for each request and not stored.
type teamDirectory struct {
	teams map[string]*tuttiv1.Team
	chats [][]string
}

func (d teamDirectory) chatOf(teamID string) []string {
	for _, c := range d.chats {
		if slices.Contains(c, teamID) {
			return c
		}
	}
	return nil
}

// networks returns the networks of all the members of a chat.
func (d teamDirectory) networks(chat []string) []string {
	var out []string
	for _, id := range chat {
		for _, m := range d.teams[id].GetMembers() {
			if !slices.Contains(out, m.Network) {
				out = append(out, m.Network)
			}
		}
	}
	return out
}

func (h *Hub) loadTeams(ctx context.Context) (teamDirectory, error) {
	return snapshot(ctx, h, func(ctx context.Context) (teamDirectory, error) {
		k := keptOf(ctx)
		if k != nil && k.teams != nil {
			return *k.teams, nil
		}
		d, err := h.readTeams(ctx)
		if err == nil && k != nil {
			k.teams = &d
		}
		return d, err
	})
}

func (h *Hub) readTeams(ctx context.Context) (teamDirectory, error) {
	d := teamDirectory{teams: map[string]*tuttiv1.Team{}}
	rows, err := h.q.ListTeams(ctx, h.ownerID)
	if err != nil {
		return d, err
	}
	people := map[string][]string{}
	for _, t := range rows {
		mode := tuttiv1.TeamMode_TEAM_MODE_NATIVE
		if core.Mode(t.Mode) == core.Relay {
			mode = tuttiv1.TeamMode_TEAM_MODE_RELAY
		}
		d.teams[t.ID] = &tuttiv1.Team{Id: t.ID, Name: t.Name, Mode: mode, Tag: t.Tag, MembersKnown: t.MembersKnown, CreatedAt: timestamppb.New(t.CreatedAt)}
		people[t.ID] = nil
	}
	mails, err := h.q.ListMailTeams(ctx, h.ownerID)
	if err != nil {
		return d, err
	}
	own := map[string]string{}
	for _, x := range mails {
		own[x.TeamID] = x.OwnAddress
		if t := d.teams[x.TeamID]; t != nil { // Or it is newer than the list of the teams.
			t.Mail = &tuttiv1.MailTeam{Company: core.Company(x.OwnAddress)}
		}
	}
	members, err := h.q.ListTeamMembers(ctx, h.ownerID)
	if err != nil {
		return d, err
	}
	for _, m := range members {
		t, ok := d.teams[m.TeamID]
		if !ok {
			continue // Outside a snapshot, a team can be newer than the list of the teams.
		}
		t.Members = append(t.Members, &tuttiv1.TeamMember{
			PersonId: m.PersonID, Name: m.Name, Network: m.Network, Address: m.Address, IdentityId: m.IdentityID, NetworkName: m.DisplayName,
			Outside: t.Mail != nil && core.IsOutside(own[m.TeamID], m.Address), New: m.IsNew, AddedBy: m.AddedBy, JoinedAt: timestamp(m.AddedAt),
		})
		people[m.TeamID] = append(people[m.TeamID], m.PersonID)
	}
	if err := h.addMailPeople(ctx, d, mails); err != nil {
		return d, err
	}
	d.chats = core.SamePeople(people)
	return d, h.readChanges(ctx, d)
}

// readChanges tells what the user can change in each team.
func (h *Hub) readChanges(ctx context.Context, d teamDirectory) error {
	rows, err := h.q.ListTeamNetworks(ctx, h.ownerID)
	if err != nil {
		return err
	}
	networks := map[string]string{}
	for _, r := range rows {
		networks[r.TeamID] = r.Network
	}
	for id, t := range d.teams {
		network, ok := networks[id]
		switch {
		case t.Mail != nil: // Each email selects its people.
		case !ok:
			t.Left = true
		case t.Mode == tuttiv1.TeamMode_TEAM_MODE_RELAY:
			t.CanRename, t.CanAdd, t.CanRemove, t.CanLeave = true, true, len(t.Members) > 1, true
		default:
			c := h.capabilities(network)
			t.CanRename, t.CanAdd, t.CanRemove, t.CanLeave = c.RenameGroups, c.AddMembers, c.RemoveMembers && len(t.Members) > 1, c.LeaveGroups
		}
	}
	return nil
}

type teamPlan struct {
	core.Plan
	name string
	tag  string
}

func teamName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return "", invalid("the team name must have 1 to 100 characters")
	}
	return name, nil
}

// candidate returns a person with the addresses on the connected networks.
func (h *Hub) candidate(ctx context.Context, in *tuttiv1.TeamMemberInput) (c core.Candidate, err error) {
	person, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: in.PersonId})
	if err != nil {
		return c, found(err, "person")
	}
	c = core.Candidate{PersonID: person.ID, Name: person.Name, Network: in.Network}
	networks, err := h.openNetworks(ctx)
	if err != nil {
		return c, err
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return c, err
	}
	last, err := h.q.LastPersonNetwork(ctx, db.LastPersonNetworkParams{OwnerID: h.ownerID, PersonID: person.ID, Networks: networks, Closed: closed.accounts})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return c, err
	}
	for _, network := range networks {
		identity, err := h.pickIdentity(ctx, person.ID, network, "")
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return c, err
		}
		a := core.Address{IdentityID: identity.ID, Network: network, Address: identity.Address, Name: identity.DisplayName}
		if network == last { // The network that the person uses comes first.
			c.Addresses = slices.Insert(c.Addresses, 0, a)
		} else {
			c.Addresses = append(c.Addresses, a)
		}
	}
	return c, nil
}

func (h *Hub) planTeam(ctx context.Context, name string, inputs []*tuttiv1.TeamMemberInput) (teamPlan, error) {
	p := teamPlan{}
	var err error
	if p.name, err = teamName(name); err != nil {
		return p, err
	}
	candidates := make([]core.Candidate, 0, len(inputs))
	for _, in := range inputs {
		c, err := h.candidate(ctx, in)
		if err != nil {
			return p, err
		}
		candidates = append(candidates, c)
	}
	plan, err := core.PlanTeam(candidates, h.hasGroups)
	if err != nil {
		return p, invalid("%w", err)
	}
	tags, err := h.q.ListTeamTags(ctx, h.ownerID)
	p.Plan, p.tag = plan, core.NewTag(p.name, tags)
	return p, err
}

// PreviewTeam implements the API.
func (h *Hub) PreviewTeam(ctx context.Context, r *tuttiv1.PreviewTeamRequest) (*tuttiv1.PreviewTeamResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.PreviewTeamResponse, error) { return h.previewTeam(ctx, r) })
}

func (h *Hub) previewTeam(ctx context.Context, r *tuttiv1.PreviewTeamRequest) (*tuttiv1.PreviewTeamResponse, error) {
	p, err := h.planTeam(ctx, r.Name, r.Members)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.PreviewTeamResponse{Mode: tuttiv1.TeamMode_TEAM_MODE_NATIVE, Warnings: p.Warnings()}
	ids := make([]string, len(p.Members))
	for i, m := range p.Members {
		ids[i] = m.PersonID
		res.Members = append(res.Members, &tuttiv1.TeamMember{PersonId: m.PersonID, Name: m.Name, Network: m.Address.Network, IdentityId: m.Address.IdentityID})
	}
	if p.Mode == core.Relay {
		res.Mode = tuttiv1.TeamMode_TEAM_MODE_RELAY
		for _, leg := range p.Legs {
			names := make([]string, len(leg.Members))
			for i, m := range leg.Members {
				names[i] = m.Name
			}
			res.Notices = append(res.Notices, &tuttiv1.TeamNotice{
				Network: leg.Network, Recipient: strings.Join(names, ", "), Body: p.Notice(h.name(), p.name, p.tag, leg),
			})
		}
	}
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return nil, err
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	slices.Sort(ids)
	for id, t := range dir.teams {
		if closed.has("", id) {
			continue
		}
		var other []string
		for _, m := range t.Members {
			other = append(other, m.PersonId)
		}
		slices.Sort(other)
		if slices.Equal(ids, slices.Compact(other)) {
			res.Warnings = append(res.Warnings, fmt.Sprintf(
				"You have a chat with these people already: %s. The new team appears in that chat.", dir.teams[dir.chatOf(id)[0]].Name))
			break
		}
	}
	return res, nil
}

// CreateTeam implements the API.
func (h *Hub) CreateTeam(ctx context.Context, r *tuttiv1.CreateTeamRequest) (*tuttiv1.CreateTeamResponse, error) {
	p, err := h.planTeam(ctx, r.Name, r.Members)
	if err != nil {
		return nil, err
	}
	if p.Mode == core.Relay && !r.AcceptRelay {
		return nil, precondition("this team copies messages between networks: show the preview, then set accept_relay")
	}
	h.groupMu.Lock()
	defer h.groupMu.Unlock()
	if team, err := h.createdBefore(ctx, r.ClientId); err != nil || team != nil {
		return &tuttiv1.CreateTeamResponse{Team: team}, err
	}
	// A lost connection must not leave a group on the network without its team.
	ctx = context.WithoutCancel(ctx)
	// The groups come first, because a network can refuse them.
	external, from := make([]string, len(p.Legs)), make([]*link, len(p.Legs))
	var created []string
	for i, leg := range p.Legs {
		x, err := h.pickLink(ctx, leg.Members[0].PersonID, leg.Network, r.AccountId)
		if err != nil {
			return nil, err
		}
		from[i] = x
		if leg.Group {
			addresses := make([]string, len(leg.Members))
			for j, m := range leg.Members {
				addresses[j] = m.Address.Address
			}
			external[i], err = x.connector.CreateGroup(ctx, p.name, addresses)
		} else {
			external[i], err = x.connector.OpenDirect(ctx, leg.Members[0].Address.Address)
		}
		if err != nil {
			err = fmt.Errorf("%s: %w", core.Label(leg.Network), err)
			if len(created) > 0 {
				err = fmt.Errorf("%w (an empty group stays on %s)", err, strings.Join(created, ", "))
			}
			return nil, connect.NewError(connect.CodeUnavailable, err)
		}
		if leg.Group {
			created = append(created, core.Label(leg.Network))
		}
	}
	teamID := newID()
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		err := q.CreateTeam(ctx, db.CreateTeamParams{ID: teamID, OwnerID: h.ownerID, Name: p.name, Mode: string(p.Mode), Tag: p.tag, ClientID: optional(r.ClientId)})
		if err != nil {
			return err
		}
		for _, m := range p.Members {
			err := q.AddTeamMember(ctx, db.AddTeamMemberParams{OwnerID: h.ownerID, TeamID: teamID, IdentityID: m.Address.IdentityID})
			if err != nil {
				return err
			}
		}
		notice := draft{msg: db.CreateMessageParams{
			ID: newID(), OwnerID: h.ownerID, TeamID: &teamID, Notice: true, SentAt: time.Now(),
			Body: "Relay started. Tutti told all the members that it copies the messages.",
		}}
		for i, leg := range p.Legs {
			params := db.UpsertConversationParams{
				ID: newID(), OwnerID: h.ownerID, AccountID: from[i].accountID, Network: leg.Network, ExternalID: external[i],
			}
			if !leg.Group {
				params.IdentityID = &leg.Members[0].Address.IdentityID
			}
			conv, err := q.UpsertConversation(ctx, params)
			if err != nil {
				return err
			}
			if err := q.AddTeamLeg(ctx, db.AddTeamLegParams{OwnerID: h.ownerID, TeamID: teamID, ConversationID: conv.ID}); err != nil {
				return err
			}
			notice.deliveries = append(notice.deliveries, draftDelivery{conv.ID, leg.Network, p.Notice(h.name(), p.name, p.tag, leg)})
		}
		if p.Mode == core.Native {
			return nil
		}
		_, err = h.queue(ctx, tx, q, notice, "", nil)
		return err
	})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	dir, err := h.loadTeams(ctx)
	return &tuttiv1.CreateTeamResponse{Team: dir.teams[teamID]}, err
}

// createdBefore returns the team that already has this client ID, if there is one.
func (h *Hub) createdBefore(ctx context.Context, clientID string) (*tuttiv1.Team, error) {
	if clientID == "" {
		return nil, nil
	}
	id, err := h.q.FindTeamByClientID(ctx, db.FindTeamByClientIDParams{OwnerID: h.ownerID, ClientID: &clientID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dir, err := h.loadTeams(ctx)
	return dir.teams[id], err
}
