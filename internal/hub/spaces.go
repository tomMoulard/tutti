package hub

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	maxSpaces    = 20
	maxSpaceName = 40
)

// everything is the view of all the accounts, and the one without a space.
const everything = ""

type viewKey struct{}

// door tells when a view shows the accounts that wait for the passkey.
type door int

const (
	// opensByUnlock is for a request of the user.
	opensByUnlock door = iota
	// alwaysOpen is for a workflow. The user made it in its space, so it works
	// there also while the space waits for the passkey.
	alwaysOpen
	// alwaysShut is for the assistant: nobody unlocks its work, and what it
	// tells stays on the screen after the lock.
	alwaysShut
)

// view is a space that a context sees in place of the one that the user opened.
type view struct {
	space string
	door  door
}

func withView(ctx context.Context, v view) context.Context {
	return context.WithValue(ctx, viewKey{}, v)
}

// lookIn makes a context see a space.
func lookIn(ctx context.Context, space string) context.Context {
	return withView(ctx, view{space, opensByUnlock})
}

// everywhere makes a context see all the accounts.
func everywhere(ctx context.Context) context.Context { return lookIn(ctx, everything) }

// lookWhere makes a context see what a search asks for: all the accounts, one
// space, or the open space.
func lookWhere(ctx context.Context, r interface {
	GetAllSpaces() bool
	GetSpaceId() string
},
) context.Context {
	if r.GetAllSpaces() {
		return everywhere(ctx)
	}
	return lookAt(ctx, r.GetSpaceId())
}

// lookAt makes a context see a space, or the open one without an ID.
func lookAt(ctx context.Context, space string) context.Context {
	if space == "" {
		return ctx
	}
	return lookIn(ctx, space)
}

// workView is what a workflow reads and writes in. A text for the user goes to
// the conversation with the assistant, see talkIn.
func workView(w db.Workflow, plan *tuttiv1.WorkflowPlan) view {
	v := view{value(w.SpaceID), alwaysOpen}
	if v.space == everything && plan.GetResult() == tuttiv1.WorkflowResult_WORKFLOW_RESULT_ME {
		v.door = alwaysShut
	}
	return v
}

// talkIn makes a context see what a conversation with the assistant can tell.
// The passkey of a space closes its conversation too, but the one of
// "Everything" is always visible.
func (h *Hub) talkIn(ctx context.Context) (context.Context, error) {
	space, err := h.openSpace(ctx)
	if err != nil || space != everything {
		return ctx, err
	}
	return withView(ctx, view{space, alwaysShut}), nil
}

func (h *Hub) view(ctx context.Context) (view, error) {
	if v, ok := ctx.Value(viewKey{}).(view); ok {
		return v, nil
	}
	space, err := h.userSpace(ctx)
	return view{space: space}, err
}

// openSpace returns the ID of the space that the context sees.
func (h *Hub) openSpace(ctx context.Context) (string, error) {
	v, err := h.view(ctx)
	return v.space, err
}

// userSpace returns the ID of the space that the user opened.
func (h *Hub) userSpace(ctx context.Context) (string, error) {
	s, err := h.settingsRow(ctx)
	return value(s.OpenSpaceID), err
}

// shut is what a view does not show.
type shut struct{ accounts, teams []string }

// hasAny tells that the view does not show one of the accounts, or the team.
func (s shut) hasAny(accounts []string, teamID string) bool {
	return s.has("", teamID) || slices.ContainsFunc(accounts, func(id string) bool { return s.has(id, "") })
}

func (s shut) has(accountID, teamID string) bool {
	return slices.Contains(s.accounts, accountID) || slices.Contains(s.teams, teamID)
}

