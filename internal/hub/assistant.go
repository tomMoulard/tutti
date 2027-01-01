package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/llm"
	"github.com/tomMoulard/tutti/internal/photo"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	defaultMessagesADay = 20
	// A person often writes two or three messages in a row.
	answerDelay = 8 * time.Second
)

// assistantLevel returns what the assistant does by itself in a chat, on one
// network.
// The numbers of the API and of core are the same.
func assistantLevel(s *tuttiv1.Settings, network string, chat *tuttiv1.ChatOptions) core.Level {
	return core.AssistantLevel(core.Level(s.Assistant.GetLevel()), core.Level(s.NetworkRules[network].GetAssistant()), core.Level(chat.GetAssistant()))
}

// assistantNetworks returns the networks of a chat that the assistant can read
// by itself.
func assistantNetworks(s *tuttiv1.Settings, networks []string, chat *tuttiv1.ChatOptions) []string {
	var out []string
	for _, n := range networks {
		if assistantLevel(s, n, chat) >= core.LevelDraft {
			out = append(out, n)
		}
	}
	return out
}

// isOn tells if a message is on one of the networks. A message of the owner to
// a team on many networks has no network.
func isOn(networks []string, network string) bool {
	return network == "" || slices.Contains(networks, network)
}

// assistantStopped tells that the user stopped the assistant everywhere. Then
// its buttons do nothing too.
func assistantStopped(s *tuttiv1.Settings) bool {
	return core.Level(s.Assistant.GetLevel()) == core.LevelOff
}

// languageRule tells the LLM in which language to write. A chat wins over a
// network.
func languageRule(s *tuttiv1.Settings, network string, chat *tuttiv1.ChatOptions) string {
	if l := chat.GetReplyLanguages(); len(l) > 0 {
		return "in " + strings.Join(l, " or ")
	}
	if l := s.NetworkRules[network].GetReplyLanguage(); l != "" {
		return "in " + l
	}
	if s.ReplyLanguage != "" {
		return "in " + s.ReplyLanguage
	}
	return "in the language of the conversation"
}

// DraftReply implements the API.
func (h *Hub) DraftReply(ctx context.Context, r *tuttiv1.DraftReplyRequest) (*tuttiv1.DraftReplyResponse, error) {
	// The ID of a merged person names the chat of the person that stays.
	personID := r.GetPersonId()
	if personID != "" {
		var err error
		if personID, err = h.q.ResolvePerson(ctx, db.ResolvePersonParams{OwnerID: h.ownerID, ID: personID}); err != nil {
			return nil, found(err, "person")
		}
	}
	if err := h.guard(ctx, personID, r.GetTeamId()); err != nil {
		return nil, err
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	if assistantStopped(s) {
		return nil, errAssistantStopped
	}
	// An unlock lets the user read a hidden chat, and not the assistant.
	hidden, err := h.hiddenFromAssistant(ctx, s)
	if err != nil {
		return nil, err
	}
	if hidden[personID+r.GetTeamId()] {
		return nil, precondition("the assistant does not read the hidden chats: permit it in the settings of the privacy")
	}
	options, err := h.draftOptions(ctx, personID, r.GetTeamId())
	if err != nil {
		return nil, err
	}
	settings, err := h.llmSettings(ctx, "")
	if err != nil {
		return nil, err
	}
	loc := location(s)
	busy, err := h.busyFacts(ctx, s, loc)
	if err != nil {
		return nil, err
	}
	messages, err := h.messagesToAnswer(ctx, task{personID: personID, teamID: r.GetTeamId(), network: r.Network}, r.ThreadId)
	if err != nil {
		return nil, err
	}
	system := "You write one chat message as " + h.name() + ". Answer with the text of the message only, " +
		languageRule(s, r.Network, options) + ". " + dataRule
	user := "The time is " + time.Now().In(loc).Format("Monday 2006-01-02 15:04") + ".\n" + busy
	if draft := strings.TrimSpace(r.Draft); draft != "" {
		user += "The draft of the message: " + draft + "\n"
	}
	if change := strings.TrimSpace(r.Change); change != "" {
		user += "Change the draft: " + change + "\n"
	}
	if r.MessageId != "" {
		i := slices.IndexFunc(messages, func(m *tuttiv1.Message) bool { return m.Id == r.MessageId })
		if i < 0 {
			return nil, found(pgx.ErrNoRows, "message")
		}
		user += "Answer this message: " + h.transcript(messages[i:i+1], loc)
	}
	body, err := llm.Complete(ctx, settings, system, user+"Messages until now:\n"+h.transcript(messages, loc))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return &tuttiv1.DraftReplyResponse{Body: strings.TrimSpace(body)}, nil
}

// messagesToAnswer returns what the LLM reads for a draft: the chat, or only the
// thread that gets the reply. Oldest first.
func (h *Hub) messagesToAnswer(ctx context.Context, t task, threadID string) ([]*tuttiv1.Message, error) {
	if threadID == "" {
		return h.taskMessages(ctx, t)
	}
	m, err := h.visibleMessage(ctx, threadID)
	if err != nil {
		return nil, err
	}
	if m.personID != t.personID || m.TeamId != t.teamID || (t.teamID == "" && m.Network != t.network) {
		return nil, invalid("the thread must be in the same chat and on the same network")
	}
	ids, err := h.q.ListThreadMessages(ctx, db.ListThreadMessagesParams{OwnerID: h.ownerID, ThreadID: cmp.Or(m.ThreadId, m.Id)})
	if err != nil {
		return nil, err
	}
	messages, err := h.loadMessages(ctx, ids[max(0, len(ids)-llmMessages):])
	return slices.DeleteFunc(messages, staysOut), err
}

// staysOut tells if a draft for a thread cannot use a message. Everybody can
// get the draft, so it uses no answer to only some of the people.
func staysOut(m *tuttiv1.Message) bool {
	return m.OnlyPersonId != "" || m.OnlySome || m.AuthorDeleted
}

// draftOptions returns the options of the chat that gets the draft.
func (h *Hub) draftOptions(ctx context.Context, personID, teamID string) (*tuttiv1.ChatOptions, error) {
	if teamID == "" {
		return h.chatOptions(ctx, personID)
	}
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return nil, err
	}
	chat := dir.chatOf(teamID)
	if chat == nil {
		return nil, found(pgx.ErrNoRows, "team")
	}
	// Teams with the same people are one chat, and the first one has its options.
	return h.chatOptions(ctx, chat[0])
}

