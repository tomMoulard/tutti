package hub

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// ListTopics implements the API.
func (h *Hub) ListTopics(ctx context.Context, _ *tuttiv1.ListTopicsRequest) (*tuttiv1.ListTopicsResponse, error) {
	rows, err := h.q.ListTopics(ctx, h.ownerID)
	res := &tuttiv1.ListTopicsResponse{}
	for _, r := range rows {
		res.Topics = append(res.Topics, protoTopic(r))
	}
	return res, err
}

// CreateTopic implements the API. A name that exists returns the same topic.
func (h *Hub) CreateTopic(ctx context.Context, r *tuttiv1.CreateTopicRequest) (*tuttiv1.CreateTopicResponse, error) {
	name, err := topicName(r.Name)
	if err != nil {
		return nil, err
	}
	t, err := h.q.CreateTopic(ctx, db.CreateTopicParams{ID: newID(), OwnerID: h.ownerID, Name: name})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.CreateTopicResponse{Topic: protoTopic(t)}, nil
}

// SetTopicRule implements the API.
func (h *Hub) SetTopicRule(ctx context.Context, r *tuttiv1.SetTopicRuleRequest) (*tuttiv1.SetTopicRuleResponse, error) {
	if _, err := h.connector(r.Network); err != nil {
		return nil, err
	}
	if _, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: r.PersonId}); err != nil {
		return nil, found(err, "person")
	}
	var err error
	if r.TopicId == "" {
		err = h.q.DeleteTopicRule(ctx, db.DeleteTopicRuleParams{OwnerID: h.ownerID, PersonID: r.PersonId, Network: r.Network})
	} else {
		if _, err := h.q.GetTopic(ctx, db.GetTopicParams{OwnerID: h.ownerID, ID: r.TopicId}); err != nil {
			return nil, found(err, "topic")
		}
		err = h.q.SetTopicRule(ctx, db.SetTopicRuleParams{OwnerID: h.ownerID, PersonID: r.PersonId, Network: r.Network, TopicID: r.TopicId})
	}
	if err != nil {
		return nil, err
	}
	h.bus.chat(r.PersonId, "")
	return &tuttiv1.SetTopicRuleResponse{}, nil
}

