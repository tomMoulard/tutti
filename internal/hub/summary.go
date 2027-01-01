package hub

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/llm"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const maxSummaries = 6

// checkNotifications checks the options of the notifications that hold a list.
func checkNotifications(n *tuttiv1.NotificationSettings) error {
	if len(n.GetWords())+len(n.GetWordRules()) > maxWords {
		return invalid("there are too many words")
	}
	for _, r := range n.GetWordRules() {
		if len(r.Words) == 0 || len(r.Words) > maxWords || slices.ContainsFunc(r.Words, func(w string) bool { return strings.TrimSpace(w) == "" || len(w) > 100 }) {
			return invalid("write a short word")
		}
		for _, id := range r.Networks {
			if _, ok := core.FindNetwork(id); !ok {
				return invalid("unknown network %q", id)
			}
		}
		if r.Until != nil && !r.Until.IsValid() {
			return invalid("the end of a word is not a time")
		}
	}
	if len(n.GetSummaryMinutes()) > maxSummaries {
		return invalid("there are more than %d summaries a day", maxSummaries)
	}
	for _, m := range n.GetSummaryMinutes() {
		if m < 0 || m >= 24*60 {
			return invalid("a summary needs a time of the day")
		}
	}
	for _, b := range n.GetButtons() {
		if _, ok := tuttiv1.BannerButton_name[int32(b)]; !ok || b == tuttiv1.BannerButton_BANNER_BUTTON_UNSPECIFIED {
			return invalid("unknown button")
		}
	}
	if _, ok := tuttiv1.NotifySound_name[int32(n.GetSound())]; !ok {
		return invalid("unknown sound")
	}
	return nil
}

// summaryMinutes returns the times of the summaries of a day.
func summaryMinutes(n *tuttiv1.NotificationSettings) []int32 {
	switch {
	case n.GetNoSummary():
		return nil
	case len(n.GetSummaryMinutes()) == 0:
		return []int32{8 * 60, 18 * 60}
	default:
		return n.GetSummaryMinutes()
	}
}

type summaryArgs struct {
	At time.Time `json:"at"`
}

func (summaryArgs) Kind() string { return "summary" }

type summaryWorker struct {
	river.WorkerDefaults[summaryArgs]
	hub *Hub
}

func (w *summaryWorker) Timeout(*river.Job[summaryArgs]) time.Duration { return 3 * time.Minute }

// Work tells the user about the silent messages. After a stop of the hub, it is
// only late.
func (w *summaryWorker) Work(ctx context.Context, job *river.Job[summaryArgs]) error {
	if wait := time.Until(job.Args.At); wait > 0 {
		return river.JobSnooze(wait)
	}
	return w.hub.summarize(ctx, job.Args.At)
}

// holdForSummary keeps a message that did not tell the user for the next
// summary. Without a summary, it does nothing.
func (h *Hub) holdForSummary(ctx context.Context, s *tuttiv1.Settings, messageID string, now time.Time) error {
	at := core.NextAt(summaryMinutes(s.Notifications), now)
	if at.IsZero() {
		return nil
	}
	return h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := q.AddSilentMessage(ctx, db.AddSilentMessageParams{OwnerID: h.ownerID, MessageID: messageID}); err != nil {
			return err
		}
		return h.planSummary(ctx, tx, at)
	})
}

// planSummary adds the job of a summary, one time for each time.
func (h *Hub) planSummary(ctx context.Context, tx pgx.Tx, at time.Time) error {
	return h.insert(ctx, tx, summaryArgs{At: at.UTC()}, river.InsertOpts{
		ScheduledAt: at, UniqueOpts: river.UniqueOpts{ByArgs: true, ByQueue: true},
	})
}

