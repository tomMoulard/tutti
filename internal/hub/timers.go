package hub

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// timerCheck is the longest time between two searches for messages whose time
// is over. One that could not go before gets a new try then.
const timerCheck = time.Minute

func inSeconds(d time.Duration) int32 { return int32(d / time.Second) } //nolint:gosec // The timers of the networks have some years at most.

// timersChanged starts a search for messages whose time is over.
func (h *Hub) timersChanged() {
	select {
	case h.timerWake <- struct{}{}:
	default: // The search starts already.
	}
}

// watchTimers deletes each message at the end of its time, until ctx ends.
func (h *Hub) watchTimers(ctx context.Context) {
	for {
		wait, err := h.deleteExpired(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("delete the messages whose time is over", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-h.timerWake:
		case <-time.After(wait):
		}
	}
}

// deleteExpired deletes the messages whose time is over, or marks the ones that
// the user keeps. It returns the time until the next one.
func (h *Hub) deleteExpired(ctx context.Context) (time.Duration, error) {
	for {
		rows, err := h.q.ListExpired(ctx, db.ListExpiredParams{OwnerID: h.ownerID, Now: time.Now()})
		if err != nil {
			return timerCheck, err
		}
		if len(rows) == 0 {
			break
		}
		keeps, err := h.keeper(ctx)
		if err != nil {
			return timerCheck, err
		}
		kept, gone := []string{}, []string{}
		for _, r := range rows {
			if keeps(r.PersonID+r.TeamID, r.Network) {
				kept = append(kept, r.ID)
			} else {
				gone = append(gone, r.ID)
			}
		}
		err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
			if err := q.MarkKept(ctx, db.MarkKeptParams{OwnerID: h.ownerID, Ids: kept}); err != nil {
				return err
			}
			return h.deleteMessages(ctx, q, gone)
		})
		if err != nil {
			return timerCheck, err
		}
		told := map[string]bool{}
		for _, r := range rows {
			if chat := r.PersonID + r.TeamID; !told[chat] {
				told[chat] = true
				h.bus.chat(r.PersonID, r.TeamID)
			}
		}
		h.bus.activity()
	}
	next, err := h.q.NextExpiry(ctx, db.NextExpiryParams{OwnerID: h.ownerID, Now: time.Now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return timerCheck, nil
	}
	if err != nil {
		return timerCheck, err
	}
	return min(max(time.Until(*next), 0), timerCheck), nil
}

// keeper returns a function that tells if Tutti keeps its copy of a message that
// deletes itself: the value of the chat, then of the network, then of the
// settings.
func (h *Hub) keeper(ctx context.Context) (func(chatID, network string) bool, error) {
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return nil, err
	}
	chats := map[string]*bool{}
	for id, f := range flags {
		o, err := readChatOptions(f)
		if err != nil {
			return nil, err
		}
		chats[id] = o.KeepTimed
	}
	return func(chatID, network string) bool {
		var rule *bool
		if r := s.NetworkRules[network]; r != nil {
			rule = r.KeepTimed
		}
		return core.KeepsCopy(chats[chatID], rule, s.KeepTimed)
	}, nil
}

// setTimer gives a new message its time. It returns false for a message whose
// time is over already, when the user does not keep it: a network can give it
// again after its end.
func (h *Hub) setTimer(ctx context.Context, x *link, msg *db.CreateMessageParams, e connector.MessageReceived, chatID string) (bool, error) {
	msg.TimerSeconds = inSeconds(e.Timer)
	msg.ExpiresAt = core.TimerEnd(orNow(e.At), e.Timer, e.Sender != nil, msg.Unread, x.connector.Capabilities().TimerAfterRead, time.Now())
	if msg.ExpiresAt == nil || msg.ExpiresAt.After(time.Now()) {
		return true, nil
	}
	keeps, err := h.keeper(ctx)
	if err != nil {
		return false, err
	}
	return keeps(chatID, x.network), nil
}