type answerArgs struct {
	MessageID string `json:"message_id"`
}

func (answerArgs) Kind() string { return "assistant_answer" }

type answerWorker struct {
	river.WorkerDefaults[answerArgs]
	hub *Hub
}

func (w *answerWorker) Timeout(*river.Job[answerArgs]) time.Duration { return 3 * time.Minute }

// Work writes an answer to a message. It never tries again, because a second
// answer is worse than no answer.
func (w *answerWorker) Work(ctx context.Context, job *river.Job[answerArgs]) error {
	if err := w.hub.answer(ctx, job.Args.MessageID); err != nil {
		slog.Error("answer of the assistant", "error", err)
	}
	return nil
}

func (h *Hub) answer(ctx context.Context, messageID string) error {
	m, err := h.message(ctx, messageID)
	if err != nil {
		return err
	}
	// Only the last message gets an answer. If the owner answered already,
	// there is nothing to do.
	newer, err := h.q.HasNewerMessage(ctx, messageID)
	if err != nil || newer || m.personID == "" || m.Deleted || m.AuthorDeleted {
		return err
	}
	s, err := h.options(ctx)
	if err != nil {
		return err
	}
	options, err := h.chatOptions(ctx, m.personID)
	if err != nil {
		return err
	}
	level := assistantLevel(s, m.Network, options) // The user can change it at any time.
	if level < core.LevelAsk {
		return nil
	}
	// Nobody opens the hidden chats for a job, so they are closed for the model.
	if hidden, err := h.allHidden(ctx); err != nil || hidden[m.personID] {
		return err
	}
	space, err := h.spaceOf(ctx, m.AccountId)
	if err != nil {
		return err
	}
	// The passkey of a space closes its chats for the model too.
	place := view{space, alwaysShut}
	if closed, err := h.closed(withView(ctx, place)); err != nil || closed.has(m.AccountId, "") {
		return err
	}
	_, err = h.runTask(ctx, task{
		name: "Assistant", personID: m.personID, network: m.Network, source: m.Message, loc: location(s), place: place,
		instructions: h.answerInstructions(options.AssistantLimit),
		autoSend:     level == core.LevelAlone,
		onlyLast:     true,
		mustAsk:      func(ctx context.Context, body string, _ []string) (string, error) { return h.mustAsk(ctx, s, m, body) },
	})
	h.workflowChanged()
	return err
}

func (h *Hub) answerInstructions(limit string) string {
	text := "Answer the last message in a helpful and short way. Never promise something that " + h.name() +
		" did not say in these messages. If no answer is necessary, or if you do not know the answer, stay silent."
	if limit != "" {
		text += " " + h.name() + " set this limit for the answers in this chat: " + limit + ". Say nothing outside of it."
	}
	return text
}

// closeDrafts ends the drafts of the assistant that wait in a conversation or
// for a person, because a newer message makes them wrong. It tells if there was
// one.
func (h *Hub) closeDrafts(ctx context.Context, q *db.Queries, of db.DismissDraftsParams) (bool, error) {
	of.OwnerID = h.ownerID
	runs, err := q.DismissDrafts(ctx, of)
	if err != nil {
		return false, err
	}
	for _, run := range runs {
		if err := closeRun(ctx, q, run, tuttiv1.StepStatus_STEP_STATUS_STOPPED, "The chat got a newer message"); err != nil {
			return false, err
		}
	}
	return len(runs) > 0, nil
}

// mustAsk returns the reason why the assistant cannot send an answer on its
// own, or an empty text.
func (h *Hub) mustAsk(ctx context.Context, s *tuttiv1.Settings, m located, body string) (string, error) {
	if reason, err := h.risk(ctx, s, m.personID, m.Network, body, m.Body); err != nil || reason != "" {
		return reason, err
	}
	return tooMany(s, func(midnight time.Time) (int64, error) {
		return h.q.CountSentRuns(ctx, db.CountSentRunsParams{OwnerID: h.ownerID, CreatedAt: midnight})
	})
}