func (h *Hub) summarize(ctx context.Context, at time.Time) error {
	s, err := h.options(ctx)
	if err != nil {
		return err
	}
	rows, err := h.q.ListSilentMessages(ctx, h.ownerID)
	if err != nil || len(rows) == 0 {
		return err
	}
	n, now := s.Notifications, time.Now().In(location(s))
	times := summaryMinutes(n)
	next := core.NextAt(times, now)
	local := at.In(location(s))
	planned := slices.Contains(times, int32(local.Hour()*60+local.Minute())) //nolint:gosec // At most 1439.
	paused := n.GetPausedUntil() != nil && now.Before(n.PausedUntil.AsTime())
	if !next.IsZero() && (!planned || paused) { // The user changed the times, or wants silence now.
		return h.inTx(ctx, func(tx pgx.Tx, _ *db.Queries) error { return h.planSummary(ctx, tx, next) })
	}
	hidden, err := h.allHidden(ctx)
	if err != nil {
		return err
	}
	space, err := h.userSpace(ctx)
	if err != nil {
		return err
	}
	closed, err := h.closedIn(ctx, space, false)
	if err != nil {
		return err
	}
	var all, fresh []string
	var titles []string
	var chats []db.ListSilentMessagesRow
	for _, r := range rows {
		all = append(all, r.MessageID)
		if r.IsNew && !hidden[r.PersonID] && !hidden[r.TeamID] && !closed.has(r.AccountID, r.TeamID) {
			fresh, titles, chats = append(fresh, r.MessageID), append(titles, r.Title), append(chats, r)
		}
	}
	e := &tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_NOTIFICATION, Notification: &tuttiv1.Notification{
		Title: fmt.Sprintf("%d quiet messages", len(fresh)), Body: core.CountNames(titles), Banner: true, Phone: true, Summary: true,
	}}
	if len(fresh) == 1 {
		e.Notification.Title = "1 quiet message"
	}
	if !n.GetSummaryByNames() && !n.GetHideText() && !next.IsZero() {
		text, err := h.writeSummary(ctx, s, chats)
		if err != nil {
			slog.Error("the assistant did not write the summary", "error", err)
		} else if text != "" {
			e.Notification.Body = text
		}
	}
	// A second summary is worse than none, so the messages go away first.
	if err := h.q.DeleteSilentMessages(ctx, db.DeleteSilentMessagesParams{OwnerID: h.ownerID, MessageIds: all}); err != nil {
		return err
	}
	if len(fresh) == 0 || next.IsZero() {
		return nil
	}
	return h.tell(ctx, s, e, "")
}

// writeSummary asks the LLM for a summary of the chats that the assistant can
// read, and adds the names of the others. It returns nothing when it can read
// no chat.
func (h *Hub) writeSummary(ctx context.Context, s *tuttiv1.Settings, rows []db.ListSilentMessagesRow) (string, error) {
	var titles, closed []string
	ids := map[string][]string{}
	for _, r := range rows {
		options, err := h.chatOptions(ctx, r.PersonID+r.TeamID)
		if err != nil {
			return "", err
		}
		if assistantLevel(s, r.Network, options) == core.LevelOff {
			closed = append(closed, r.Title)
			continue
		}
		if len(ids[r.Title]) == 0 {
			titles = append(titles, r.Title)
		}
		ids[r.Title] = append(ids[r.Title], r.MessageID)
	}
	if len(titles) == 0 {
		return "", nil
	}
	settings, err := h.llmSettings(ctx, "")
	if err != nil {
		return "", err
	}
	var text strings.Builder
	for _, title := range titles {
		messages, err := h.loadMessages(ctx, ids[title][max(0, len(ids[title])-llmMessages):])
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&text, "Chat: %s\n%s\n", title, h.transcript(messages, location(s)))
	}
	answer, err := llm.Complete(ctx, settings,
		"You write one notification for "+h.name()+": a summary of new messages, in 300 characters at most. "+
			"Name the people. Start with what needs an answer. Use the language of the messages. "+dataRule,
		"Messages:\n"+text.String())
	answer = strings.TrimSpace(answer)
	if err == nil && len(closed) > 0 {
		answer += "\nAlso: " + core.CountNames(closed)
	}
	return answer, err
}