// closed returns what the context does not show. It is the only filter of the
// spaces: each query of the chats, the messages, and the numbers gets it.
func (h *Hub) closed(ctx context.Context) (shut, error) {
	v, err := h.view(ctx)
	if err != nil {
		return shut{}, err
	}
	k := keptOf(ctx)
	if k != nil {
		if known, ok := k.closed[v]; ok {
			return known, nil
		}
	}
	unlocked := v.door == alwaysOpen
	if v.door == opensByUnlock {
		if unlocked, err = h.unlocked(ctx); err != nil {
			return shut{}, err
		}
	}
	out, err := h.closedIn(ctx, v.space, unlocked)
	if err == nil && k != nil {
		if k.closed == nil {
			k.closed = map[view]shut{}
		}
		k.closed[v] = out
	}
	return out, err
}

// closedIn returns what a space does not show, with or without an unlock.
func (h *Hub) closedIn(ctx context.Context, space string, unlocked bool) (shut, error) {
	accounts, err := h.q.ListClosedAccounts(ctx, db.ListClosedAccountsParams{OwnerID: h.ownerID, SpaceID: space, Unlocked: unlocked})
	if err != nil || len(accounts) == 0 {
		return shut{accounts: list(accounts)}, err
	}
	teams, err := h.q.ListClosedTeams(ctx, db.ListClosedTeamsParams{OwnerID: h.ownerID, Closed: accounts})
	return shut{accounts, teams}, err
}

// unseen is all that a request must not return: the hidden chats, and what the
// open space does not show.
type unseen struct {
	chats  map[string]bool
	closed []string // The accounts.
}

func (h *Hub) unseen(ctx context.Context) (unseen, error) {
	return snapshot(ctx, h, func(ctx context.Context) (unseen, error) {
		hidden, err := h.hiddenNow(ctx)
		if err != nil {
			return unseen{}, err
		}
		closed, err := h.closed(ctx)
		for _, id := range closed.teams {
			hidden[id] = true
		}
		return unseen{hidden, closed.accounts}, err
	})
}

// list returns the chats as a parameter for the database.
func (u unseen) list() []string { return list(slices.Collect(maps.Keys(u.chats))) }

// call tells that the screen must not show who calls.
func (u unseen) call(c db.GetCallRow) bool {
	return u.chats[c.PersonID] || slices.Contains(u.closed, value(c.AccountID))
}

var errOtherSpace = precondition("this is in another space: open that space first")

// guardSpace refuses what the open space does not show.
func (h *Hub) guardSpace(ctx context.Context, accountID string, teamIDs ...string) error {
	closed, err := h.closed(ctx)
	if err != nil {
		return err
	}
	if closed.has(accountID, "") || slices.ContainsFunc(teamIDs, func(id string) bool { return closed.has("", id) }) {
		return errOtherSpace
	}
	return nil
}

// guardRun refuses a run that used what the open space does not show.
func (h *Hub) guardRun(ctx context.Context, accounts []string, teamID string) error {
	closed, err := h.closed(ctx)
	if err == nil && closed.hasAny(accounts, teamID) {
		err = errOtherSpace
	}
	return err
}

// guardFile refuses a file that this request must not see.
func (h *Hub) guardFile(ctx context.Context, a db.GetAttachmentRow) error {
	if err := h.guard(ctx, a.ChatID); err != nil {
		return err
	}
	return h.guardSpace(ctx, a.AccountID)
}

// openLinks returns the connected accounts that the open space shows.
func (h *Hub) openLinks(ctx context.Context) ([]*link, error) {
	closed, err := h.closed(ctx)
	return slices.DeleteFunc(h.links.list(), func(x *link) bool { return closed.has(x.accountID, "") }), err
}

// openLinksOf returns the ones of a network.
func (h *Hub) openLinksOf(ctx context.Context, network string) ([]*link, error) {
	links, err := h.openLinks(ctx)
	return slices.DeleteFunc(links, func(x *link) bool { return x.network != network }), err
}

// openNetworks returns the networks of openLinks.
func (h *Hub) openNetworks(ctx context.Context) ([]string, error) {
	links, err := h.openLinks(ctx)
	return slices.DeleteFunc(h.links.networks(), func(id string) bool {
		return !slices.ContainsFunc(links, func(x *link) bool { return x.network == id })
	}), err
}