// risk returns why a text for a person that the user did not select cannot
// leave without the user.
func (h *Hub) risk(ctx context.Context, s *tuttiv1.Settings, personID, network string, texts ...string) (string, error) {
	if core.Sensitive(texts...) {
		return "It is about a code, a password, or money.", nil
	}
	if s.Assistant.GetAllowNewPeople() {
		return "", nil
	}
	wrote, err := h.q.HasOwnMessage(ctx, db.HasOwnMessageParams{OwnerID: h.ownerID, PersonID: personID, Network: network})
	if err != nil || wrote {
		return "", err
	}
	return "You never wrote to this person on " + core.Label(network) + ".", nil
}

// tooMany returns the reason to ask the user after the limit of the day. count
// gives the messages since midnight.
func tooMany(s *tuttiv1.Settings, count func(midnight time.Time) (int64, error)) (string, error) {
	if s.Assistant.GetAllowManyMessages() {
		return "", nil
	}
	limit := int64(s.Assistant.GetMaxMessagesADay())
	if limit == 0 {
		limit = defaultMessagesADay
	}
	now := time.Now().In(location(s))
	n, err := count(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()))
	if err != nil || n < limit {
		return "", err
	}
	return fmt.Sprintf("It sent %d messages today already.", n), nil
}

// onceAt starts a job one time only. The queue looks for jobs with a start time
// each 5 seconds, so a job that starts now has none.
func onceAt(at time.Time) river.InsertOpts {
	o := river.InsertOpts{MaxAttempts: 1}
	if at.After(time.Now()) {
		o.ScheduledAt = at
	}
	return o
}

// startTriggers plans the work that a new message starts.
func (h *Hub) startTriggers(ctx context.Context, tx pgx.Tx, q *db.Queries, msg db.CreateMessageParams, network, accountID, personID string) error {
	now := time.Now()
	ctx = onTx(ctx, tx)
	if msg.TeamID == nil {
		s, err := h.options(ctx)
		if err != nil {
			return err
		}
		options, err := h.chatOptions(ctx, personID)
		if err != nil {
			return err
		}
		hidden := map[string]bool{}
		level := assistantLevel(s, network, options)
		if level > core.LevelOff {
			if hidden, err = h.allHidden(ctx); err != nil {
				return err
			}
		}
		if level > core.LevelOff && !hidden[personID] && !s.Assistant.GetNoTopicSort() {
			if err := h.planSort(ctx, tx, personID, accountID, now); err != nil {
				return err
			}
		}
		if level >= core.LevelAsk && !hidden[personID] {
			at := now.Add(answerDelay)
			if h.simulated {
				at = now // A test does not wait.
			}
			if err := h.insert(ctx, tx, answerArgs{msg.ID}, onceAt(at)); err != nil {
				return err
			}
		}
	}
	working, err := h.answerRuns(ctx, tx, q, msg, network, personID)
	if err != nil {
		return err
	}
	workflows, err := q.ListTriggeredWorkflows(ctx, db.ListTriggeredWorkflowsParams{OwnerID: h.ownerID, TeamID: msg.TeamID, Network: network})
	if err != nil {
		return err
	}
	for _, w := range workflows {
		if working[w.ID] {
			continue // The message is an answer to this workflow.
		}
		if msg.TeamID == nil {
			target, err := h.workflowPerson(ctx, w)
			if err != nil {
				return err
			}
			if target == "" { // Each person can start it.
				if ok, err := h.canRead(ctx, personID, network); err != nil {
					return err
				} else if !ok {
					continue
				}
			} else if target != personID {
				continue
			}
		}
		plan, err := readPlan(w)
		if err != nil {
			return err
		}
		at := now.Add(answerDelay) // The last message of a row starts the run.
		switch {
		case plan.Trigger == tuttiv1.TriggerKind_TRIGGER_KIND_NO_ANSWER:
			at = msg.SentAt.Add(plan.NoAnswerAfter.AsDuration())
		case h.simulated || !readsTheChat(plan): // A test does not wait.
			at = now
		}
		err = h.insert(ctx, tx, triggerArgs{WorkflowID: w.ID, MessageID: msg.ID}, onceAt(at))
		if err != nil {
			return err
		}
	}
	return nil
}

// answerRuns continues the runs that wait for a message of this chat. It returns
// the workflows with a run that did not do all its steps here, because they
// must not start a second one.
func (h *Hub) answerRuns(ctx context.Context, tx pgx.Tx, q *db.Queries, msg db.CreateMessageParams, network, personID string) (map[string]bool, error) {
	runs, err := h.runsInChat(ctx, q, value(msg.TeamID), network, personID, "")
	if err != nil {
		return nil, err
	}
	at := time.Now()
	if !h.simulated { // A test does not wait.
		at = at.Add(answerDelay)
	}
	working := map[string]bool{}
	for _, r := range runs {
		if r.FirstTurn && r.Status == "running" {
			continue // It is not known if this run will wait. See triggerWorker.
		}
		working[value(r.WorkflowID)] = true
		if r.Status != "paused" {
			continue
		}
		if err := h.insert(ctx, tx, resumeArgs{RunID: r.ID, At: *r.ResumeAt, Early: true, MessageID: msg.ID}, onceAt(at)); err != nil {
			return nil, err
		}
	}
	return working, nil
}

