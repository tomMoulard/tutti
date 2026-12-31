package hub

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/llm"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	digestMessages = 400
	digestOfOne    = 40
	// The start of a long email is enough.
	digestCharacters = 1500
)

var digestDays = map[tuttiv1.DigestPeriod]int{
	tuttiv1.DigestPeriod_DIGEST_PERIOD_UNSPECIFIED: 1,
	tuttiv1.DigestPeriod_DIGEST_PERIOD_WEEK:        7,
	tuttiv1.DigestPeriod_DIGEST_PERIOD_MONTH:       30,
}

// digests keeps the last answer for each period, because the page asks for it
// each time that the user opens it. The key has all that the LLM read, so an
// answer never shows a chat that is closed now.
type digests struct {
	mu   sync.Mutex
	last map[tuttiv1.DigestPeriod]digestAnswer
}

type digestAnswer struct {
	key  [sha256.Size]byte
	text string
}

func (d *digests) get(period tuttiv1.DigestPeriod, key [sha256.Size]byte) (string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	a, ok := d.last[period]
	return a.text, ok && a.key == key
}

func (d *digests) put(period tuttiv1.DigestPeriod, a digestAnswer) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.last == nil {
		d.last = map[tuttiv1.DigestPeriod]digestAnswer{}
	}
	d.last[period] = a
}

const digestPrompt = `You write a digest of the chats of %[1]s, for %[1]s. Answer with one JSON object and nothing else:
{"changed": "The flat visit is today at 18:00. Jonas moved the review to Thursday.", "waiting": [{"message": 12, "text": "Alice asks for the door code", "call": false}], "promised": [{"message": 15, "text": "Bring the tape measure", "due": "2026-12-30 18:00"}]}
"changed" tells what is new since the start of the period: the decisions, the dates, and the facts, in four short sentences at most. It is empty when nothing is new.
"waiting" has the questions and the requests to %[1]s without an answer in a later message, the newest first. "text" names the person and says what they want, in ten words at most. "call" is true when the person asks for a call.
"promised" has what %[1]s promised in a message of %[1]s and did not do yet. "text" is what to do, without a date. "due" is a date with a time such as 2026-12-30 18:00, a date alone such as 2026-12-30, or empty.
"message" is the number before the message. An empty list is a good answer. Call %[1]s "you". Write in %[2]s. %[3]s`

// GetDigest implements the API.
func (h *Hub) GetDigest(ctx context.Context, r *tuttiv1.GetDigestRequest) (*tuttiv1.GetDigestResponse, error) {
	days, ok := digestDays[r.Period]
	if !ok {
		return nil, invalid("unknown period")
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := h.llmSettings(ctx, "")
	if err != nil {
		return nil, err
	}
	if ctx, err = h.talkIn(ctx); err != nil {
		return nil, err
	}
	loc := location(s)
	now := time.Now().In(loc)
	start, from := core.DigestStart(now, days)
	chats, partial, err := h.digestChats(ctx, s, from)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.GetDigestResponse{NoChats: len(chats) == 0, Partial: partial}
	// The messages of the prompt, and the chat of each one.
	var messages []*tuttiv1.Message
	var chatOf []readable
	var mine []bool
	var text strings.Builder
	for _, c := range chats {
		inPeriod := 0
		title := "\nChat: " + c.Title + "\n"
		for _, m := range c.messages {
			line := h.transcript([]*tuttiv1.Message{m}, loc)
			if line == "" {
				continue
			}
			messages, chatOf, mine = append(messages, m), append(chatOf, c), append(mine, m.FromMe)
			fmt.Fprintf(&text, "%s%d. %s\n", title, len(messages), cut(strings.TrimSpace(line), digestCharacters))
			title = ""
			if m.SentAt.AsTime().Before(start) {
				continue
			}
			inPeriod++
			if m.Network != "" && !slices.Contains(res.Networks, m.Network) {
				res.Networks = append(res.Networks, m.Network)
			}
		}
		if inPeriod > 0 {
			res.ChatCount++
			res.MessageCount += int32(inPeriod) //nolint:gosec // At most digestMessages.
		}
	}
	if len(messages) == 0 {
		return res, nil
	}
	system := fmt.Sprintf(digestPrompt, h.name(), readLanguages(s)[0], dataRule)
	user := "Today is " + now.Format("Monday 2006-01-02") + ". The period starts on " + start.Format("Monday 2006-01-02") + ".\n" + text.String()
	key := sha256.Sum256([]byte(settings.BaseURL + "\n" + settings.Model + "\n" + system + "\n" + user))
	answer, ok := h.digests.get(r.Period, key)
	if !ok {
		if answer, err = llm.Complete(ctx, settings, system, user); err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, err)
		}
	}
	digest, err := core.ReadDigest(answer, mine)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	h.digests.put(r.Period, digestAnswer{key, answer})
	if res.MessageCount > 0 {
		res.Changed = digest.Changed
	}
	items := func(lines []core.DigestLine) (out []*tuttiv1.DigestItem, err error) {
		for _, l := range lines {
			i, err := h.digestItem(ctx, l, messages[l.Message-1], chatOf[l.Message-1], loc)
			if err != nil {
				return nil, err
			}
			out = append(out, i)
		}
		return out, nil
	}
	if res.Waiting, err = items(digest.Waiting); err != nil {
		return nil, err
	}
	res.Promised, err = items(digest.Promised)
	return res, err
}