// openTeams returns the teams, and in each chat only the ones of the open space.
func (h *Hub) openTeams(ctx context.Context) (teamDirectory, error) {
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return dir, err
	}
	closed, err := h.closed(ctx)
	if err != nil || len(closed.teams) == 0 {
		return dir, err
	}
	var chats [][]string
	for _, chat := range dir.chats {
		open := slices.DeleteFunc(slices.Clone(chat), func(id string) bool { return closed.has("", id) })
		if len(open) > 0 {
			chats = append(chats, open)
		}
	}
	dir.chats = chats
	return dir, nil
}

// closedIdentities returns the addresses that belong to the closed accounts, of
// one person or of all.
func (h *Hub) closedIdentities(ctx context.Context, personID string) ([]string, error) {
	closed, err := h.closed(ctx)
	if err != nil || len(closed.accounts) == 0 {
		return []string{}, err
	}
	ids, err := h.q.ListClosedIdentities(ctx, db.ListClosedIdentitiesParams{OwnerID: h.ownerID, PersonID: personID, Closed: closed.accounts})
	return list(ids), err
}

// pickIdentity returns the address of a person on a network. An empty address
// selects the one of the latest message.
func (h *Hub) pickIdentity(ctx context.Context, personID, network, address string) (db.Identity, error) {
	closed, err := h.closedIdentities(ctx, personID)
	if err != nil {
		return db.Identity{}, err
	}
	return h.q.PickIdentity(ctx, db.PickIdentityParams{OwnerID: h.ownerID, PersonID: personID, Network: network, Address: address, Without: closed})
}

// withoutClosed removes the addresses of the closed accounts from persons.
func (h *Hub) withoutClosed(ctx context.Context, persons map[string]*tuttiv1.Person, only string) error {
	closed, err := h.closedIdentities(ctx, only)
	if err != nil || len(closed) == 0 {
		return err
	}
	gone := map[string]bool{}
	for _, id := range closed {
		gone[id] = true
	}
	for _, p := range persons {
		p.Identities = slices.DeleteFunc(p.Identities, func(i *tuttiv1.Identity) bool { return gone[i.Id] })
	}
	return nil
}

// openPersons removes what belongs to the closed accounts: the addresses, and
// the persons that have no other one.
func (h *Hub) openPersons(ctx context.Context, persons map[string]*tuttiv1.Person) error {
	closed, err := h.closed(ctx)
	if err != nil || len(closed.accounts) == 0 {
		return err
	}
	err = h.withoutClosed(ctx, persons, "")
	maps.DeleteFunc(persons, func(_ string, p *tuttiv1.Person) bool { return len(p.Identities) == 0 })
	return err
}

// elsewhere tells where the other chats with a person are.
func (h *Hub) elsewhere(ctx context.Context, personID string) ([]*tuttiv1.ChatElsewhere, error) {
	closed, err := h.closed(ctx)
	if err != nil || len(closed.accounts) == 0 {
		return nil, err
	}
	rows, err := h.q.ListElsewhere(ctx, db.ListElsewhereParams{OwnerID: h.ownerID, PersonID: personID, Closed: closed.accounts})
	var out []*tuttiv1.ChatElsewhere
	for _, r := range rows {
		out = append(out, &tuttiv1.ChatElsewhere{Network: r.Network, Label: core.Label(r.Network), SpaceId: r.SpaceID, SpaceName: r.SpaceName})
	}
	return out, err
}

// spaceOf returns the first space that has all these accounts. The assistant
// answers there.
func (h *Hub) spaceOf(ctx context.Context, accounts ...string) (string, error) {
	spaces, err := h.q.ListSpaces(ctx, h.ownerID)
	return firstSpace(spaces, accounts...), err
}

func firstSpace(spaces []db.Space, accounts ...string) string {
	for _, s := range spaces {
		isOut := func(id string) bool { return !slices.Contains(s.Accounts, id) }
		if len(accounts) > 0 && !slices.ContainsFunc(accounts, isOut) {
			return s.ID
		}
	}
	return everything
}