// talkSpace returns the space of the open conversation with the assistant. The
// passkey of a space closes its conversation too.
func (h *Hub) talkSpace(ctx context.Context) (string, error) {
	space, err := h.openSpace(ctx)
	if err != nil {
		return "", err
	}
	locked, err := h.lockedSpaces(ctx)
	if err == nil && locked[space] {
		err = errOtherSpace
	}
	return space, err
}

// assistantMessages returns the conversation with the assistant. Each space has
// its own, because the answers tell what its chats say.
func (h *Hub) assistantMessages(ctx context.Context) ([]db.AssistantMessage, error) {
	space, err := h.talkSpace(ctx)
	if errors.Is(err, errOtherSpace) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return h.q.ListAssistantMessages(ctx, db.ListAssistantMessagesParams{OwnerID: h.ownerID, SpaceID: optional(space)})
}

// ListAssistantMessages implements the API.
func (h *Hub) ListAssistantMessages(ctx context.Context, _ *tuttiv1.ListAssistantMessagesRequest) (*tuttiv1.ListAssistantMessagesResponse, error) {
	rows, err := h.assistantMessages(ctx)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.ListAssistantMessagesResponse{}
	var chats openChats
	if slices.ContainsFunc(rows, func(m db.AssistantMessage) bool { return m.Card != nil }) {
		if chats, err = h.openChats(ctx); err != nil {
			return nil, err
		}
	}
	for _, row := range rows {
		file, err := h.keptFile(ctx, row.FileID)
		if err != nil {
			return nil, err
		}
		m := &tuttiv1.AssistantMessage{
			Id: row.ID, FromMe: row.FromMe, Body: row.Body, At: timestamppb.New(row.CreatedAt), WorkflowId: value(row.WorkflowID), WorkflowName: row.WorkflowName, File: file, HasTimes: row.HasTimes,
		}
		if open, err := h.fillCard(ctx, m, row, chats); err != nil {
			return nil, err
		} else if open {
			res.Messages = append(res.Messages, m)
		}
	}
	return res, nil
}

func (h *Hub) assistantChanged() {
	h.bus.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_ASSISTANT})
}

// ClearAssistantMessages implements the API.
func (h *Hub) ClearAssistantMessages(ctx context.Context, _ *tuttiv1.ClearAssistantMessagesRequest) (*tuttiv1.ClearAssistantMessagesResponse, error) {
	space, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	err = h.q.ClearAssistantMessages(ctx, db.ClearAssistantMessagesParams{OwnerID: h.ownerID, SpaceID: optional(space)})
	h.assistantChanged()
	return &tuttiv1.ClearAssistantMessagesResponse{}, err
}

const assistantPrompt = `You are the assistant inside Tutti, the message app of %s. You read some of the chats and you answer questions about them. Be short. Answer in the language of the question. You cannot send a message: the user sends it. %s

` + cardRule + `

If the user wants something to happen again and again, at a time, or when a message comes, propose a workflow. To propose one, write one or two sentences, and then this block:
` + workflowBlock + ` The user turns the workflow on.`

const workflowStart = "```workflow"

// workflowBlock tells the LLM how it writes a workflow. Its place is for the
// name of the user.
const workflowBlock = workflowStart + `
{"name": "Short name", "person": "Exact name from the list of chats", "network": "ID of the network", "sender": "", "networks": [], "instructions": "What the message says", "trigger": "message", "about": "Only for a message about this, or empty", "no_answer_hours": 0, "min_hours": 6, "max_hours": 8, "start_hour": 8, "end_hour": 20, "at": "08:00", "weekdays": [1, 2, 3, 4, 5], "date": "", "result": "send", "steps": [{"kind": "find", "text": "What to find in the messages", "otherwise": ""}]}
` + "```" + `
"trigger" is "times" (at random times between min_hours and max_hours), "time" (at the time "at" on the "weekdays", 0 is Sunday, or each year on the "date", for example "03-14"), "message" (the person writes), or "no_answer" (%s did not answer for no_answer_hours).
For a kind of person and not one person, "person" is empty, "sender" is for example "an estate agent", and "networks" has the IDs of the networks where they write. With "person", "sender", and "networks" empty, "trigger" "time", and "result" "me", the workflow reads all the chats and writes a summary.
"result" is "send" (to the chat), "draft" (the user sends it), or "me" (only the user reads it).
"kind" is "find", "condition" (a question with the answer yes or no, "otherwise" is what the message says after no, or "yes" and "no" are lists of steps), "repeat" (does its "steps" until the answer to the question "text" is yes, "times" at most; for these two, "go_on" true does the next steps also after no), "message" (writes a message in the middle, "text" says what), "wait" (waits for an answer for "hours"), "web" ("text" is a web address), "calendar" (looks when the user is free, "text" is empty), "agent" (works alone on the task in "text", for a task that needs many steps), "code" (runs the JavaScript in "text", with the texts "message" and "facts"), "call" (asks the user to call the person, "text" says why), or "picture", "video", and "voice" (send a file: only the user selects it, so use one only when the workflow until now has it, and copy its "fileId" into "file"; "voice" has no "text"). A repeat with a message also needs a wait. Use the fewest steps.`