// SetMessageTopic implements the API.
func (h *Hub) SetMessageTopic(ctx context.Context, r *tuttiv1.SetMessageTopicRequest) (*tuttiv1.SetMessageTopicResponse, error) {
	if _, err := h.visibleMessage(ctx, r.MessageId); err != nil {
		return nil, err
	}
	p := db.SetMessageTopicParams{OwnerID: h.ownerID, ID: r.MessageId}
	if !r.UseRule {
		p.TopicIsManual, p.TopicID = true, optional(r.TopicId)
		if r.TopicId != "" {
			if _, err := h.q.GetTopic(ctx, db.GetTopicParams{OwnerID: h.ownerID, ID: r.TopicId}); err != nil {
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
func (h *Hub) ListMergeSuggestions(ctx context.Context, r *tuttiv1.ListMergeSuggestionsRequest) (*tuttiv1.ListMergeSuggestionsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListMergeSuggestionsResponse, error) {
		return h.listMergeSuggestions(ctx, r.PersonId)
	})
}

// pair is two persons, and the reason why they can be the same.
type pair struct{ keep, merge, reason string }

// listMergeSuggestions returns the pairs of all the persons, or with only one
// person.
func (h *Hub) listMergeSuggestions(ctx context.Context, only string) (*tuttiv1.ListMergeSuggestionsResponse, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := h.q.ListPersonIDs(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { return hidden[id] })
	if only != "" && !slices.Contains(ids, only) {
		return nil, cmp.Or(h.guard(ctx, only), found(pgx.ErrNoRows, "person"))
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	if s.NoMergeSuggestions && only == "" { // The page of a person asks by itself.
		return &tuttiv1.ListMergeSuggestionsResponse{}, nil
	}
	persons, err := h.persons(ctx, ids)
	if err != nil {
		return nil, err
	}
	if err := h.openPersons(ctx, persons); err != nil {
		return nil, err
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { return persons[id] == nil })
	if only != "" && persons[only] == nil {
		return &tuttiv1.ListMergeSuggestionsResponse{}, nil
	}
	pairs, err := h.samePerson(ctx, ids, persons, only)
	if err != nil {
		return nil, err
	}
	dismissed, err := h.q.ListDismissals(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	seen := map[[2]string]bool{}
	for _, d := range dismissed {
		seen[[2]string{d.PersonA, d.PersonB}] = true
	}
	res := &tuttiv1.ListMergeSuggestionsResponse{}
	for _, p := range pairs {
		key := [2]string{min(p.keep, p.merge), max(p.keep, p.merge)}
		keep, merge := persons[p.keep], persons[p.merge]
		if seen[key] || keep == nil || merge == nil || only != "" && only != p.keep && only != p.merge {
			continue
		}
		seen[key] = true
		// The chat keeps the better name.
		if only == p.merge || only == "" && nameless(keep) && !nameless(merge) {
			keep, merge = merge, keep
		}
		res.Suggestions = append(res.Suggestions, &tuttiv1.MergeSuggestion{Keep: keep, Merge: merge, Reason: p.reason})
	}
	return res, nil
}

// samePerson returns the possible pairs, the best reasons first: the same
// address, the same contact, a message with the name, and then the same name.
func (h *Hub) samePerson(ctx context.Context, ids []string, persons map[string]*tuttiv1.Person, only string) ([]pair, error) {
	rows, err := h.q.ListMergeCandidates(ctx, db.ListMergeCandidatesParams{OwnerID: h.ownerID, NoNames: noNames})
	if err != nil {
		return nil, err
	}
	fromContacts, err := h.q.ListContactCandidates(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	var strong, medium, weak []pair
	for _, r := range rows {
		if !hasPoint(persons[r.KeepID], r.Phone, r.Email) || !hasPoint(persons[r.MergeID], r.Phone, r.Email) {
			continue // The open space does not show the reason.
		}
		switch {
		case r.Phone != "":
			strong = append(strong, pair{r.KeepID, r.MergeID, "same phone number: " + core.SpacedPhone(r.Phone)})
		case r.Email != "":
			strong = append(strong, pair{r.KeepID, r.MergeID, "same email address: " + r.Email})
		case unnamed(r.Name, ""):
			// Many persons have this text in place of a name.
		default:
			weak = append(weak, pair{r.KeepID, r.MergeID, "same name"})
		}
	}
	for _, r := range fromContacts {
		medium = append(medium, pair{r.KeepID, r.MergeID, "one person in your contacts: " + r.Name})
	}
	wrote, err := h.wroteName(ctx, ids, persons, only)
	if err != nil {
		return nil, err
	}
	if only != "" {
		for _, id := range ids {
			if id != only && core.SameFamily(persons[only].Name, persons[id].Name, addresses(persons[id])...) {
				weak = append(weak, pair{only, id, "same family name"})
			}
		}
	}
	return slices.Concat(strong, medium, wrote, weak), nil
}

// hasPoint tells if an address of a person has this phone number and this email
// address. An empty value fits each address.
func hasPoint(p *tuttiv1.Person, phone, email string) bool {
	return slices.ContainsFunc(p.GetIdentities(), func(i *tuttiv1.Identity) bool {
		return (phone == "" || i.Phone == phone) && (email == "" || i.Email == email)
	})
}

func addresses(p *tuttiv1.Person) []string {
	out := make([]string, len(p.Identities))
	for i, x := range p.Identities {
		out[i] = x.Address
	}
	return out
}

// nameless tells if the user sees only an address of a person.
func nameless(p *tuttiv1.Person) bool {
	return unnamed(p.Name, "") || slices.Contains(addresses(p), p.Name)
}

// wroteName finds the persons without a name who wrote it, for example "It is
// Noor." When many persons have this name, only the sheet of one of them shows
// the pair.
func (h *Hub) wroteName(ctx context.Context, ids []string, persons map[string]*tuttiv1.Person, only string) ([]pair, error) {
	var unknown, named []string
	for _, id := range ids {
		if nameless(persons[id]) {
			unknown = append(unknown, id)
		} else {
			named = append(named, id)
		}
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListFirstMessages(ctx, db.ListFirstMessagesParams{OwnerID: h.ownerID, PersonIds: list(unknown), Closed: closed.accounts})
	if err != nil {
		return nil, err
	}
	var out []pair
	for _, r := range rows {
		name, quote := core.OwnName(r.Body)
		if name == "" {
			continue
		}
		var match []string
		for _, id := range named {
			if core.HasName(persons[id].Name, name) {
				match = append(match, id)
			}
		}
		for _, id := range match {
			if len(match) == 1 || only != "" {
				first, _, _ := strings.Cut(persons[id].Name, " ")
				out = append(out, pair{id, r.PersonID, first + " wrote: “" + quote + "”"})
			}
		}
	}
	return out, nil
}

// noNames are the texts of the connectors for a person without a name.
var noNames = []string{"WhatsApp user", "Signal user", "Telegram user", "Instagram user", "Messenger user", "X user", "LinkedIn user", "Teams user", "Google Chat user", "Discord user", "Unknown"}

// unnamed tells if a person has only an address in place of a name.
func unnamed(name, address string) bool {
	return name == "" || name == address || core.IsNumber(name) || slices.Contains(noNames, name)
}

// DismissMergeSuggestion implements the API.
func (h *Hub) DismissMergeSuggestion(ctx context.Context, r *tuttiv1.DismissMergeSuggestionRequest) (*tuttiv1.DismissMergeSuggestionResponse, error) {
	if _, err := h.persons(ctx, []string{r.PersonId, r.OtherPersonId}); err != nil {
		return nil, err
	}
	err := h.q.DismissMerge(ctx, db.DismissMergeParams{OwnerID: h.ownerID, A: r.PersonId, B: r.OtherPersonId})
	h.bus.directory()
	return &tuttiv1.DismissMergeSuggestionResponse{}, err
}

// MergePersons implements the API.
func (h *Hub) MergePersons(ctx context.Context, r *tuttiv1.MergePersonsRequest) (*tuttiv1.MergePersonsResponse, error) {
	var ids []string
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) (err error) {
		ids, err = h.merge(onTx(ctx, tx), q, r.KeepPersonId, append([]string{r.MergePersonId}, r.MorePersonIds...))
		return err
	})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.MergePersonsResponse{MergeId: ids[0], MergeIds: ids}, nil
}

// merge moves the addresses of the persons to one of them. It returns the ID
// of each merge.
func (h *Hub) merge(ctx context.Context, q *db.Queries, keep string, persons []string) ([]string, error) {
	all := append([]string{keep}, persons...)
	slices.Sort(all)
	if len(persons) == 0 || len(slices.Compact(all)) != len(persons)+1 {
		return nil, invalid("select two different persons")
	}
	if err := h.guard(ctx, all...); err != nil {
		return nil, err
	}
	rules, err := h.keepRules(ctx, nil)
	if err != nil {
		return nil, err
	}
	locked, err := q.LockPersons(ctx, db.LockPersonsParams{OwnerID: h.ownerID, Ids: all})
	if err != nil {
		return nil, err
	}
	if len(locked) != len(all) {
		return nil, found(pgx.ErrNoRows, "person")
	}
	known, err := h.persons(ctx, all)
	if err != nil {
		return nil, err
	}
	networks := map[string][]string{}
	for id, p := range known {
		for _, i := range p.Identities {
			networks[id] = append(networks[id], i.Network)
		}
	}
	if err := rules.join(ctx, q, h.ownerID, networks); err != nil {
		return nil, err
	}
	if err := h.joinLevel(ctx, q, keep, networks); err != nil {
		return nil, err
	}
	var out []string
	for _, id := range persons {
		moved, err := q.MoveIdentities(ctx, db.MoveIdentitiesParams{ToPersonID: keep, OwnerID: h.ownerID, FromPersonID: id})
		if err != nil {
			return nil, err
		}
		if err := q.CopyTopicRules(ctx, db.CopyTopicRulesParams{ToPersonID: keep, OwnerID: h.ownerID, FromPersonID: id}); err != nil {
			return nil, err
		}
		// A merge must never show a hidden chat.
		if rules.flags[id].Hidden && !rules.flags[keep].Hidden {
			if err := q.HideChat(ctx, db.HideChatParams{OwnerID: h.ownerID, ChatID: keep}); err != nil {
				return nil, err
			}
		}
		if err := q.SetMergedInto(ctx, db.SetMergedIntoParams{OwnerID: h.ownerID, ID: id, MergedInto: &keep}); err != nil {
			return nil, err
		}
		out = append(out, newID())
		err = q.CreateMerge(ctx, db.CreateMergeParams{ID: out[len(out)-1], OwnerID: h.ownerID, KeptPersonID: keep, MergedPersonID: id, IdentityIds: moved})
		if err != nil {
			return nil, err
		}
	}
	return out, h.joinTeams(ctx, q, rules)
}

// mergeContacts makes one chat of the persons that are one contact in the address
// book. A hidden chat stays as it is, because a merge would show that it exists.
func (h *Hub) mergeContacts(ctx context.Context, q *db.Queries) error {
	links, err := h.contactPersons(ctx, q, nil)
	if err != nil {
		return err
	}
	apart, err := h.keptApart(ctx, q)
	if err != nil {
		return err
	}
	for _, group := range core.OnePerson(links, apart) {
		persons, err := h.persons(ctx, group)
		if err != nil {
			return err
		}
		// The chat keeps the better name.
		keep := max(0, slices.IndexFunc(group, func(id string) bool { return !nameless(persons[id]) }))
		if _, err := h.merge(ctx, q, group[keep], slices.Delete(slices.Clone(group), keep, keep+1)); err != nil {
			return err
		}
	}
	return nil
}

// contactPersons returns the persons of the contacts, but not the hidden ones.
// With points, only the contacts that have one of these addresses count.
func (h *Hub) contactPersons(ctx context.Context, q *db.Queries, points []string) ([]core.ContactPerson, error) {
	rows, err := q.ListContactLinks(ctx, db.ListContactLinksParams{OwnerID: h.ownerID, Points: points})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	hidden, err := h.allHidden(ctx)
	if err != nil {
		return nil, err
	}
	var out []core.ContactPerson
	for _, r := range rows {
		if !hidden[r.PersonID] {
			out = append(out, core.ContactPerson(r))
		}
	}
	return out, nil
}

// keptApart returns the pairs that the user does not want as one person. A pair
// follows its persons into their later merges.
func (h *Hub) keptApart(ctx context.Context, q *db.Queries) ([][2]string, error) {
	pairs, err := q.ListDismissals(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	merged, err := q.ListMergedPersons(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	now := intoLast(merged)
	out := make([][2]string, len(pairs))
	for i, p := range pairs {
		out[i] = [2]string{now(p.PersonA), now(p.PersonB)}
	}
	return out, nil
}

// keepApart remembers that two persons are not one, when they are one contact.
// Without this, the next import of the contacts merges them again.
func (h *Hub) keepApart(ctx context.Context, q *db.Queries, a, b string) error {
	links, err := h.contactPersons(ctx, q, nil)
	if err != nil {
		return err
	}
	pair := slices.DeleteFunc(links, func(l core.ContactPerson) bool { return l.PersonID != a && l.PersonID != b })
	if len(core.OnePerson(pair, nil)) == 0 {
		return nil
	}
	return q.DismissMerge(ctx, db.DismissMergeParams{OwnerID: h.ownerID, A: a, B: b})
}

// intoLast returns a function that gives the person of a chat for a person who
// is maybe merged.
func intoLast(merged []db.ListMergedPersonsRow) func(string) string {
	into := make(map[string]string, len(merged))
	for _, m := range merged {
		into[m.ID] = m.MergedInto
	}
	return func(id string) string {
		for into[id] != "" {
			id = into[id]
		}
		return id
	}
}

// errPreview ends the transaction of a preview.
var errPreview = errors.New("this is a preview")

// PreviewMerge implements the API. It merges the persons, reads the chat, and
// then forgets all of it.
func (h *Hub) PreviewMerge(ctx context.Context, r *tuttiv1.PreviewMergeRequest) (*tuttiv1.PreviewMergeResponse, error) {
	res := &tuttiv1.PreviewMergeResponse{}
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) (err error) {
		ctx := onTx(ctx, tx) // The queries of the chat see the merge.
		if _, err := h.merge(ctx, q, r.KeepPersonId, r.PersonIds); err != nil {
			return err
		}
		if res.Chat, err = h.getPersonChat(ctx, &tuttiv1.GetPersonChatRequest{PersonId: r.KeepPersonId, Limit: r.Limit}); err != nil {
			return err
		}
		return errPreview
	})
	if errors.Is(err, errPreview) {
		err = nil
	}
	return res, err
}

// SplitPerson implements the API.
func (h *Hub) SplitPerson(ctx context.Context, r *tuttiv1.SplitPersonRequest) (*tuttiv1.SplitPersonResponse, error) {
	if err := h.guard(ctx, r.PersonId); err != nil {
		return nil, err
	}
	res := &tuttiv1.SplitPersonResponse{}
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) (err error) {
		res.PersonId, err = h.split(onTx(ctx, tx), q, r.PersonId, r.IdentityId)
		return err
	})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return res, nil
}

func (h *Hub) split(ctx context.Context, q *db.Queries, personID, identityID string) (string, error) {
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return "", err
	}
	locked, err := q.LockPersons(ctx, db.LockPersonsParams{OwnerID: h.ownerID, Ids: []string{personID}})
	if err != nil {
		return "", err
	}
	if len(locked) == 0 {
		return "", found(pgx.ErrNoRows, "person")
	}
	all, err := q.ListPersonIdentities(ctx, db.ListPersonIdentitiesParams{OwnerID: h.ownerID, PersonIds: []string{personID}})
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(all, func(x db.Identity) bool { return x.ID == identityID })
	if i < 0 {
		return "", found(pgx.ErrNoRows, "address of the person")
	}
	if len(all) == 1 {
		return "", precondition("this person has only one address")
	}
	one := all[i]
	var rest []string
	for _, x := range all {
		if x.ID != identityID {
			rest = append(rest, x.ID)
		}
	}
	merges, err := q.ListMergesInto(ctx, db.ListMergesIntoParams{OwnerID: h.ownerID, KeptPersonID: personID})
	if err != nil {
		return "", err
	}
	only := func(m db.ListMergesIntoRow, ids ...string) bool {
		return len(m.IdentityIds) == len(ids) && !slices.ContainsFunc(ids, func(id string) bool { return !slices.Contains(m.IdentityIds, id) })
	}
	other := ""
	for _, m := range merges {
		// The user merged exactly this address, so the old person comes back with
		// its name.
		if only(m, identityID) || only(m, rest...) {
			if err := h.undo(ctx, q, m.ID); err != nil {
				return "", err
			}
			other = m.MergedPersonID
			break
		}
	}
	if other == "" {
		if other, err = h.newChat(ctx, q, personID, one); err != nil {
			return "", err
		}
		// When each other address came with a merge, the undo of all of them would
		// leave the person without an address. The first ones then stay for good.
		var moved []string
		for _, m := range merges {
			moved = append(moved, m.IdentityIds...)
		}
		if !slices.ContainsFunc(rest, func(id string) bool { return !slices.Contains(moved, id) }) {
			if err := q.MarkMergeUndone(ctx, db.MarkMergeUndoneParams{OwnerID: h.ownerID, ID: merges[len(merges)-1].ID}); err != nil {
				return "", err
			}
		}
	}
	// The undo changes the options of the other person.
	now, err := h.chatFlags(ctx)
	if err != nil {
		return "", err
	}
	// The user silenced the two chats as one, and chose what the assistant reads.
	a, b := flags[personID], now[other]
	if err := q.SetChatFlags(ctx, db.SetChatFlagsParams{
		OwnerID: h.ownerID, ChatID: other,
		Archived: a.Archived || b.Archived, Hidden: a.Hidden || b.Hidden, Muted: a.Muted || b.Muted,
	}); err != nil {
		return "", err
	}
	if err := h.keepLevel(ctx, q, a, other, b); err != nil {
		return "", err
	}
	// The same number must not bring the two together again as a suggestion.
	return other, q.DismissMerge(ctx, db.DismissMergeParams{OwnerID: h.ownerID, A: personID, B: other})
}

// newChat makes a person of one address of a different person.
func (h *Hub) newChat(ctx context.Context, q *db.Queries, from string, one db.Identity) (string, error) {
	name := one.DisplayName
	if unnamed(name, one.Address) {
		known, err := contactName(ctx, q, h.ownerID, one.Phone, one.Email)
		if err != nil {
			return "", err
		}
		name = cmp.Or(known, name, one.Address)
	}
	id := newID()
	if err := q.CreatePerson(ctx, db.CreatePersonParams{ID: id, OwnerID: h.ownerID, Name: name}); err != nil {
		return "", err
	}
	if _, err := q.MoveIdentity(ctx, db.MoveIdentityParams{ToPersonID: id, OwnerID: h.ownerID, ID: one.ID, FromPersonID: from}); err != nil {
		return "", err
	}
	if err := q.ForgetMergedIdentity(ctx, db.ForgetMergedIdentityParams{IdentityID: one.ID, OwnerID: h.ownerID}); err != nil {
		return "", err
	}
	if err := q.CopyTopicRules(ctx, db.CopyTopicRulesParams{ToPersonID: id, OwnerID: h.ownerID, FromPersonID: from}); err != nil {
		return "", err
	}
	return id, h.keepTeamsPrivate(ctx, q, from)
}

// keepLevel gives a chat the assistant level of the chat that it was a part of,
// but never a higher one than its own, and its limit. A chat without a
// translation stays so, because a translation gives its messages to the model.
// The messages also stay as long as before, the files have the same choices, and
// a VIP stays a VIP.
func (h *Hub) keepLevel(ctx context.Context, q *db.Queries, from db.ChatFlag, to string, own db.ChatFlag) error {
	was, err := readChatOptions(from)
	if err != nil {
		return err
	}
	options, err := readChatOptions(own)
	if err != nil {
		return err
	}
	lower := was.Assistant != 0 && (options.Assistant == 0 || options.Assistant > was.Assistant)
	limited := was.AssistantLimit != "" && options.AssistantLimit == ""
	silent := was.TranslateInto == core.NoTranslation && options.TranslateInto != core.NoTranslation
	if !lower && !limited && !silent && was.KeepDays == nil && was.KeepTimed == nil && was.KeepDeleted == nil && was.SaveFiles == 0 && was.CameraRoll == nil && was.Vip == options.Vip {
		return nil
	}
	if lower {
		options.Assistant = was.Assistant
	}
	if limited {
		options.AssistantLimit = was.AssistantLimit
	}
	if silent {
		options.TranslateInto = core.NoTranslation
	}
	if was.KeepDays != nil {
		options.KeepDays = was.KeepDays
	}
	if was.KeepTimed != nil {
		options.KeepTimed = was.KeepTimed
	}
	if was.KeepDeleted != nil {
		options.KeepDeleted = was.KeepDeleted
	}
	if was.SaveFiles != 0 {
		options.SaveFiles = was.SaveFiles
	}
	if was.CameraRoll != nil {
		options.CameraRoll = was.CameraRoll
	}
	options.Vip = was.Vip
	return writeChatOptions(ctx, q, h.ownerID, to, options)
}

// joinLevel gives the chat that stays the lowest assistant level of the chats
// that become one, so a merge never lets the assistant read or send more.
func (h *Hub) joinLevel(ctx context.Context, q *db.Queries, keep string, networks map[string][]string) error {
	s, err := h.options(ctx)
	if err != nil {
		return err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return err
	}
	chosen, lowest := false, core.LevelAlone
	for id, used := range networks {
		options, err := readChatOptions(flags[id])
		if err != nil {
			return err
		}
		chosen = chosen || options.Assistant != 0
		for _, network := range used {
			lowest = min(lowest, assistantLevel(s, network, options))
		}
	}
	if !chosen {
		return nil
	}
	options, err := readChatOptions(flags[keep])
	if err != nil {
		return err
	}
	options.Assistant = tuttiv1.AssistantLevel(lowest) //nolint:gosec // The levels are 0 to 4.
	return writeChatOptions(ctx, q, h.ownerID, keep, options)
}

// keepTeamsPrivate does keepPrivate for each chat of a person, before some of
// the addresses go to a different person.
func (h *Hub) keepTeamsPrivate(ctx context.Context, q *db.Queries, personID string) error {
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return err
	}
	for _, chat := range dir.chats {
		if slices.ContainsFunc(dir.teams[chat[0]].Members, func(m *tuttiv1.TeamMember) bool { return m.PersonId == personID }) {
			if err := h.keepPrivate(ctx, q, chat); err != nil {
				return err
			}
		}
	}
	return nil
}