// leavesSpace tells the two spaces of the first copy that leaves the space of
// its message.
func (h *Hub) leavesSpace(ctx context.Context, sources []located, copies []draft) (*tuttiv1.OtherSpace, error) {
	spaces, err := h.q.ListSpaces(ctx, h.ownerID)
	if err != nil || len(spaces) == 0 {
		return nil, err
	}
	for _, m := range sources {
		from, err := h.q.ListMessageAccounts(ctx, db.ListMessageAccountsParams{OwnerID: h.ownerID, MessageID: m.Id})
		if err != nil {
			return nil, err
		}
		for _, c := range copies {
			var chats []string
			for _, d := range c.deliveries {
				chats = append(chats, d.conversationID)
			}
			to, err := h.q.ListConversationAccounts(ctx, db.ListConversationAccountsParams{OwnerID: h.ownerID, Ids: chats})
			if err != nil {
				return nil, err
			}
			if other := otherSpace(spaces, from, to); other != nil {
				return other, nil
			}
		}
	}
	return nil, nil
}

// otherSpace returns the two spaces of a copy, or nil when one space has an
// account of the message and all the accounts of the copy. An account without a
// space has nothing that can leave a space.
func otherSpace(spaces []db.Space, from, to []string) *tuttiv1.OtherSpace {
	left := everything
	for _, id := range from {
		if firstSpace(spaces, append(to, id)...) != everything {
			return nil
		}
		if left == everything {
			left = firstSpace(spaces, id)
		}
	}
	if left == everything {
		return nil
	}
	return &tuttiv1.OtherSpace{FromSpaceId: left, ToSpaceId: firstSpace(spaces, to...)}
}

// showsWork tells which workflows this request can see. Each one belongs to a
// space, and "Everything" shows all of them.
func (h *Hub) showsWork(ctx context.Context) (func(space *string) bool, error) {
	open, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	locked, err := h.lockedSpaces(ctx)
	return func(space *string) bool {
		id := value(space)
		return (open == everything || open == id) && !locked[id]
	}, err
}

// guardWork refuses a workflow that this request cannot see.
func (h *Hub) guardWork(ctx context.Context, space *string) error {
	shows, err := h.showsWork(ctx)
	if err == nil && !shows(space) {
		err = errOtherSpace
	}
	return err
}

// lockedSpaces returns the spaces that need an unlock before they open.
func (h *Hub) lockedSpaces(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	unlocked, err := h.unlocked(ctx)
	if err != nil || unlocked {
		return out, err
	}
	spaces, err := h.q.ListSpaces(ctx, h.ownerID)
	for _, s := range spaces {
		out[s.ID] = s.AskPasskey
	}
	return out, err
}

func protoSpace(s db.Space) *tuttiv1.Space {
	return &tuttiv1.Space{Id: s.ID, Name: s.Name, AccountIds: s.Accounts, AskPasskey: s.AskPasskey, Hours: protoHours(s)}
}

// ListSpaces implements the API.
func (h *Hub) ListSpaces(ctx context.Context, _ *tuttiv1.ListSpacesRequest) (*tuttiv1.ListSpacesResponse, error) {
	return snapshot(ctx, h, h.listSpaces)
}

