package hub_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func TestSlowSendIsPossiblySent(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	if d := hub.SendTimeout(); d < 10*time.Minute {
		t.Errorf("a delivery has %s, which is too short for large files", d)
	}
	receive(t, e, alice("first"))
	// The queue does not see this message, so only this test sends it.
	m := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: personOf(t, e, "Alice"), Network: "whatsapp", Body: "a large video", SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t).MessageId
	if _, err := e.Pool.Exec(ctx, "UPDATE message SET scheduled_at = NULL WHERE id = $1", m); err != nil {
		t.Fatal(err)
	}
	var delivery, status, problem string
	if err := e.Pool.QueryRow(ctx, "SELECT id FROM delivery WHERE message_id = $1", m).Scan(&delivery); err != nil {
		t.Fatal(err)
	}
	e.Nets["whatsapp"].SetBehavior("", time.Minute)
	short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if err := e.Hub.WorkSend(short, delivery, 1); err != nil {
		t.Fatal(err)
	}
	if err := e.Pool.QueryRow(ctx, "SELECT status, error FROM delivery WHERE id = $1", delivery).Scan(&status, &problem); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || !strings.Contains(problem, "The message is possibly sent.") {
		t.Errorf("the delivery is %s: %q", status, problem)
	}
}
