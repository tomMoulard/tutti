package hub_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/secret"
)

// A hub that starts without its data must stop, and must not work with half
// of it.
func TestStartTellsADatabaseProblem(t *testing.T) {
	t.Parallel()
	e, ctx := StartReal(t), t.Context()
	_, login := mailServer(t)
	Must(e.ConnectAccount(ctx, login))(t)
	waitForState(t, e, v1.AccountState_ACCOUNT_STATE_CONNECTED)
	box, err := secret.NewBox(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	t.Run("a real hub", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			return func(ctx context.Context) error {
				_, err := hub.New(ctx, hub.Config{Pool: e.Pool, OwnerID: hub.FirstUser, Secrets: box})
				return err
			}
		})
	})
	t.Run("DisconnectAccount", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error {
			return run1(e.DisconnectAccount, &v1.DisconnectAccountRequest{Network: "email"})
		})
	})
	t.Run("ConnectAccount", func(t *testing.T) {
		EachFault(t, func() func(context.Context) error { return run1(e.Hub.ConnectAccount, login) })
	})
	t.Run("a simulated hub", func(t *testing.T) {
		networks, _ := fake.Defaults(time.Millisecond)
		connectors := make([]connector.Connector, len(networks))
		for i, n := range networks {
			connectors[i] = n
		}
		EachFault(t, func() func(context.Context) error {
			return func(ctx context.Context) error {
				h, err := hub.New(ctx, hub.Config{Pool: e.Pool, Connectors: connectors, OwnerID: hub.FirstUser, Secrets: box})
				if err != nil {
					return err
				}
				if err := hub.Seed(ctx, h, networks); err != nil {
					// The next try starts with an empty database.
					if _, err := e.Pool.Exec(t.Context(), "DELETE FROM message; DELETE FROM conversation; DELETE FROM team; DELETE FROM topic; DELETE FROM identity; DELETE FROM person"); err != nil {
						t.Fatal(err)
					}
					return err
				}
				return nil
			}
		}, "GetSettings", "ListChatFlags", "GetMessageTarget", "ListTriggers")
	})
	t.Run("the start of the work", func(t *testing.T) {
		for at := 1; at < 3; at++ {
			h, err := hub.New(ctx, hub.Config{Pool: e.Pool, OwnerID: hub.FirstUser, Secrets: box})
			if err != nil {
				t.Fatal(err)
			}
			if err := h.Run(WithFault(ctx, at)); err == nil {
				t.Errorf("the hub works without query %d", at)
			}
		}
	})
}

func TestCalendarWithProblems(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	text := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:x\r\nBEGIN:VEVENT\r\nUID:1\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:never\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(text)) }))
	t.Cleanup(s.Close)
	c := Must(e.AddCalendar(ctx, &v1.AddCalendarRequest{Name: "Work", Url: s.URL}))(t).Calendar
	if !strings.Contains(c.Error, "cannot read 1 events") {
		t.Errorf("calendar = %v", c)
	}
	setLLM(t, e, e.URL+"/fake/llm/v1", "sk-test")
	changeSettings(t, e, func(s *v1.Settings) {
		s.Assistant = &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT, ReadCalendar: true}
	})
	sam := e.Receive("sms", "+33600000001", "Sam", "Are you free at 3?")
	draft := &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_PersonId{PersonId: sam}, Network: "sms"}
	// "Free" is possibly false, so there is no answer.
	_, err := e.DraftReply(ctx, draft)
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestMergeProblems(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	a, b, c := e.Receive("telegram", "@a", "A", "a"), e.Receive("telegram", "@b", "B", "b"), e.Receive("telegram", "@c", "C", "c")
	first := Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: a, MergePersonId: b}))(t).MergeId
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: c, MergePersonId: a}))(t)
	_, err := e.UndoMerge(ctx, &v1.UndoMergeRequest{MergeId: first})
	wantCode(t, err, connect.CodeFailedPrecondition)

	// Two networks give the same email address.
	for _, n := range []string{"slack", "teams"} {
		p := &connector.Contact{Address: "at-" + n, Name: "Name in " + n, Email: "dana@example.com"}
		if err := e.Hub.Ingest(ctx, n, connector.MessageReceived{
			Conversation: connector.Conversation{ID: "direct:" + p.Address, Peer: p}, Sender: p, ExternalID: n, Body: "hi", At: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
	}
	found := false
	for _, s := range Must(e.ListMergeSuggestions(ctx, &v1.ListMergeSuggestionsRequest{}))(t).Suggestions {
		found = found || s.Reason == "same email address: dana@example.com"
	}
	if !found {
		t.Error("the same email address gives no suggestion")
	}
}