func (h *Hub) listSpaces(ctx context.Context) (*tuttiv1.ListSpacesResponse, error) {
	spaces, err := h.q.ListSpaces(ctx, h.ownerID)
	if err != nil || len(spaces) == 0 {
		return &tuttiv1.ListSpacesResponse{}, err
	}
	res := &tuttiv1.ListSpacesResponse{}
	if res.OpenSpaceId, err = h.openSpace(ctx); err != nil {
		return nil, err
	}
	if res.Switched, err = h.switched(ctx, spaces); err != nil {
		return nil, err
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	unread, err := h.closedUnread(ctx, closed)
	if err != nil {
		return nil, err
	}
	locked, err := h.lockedSpaces(ctx)
	if err != nil {
		return nil, err
	}
	for _, s := range spaces {
		out := protoSpace(s)
		for _, id := range s.Accounts {
			if !locked[s.ID] {
				out.Unread += unread[id]
			}
		}
		res.Spaces = append(res.Spaces, out)
	}
	failed, err := h.q.CountClosedFailed(ctx, db.CountClosedFailedParams{OwnerID: h.ownerID, Closed: closed.accounts})
	for _, f := range failed {
		res.NotSent = append(res.NotSent, &tuttiv1.NotSent{SpaceId: firstSpace(spaces, f.AccountID), Network: f.Network, Messages: f.Messages})
	}
	return res, err
}

// closedUnread counts the new messages of each closed account, without the
// chats that are silent or hidden.
func (h *Hub) closedUnread(ctx context.Context, closed shut) (map[string]int32, error) {
	without, err := h.allHidden(ctx)
	if err != nil {
		return nil, err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return nil, err
	}
	for id, f := range flags {
		options, err := readChatOptions(f)
		if err != nil {
			return nil, err
		}
		without[id] = without[id] || mutedNow(f, options)
	}
	maps.DeleteFunc(without, func(_ string, silent bool) bool { return !silent })
	rows, err := h.q.CountClosedUnread(ctx, db.CountClosedUnreadParams{
		OwnerID: h.ownerID, Closed: closed.accounts, Without: list(slices.Collect(maps.Keys(without))),
	})
	out := map[string]int32{}
	for _, r := range rows {
		out[r.AccountID] = r.Unread
	}
	return out, err
}

var errSpaceLocked = connect.NewError(connect.CodePermissionDenied, errors.New("a space asks for your passkey: unlock it first"))

// guardSpaces protects the content of the spaces. While one of them asks for
// the passkey, a person without it must not move its accounts to a different
// space.
func (h *Hub) guardSpaces(ctx context.Context) error {
	locked, err := h.lockedSpaces(ctx)
	if err == nil && slices.Contains(slices.Collect(maps.Values(locked)), true) {
		return errSpaceLocked
	}
	return err
}

// SaveSpace implements the API.
func (h *Hub) SaveSpace(ctx context.Context, r *tuttiv1.SaveSpaceRequest) (*tuttiv1.SaveSpaceResponse, error) {
	p, err := h.checkSpace(ctx, r.Space)
	if err != nil {
		return nil, err
	}
	var s db.Space
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		old, err := q.GetSpace(ctx, db.GetSpaceParams{OwnerID: h.ownerID, ID: p.ID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if s, err = q.SaveSpace(ctx, p); err != nil || proto.Equal(protoHours(old), protoHours(s)) {
			return found(err, "space")
		}
		return q.RestartSpaceHours(ctx, h.ownerID)
	})
	if err != nil {
		return nil, err
	}
	h.spacesChanged()
	return &tuttiv1.SaveSpaceResponse{Space: protoSpace(s)}, nil
}

func (h *Hub) checkSpace(ctx context.Context, s *tuttiv1.Space) (db.SaveSpaceParams, error) {
	accounts := slices.Sorted(slices.Values(s.GetAccountIds()))
	hours := s.GetHours()
	p := db.SaveSpaceParams{
		ID: s.GetId(), OwnerID: h.ownerID, Name: strings.TrimSpace(s.GetName()), Accounts: list(slices.Compact(accounts)), AskPasskey: s.GetAskPasskey(),
		Weekdays:    list(slices.Compact(slices.Sorted(slices.Values(hours.GetWeekdays())))),
		StartMinute: hours.GetStartMinute(), EndMinute: hours.GetEndMinute(), Switches: hours.GetSwitches(),
	}
	if !coreHours(hours).Valid() {
		return p, invalid("the hours of a space need two different times and the days of a week")
	}
	if p.Name == "" || utf8.RuneCountInString(p.Name) > maxSpaceName {
		return p, invalid("the space needs a name of 1 to %d characters", maxSpaceName)
	}
	own, err := h.q.ListOwnAccounts(ctx, db.ListOwnAccountsParams{OwnerID: h.ownerID, Ids: p.Accounts})
	if err != nil {
		return p, err
	}
	if len(own) != len(p.Accounts) {
		return p, invalid("an account of the space is not yours")
	}
	if err := h.guardSpaces(ctx); err != nil {
		return p, err
	}
	if p.AskPasskey {
		settings, err := h.settingsRow(ctx)
		if err != nil {
			return p, err
		}
		if settings.PassphraseHash == nil {
			return p, precondition("set a passphrase before a space asks for your passkey")
		}
	}
	if p.ID != "" {
		_, err := h.q.GetSpace(ctx, db.GetSpaceParams{OwnerID: h.ownerID, ID: p.ID})
		return p, found(err, "space")
	}
	p.ID = newID()
	spaces, err := h.q.ListSpaces(ctx, h.ownerID)
	if err == nil && len(spaces) >= maxSpaces {
		err = precondition("you can have %d spaces", maxSpaces)
	}
	return p, err
}

// DeleteSpace implements the API. A workflow of the space stops, because it can
// read and write more in "Everything" than the user permitted.
func (h *Hub) DeleteSpace(ctx context.Context, r *tuttiv1.DeleteSpaceRequest) (*tuttiv1.DeleteSpaceResponse, error) {
	if err := h.guardSpaces(ctx); err != nil {
		return nil, err
	}
	return &tuttiv1.DeleteSpaceResponse{}, h.changeProfile(ctx, func(q *db.Queries) error {
		if err := q.StopSpaceWorkflows(ctx, db.StopSpaceWorkflowsParams{OwnerID: h.ownerID, SpaceID: &r.SpaceId}); err != nil {
			return err
		}
		if err := q.StopOpenRuns(ctx, db.StopOpenRunsParams{OwnerID: h.ownerID, SpaceID: r.SpaceId, Error: "You deleted its space."}); err != nil {
			return err
		}
		if err := h.leaveSpace(ctx, q, r.SpaceId); err != nil {
			return err
		}
		n, err := q.DeleteSpace(ctx, db.DeleteSpaceParams{OwnerID: h.ownerID, ID: r.SpaceId})
		if err == nil && n == 0 {
			err = found(pgx.ErrNoRows, "space")
		}
		return err
	})
}

// OpenSpace implements the API.
func (h *Hub) OpenSpace(ctx context.Context, r *tuttiv1.OpenSpaceRequest) (*tuttiv1.OpenSpaceResponse, error) {
	if r.SpaceId != everything {
		if _, err := h.q.GetSpace(ctx, db.GetSpaceParams{OwnerID: h.ownerID, ID: r.SpaceId}); err != nil {
			return nil, found(err, "space")
		}
	}
	locked, err := h.lockedSpaces(ctx)
	if err != nil {
		return nil, err
	}
	if locked[r.SpaceId] {
		return nil, errSpaceLocked
	}
	return &tuttiv1.OpenSpaceResponse{}, h.changeProfile(ctx, func(q *db.Queries) error {
		return q.SetOpenSpace(ctx, db.SetOpenSpaceParams{OwnerID: h.ownerID, SpaceID: optional(r.SpaceId), Stays: r.Stay})
	})
}

// spacesChanged tells the clients to load everything again, because a space
// changes each list and each number.
func (h *Hub) spacesChanged() {
	h.bus.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_READY})
}