// keepPrivate prepares the end of a chat that has many teams. Such a chat is
// hidden when one of its teams has the flag, and has the options of its first
// team. Without this, a team that goes away shows its old messages.
func (h *Hub) keepPrivate(ctx context.Context, q *db.Queries, chat []string) error {
	if len(chat) < 2 {
		return nil
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return err
	}
	hidden := slices.ContainsFunc(chat, func(id string) bool { return flags[id].Hidden })
	for _, id := range chat {
		if hidden && !flags[id].Hidden {
			if err := q.HideChat(ctx, db.HideChatParams{OwnerID: h.ownerID, ChatID: id}); err != nil {
				return err
			}
		}
		if err := h.keepLevel(ctx, q, flags[chat[0]], id, flags[id]); err != nil {
			return err
		}
	}
	return nil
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
	rows, err := h.q.ListMerges(ctx, h.ownerID)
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
	if err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error { return h.undo(onTx(ctx, tx), q, r.MergeId) }); err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.UndoMergeResponse{}, nil
}

func (h *Hub) undo(ctx context.Context, q *db.Queries, id string) error {
	m, err := q.LockMerge(ctx, db.LockMergeParams{OwnerID: h.ownerID, ID: id})
	if err != nil {
		return found(err, "merge")
	}
	if err := h.guard(ctx, m.KeptPersonID); err != nil {
		return err
	}
	kept, err := q.LockPersons(ctx, db.LockPersonsParams{OwnerID: h.ownerID, Ids: []string{m.KeptPersonID}})
	if err != nil {
		return err
	}
	if len(kept) == 0 {
		return precondition("undo the later merge first")
	}
	rules, err := h.keepRules(ctx, nil)
	if err != nil {
		return err
	}
	// The two chats were hidden as one, so both stay hidden.
	if rules.flags[m.KeptPersonID].Hidden {
		if err := q.HideChat(ctx, db.HideChatParams{OwnerID: h.ownerID, ChatID: m.MergedPersonID}); err != nil {
			return err
		}
	}
	// The messages of the two chats had the same values, so each chat gets them.
	values, err := readChatOptions(rules.flags[m.KeptPersonID])
	if err != nil {
		return err
	}
	if err := rules.save(ctx, q, h.ownerID, m.MergedPersonID, values); err != nil {
		return err
	}
	if err := h.keepTeamsPrivate(ctx, q, m.KeptPersonID); err != nil {
		return err
	}
	if err := q.MoveIdentitiesByID(ctx, db.MoveIdentitiesByIDParams{ToPersonID: m.MergedPersonID, OwnerID: h.ownerID, Ids: m.IdentityIds}); err != nil {
		return err
	}
	if err := q.SetMergedInto(ctx, db.SetMergedIntoParams{OwnerID: h.ownerID, ID: m.MergedPersonID}); err != nil {
		return err
	}
	if err := h.keepApart(ctx, q, m.KeptPersonID, m.MergedPersonID); err != nil {
		return err
	}
	return q.MarkMergeUndone(ctx, db.MarkMergeUndoneParams{OwnerID: h.ownerID, ID: m.ID})
}
