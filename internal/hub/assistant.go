package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	defaultMessagesADay = 20
	// A person often writes two or three messages in a row.
	answerDelay = 8 * time.Second
)

// assistantLevel returns what the assistant can do in a chat, on one network.
// The numbers of the API and of core are the same.
func assistantLevel(s *tuttiv1.Settings, network string, chat *tuttiv1.ChatOptions) core.Level {
	return core.AssistantLevel(core.Level(s.Assistant.GetLevel()), core.Level(s.NetworkRules[network].GetAssistant()), core.Level(chat.GetAssistant()))
}

func protoLevel(l core.Level) tuttiv1.AssistantLevel {
	return tuttiv1.AssistantLevel(l) //nolint:gosec // The levels are 0 to 4.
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
	chatID := personID + r.GetTeamId()
	// An unlock lets the user read a hidden chat, and not the assistant.
	hidden, err := h.hiddenFromAssistant(ctx, s)
	if err != nil {
		return nil, err
	}
	if hidden[chatID] {
		return nil, precondition("the assistant does not read the hidden chats: permit it in the settings of the privacy")
	}
	options, err := h.chatOptions(ctx, chatID)
	if err != nil {
		return nil, err
	}
	if assistantLevel(s, r.Network, options) < core.LevelDraft {
		return nil, errAssistantOff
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
	messages, err := h.taskMessages(ctx, task{personID: personID, teamID: r.GetTeamId(), network: r.Network})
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
	body, err := llm.Complete(ctx, settings, system, user+"Messages until now:\n"+h.transcript(messages, loc))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return &tuttiv1.DraftReplyResponse{Body: strings.TrimSpace(body)}, nil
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
	if err != nil || newer || m.personID == "" || m.Deleted {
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
		instructions: "Answer the last message in a helpful and short way. Never promise something that " + h.name() +
			" did not say in these messages. If no answer is necessary, or if you do not know the answer, stay silent.",
		autoSend: level == core.LevelAlone,
		mustAsk:  func(ctx context.Context, body string) (string, error) { return h.mustAsk(ctx, s, m, body) },
	})
	h.workflowChanged()
	return err
}