// digestChats returns the chats that the assistant can read, with their last
// messages since a moment. partial is true when a chat had more of them.
func (h *Hub) digestChats(ctx context.Context, s *tuttiv1.Settings, since time.Time) (chats []readable, partial bool, err error) {
	hidden, err := h.hiddenFromAssistant(ctx, s)
	if err != nil {
		return nil, false, err
	}
	// One more than the digest reads tells that there are more.
	if chats, err = h.chatsSince(ctx, s, hidden, nil, since, digestOfOne+1); err != nil {
		return nil, false, err
	}
	counts := make([]int, len(chats))
	for i, c := range chats {
		counts[i] = len(c.ids)
	}
	shares := core.Shares(counts, digestOfOne, digestMessages)
	for i, share := range shares {
		chats[i].keepLast(share)
	}
	return chats, !slices.Equal(shares, counts), h.loadMessagesOf(ctx, chats)
}

// chatsSince is readableChats with the last messages of each conversation since
// a moment.
func (h *Hub) chatsSince(
	ctx context.Context, s *tuttiv1.Settings, hidden map[string]bool, only []string, since time.Time, ofOne int64,
) ([]readable, error) {
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListMessagesSince(ctx, db.ListMessagesSinceParams{OwnerID: h.ownerID, Since: since, OfOne: ofOne, Closed: closed.accounts})
	if err != nil {
		return nil, err
	}
	latest := make([]db.ListLatestMessagesRow, len(rows))
	for i, r := range rows {
		latest[i] = db.ListLatestMessagesRow(r)
	}
	return h.readableChats(ctx, s, hidden, only, latest)
}

// digestItem adds what Tutti knows to a line of the LLM.
func (h *Hub) digestItem(ctx context.Context, l core.DigestLine, m *tuttiv1.Message, c readable, loc *time.Location) (*tuttiv1.DigestItem, error) {
	i := &tuttiv1.DigestItem{Text: l.Text, Message: m, Title: c.Title}
	if at, allDay, ok := core.ReadDue(l.Due, loc); ok {
		i.Due, i.DueAllDay = timestamppb.New(at), allDay
	}
	if id := c.GetTeamId(); id != "" {
		i.Target = &tuttiv1.DigestItem_TeamId{TeamId: id}
		dir, err := h.loadTeams(ctx)
		if err != nil {
			return nil, err
		}
		for _, x := range dir.teams[m.TeamId].GetMembers() {
			if !m.FromMe && x.Network == m.Network && x.Address == m.SenderAddress {
				i.SenderPersonId = x.PersonId
			}
		}
		return i, nil
	}
	id := c.GetPersonId()
	i.Target = &tuttiv1.DigestItem_PersonId{PersonId: id}
	if m.FromMe {
		return i, nil
	}
	i.SenderPersonId = id
	if l.Call {
		persons, err := h.persons(ctx, []string{id})
		if err != nil {
			return nil, err
		}
		ways, err := h.callOptions(ctx, persons[id])
		if err != nil {
			return nil, err
		}
		i.Call = len(ways) > 0
	}
	return i, nil
}
