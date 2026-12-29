package core

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Mode is how a team works.
type Mode string

// The two team modes.
const (
	Native Mode = "native" // One real group on one network.
	Relay  Mode = "relay"  // Tutti forwards messages between networks.
)

// Address is one way to reach a member.
type Address struct {
	IdentityID string
	Network    string
	Address    string
	// Name is the name that the person has on the network.
	Name string
}

// Candidate is a person that the user wants in a team.
type Candidate struct {
	PersonID string
	Name     string
	// Network is the choice of the user. Empty lets the plan decide.
	Network string
	// Addresses are in order of preference.
	Addresses []Address
}

// Member is a candidate with the address that the team uses.
type Member struct {
	PersonID string
	Name     string
	Address  Address
}

// Leg is one conversation that carries the team.
type Leg struct {
	Network string
	// Group is false for a direct conversation, which has exactly one member.
	Group   bool
	Members []Member
}

// Plan is the shape of a new team.
type Plan struct {
	Mode    Mode
	Members []Member
	Legs    []Leg
}

// PlanTeam selects one native group when all the members share a network with
// groups. If they do not, it plans a relay: one group per network with groups,
// and one direct conversation per member on the other networks.
func PlanTeam(candidates []Candidate, hasGroups func(network string) bool) (Plan, error) {
	if len(candidates) < 2 {
		return Plan{}, errors.New("a team needs two people or more")
	}
	common := commonNetwork(candidates, hasGroups)
	plan := Plan{Mode: Relay}
	seen := map[string]bool{}
	for _, c := range candidates {
		if seen[c.PersonID] {
			return Plan{}, fmt.Errorf("%s is in the team two times", c.Name)
		}
		seen[c.PersonID] = true
		want := c.Network
		if want == "" {
			want = common
		}
		i := 0
		if want != "" {
			i = slices.IndexFunc(c.Addresses, func(a Address) bool { return a.Network == want })
			if i < 0 {
				return Plan{}, fmt.Errorf("%s has no %s address", c.Name, Label(want))
			}
		}
		if len(c.Addresses) == 0 {
			return Plan{}, fmt.Errorf("%s has no address", c.Name)
		}
		plan.Members = append(plan.Members, Member{PersonID: c.PersonID, Name: c.Name, Address: c.Addresses[i]})
	}
	for _, m := range plan.Members {
		network := m.Address.Network
		if !hasGroups(network) {
			plan.Legs = append(plan.Legs, Leg{Network: network, Members: []Member{m}})
			continue
		}
		i := slices.IndexFunc(plan.Legs, func(l Leg) bool { return l.Group && l.Network == network })
		if i < 0 {
			plan.Legs = append(plan.Legs, Leg{Network: network, Group: true})
			i = len(plan.Legs) - 1
		}
		plan.Legs[i].Members = append(plan.Legs[i].Members, m)
	}
	if len(plan.Legs) == 1 && plan.Legs[0].Group {
		plan.Mode = Native
	}
	return plan, nil
}

// commonNetwork returns a network with groups where each candidate has an
// address and that does not conflict with a choice of the user.
func commonNetwork(candidates []Candidate, hasGroups func(string) bool) string {
	for _, first := range candidates[0].Addresses {
		if !hasGroups(first.Network) {
			continue
		}
		all := !slices.ContainsFunc(candidates, func(c Candidate) bool {
			return (c.Network != "" && c.Network != first.Network) ||
				!slices.ContainsFunc(c.Addresses, func(a Address) bool { return a.Network == first.Network })
		})
		if all {
			return first.Network
		}
	}
	return ""
}

// Warnings lists what the user must know before the team starts.
func (p Plan) Warnings() []string {
	if p.Mode == Native {
		return nil
	}
	var labels, work []string
	for _, l := range p.Legs {
		label := Label(l.Network)
		if !slices.Contains(labels, label) {
			labels = append(labels, label)
			if n, ok := FindNetwork(l.Network); ok && n.Work {
				work = append(work, label)
			}
		}
	}
	out := []string{"Tutti copies each message of this team to: " + strings.Join(labels, ", ") + "."}
	if len(work) > 0 {
		out = append(out, "Messages from "+strings.Join(work, " and ")+
			" leave the company. Make sure that the company permits this.")
	}
	return out
}