// mustAsk returns the reason why the assistant cannot send an answer on its
// own, or an empty text.
func (h *Hub) mustAsk(ctx context.Context, s *tuttiv1.Settings, m located, body string) (string, error) {
	// The model needs time to write. An answer to an old question is wrong.
	if newer, err := h.q.HasNewerMessage(ctx, m.Id); err != nil || newer {
		return "The chat got a newer message while the assistant wrote.", err
	}
	if core.Sensitive(body, m.Body) {
		return "It is about a code, a password, or money.", nil
	}
	if !s.Assistant.GetAllowNewPeople() {
		wrote, err := h.q.HasOwnMessage(ctx, db.HasOwnMessageParams{OwnerID: h.ownerID, PersonID: m.personID, Network: m.Network})
		if err != nil {
			return "", err
		}
		if !wrote {
			return "You never wrote to this person on " + core.Label(m.Network) + ".", nil
		}
	}
	limit := int64(s.Assistant.GetMaxMessagesADay())
	if limit == 0 {
		limit = defaultMessagesADay
	}
	now := time.Now().In(location(s))
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	n, err := h.q.CountSentRuns(ctx, db.CountSentRunsParams{OwnerID: h.ownerID, CreatedAt: midnight})
	if err == nil && n >= limit {
		return fmt.Sprintf("It sent %d messages today already.", n), nil
	}
	return "", err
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
func (h *Hub) startTriggers(ctx context.Context, tx pgx.Tx, q *db.Queries, msg db.CreateMessageParams, network, personID string) error {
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
		wanted := assistantLevel(s, network, options) >= core.LevelAsk
		if wanted {
			if hidden, err = h.allHidden(ctx); err != nil {
				return err
			}
		}
		if wanted && !hidden[personID] {
			at := now.Add(answerDelay)
			if h.simulated {
				at = now // A test does not wait.
			}
			if err := h.insert(ctx, tx, answerArgs{msg.ID}, onceAt(at)); err != nil {
				return err
			}
		}
	}
	workflows, err := q.ListTriggeredWorkflows(ctx, db.ListTriggeredWorkflowsParams{OwnerID: h.ownerID, TeamID: msg.TeamID, Network: network})
	if err != nil {
		return err
	}
	for _, w := range workflows {
		if msg.TeamID == nil {
			target, err := h.workflowPerson(ctx, w)
			if err != nil {
				return err
			}
			if target != personID {
				continue
			}
		} else if value(w.TeamID) != *msg.TeamID {
			continue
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

// assistantMessages returns the conversation with the assistant. Each space has
// its own, because the answers tell what its chats say.
func (h *Hub) assistantMessages(ctx context.Context) ([]db.AssistantMessage, error) {
	space, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	locked, err := h.lockedSpaces(ctx)
	if err != nil || locked[space] {
		return nil, err
	}
	return h.q.ListAssistantMessages(ctx, db.ListAssistantMessagesParams{OwnerID: h.ownerID, SpaceID: optional(space)})
}

// ListAssistantMessages implements the API.
func (h *Hub) ListAssistantMessages(ctx context.Context, _ *tuttiv1.ListAssistantMessagesRequest) (*tuttiv1.ListAssistantMessagesResponse, error) {
	rows, err := h.assistantMessages(ctx)
	res := &tuttiv1.ListAssistantMessagesResponse{}
	for _, m := range rows {
		res.Messages = append(res.Messages, &tuttiv1.AssistantMessage{
			Id: m.ID, FromMe: m.FromMe, Body: m.Body, At: timestamppb.New(m.CreatedAt), WorkflowId: value(m.WorkflowID),
		})
	}
	return res, err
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

const assistantPrompt = `You are the assistant inside Tutti, the message app of %s. You read some of the chats and you answer questions about them. Be short. Answer in the language of the question. You cannot send a message. %s

If the user wants something to happen again and again, or when a message comes, propose a workflow. To propose one, write one or two sentences, and then this block:
` + "```workflow" + `
{"name": "Short name", "person": "Exact name from the list of chats", "network": "ID of the network", "instructions": "What the message says", "trigger": "message", "about": "Only for a message about this, or empty", "no_answer_hours": 0, "min_hours": 6, "max_hours": 8, "start_hour": 8, "end_hour": 20, "steps": [{"kind": "find", "text": "What to find in the messages", "otherwise": ""}]}
` + "```" + `
"trigger" is "times" (at random times between min_hours and max_hours), "message" (the person writes), or "no_answer" (%s did not answer for no_answer_hours). "kind" is "find", "condition" (a question with the answer yes or no, "otherwise" is what the message says after no), "web" ("text" is a web address), or "calendar" (looks when the user is free, "text" is empty). Use the fewest steps. The user turns the workflow on.`

// proposal is the block that the LLM writes for a workflow.
type proposal struct {
	Name          string  `json:"name"`
	Person        string  `json:"person"`
	Network       string  `json:"network"`
	Instructions  string  `json:"instructions"`
	Trigger       string  `json:"trigger"`
	About         string  `json:"about"`
	NoAnswerHours float64 `json:"no_answer_hours"`
	MinHours      float64 `json:"min_hours"`
	MaxHours      float64 `json:"max_hours"`
	StartHour     float64 `json:"start_hour"`
	EndHour       float64 `json:"end_hour"`
	Steps         []struct {
		Kind      string `json:"kind"`
		Text      string `json:"text"`
		Otherwise string `json:"otherwise"`
	} `json:"steps"`
}

// AskAssistant implements the API.
func (h *Hub) AskAssistant(ctx context.Context, r *tuttiv1.AskAssistantRequest) (*tuttiv1.AskAssistantResponse, error) {
	if err := checkBody(r.Body); err != nil {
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
	known, chats, err := h.assistantView(ctx, s)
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
	space, err := h.openSpace(ctx)
	if err != nil {
		return nil, err
	}
	err = h.q.CreateAssistantMessage(ctx, db.CreateAssistantMessageParams{ID: newID(), OwnerID: h.ownerID, FromMe: true, Body: r.Body, SpaceID: optional(space)})
	if err != nil {
		return nil, err
	}
	h.assistantChanged()
	var user strings.Builder
	user.WriteString("The time is " + time.Now().In(location(s)).Format("Monday 2006-01-02 15:04") + ".\n" + busy + chats)
	user.WriteString("\nYour conversation with the user until now:\n")
	for _, m := range history[max(0, len(history)-20):] {
		who := "You"
		if m.FromMe {
			who = "User"
		}
		user.WriteString(who + ": " + m.Body + "\n")
	}
	user.WriteString("User: " + r.Body)
	answer, err := llm.Complete(ctx, settings, fmt.Sprintf(assistantPrompt, h.name(), dataRule, h.name()), user.String())
	reply := db.CreateAssistantMessageParams{ID: newID(), OwnerID: h.ownerID, Body: strings.TrimSpace(answer), SpaceID: optional(space)}
	if err != nil {
		reply.Body = "The LLM gave an error: " + err.Error()
	} else if text, block, ok := splitProposal(answer); ok {
		reply.Body = text
		if id, err := h.saveProposal(ctx, s, known, block); err != nil {
			reply.Body = strings.TrimSpace(text + "\n\nI could not make this workflow: " + connectMessage(err))
		} else {
			reply.WorkflowID = &id
		}
	}
	err = h.q.CreateAssistantMessage(context.WithoutCancel(ctx), reply)
	h.assistantChanged()
	return &tuttiv1.AskAssistantResponse{}, err
}

// connectMessage returns the text of an error without its code.
func connectMessage(err error) string {
	var c *connect.Error
	if errors.As(err, &c) {
		return c.Message()
	}
	return err.Error()
}

// assistantView writes the chats that the assistant can read in the context of
// talkIn. It has no hidden chat without the option of the user, because the
// conversation with the assistant is always visible.
func (h *Hub) assistantView(ctx context.Context, s *tuttiv1.Settings) (map[string]*tuttiv1.Chat, string, error) {
	hidden, err := h.hiddenFromAssistant(ctx, s)
	if err != nil {
		return nil, "", err
	}
	list, err := h.ListChats(ctx, &tuttiv1.ListChatsRequest{})
	if err != nil {
		return nil, "", err
	}
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, "", err
	}
	latest, err := h.q.ListLatestMessages(ctx, db.ListLatestMessagesParams{OwnerID: h.ownerID, Closed: closed.accounts})
	if err != nil {
		return nil, "", err
	}
	// The query gives the chat of each message. One more load for each of
	// the 600 messages needs about 5,000 queries.
	ids, chatOf := make([]string, len(latest)), make(map[string]string, len(latest))
	for i, m := range latest {
		ids[i], chatOf[m.ID] = m.ID, m.PersonID+m.TeamID
	}
	targets := map[string][]*tuttiv1.Message{}
	messages, err := h.loadMessages(ctx, ids)
	if err != nil {
		return nil, "", err
	}
	for _, m := range messages {
		targets[chatOf[m.Id]] = append(targets[chatOf[m.Id]], m)
	}
	known := map[string]*tuttiv1.Chat{}
	var b strings.Builder
	b.WriteString("The chats that you can read:\n")
	budget := llmMessages
	for _, c := range list.Chats {
		id := c.GetPersonId() + c.GetTeamId()
		if hidden[id] {
			continue
		}
		var networks []string
		for _, n := range c.Networks {
			if assistantLevel(s, n, c.Options) >= core.LevelDraft {
				networks = append(networks, n)
			}
		}
		if len(networks) == 0 {
			continue
		}
		known[strings.ToLower(c.Title)] = &tuttiv1.Chat{Target: c.Target, Title: c.Title, Networks: networks}
		fmt.Fprintf(&b, "\nChat: %s (networks: %s)\n", c.Title, strings.Join(networks, ", "))
		var shown []*tuttiv1.Message
		for _, m := range targets[id] {
			allowed := m.Network == ""
			for _, n := range networks {
				allowed = allowed || n == m.Network
			}
			if allowed && len(shown) < 30 && budget > 0 {
				shown = append(shown, m)
				budget--
			}
		}
		b.WriteString(h.transcript(reversed(shown), location(s)))
	}
	if len(known) == 0 {
		return nil, "", precondition("the assistant can read no chat: turn it on in the settings")
	}
	return known, b.String(), nil
}

// splitProposal takes the workflow block out of an answer.
func splitProposal(answer string) (text, block string, ok bool) {
	before, rest, ok := strings.Cut(answer, "```workflow")
	if !ok {
		return answer, "", false
	}
	block, after, _ := strings.Cut(rest, "```")
	return strings.TrimSpace(strings.TrimSpace(before) + "\n" + strings.TrimSpace(after)), block, true
}

func hours(n float64) time.Duration { return time.Duration(n * float64(time.Hour)) }

func (h *Hub) saveProposal(ctx context.Context, s *tuttiv1.Settings, known map[string]*tuttiv1.Chat, block string) (string, error) {
	var p proposal
	if err := json.Unmarshal([]byte(block), &p); err != nil {
		return "", errors.New("the block is not valid")
	}
	chat := known[strings.ToLower(strings.TrimSpace(p.Person))]
	if chat == nil {
		return "", fmt.Errorf("there is no chat with %q that I can read", p.Person)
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
	}
	kinds := map[string]tuttiv1.StepKind{
		"find": tuttiv1.StepKind_STEP_KIND_FIND, "condition": tuttiv1.StepKind_STEP_KIND_CONDITION, "web": tuttiv1.StepKind_STEP_KIND_WEB,
		"calendar": tuttiv1.StepKind_STEP_KIND_CALENDAR,
	}
	for _, x := range p.Steps {
		w.Plan.Steps = append(w.Plan.Steps, &tuttiv1.WorkflowStep{Kind: kinds[x.Kind], Text: x.Text, Otherwise: x.Otherwise})
	}
	if id := chat.GetTeamId(); id != "" {
		w.Target = &tuttiv1.Workflow_TeamId{TeamId: id}
	} else {
		w.Target = &tuttiv1.Workflow_PersonId{PersonId: chat.GetPersonId()}
		allowed := false
		for _, n := range chat.Networks {
			allowed = allowed || n == w.Network
		}
		if !allowed {
			w.Network = chat.Networks[0]
		}
	}
	// It is off, and it asks before each message.
	res, err := h.SaveWorkflow(ctx, &tuttiv1.SaveWorkflowRequest{Workflow: w})
	return res.GetWorkflow().GetId(), err
}