// setPinned pins a chat in a space.
func (h *Hub) setPinned(ctx context.Context, q *db.Queries, space, chatID string, pinned bool) error {
	if space == everything {
		return q.PinChat(ctx, db.PinChatParams{OwnerID: h.ownerID, ChatID: chatID, Pinned: pinned})
	}
	return q.PinSpaceChat(ctx, db.PinSpaceChatParams{OwnerID: h.ownerID, SpaceID: space, ChatID: chatID, Pinned: pinned})
}

// setSection moves a chat to a section of a space.
func setSection(ctx context.Context, q *db.Queries, space string, p db.SetChatSectionParams) error {
	if space == everything {
		return q.SetChatSection(ctx, p)
	}
	return q.SetSpaceChatSection(ctx, db.SetSpaceChatSectionParams{
		OwnerID: p.OwnerID, SpaceID: space, ChatID: p.ChatID, SectionByHand: p.SectionByHand, SectionID: p.SectionID,
	})
}

// placeInSpace gives the flags the pins and the sections of the open space.
// The other flags are the same in each space.
func (h *Hub) placeInSpace(ctx context.Context, rows []db.ChatFlag) ([]db.ChatFlag, error) {
	space, err := h.openSpace(ctx)
	if err != nil || space == everything {
		return rows, err
	}
	places, err := h.q.ListSpaceChats(ctx, db.ListSpaceChatsParams{OwnerID: h.ownerID, SpaceID: space})
	for i := range rows {
		rows[i].Pinned, rows[i].SectionByHand, rows[i].SectionID = false, false, nil
	}
	for _, p := range places {
		i := slices.IndexFunc(rows, func(f db.ChatFlag) bool { return f.ChatID == p.ChatID })
		if i < 0 {
			i = len(rows)
			rows = append(rows, db.ChatFlag{OwnerID: p.OwnerID, ChatID: p.ChatID})
		}
		rows[i].Pinned, rows[i].SectionByHand, rows[i].SectionID = p.Pinned, p.SectionByHand, p.SectionID
	}
	return rows, err
}