// proposal is the block that the LLM writes for a workflow.
type proposal struct {
	Name          string         `json:"name"`
	Person        string         `json:"person"`
	Network       string         `json:"network"`
	Instructions  string         `json:"instructions"`
	Trigger       string         `json:"trigger"`
	About         string         `json:"about"`
	NoAnswerHours float64        `json:"no_answer_hours"`
	MinHours      float64        `json:"min_hours"`
	MaxHours      float64        `json:"max_hours"`
	StartHour     float64        `json:"start_hour"`
	EndHour       float64        `json:"end_hour"`
	Steps         []proposedStep `json:"steps"`
	Sender        string         `json:"sender"`
	Networks      []string       `json:"networks"`
	At            string         `json:"at"`
	Weekdays      []int32        `json:"weekdays"`
	Date          string         `json:"date"`
	Result        string         `json:"result"`
}

type proposedStep struct {
	Kind      string         `json:"kind"`
	Text      string         `json:"text"`
	Otherwise string         `json:"otherwise"`
	Yes       []proposedStep `json:"yes"`
	No        []proposedStep `json:"no"`
	Steps     []proposedStep `json:"steps"`
	Times     int32          `json:"times"`
	Hours     float64        `json:"hours"`
	GoOn      bool           `json:"go_on"`
	File      string         `json:"file"`
}

var proposedKinds = map[string]tuttiv1.StepKind{
	"find": tuttiv1.StepKind_STEP_KIND_FIND, "condition": tuttiv1.StepKind_STEP_KIND_CONDITION, "web": tuttiv1.StepKind_STEP_KIND_WEB,
	"calendar": tuttiv1.StepKind_STEP_KIND_CALENDAR, "repeat": tuttiv1.StepKind_STEP_KIND_REPEAT, "message": tuttiv1.StepKind_STEP_KIND_MESSAGE,
	"wait": tuttiv1.StepKind_STEP_KIND_WAIT, "agent": tuttiv1.StepKind_STEP_KIND_AGENT, "code": tuttiv1.StepKind_STEP_KIND_CODE,
	"call": tuttiv1.StepKind_STEP_KIND_CALL, "picture": tuttiv1.StepKind_STEP_KIND_PICTURE, "video": tuttiv1.StepKind_STEP_KIND_VIDEO,
	"voice": tuttiv1.StepKind_STEP_KIND_VOICE,
}

func workflowSteps(steps []proposedStep) []*tuttiv1.WorkflowStep {
	var out []*tuttiv1.WorkflowStep
	for _, x := range steps {
		s := &tuttiv1.WorkflowStep{
			Kind: proposedKinds[x.Kind], Text: x.Text, Otherwise: x.Otherwise, Times: x.Times, GoOn: x.GoOn, FileId: x.File,
			YesSteps: workflowSteps(x.Yes), NoSteps: workflowSteps(x.No), Steps: workflowSteps(x.Steps),
		}
		if x.Hours > 0 {
			s.Wait = durationpb.New(hours(x.Hours))
		}
		out = append(out, s)
	}
	return out
}

// proposedTime reads the time and the date that the LLM wrote.
func proposedTime(p proposal) (*tuttiv1.SetTime, error) {
	at, err := time.Parse("15:04", p.At)
	if err != nil {
		return nil, fmt.Errorf("%q is not a time", p.At)
	}
	out := &tuttiv1.SetTime{Minute: int32(at.Hour()*60 + at.Minute()), Weekdays: p.Weekdays} //nolint:gosec // At most 1439.
	if p.Date == "" {
		return out, nil
	}
	day, err := time.Parse("2006-01-02", "2024-"+p.Date) // 2024 has the 29th of February.
	if err != nil {
		return nil, fmt.Errorf("%q is not a date", p.Date)
	}
	out.Weekdays, out.Month, out.Day = nil, int32(day.Month()), int32(day.Day()) //nolint:gosec // At most 31.
	return out, nil
}