// Notice is the text that a leg receives when a relay starts. It has the names
// of the networks, because the names of the contacts are private.
func (p Plan) Notice(owner, team, tag string, leg Leg) string {
	s := p.added(owner, "you", team)
	if !leg.Group {
		s += " To write to the team, start your message with #" + tag + ". Your other messages stay private."
	}
	return s
}

// Joined is the text that the other legs receive when the last member of the
// plan is new.
func (p Plan) Joined(owner, team, tag string, groupLeg bool) string {
	return RelayBody(tag, groupLeg, "", p.added(owner, p.Members[len(p.Members)-1].public(), team))
}

func (p Plan) added(owner, who, team string) string {
	members := make([]string, len(p.Members))
	for i, m := range p.Members {
		members[i] = m.public()
	}
	return fmt.Sprintf("%s added %s to the team %q with %s. Messages of this team are copied to all these networks.",
		owner, who, team, strings.Join(members, ", "))
}

// public is the name that the other members can see.
func (m Member) public() string {
	return PublicName(m.Address.Name, m.Address.Address) + " (" + Label(m.Address.Network) + ")"
}

// PublicName is the name of a person on the network. A number or an address is
// private, so a person without a name stays without one.
func PublicName(name, address string) string {
	if name == "" || name == address || IsNumber(name) {
		return "a person"
	}
	return name
}

// Stopped is the text that a leg receives when the owner ends a relay.
func Stopped(owner, team, tag string, groupLeg bool) string {
	return RelayBody(tag, groupLeg, "", fmt.Sprintf("%s stopped the team %q. Your messages are not copied to the other networks now.", owner, team))
}

// RelayBody is the text that a leg receives for a message. An empty sender
// means that the owner wrote it.
func RelayBody(tag string, groupLeg bool, sender, body string) string {
	if sender != "" {
		body = sender + ": " + body
	}
	if !groupLeg {
		body = "[#" + tag + "] " + body
	}
	return body
}

// ParseTag splits "#trip hello" into "trip" and "hello". Without a tag or
// without a text, the message is a private message and tag is empty.
func ParseTag(body string) (tag, rest string) {
	s := strings.TrimSpace(body)
	if !strings.HasPrefix(s, "#") {
		return "", body
	}
	end := strings.IndexFunc(s, unicode.IsSpace)
	if end < 0 {
		return "", body
	}
	return strings.ToLower(strings.TrimRight(s[1:end], ":,.")), strings.TrimSpace(s[end:])
}

// NewTag makes a short tag from a team name that is not in taken.
func NewTag(name string, taken []string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if b.Len() >= 12 {
			break
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	base := b.String()
	if base == "" {
		base = "team"
	}
	tag := base
	for i := 2; slices.Contains(taken, tag); i++ {
		tag = base + strconv.Itoa(i)
	}
	return tag
}

// SamePeople groups teams that have exactly the same people. The key is a team
// ID and the value is the set of person IDs. Each group is sorted by team ID.
//
// Two groups with the same people are one chat, on one network or on many.
func SamePeople(teams map[string][]string) [][]string {
	byPeople := map[string][]string{}
	for team, people := range teams {
		p := slices.Clone(people)
		slices.Sort(p)
		key := strings.Join(slices.Compact(p), "\n")
		if key == "" {
			key = team // Unknown members: never join these teams.
		}
		byPeople[key] = append(byPeople[key], team)
	}
	out := make([][]string, 0, len(byPeople))
	for _, ids := range byPeople {
		slices.Sort(ids)
		out = append(out, ids)
	}
	slices.SortFunc(out, slices.Compare)
	return out
}