// sections returns the sections of the open space.
func (h *Hub) sections(ctx context.Context) ([]db.Section, error) {
	space, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	return h.q.ListSections(ctx, db.ListSectionsParams{OwnerID: h.ownerID, SpaceID: optional(space)})
}

// tells is what a notification shows because of the spaces.
type tells int

const (
	tellsAll tells = iota
	tellsNoName
	tellsNotSent // Only that a message of a closed space did not leave.
	tellsNothing
)

// spaceTells hides the news of a closed space, and the names of a space that
// waits for the passkey. A message that was not sent always tells the user. The
// news of a person who can always reach the user come with their space.
func (h *Hub) spaceTells(ctx context.Context, n news, reaches bool) (tells, *string, error) {
	space, err := h.userSpace(ctx)
	if err != nil {
		return tellsNothing, nil, err
	}
	opened, err := h.closedIn(ctx, space, true)
	if err != nil {
		return tellsNothing, nil, err
	}
	isClosed := opened.hasAny(n.accounts, n.teamID)
	switch {
	case isClosed && n.kind == core.NewsFailed:
		return tellsNotSent, nil, nil
	case isClosed && reaches && n.isFromPerson():
		other, shows, err := h.spaceWithNews(ctx, n)
		if err != nil || !shows {
			return tellsNoName, nil, err
		}
		return tellsAll, &other, nil
	case isClosed:
		return tellsNothing, nil, nil
	}
	locked, err := h.closedIn(ctx, space, false)
	if err != nil {
		return tellsNothing, nil, err
	}
	if locked.hasAny(n.accounts, n.teamID) {
		return tellsNoName, nil, nil
	}
	return tellsAll, nil, nil
}

// spaceWithNews returns the first space that shows the news without the
// passkey, or "Everything". It returns false when all of them ask for it.
func (h *Hub) spaceWithNews(ctx context.Context, n news) (string, bool, error) {
	spaces, err := h.q.ListSpaces(ctx, h.ownerID)
	if err != nil {
		return everything, false, err
	}
	for _, s := range append(spaces, db.Space{ID: everything}) {
		closed, err := h.closedIn(ctx, s.ID, false)
		if err != nil || !closed.hasAny(n.accounts, n.teamID) {
			return s.ID, err == nil, err
		}
	}
	return everything, false, nil
}
