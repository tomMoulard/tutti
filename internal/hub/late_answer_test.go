package hub_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestAssistantDoesNotAnswerAfterTheOwner(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	started, release := make(chan struct{}, 10), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if strings.Contains(string(data), "at six?") { // The model is slow.
			started <- struct{}{}
			<-release
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Yes, see you."}}]}`))
	}))
	defer server.Close()
	receive(t, e, alice("first"))
	person := personOf(t, e, "Alice")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "hi"}))(t)
	e.Eventually("hi", func() bool { return len(e.Sent()) == 1 })
	setLLM(t, e, server.URL, "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_ALONE})

	receive(t, e, alice("See you at six?"))
	select {
	case <-started:
	case <-time.After(15 * time.Second):
		t.Fatal("the assistant did not start")
	}
	// The owner answers while the model writes.
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", Body: "Yes, at six"}))(t)
	close(release)
	e.Eventually("the assistant stops", func() bool { return len(runs(t, e)) == 1 })
	e.Eventually("the answer of the owner leaves", func() bool { return len(e.Sent()) == 2 })
	time.Sleep(300 * time.Millisecond) // Time for a wrong second answer.
	run := runs(t, e)[0]
	if run.Status != v1.RunStatus_RUN_STATUS_SKIPPED {
		t.Errorf("run = %v", run) // The field of the chat shows a run that waits.
	}
	if got := e.Sent(); !slices.Equal(got, []string{"whatsapp:hi", "whatsapp:Yes, at six"}) || !strings.Contains(run.Steps[len(run.Steps)-1].Detail, "newer message") {
		t.Errorf("sent %v, run = %v", got, run)
	}
}
