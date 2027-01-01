package hub

import (
	"cmp"
	"context"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const maxReceivers = 25

// An email with many people is a team. Its people can change with each email,
// so each message has its receivers.

// findMailTeam returns the team of the question that an email answers, when the
// people are the same, or when some joined or left. An answer to the owner only
// is private, so it stays in the chat with its sender.
func (h *Hub) findMailTeam(ctx context.Context, q *db.Queries, x *link, conv db.Conversation, e connector.MessageReceived) (*db.Team, error) {
	if !core.IsMail(x.network) || e.Conversation.Peer != nil || e.ReplyTo == "" {
		return nil, nil //nolint:nilnil // No team is a normal answer.
	}
	question, err := q.FindMail(ctx, db.FindMailParams{OwnerID: h.ownerID, AccountID: x.accountID, ExternalID: e.ReplyTo})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && question.TeamID == nil) {
		return nil, nil //nolint:nilnil // The question is not in Tutti, or it is private.
	}
	if err != nil {
		return nil, err
	}
	team, err := q.GetTeam(ctx, db.GetTeamParams{OwnerID: h.ownerID, ID: *question.TeamID})
	if err != nil || core.Mode(team.Mode) != core.Native {
		return nil, err
	}
	rows, err := q.ListTeamIdentities(ctx, db.ListTeamIdentitiesParams{OwnerID: h.ownerID, TeamID: team.ID})
	if err != nil {
		return nil, err
	}
	var before, now []string
	for _, m := range rows {
		before = append(before, m.Address)
	}
	for _, m := range e.Conversation.Members {
		now = append(now, m.Address)
	}
	if !core.SameDiscussion(before, now) {
		return nil, nil //nolint:nilnil // Other people are a different chat.
	}
	if len(now) < len(before) {
		return &team, nil
	}
	if err := h.joinMail(ctx, q, team, before, e); err != nil {
		return nil, err
	}
	return &team, q.MoveTeamLeg(ctx, db.MoveTeamLegParams{ConversationID: conv.ID, OwnerID: h.ownerID, TeamID: team.ID})
}

// joinMail adds the new people of an email, and writes who added them.
func (h *Hub) joinMail(ctx context.Context, q *db.Queries, team db.Team, before []string, e connector.MessageReceived) error {
	by, who := "You", (*string)(nil)
	if e.Sender != nil {
		sender, err := h.findIdentity(ctx, q, "email", *e.Sender)
		if err != nil {
			return err
		}
		by, who = sender.DisplayName, &sender.ID
	}
	var names []string
	for _, m := range e.Conversation.Members {
		if slices.Contains(before, m.Address) {
			continue
		}
		identity, err := h.findIdentity(ctx, q, "email", m)
		if err != nil {
			return err
		}
		err = q.JoinTeam(ctx, db.JoinTeamParams{OwnerID: h.ownerID, TeamID: team.ID, IdentityID: identity.ID, AddedAt: &e.At, AddedBy: who})
		if err != nil {
			return err
		}
		names = append(names, identity.DisplayName)
	}
	if len(names) == 0 {
		return nil
	}
	_, err := q.CreateMessage(ctx, db.CreateMessageParams{
		ID: newID(), OwnerID: h.ownerID, TeamID: &team.ID, SenderIdentityID: who, Notice: true,
		Body: by + " added " + core.JoinNames(names), SentAt: e.At.Add(-time.Millisecond),
	})
	return err
}

// storeMail keeps the receivers of an email that arrived, and its subject.
func (h *Hub) storeMail(ctx context.Context, q *db.Queries, network string, msg db.CreateMessageParams, e connector.MessageReceived) error {
	if msg.TeamID == nil || len(e.Receivers) == 0 {
		return nil
	}
	identities := make([]*string, len(e.Receivers))
	for i, r := range e.Receivers {
		if r.Contact == nil {
			continue
		}
		identity, err := h.findIdentity(ctx, q, network, *r.Contact)
		if err != nil {
			return err
		}
		identities[i] = &identity.ID
	}
	if err := h.storeReceivers(ctx, q, msg.ID, e.Receivers, identities); err != nil {
		return err
	}
	return q.NameMailTeam(ctx, db.NameMailTeamParams{Name: e.Conversation.Title, OwnerID: h.ownerID, ID: *msg.TeamID, At: e.At})
}

