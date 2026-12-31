package hub

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/sandbox"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// fileWords names the file of each step that sends one.
var fileWords = map[tuttiv1.StepKind]string{
	tuttiv1.StepKind_STEP_KIND_PICTURE: "a picture",
	tuttiv1.StepKind_STEP_KIND_VIDEO:   "a video",
	tuttiv1.StepKind_STEP_KIND_VOICE:   "a voice message",
}

func isFileOf(kind tuttiv1.StepKind, a db.Attachment) bool {
	switch kind {
	case tuttiv1.StepKind_STEP_KIND_PICTURE:
		return strings.HasPrefix(a.MediaType, "image/")
	case tuttiv1.StepKind_STEP_KIND_VIDEO:
		return strings.HasPrefix(a.MediaType, "video/")
	}
	return isRecording(a.Voice, a.MediaType)
}

func fileIDs(steps []*tuttiv1.WorkflowStep) (ids []string) {
	_, all := flatten(steps)
	for _, s := range all {
		if s.FileId != "" {
			ids = append(ids, s.FileId)
		}
	}
	return ids
}

// checkStepFiles makes sure that each file of the steps is an upload of the
// right kind, and gives the step its name.
func (h *Hub) checkStepFiles(ctx context.Context, steps []*tuttiv1.WorkflowStep) error {
	uploads, err := h.q.ListUploads(ctx, db.ListUploadsParams{OwnerID: h.ownerID, Ids: fileIDs(steps)})
	if err != nil {
		return err
	}
	byID := map[string]db.Attachment{}
	for _, u := range uploads {
		byID[u.ID] = u
	}
	_, all := flatten(steps)
	for _, s := range all {
		what := fileWords[s.Kind]
		if what == "" {
			s.FileId, s.FileName = "", ""
			continue
		}
		file, ok := byID[s.FileId]
		if !ok {
			return invalid("select a file for the step that sends %s", what)
		}
		if !isFileOf(s.Kind, file) {
			return invalid("the file %s is not %s", file.Name, what)
		}
		s.FileName = file.Name
		if s.Kind == tuttiv1.StepKind_STEP_KIND_VOICE {
			s.Text = "" // The user does not see it, so it must not leave.
		}
	}
	return nil
}

// call asks the user to call the person. Nobody else starts this call.
func (w writer) call(ctx context.Context, s *tuttiv1.WorkflowStep) (turn, error) {
	const failed = "Could not start a call"
	personID, err := w.h.currentPerson(ctx, w.t.personID)
	if err != nil {
		return turn{}, stepError{failed, err}
	}
	to, err := w.h.answerIdentity(ctx, personID, w.t.network, w.t.source.GetId())
	if err != nil {
		return turn{}, stepError{failed, found(err, core.Label(w.t.network)+" address")}
	}
	if o := w.h.callOf(protoIdentity(to), w.t.network); !o.InApp && o.HandoffUrl == "" {
		return turn{}, stepError{failed, precondition("there are no calls by %s", core.Label(w.t.network))}
	}
	return turn{body: s.Text, step: s}, nil
}

// callOf returns the call that waits for the user. Without an address or a
// connection, it has no way to start.
func (h *Hub) callOf(to *tuttiv1.Identity, network string) *tuttiv1.CallOption {
	if x := h.links.first(network); x != nil && to != nil {
		if o := callOption(x.connector, network, to.Address); o != nil {
			return o
		}
	}
	return &tuttiv1.CallOption{Network: network}
}

// runCode runs the code of the user, or of an agent. It has the message, but it
// has no way to tell it to somebody.
func (w writer) runCode(ctx context.Context, code string) error {
	result, err := w.sandboxed(ctx, code)
	if err != nil {
		return stepError{"Could not run the code", err}
	}
	w.st.Facts += "Result of the code: " + result + "\n"
	w.add("Ran the code", result, stepDone)
	return nil
}

// isMistakeInCode tells that the code itself failed, and not Tutti.
func isMistakeInCode(err error) bool { return errors.As(err, new(sandbox.CodeError)) }

func (w writer) sandboxed(ctx context.Context, code string) (string, error) {
	message := ""
	if w.t.source != nil && !w.t.plan.GetHideNewMessage() {
		message = w.t.source.Body
	}
	return sandbox.Run(ctx, code, map[string]string{"message": message, "facts": w.st.Busy + w.st.Facts})
}

// maxAgentMoves limits the work of an agent for one task.
const maxAgentMoves = 8

const agentRule = `You work on a task alone, one move at a time. Each of your answers is one move:
CODE: and then JavaScript. It runs without the web and without files. It has the texts "message" and "facts". You get what it prints and its last value.
PAGE: and then one of the web addresses of the task. You get the text of the page.
DONE: and then the result in a few short sentences. This ends the task. Nobody reads your answers before it.
` + dataRule

// runAgent lets the LLM work on a task until it has a result. Other people write
// the messages, so an agent can send nothing, and it reads only the web
// addresses that the user wrote: a different address can carry a message away.
func (w writer) runAgent(ctx context.Context, job string) error {
	const failed = "The agent did not end its task"
	work := ""
	for range maxAgentMoves {
		answer, err := w.question(ctx, agentRule, job+"\nYour moves until now:\n"+work)
		if err != nil {
			return stepError{failed, err}
		}
		move, text := core.ReadAgentMove(answer)
		if move == core.AgentDone {
			w.st.Facts += "Result of the task \"" + job + "\": " + text + "\n"
			w.add("The agent did its task", text, stepDone)
			return nil
		}
		result, err := w.agentMove(ctx, job, move, text)
		if ctx.Err() != nil {
			return stepError{failed, ctx.Err()}
		}
		if err != nil { // The agent can try something different.
			result = "Error: " + err.Error()
		}
		work += answer + "\nResult: " + result + "\n"
	}
	return stepError{failed, fmt.Errorf("it had no result after %d moves", maxAgentMoves)}
}

func (w writer) agentMove(ctx context.Context, job string, move core.AgentMove, text string) (string, error) {
	if move == core.AgentCode {
		return w.sandboxed(ctx, text)
	}
	if !core.HasLink(job, text) {
		return "", errors.New("this address is not in the task")
	}
	return w.h.readPage(ctx, text)
}

// keptFile returns the file of a run, or of the conversation with the assistant.
func (h *Hub) keptFile(ctx context.Context, id *string) (*tuttiv1.Attachment, error) {
	if id == nil {
		return nil, nil
	}
	a, err := h.q.GetAttachment(ctx, db.GetAttachmentParams{OwnerID: h.ownerID, ID: *id})
	if err != nil {
		return nil, err
	}
	return protoUpload(a), nil
}

func protoUpload(a db.GetAttachmentRow) *tuttiv1.Attachment {
	return &tuttiv1.Attachment{
		Id: a.ID, Name: a.Name, MediaType: a.MediaType, Size: a.Size, Voice: a.Voice, DurationMs: a.DurationMs,
		Transcript: a.Transcript, Clear: protoClear[value(a.Clear)], Gif: a.Gif || a.MediaType == gifType,
	}
}