// startOwnTimer stores the time of a message that Tutti sent, as the network
// tells it.
func (h *Hub) startOwnTimer(ctx context.Context, q *db.Queries, conv string, e connector.MessageReceived) error {
	if e.Timer <= 0 {
		return nil
	}
	_, err := q.StartOwnTimer(ctx, db.StartOwnTimerParams{
		Seconds: inSeconds(e.Timer), ExpiresAt: orNow(e.At).Add(e.Timer), OwnerID: h.ownerID, Ref: e.Ref, ConversationID: conv, ExternalID: e.ExternalID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // It has its time already, or it left in many conversations.
	}
	return err
}

// ingestTimer stores the timer of a conversation.
func (h *Hub) ingestTimer(ctx context.Context, x *link, e connector.TimerChanged) error {
	conv, err := h.q.FindConversation(ctx, db.FindConversationParams{OwnerID: h.ownerID, AccountID: x.accountID, ExternalID: e.ConversationID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // The first message tells it again.
	}
	if err != nil {
		return err
	}
	changed, err := h.storeTimer(ctx, h.q, conv.ID, e.Timer, orNow(e.At))
	if err != nil || !changed {
		return err
	}
	return h.tellConversation(ctx, conv)
}

// storeTimer returns true for a change of the timer of a conversation.
func (h *Hub) storeTimer(ctx context.Context, q *db.Queries, conv string, timer time.Duration, at time.Time) (bool, error) {
	n, err := q.SetConversationTimer(ctx, db.SetConversationTimerParams{Seconds: inSeconds(timer), At: at, OwnerID: h.ownerID, ID: conv})
	return n > 0, err
}

// tellConversation tells the pages that the chat of a conversation changed.
func (h *Hub) tellConversation(ctx context.Context, conv db.Conversation) error {
	if conv.IdentityID != nil {
		i, err := h.q.GetIdentity(ctx, db.GetIdentityParams{OwnerID: h.ownerID, ID: *conv.IdentityID})
		if err == nil {
			h.bus.chat(i.PersonID, "")
		}
		return err
	}
	teams, err := h.q.ListTeamsOfConversation(ctx, db.ListTeamsOfConversationParams{OwnerID: h.ownerID, ConversationID: conv.ID})
	for _, t := range teams {
		h.bus.chat("", t.ID)
	}
	return err
}

// addTimers tells which messages stay in Tutti at the end of their time. chats
// has the chat of each message with a timer.
func (h *Hub) addTimers(ctx context.Context, chats map[string]string, byID map[string]*tuttiv1.Message) error {
	if len(chats) == 0 {
		return nil
	}
	keeps, err := h.keeper(ctx)
	if err != nil {
		return err
	}
	for id, chat := range chats {
		m := byID[id]
		network := m.Network
		if network == "" && len(m.Deliveries) > 0 {
			network = m.Deliveries[0].Network
		}
		m.KeepsCopy = m.KeepsCopy || keeps(chat, network)
	}
	return nil
}

// timer describes the timer of a conversation. It returns nil on a network
// without timers.
func (h *Hub) timer(s *tuttiv1.Settings, network, accountID, teamID string, now int32) *tuttiv1.ChatTimer {
	x := h.links.get(accountID)
	if x == nil || !x.connector.Capabilities().Timed {
		return nil
	}
	t := &tuttiv1.ChatTimer{Network: network, AccountId: accountID, TeamId: teamID, Seconds: now}
	for _, d := range x.connector.Capabilities().Timers {
		t.Choices = append(t.Choices, inSeconds(d))
	}
	var rule *bool
	if r := s.NetworkRules[network]; r != nil {
		rule = r.KeepTimed
	}
	t.KeepsBySettings = core.KeepsCopy(nil, rule, s.KeepTimed)
	return t
}

func (h *Hub) personTimers(ctx context.Context, s *tuttiv1.Settings, personID string) (out []*tuttiv1.ChatTimer, err error) {
	rows, err := h.q.ListPersonConversations(ctx, db.ListPersonConversationsParams{OwnerID: h.ownerID, PersonID: personID})
	for _, c := range rows {
		if t := h.timer(s, c.Network, c.AccountID, "", c.TimerSeconds); t != nil {
			out = append(out, t)
		}
	}
	return out, err
}

// teamTimers returns the timers of the groups of a chat. The direct
// conversations of a relay team belong to the chats of their people.
func (h *Hub) teamTimers(ctx context.Context, s *tuttiv1.Settings, teamIDs []string) (out []*tuttiv1.ChatTimer, err error) {
	for _, id := range teamIDs {
		legs, err := h.q.ListTeamLegs(ctx, db.ListTeamLegsParams{OwnerID: h.ownerID, TeamID: id})
		if err != nil {
			return nil, err
		}
		for _, l := range legs {
			if t := h.timer(s, l.Network, l.AccountID, id, l.TimerSeconds); t != nil && l.IsGroup {
				out = append(out, t)
			}
		}
	}
	return out, nil
}

// SetTimer implements the API.
func (h *Hub) SetTimer(ctx context.Context, r *tuttiv1.SetTimerRequest) (*tuttiv1.SetTimerResponse, error) {
	if (r.PersonId == "") == (r.TeamId == "") {
		return nil, invalid("select a person or a team")
	}
	if err := h.guard(ctx, r.PersonId, r.TeamId); err != nil {
		return nil, err
	}
	x, err := h.linkOf(r.AccountId, r.Network)
	if err != nil {
		return nil, err
	}
	timer := time.Duration(r.Seconds) * time.Second
	setter, ok := x.connector.(connector.TimerSetter)
	if choices := x.connector.Capabilities().Timers; !ok || len(choices) == 0 {
		return nil, precondition("change the timer in the app of %s", core.Label(x.network))
	} else if timer != 0 && !slices.Contains(choices, timer) {
		return nil, invalid("%s does not have this time", core.Label(x.network))
	}
	var places []string
	if r.TeamId != "" {
		legs, err := h.q.ListTeamLegs(ctx, db.ListTeamLegsParams{OwnerID: h.ownerID, TeamID: r.TeamId})
		if err != nil {
			return nil, err
		}
		for _, l := range legs {
			if l.IsGroup && l.AccountID == x.accountID {
				places = append(places, l.ExternalID)
			}
		}
	} else {
		rows, err := h.q.ListPersonConversations(ctx, db.ListPersonConversationsParams{OwnerID: h.ownerID, PersonID: r.PersonId})
		if err != nil {
			return nil, err
		}
		for _, c := range rows {
			if c.AccountID == x.accountID {
				places = append(places, c.ExternalID)
			}
		}
	}
	if len(places) == 0 {
		return nil, found(pgx.ErrNoRows, "conversation")
	}
	for _, place := range places {
		if err := setter.SetTimer(ctx, place, timer); err != nil {
			return nil, refusedBy(x.network, err)
		}
		if err := h.ingestTimer(ctx, x, connector.TimerChanged{ConversationID: place, Timer: timer}); err != nil {
			return nil, err
		}
	}
	return &tuttiv1.SetTimerResponse{}, nil
}