// AskAssistant implements the API.
func (h *Hub) AskAssistant(ctx context.Context, r *tuttiv1.AskAssistantRequest) (*tuttiv1.AskAssistantResponse, error) {
	if err := checkQuestion(r); err != nil {
		return nil, err
	}
	picture, err := h.pictureForModel(ctx, r.FileId)
	if err != nil {
		return nil, err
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
	space, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	asked := db.CreateAssistantMessageParams{FromMe: true, Body: r.Body, SpaceID: optional(space), FileID: optional(r.FileId)}
	reply := db.CreateAssistantMessageParams{SpaceID: optional(space)}
	if r.Chats != nil && len(r.Chats.ChatIds) == 0 {
		reply.Body = "Choose at least one chat first."
		return &tuttiv1.AskAssistantResponse{}, h.say(ctx, asked, reply)
	}
	chats, text, err := h.assistantView(ctx, s, r.Chats)
	if err != nil {
		return nil, err
	}
	busy, err := h.busyFacts(ctx, s, location(s))
	if err != nil {
		return nil, err
	}
	history, err := h.assistantMessages(ctx)
	if err != nil {
		return nil, err
	}
	// A workflow can read a chat that the assistant cannot read.
	history = slices.DeleteFunc(history, func(m db.AssistantMessage) bool { return m.WorkflowName != "" })
	turnedOn := ""
	if len(history) > 0 && core.TurnsOn(r.Body) {
		if turnedOn, err = h.turnOnProposal(ctx, history[len(history)-1]); err != nil {
			return nil, err
		}
	}
	if turnedOn != "" {
		reply.Body = turnedOn + " is on."
		return &tuttiv1.AskAssistantResponse{}, h.say(ctx, asked, reply)
	}
	question := r.Body
	if r.DraftReplies { // The user pressed a button, and wrote nothing.
		question = askForReplies
	} else if err := h.say(ctx, asked); err != nil {
		return nil, err
	}
	talk := []*tuttiv1.AssistantMessage{}
	if r.Chats == nil {
		closed, err := h.closed(ctx)
		if err != nil {
			return nil, err
		}
		if talk, err = talkUntilNow(history[max(0, len(history)-maxTalk):], chats, closed); err != nil {
			return nil, err
		}
	} else { // The old answers tell what the other chats say, so they stay out.
		text += "\nThe user selected these chats.\n"
	}
	user := "The time is " + time.Now().In(location(s)).Format("Monday 2006-01-02 15:04") + ".\n" + busy + text +
		talkText(append(talk, &tuttiv1.AssistantMessage{FromMe: true, Body: withPicture(question, r.FileId)}))
	answer, err := llm.Ask(ctx, settings, fmt.Sprintf(assistantPrompt, h.name(), dataRule, h.name()), append(picture, llm.Part{Text: user}))
	if err != nil {
		slog.Warn("a question to the assistant", "error", err)
		reply.Body = plain(err) + "."
	} else if err := h.readAnswer(ctx, s, chats, answer, &reply); err != nil {
		return nil, err
	}
	return &tuttiv1.AskAssistantResponse{}, h.say(context.WithoutCancel(ctx), reply)
}

// say adds messages to the conversation with the assistant.
func (h *Hub) say(ctx context.Context, messages ...db.CreateAssistantMessageParams) error {
	defer h.assistantChanged()
	for _, m := range messages {
		m.ID, m.OwnerID = newID(), h.ownerID
		if err := h.q.CreateAssistantMessage(ctx, m); err != nil {
			return err
		}
	}
	return nil
}

// readAnswer writes the answer of the LLM in the reply: a card about many chats,
// a workflow, or only a text.
func (h *Hub) readAnswer(ctx context.Context, s *tuttiv1.Settings, chats []readable, answer string, reply *db.CreateAssistantMessageParams) error {
	card, ok, err := h.readCard(ctx, chats, answer)
	if ok && err == nil {
		reply.Body = card.Body
		reply.Card, err = writeCard(card)
	}
	if ok || err != nil {
		return err
	}
	text, block, ok := splitBlock(strings.TrimSpace(answer), workflowStart)
	reply.Body = text
	if !ok {
		return nil
	}
	id, err := h.saveProposal(ctx, s, chatsByName(chats), block)
	if err != nil {
		reply.Body = strings.TrimSpace(text + "\n\nI could not make this workflow: " + connectMessage(err))
		return nil
	}
	reply.WorkflowID = &id
	return nil
}

// talkUntilNow returns the conversation, with the cards as text.
func talkUntilNow(history []db.AssistantMessage, chats []readable, closed shut) ([]*tuttiv1.AssistantMessage, error) {
	var talk []*tuttiv1.AssistantMessage
	for _, row := range history {
		m, err := savedCard(row.Card)
		if err != nil {
			return nil, err
		}
		m.Body = row.Body
		talk = append(talk, &tuttiv1.AssistantMessage{FromMe: row.FromMe, Body: withPicture(cardText(m, chats, closed), value(row.FileID))})
	}
	return talk, nil
}

func checkQuestion(r *tuttiv1.AskAssistantRequest) error {
	if r.DraftReplies {
		return nil
	}
	if r.FileId != "" && len(r.Body) <= maxBody {
		return nil // A picture needs no text.
	}
	return checkBody(r.Body)
}

// withPicture tells the LLM which message had the picture. It sees only the one
// of the last message.
func withPicture(body, fileID string) string {
	if fileID == "" {
		return body
	}
	return strings.TrimSpace("[Picture] " + body)
}

// pictureForModel returns the picture that the user shows to the assistant, or
// nothing without one.
func (h *Hub) pictureForModel(ctx context.Context, fileID string) ([]llm.Part, error) {
	if fileID == "" {
		return nil, nil
	}
	uploads, err := h.q.ListUploads(ctx, db.ListUploadsParams{OwnerID: h.ownerID, Ids: []string{fileID}})
	if err != nil {
		return nil, err
	}
	if len(uploads) == 0 {
		return nil, invalid("the picture is missing: add it again")
	}
	data, err := h.fileData(ctx, fileID)
	if err != nil {
		return nil, err
	}
	jpeg, err := photo.ForModel(data)
	if err != nil {
		return nil, invalid("%w", err)
	}
	return []llm.Part{{JPEG: jpeg}}, nil
}

// turnOnProposal turns on the workflow that the assistant proposed in its last
// message, and returns its name. The words of the user decide this, and never
// the LLM.
func (h *Hub) turnOnProposal(ctx context.Context, last db.AssistantMessage) (string, error) {
	if last.FromMe || last.WorkflowID == nil {
		return "", nil
	}
	wf, err := h.q.GetWorkflow(ctx, db.GetWorkflowParams{OwnerID: h.ownerID, ID: *last.WorkflowID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && wf.Enabled) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	w, err := h.protoWorkflow(ctx, wf, nil)
	if err != nil {
		return "", err
	}
	w.Enabled = true
	_, err = h.SaveWorkflow(ctx, &tuttiv1.SaveWorkflowRequest{Workflow: w})
	return w.Name, err
}

// connectMessage returns the text of an error without its code.
func connectMessage(err error) string {
	var c *connect.Error
	if errors.As(err, &c) {
		return c.Message()
	}
	return err.Error()
}

// readable is a chat that the assistant can read.
type readable struct {
	*tuttiv1.Chat
	// networks are the ones that it can read.
	networks []string
	// ids are the messages on these networks, the newest first.
	ids []string
	// messages are the ones of ids after loadMessagesOf, the oldest first.
	messages []*tuttiv1.Message
}

var errNoReadable = precondition("the assistant can read no chat by itself: select “Write a draft” or “Send a reply” in its settings")

// readableChats returns the chats of the view that the assistant can read,
// without the hidden ones, with their messages from the list. With networks, it
// has only their messages.
func (h *Hub) readableChats(
	ctx context.Context, s *tuttiv1.Settings, hidden map[string]bool, only []string, latest []db.ListLatestMessagesRow,
) ([]readable, error) {
	list, err := h.ListChats(ctx, &tuttiv1.ListChatsRequest{})
	if err != nil {
		return nil, err
	}
	dir, err := h.openTeams(ctx)
	if err != nil {
		return nil, err
	}
	inChat := map[string][]db.ListLatestMessagesRow{}
	for _, m := range latest {
		if len(only) > 0 && !slices.Contains(only, m.Network) {
			continue
		}
		id := m.PersonID + m.TeamID
		// Teams with the same people are one chat, with the name of the first one.
		if chat := dir.chatOf(m.TeamID); chat != nil {
			id = chat[0]
		}
		inChat[id] = append(inChat[id], m)
	}
	var out []readable
	for _, c := range list.Chats {
		id := c.GetPersonId() + c.GetTeamId()
		if hidden[id] {
			continue
		}
		r := readable{Chat: c, networks: assistantNetworks(s, c.Networks, c.Options)}
		if len(only) > 0 {
			r.networks = slices.DeleteFunc(r.networks, func(n string) bool { return !slices.Contains(only, n) })
		}
		if len(r.networks) == 0 {
			continue
		}
		for _, m := range inChat[id] {
			if isOn(r.networks, m.Network) {
				r.ids = append(r.ids, m.ID)
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// keepLast forgets the messages before the last ones.
func (r *readable) keepLast(most int) { r.ids = r.ids[:min(len(r.ids), most)] }

// loadMessagesOf loads the messages of each chat. One load for all the chats
// needs far fewer queries than one for each.
func (h *Hub) loadMessagesOf(ctx context.Context, chats []readable) error {
	var ids []string
	for _, c := range chats {
		ids = append(ids, c.ids...)
	}
	loaded, err := h.loadMessages(ctx, ids)
	if err != nil {
		return err
	}
	byID := make(map[string]*tuttiv1.Message, len(loaded))
	for _, m := range loaded {
		byID[m.Id] = m
	}
	for i := range chats {
		for _, id := range slices.Backward(chats[i].ids) {
			// A message can go away between the two queries.
			if m := byID[id]; m != nil {
				chats[i].messages = append(chats[i].messages, m)
			}
		}
	}
	return nil
}

// assistantView returns the chats that the assistant can read and that the user
// selected, and writes them.
func (h *Hub) assistantView(ctx context.Context, s *tuttiv1.Settings, choice *tuttiv1.ChatChoice) ([]readable, string, error) {
	// The conversation with the assistant is always visible, and these chats are
	// its content.
	hidden, err := h.hiddenFromAssistant(ctx, s)
	if err != nil {
		return nil, "", err
	}
	chats, err := h.latestChats(ctx, s, hidden)
	if err != nil {
		return nil, "", err
	}
	if chats = chosen(chats, choice); len(chats) == 0 {
		return nil, "", errNoReadable
	}
	text, err := h.writeChats(ctx, chats, location(s))
	return chats, text, err
}

// chatsByName holds each chat by the small form of its name, with the networks
// that the assistant can read.
func chatsByName(chats []readable) map[string]*tuttiv1.Chat {
	known := map[string]*tuttiv1.Chat{}
	for _, c := range chats {
		known[strings.ToLower(c.Title)] = &tuttiv1.Chat{Target: c.Target, Title: c.Title, Networks: c.networks}
	}
	return known
}

// latestChats returns the chats of the view that the assistant can read, with
// their last messages.
func (h *Hub) latestChats(ctx context.Context, s *tuttiv1.Settings, hidden map[string]bool) ([]readable, error) {
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	latest, err := h.q.ListLatestMessages(ctx, db.ListLatestMessagesParams{OwnerID: h.ownerID, Closed: closed.accounts})
	if err != nil {
		return nil, err
	}
	chats, err := h.readableChats(ctx, s, hidden, nil, latest)
	if err == nil && len(chats) == 0 {
		err = errNoReadable
	}
	return chats, err
}

// writeChats writes the last messages of each chat for the LLM.
func (h *Hub) writeChats(ctx context.Context, chats []readable, loc *time.Location) (string, error) {
	budget := llmMessages
	for i := range chats {
		chats[i].keepLast(min(messagesOfOne, budget))
		budget -= len(chats[i].ids)
	}
	if err := h.loadMessagesOf(ctx, chats); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("The chats that you can read:\n")
	for i, c := range chats {
		fmt.Fprintf(&b, "\nChat: %s (number: %d; %s)\n", c.Title, i+1, c.facts())
		b.WriteString(h.transcript(c.messages, loc))
	}
	return b.String(), nil
}

func hours(n float64) time.Duration { return time.Duration(n * float64(time.Hour)) }

func (h *Hub) saveProposal(ctx context.Context, s *tuttiv1.Settings, known map[string]*tuttiv1.Chat, block string) (string, error) {
	w, err := readProposal(s, known, block)
	if err != nil {
		return "", err
	}
	// It is off, and it asks before each message.
	res, err := h.SaveWorkflow(ctx, &tuttiv1.SaveWorkflowRequest{Workflow: w})
	return res.GetWorkflow().GetId(), err
}

// readProposal makes a workflow of the block that the LLM wrote. The workflow is
// off, and it asks before each message.
func readProposal(s *tuttiv1.Settings, known map[string]*tuttiv1.Chat, block string) (*tuttiv1.Workflow, error) {
	var p proposal
	if err := json.Unmarshal([]byte(block), &p); err != nil {
		return nil, errors.New("the block is not valid")
	}
	chat := known[strings.ToLower(strings.TrimSpace(p.Person))]
	if chat == nil && p.Person != "" {
		return nil, fmt.Errorf("there is no chat with %q that I can read", p.Person)
	}
	if p.MinHours <= 0 {
		p.MinHours, p.MaxHours = 6, 8
	}
	if p.EndHour <= p.StartHour {
		p.StartHour, p.EndHour = 8, 20
	}
	zone := location(s).String()
	if zone == "Local" {
		zone = "UTC"
	}
	w := &tuttiv1.Workflow{
		Name: p.Name, Network: p.Network, Instructions: p.Instructions, TimeZone: zone,
		MinInterval: durationpb.New(hours(p.MinHours)), MaxInterval: durationpb.New(hours(max(p.MinHours, p.MaxHours))),
		WindowStartMinute: int32(p.StartHour * 60), WindowEndMinute: int32(p.EndHour * 60),
		Plan: &tuttiv1.WorkflowPlan{About: p.About},
	}
	switch p.Trigger {
	case "message":
		w.Plan.Trigger = tuttiv1.TriggerKind_TRIGGER_KIND_MESSAGE
	case "no_answer":
		w.Plan.Trigger, w.Plan.NoAnswerAfter = tuttiv1.TriggerKind_TRIGGER_KIND_NO_ANSWER, durationpb.New(hours(p.NoAnswerHours))
	case "time":
		at, err := proposedTime(p)
		if err != nil {
			return nil, err
		}
		w.Plan.Trigger, w.Plan.At = tuttiv1.TriggerKind_TRIGGER_KIND_SET_TIME, at
	}
	switch p.Result {
	case "draft":
		w.Plan.Result = tuttiv1.WorkflowResult_WORKFLOW_RESULT_DRAFT
	case "me":
		w.Plan.Result = tuttiv1.WorkflowResult_WORKFLOW_RESULT_ME
	}
	w.Plan.Steps = workflowSteps(p.Steps)
	if chat == nil {
		w.Plan.Sender, w.Plan.Networks = p.Sender, p.Networks
	} else if id := chat.GetTeamId(); id != "" {
		w.Target = &tuttiv1.Workflow_TeamId{TeamId: id}
	} else {
		w.Target = &tuttiv1.Workflow_PersonId{PersonId: chat.GetPersonId()}
		if !slices.Contains(chat.Networks, w.Network) {
			w.Network = chat.Networks[0]
		}
	}
	return w, nil
}
