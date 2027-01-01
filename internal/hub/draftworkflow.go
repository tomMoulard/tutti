package hub

import (
	"context"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/llm"
)

const draftPrompt = `You help %s to build one workflow inside Tutti, the message app. You see the names of the chats, and no message. Be short. Answer in the language of the user. %s

If you do not know who the workflow is for or what it does, ask one short question. If not, write one or two sentences, and then this block with the complete workflow, also after a small change:
` + workflowBlock + `
Only the user changes, with the button "Edit steps", what the workflow reads, the networks where one person starts it, and if it asks before it sends.`

// maxTalk is the number of texts that the LLM reads.
const maxTalk = 20

// DraftWorkflow implements the API.
func (h *Hub) DraftWorkflow(ctx context.Context, r *tuttiv1.DraftWorkflowRequest) (*tuttiv1.DraftWorkflowResponse, error) {
	if len(r.Talk) == 0 || !r.Talk[len(r.Talk)-1].FromMe {
		return nil, invalid("write what the workflow does")
	}
	for _, m := range r.Talk {
		if err := checkBody(m.Body); err != nil {
			return nil, err
		}
	}
	if err := h.guard(ctx, r.Workflow.GetPersonId(), r.Workflow.GetTeamId()); err != nil {
		return nil, err
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	if assistantStopped(s) {
		return nil, errAssistantStopped
	}
	settings, err := h.llmSettings(ctx, r.ModelId)
	if err != nil {
		return nil, err
	}
	hidden, err := h.hiddenFromAssistant(ctx, s)
	if err != nil {
		return nil, err
	}
	chats, err := h.readableChats(ctx, s, hidden, nil, nil)
	if err != nil {
		return nil, err
	}
	if len(chats) == 0 {
		return nil, errNoReadable
	}
	user := "The time is " + time.Now().In(location(s)).Format("Monday 2006-01-02 15:04") + ".\n" +
		chatNames(chats) + draftText(r.Workflow, chats) + talkText(r.Talk[max(0, len(r.Talk)-maxTalk):])
	answer, err := llm.Complete(ctx, settings, fmt.Sprintf(draftPrompt, h.name(), dataRule, h.name()), user)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	text, block, ok := splitBlock(strings.TrimSpace(answer), workflowStart)
	if !ok {
		return &tuttiv1.DraftWorkflowResponse{Answer: text}, nil
	}
	notMade := func(problem error) *tuttiv1.DraftWorkflowResponse {
		return &tuttiv1.DraftWorkflowResponse{Answer: strings.TrimSpace(text + "\n\nI could not make this workflow: " + connectMessage(problem))}
	}
	w, err := readProposal(s, chatsByName(chats), block)
	if err != nil {
		return notMade(err), nil
	}
	keepChoices(w, r.Workflow)
	_, err = h.checkWorkflow(ctx, w)
	if err != nil && connect.CodeOf(err) != connect.CodeUnknown {
		return notMade(err), nil // The LLM made a mistake, and not Tutti.
	}
	return &tuttiv1.DraftWorkflowResponse{Answer: text, Workflow: w}, err
}

func chatNames(chats []readable) string {
	var b strings.Builder
	b.WriteString("The list of chats:\n")
	for _, c := range chats {
		fmt.Fprintf(&b, "%s (networks: %s)\n", c.Title, strings.Join(c.networks, ", "))
	}
	return b.String()
}

// draftText gives the LLM the workflow that it changes, with the name of its
// chat in place of the ID.
func draftText(w *tuttiv1.Workflow, chats []readable) string {
	if w == nil {
		return ""
	}
	name := "a kind of person, or many chats"
	if hasChat(w) {
		name = "a chat that you cannot see. Keep it with an empty \"person\""
	}
	for _, c := range chats {
		if hasChat(w) && c.GetPersonId() == w.GetPersonId() && c.GetTeamId() == w.GetTeamId() {
			name = c.Title
		}
	}
	known := proto.CloneOf(w)
	known.Target, known.Id, known.RecentRuns, known.NextRunAt = nil, "", nil, nil
	return "\nThe workflow until now is for " + name + ":\n" + protojson.Format(known) + "\n"
}

func talkText(talk []*tuttiv1.AssistantMessage) string {
	var b strings.Builder
	b.WriteString("\nYour conversation with the user until now:\n")
	for _, m := range talk {
		who := "You"
		if m.FromMe {
			who = "User"
		}
		b.WriteString(who + ": " + m.Body + "\n")
	}
	return b.String()
}

// keepChoices keeps what only the user decides: the LLM never permits a workflow
// to read more or less, or to send without a question.
func keepChoices(w, old *tuttiv1.Workflow) {
	if old == nil {
		return
	}
	w.Id, w.AutoSend, w.Enabled, w.TimeZone = old.Id, old.AutoSend, old.Enabled, old.TimeZone
	was := old.GetPlan()
	w.Plan.ModelId, w.Plan.OnFailure = was.GetModelId(), was.GetOnFailure()
	w.Plan.OnlyNewMessage, w.Plan.HideNewMessage, w.Plan.ReadCalendar = was.GetOnlyNewMessage(), was.GetHideNewMessage(), was.GetReadCalendar()
	if !hasChat(w) && w.Plan.Sender == "" && hasChat(old) {
		w.Target, w.Network = old.Target, old.Network
	}
	if person := w.GetPersonId(); person != "" && person == old.GetPersonId() && byMessage(w.Plan) && len(was.GetNetworks()) > 0 {
		w.Network, w.Plan.Networks = old.Network, was.GetNetworks()
	}
	w.Plan.ReadOtherChats = was.GetReadOtherChats() && w.GetTeamId() == ""
}