func (h *Hub) storeReceivers(ctx context.Context, q *db.Queries, messageID string, list []connector.Receiver, identities []*string) error {
	for i, r := range list {
		err := q.AddReceiver(ctx, db.AddReceiverParams{
			OwnerID: h.ownerID, MessageID: messageID, Position: int32(i), IdentityID: identities[i], Copy: r.Copy, //nolint:gosec // A small list.
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (h *Hub) receivers(ctx context.Context, ids []string) (map[string][]*tuttiv1.Receiver, error) {
	rows, err := h.q.ListReceivers(ctx, db.ListReceiversParams{OwnerID: h.ownerID, MessageIds: ids})
	out := map[string][]*tuttiv1.Receiver{}
	for _, r := range rows {
		out[r.MessageID] = append(out[r.MessageID], &tuttiv1.Receiver{PersonId: r.PersonID, Name: r.Name, Address: r.Address, Copy: r.Copy})
	}
	return out, err
}

func (h *Hub) addReceivers(ctx context.Context, ids []string, byID map[string]*tuttiv1.Message) error {
	receivers, err := h.receivers(ctx, ids)
	for id, list := range receivers {
		byID[id].Receivers = list
	}
	return err
}

// addMailPeople adds the people of its discussion to each team that is an
// email. The members of the team get the same order.
func (h *Hub) addMailPeople(ctx context.Context, d teamDirectory, mails []db.ListMailTeamsRow) error {
	if len(mails) == 0 {
		return nil
	}
	var ids []string
	for _, x := range mails {
		ids = append(ids, x.FirstID, x.LastID)
	}
	receivers, err := h.receivers(ctx, ids)
	if err != nil {
		return err
	}
	for _, x := range mails {
		if team := d.teams[x.TeamID]; team != nil { // Or it is newer than the list of the teams.
			arrangeMail(team, x, receivers[x.FirstID], receivers[x.LastID])
		}
	}
	return nil
}

// arrangeMail adds the people who get an answer, and puts the members in the
// order of the discussion. A member who left is after the other ones.
func arrangeMail(team *tuttiv1.Team, x db.ListMailTeamsRow, first, last []*tuttiv1.Receiver) {
	members := membersOf(team)
	if len(last) == 0 { // An email from before Tutti kept the receivers.
		last = slices.Concat(members, []*tuttiv1.Receiver{{}})
	}
	known := map[string]*tuttiv1.Receiver{}
	for _, r := range slices.Concat(members, last) {
		known[r.Address] = r
	}
	isNew := slices.ContainsFunc(team.Members, func(m *tuttiv1.TeamMember) bool { return m.New && m.Address == x.LastSender })
	sender, people := core.MailPeople(mailOf(x.FirstSender, first), mailOf(x.LastSender, last), isNew)
	team.Mail.SenderAddress, team.Mail.OnlyAddress = sender, cmp.Or(sender, x.LastSender)
	for _, p := range core.SenderFirst(sender, people) {
		if p.Address == "" {
			team.Mail.You = &tuttiv1.Receiver{Copy: p.Copy}
		} else if r := known[p.Address]; r != nil {
			team.Mail.Everyone = append(team.Mail.Everyone, &tuttiv1.Receiver{PersonId: r.PersonId, Name: r.Name, Address: r.Address, Copy: p.Copy})
		}
	}
	slices.SortStableFunc(team.Members, func(a, b *tuttiv1.TeamMember) int {
		return cmp.Compare(core.PlaceInMail(people, a.Address), core.PlaceInMail(people, b.Address))
	})
}

func membersOf(team *tuttiv1.Team) []*tuttiv1.Receiver {
	var out []*tuttiv1.Receiver
	for _, m := range team.Members {
		out = append(out, &tuttiv1.Receiver{PersonId: m.PersonId, Name: m.Name, Address: m.Address})
	}
	return out
}

func mailOf(from string, to []*tuttiv1.Receiver) core.Mail {
	m := core.Mail{From: from}
	for _, r := range to {
		m.To = append(m.To, core.MailPerson{Address: r.Address, Copy: r.Copy})
	}
	return m
}

// addMailReceivers selects who gets an email. asker is the address of the person
// who wrote the question. It is empty for an answer to the discussion.
func (h *Hub) addMailReceivers(ctx context.Context, d *draft, team db.Team, asker string, chosen []*tuttiv1.Receiver) error {
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return err
	}
	of := dir.teams[team.ID].GetMail()
	if of == nil {
		if len(chosen) > 0 {
			return invalid("only an email has receivers")
		}
		return nil
	}
	if len(chosen) == 0 {
		chosen = of.Everyone
	}
	if len(chosen) > maxReceivers {
		return invalid("an email can have %d receivers", maxReceivers)
	}
	d.msg.Subject = team.Name
	seen := map[string]bool{}
	for _, r := range chosen {
		a, err := mail.ParseAddress(r.Address)
		if err != nil {
			return invalid("%q is not an email address", r.Address)
		}
		address := strings.ToLower(a.Address)
		if seen[address] {
			return invalid("%s is two times in the list", address)
		}
		seen[address] = true
		d.receivers = append(d.receivers, connector.Receiver{Contact: &connector.Contact{Address: address}, Copy: r.Copy})
	}
	d.private = len(d.receivers) == 1 && len(of.Everyone) > 1
	onlyAsker := d.private && (seen[strings.ToLower(asker)] || seen[strings.ToLower(of.OnlyAddress)])
	d.msg.OnlySome = !onlyAsker && slices.ContainsFunc(of.Everyone, func(r *tuttiv1.Receiver) bool { return !seen[strings.ToLower(r.Address)] })
	return h.continueMail(ctx, d)
}

// continueMail puts an email that the user writes in the chat in the discussion
// that it continues. The chat has no threads, so it also shows each answer.
func (h *Hub) continueMail(ctx context.Context, d *draft) error {
	if d.msg.ThreadID != nil {
		d.msg.AlsoInChat = true
		return nil
	}
	s, err := h.options(ctx)
	if err != nil || s.NewEmail || d.private {
		return err
	}
	thread, err := h.q.LastMailThread(ctx, db.LastMailThreadParams{OwnerID: h.ownerID, TeamID: *d.msg.TeamID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	d.msg.ThreadID, d.msg.AlsoInChat = &thread, true
	return err
}

// mailThreads returns the discussions that an email to one person can continue.
func (h *Hub) mailThreads(ctx context.Context, personID string, closed []string) ([]*tuttiv1.MailThread, error) {
	rows, err := h.q.ListMailThreads(ctx, db.ListMailThreadsParams{OwnerID: h.ownerID, PersonID: personID, Closed: closed})
	var out []*tuttiv1.MailThread
	for _, r := range rows {
		out = append(out, &tuttiv1.MailThread{Id: r.ID, Subject: r.Subject, AccountId: r.AccountID})
	}
	return out, err
}

// receiverIdentities finds the people of an email, and adds the new ones.
func (h *Hub) receiverIdentities(ctx context.Context, q *db.Queries, d *draft) ([]*string, error) {
	out := make([]*string, len(d.receivers))
	for i, r := range d.receivers {
		identity, err := h.findIdentity(ctx, q, "email", *r.Contact)
		if err != nil {
			return nil, err
		}
		out[i] = &identity.ID
	}
	if d.private {
		d.msg.OnlyIdentityID = out[0]
	}
	return out, nil
}

// addMail adds the discussion of an email, and its people.
func (h *Hub) addMail(ctx context.Context, out *connector.Outgoing, d db.GetDeliveryRow) error {
	if d.TeamID != nil {
		return h.addTeamMail(ctx, out, d)
	}
	if d.ThreadID == nil {
		out.Subject = d.Subject
		return nil // The account knows the last discussion with this person.
	}
	last, err := h.q.LastMailOfThread(ctx, db.LastMailOfThreadParams{OwnerID: h.ownerID, ThreadID: *d.ThreadID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	out.ReplyTo, out.Subject = last.ExternalID, last.Subject
	return err
}

// addTeamMail adds the people of an email, and the mail that it answers. Each
// receiver sees the names, so they are the names of the network, and not the
// private names of the contacts.
func (h *Hub) addTeamMail(ctx context.Context, out *connector.Outgoing, d db.GetDeliveryRow) error {
	all, err := h.q.ListReceivers(ctx, db.ListReceiversParams{OwnerID: h.ownerID, MessageIds: []string{d.MessageID}})
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return nil // A relay team, or a mail from before the update.
	}
	for _, r := range all {
		out.Receivers = append(out.Receivers, connector.Receiver{Contact: &connector.Contact{Address: r.Address, Name: r.DisplayName}, Copy: r.Copy})
	}
	if out.NewThread {
		return nil
	}
	out.Subject = d.Subject
	last, err := h.q.LastMail(ctx, db.LastMailParams{OwnerID: h.ownerID, TeamID: *d.TeamID, AccountID: d.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	out.ReplyTo = last
	return err
}

// title returns the name of a chat: the people of an email, or the name of a team.
func (d teamDirectory) title(chat []string) string {
	if people, _ := d.mailPeople(chat); people != nil {
		return core.PeopleTitle(people)
	}
	return d.teams[chat[0]].Name
}

// mailPeople returns the names and the persons when all the teams of a chat are
// emails.
func (d teamDirectory) mailPeople(chat []string) (names, ids []string) {
	for _, id := range chat {
		if d.teams[id].Mail == nil {
			return nil, nil
		}
	}
	return d.people(chat)
}

// people returns the names and the persons of the members of a chat.
func (d teamDirectory) people(chat []string) (names, ids []string) {
	seen := map[string]bool{}
	for _, id := range chat {
		for _, m := range d.teams[id].Members {
			if !seen[m.PersonId] {
				seen[m.PersonId] = true
				names, ids = append(names, m.Name), append(ids, m.PersonId)
			}
		}
	}
	return names, ids
}
