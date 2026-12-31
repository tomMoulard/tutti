package hub_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// ask connects an agent, and calls one of its tools.
func ask(t *testing.T, e *Env, token, tool string, args map[string]any) (string, error) {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: e.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer(token)}, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = session.Close() }()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return "", err
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if res.IsError {
		return "", fmt.Errorf("%s: %s", tool, text)
	}
	return text, nil
}

func newAgent(t *testing.T, e *Env) (id, token string) {
	t.Helper()
	res := Must(e.AddAgent(t.Context(), &v1.AddAgentRequest{Name: "Claude"}))(t)
	changeSettings(t, e, func(s *v1.Settings) { s.Mcp = true })
	return res.Agent.Id, res.Token
}

func TestAgentNeedsTheSwitchAndItsToken(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	res := Must(e.AddAgent(ctx, &v1.AddAgentRequest{Name: "Claude"}))(t)
	refused := func(when, token string) {
		t.Helper()
		if _, err := ask(t, e, token, "list_chats", nil); err == nil {
			t.Errorf("%s: the agent works", when)
		}
	}
	refused("the MCP server is off", res.Token)
	permitDrafts(t, e)
	changeSettings(t, e, func(s *v1.Settings) { s.Mcp = true })
	receive(t, e, alice("hello"))
	Must(ask(t, e, res.Token, "list_chats", nil))(t)
	if a := Must(e.ListAgents(ctx, &v1.ListAgentsRequest{}))(t).Agents; len(a) != 1 || a[0].SeenAt == nil || a[0].Name != "Claude" {
		t.Errorf("agents = %v", a)
	}
	refused("the session of the user", e.Token)
	refused("no token", "")
	if got := status(t, &http.Client{Transport: bearer(res.Token)}, e.URL+"/export", ""); got != http.StatusUnauthorized {
		t.Errorf("the token of an agent opens the export: %d", got)
	}
	Must(e.RemoveAgent(ctx, &v1.RemoveAgentRequest{AgentId: res.Agent.Id}))(t)
	refused("the user removed it", res.Token)
}

func TestAgentReadsWhatTheAssistantReads(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	receive(t, e, alice("plum in a hidden chat"))
	receive(t, e, carol("plum in a space with a passkey"))
	e.Receive("sms", "+33600000009", "Ed", "plum for the agent")
	e.Receive("telegram", "@gina", "Gina", "plum where the assistant is off")
	_, token := newAgent(t, e)
	if _, err := ask(t, e, token, "list_chats", nil); err == nil {
		t.Error("the agent reads, and the assistant cannot")
	}
	permitDrafts(t, e)
	changeSettings(t, e, func(s *v1.Settings) {
		s.AssistantReadsHidden = true
		s.NetworkRules = map[string]*v1.NetworkRules{"telegram": {Assistant: v1.AssistantLevel_ASSISTANT_LEVEL_OFF}}
	})
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	hidden := personOf(t, e, "Alice")
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: hidden}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	saveSpace(ctx, t, e, &v1.Space{Name: "Work", AccountIds: accountsOn(t, e, "slack"), AskPasskey: true})
	Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t)

	var list struct{ Chats []struct{ ID, Title string } }
	if err := json.Unmarshal([]byte(Must(ask(t, e, token, "list_chats", nil))(t)), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Chats) != 1 || list.Chats[0].Title != "Ed" {
		t.Fatalf("chats = %v", list.Chats)
	}
	for tool, args := range map[string]map[string]any{
		"read_chat":       {"chat_id": list.Chats[0].ID},
		"search_messages": {"query": "plum"},
	} {
		if text := Must(ask(t, e, token, tool, args))(t); !strings.Contains(text, "plum for the agent") || strings.Contains(text, "hidden") || strings.Contains(text, "passkey") || strings.Contains(text, "off") {
			t.Errorf("%s = %s", tool, text)
		}
	}
	for _, tool := range []string{"read_chat", "propose_message"} {
		if _, err := ask(t, e, token, tool, map[string]any{"chat_id": hidden, "text": "x"}); err == nil {
			t.Errorf("%s works in a hidden chat", tool)
		}
	}
}

func TestAgentSendsNothingWithoutTheUser(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	ed := e.Receive("sms", "+33600000009", "Ed", "lunch?")
	receive(t, e, carol("hi"))
	team := groupOf(t, e, "Office", "U0CAROL")
	permitDrafts(t, e)
	_, token := newAgent(t, e)
	propose := func(chat, network, text string) error {
		_, err := ask(t, e, token, "propose_message", map[string]any{"chat_id": chat, "network": network, "text": text})
		return err
	}
	if err := propose(ed, "whatsapp", "x"); err == nil {
		t.Error("the agent used a network that the chat does not have")
	}
	if err := propose(ed, "sms", ""); err == nil {
		t.Error("the agent wrote an empty message")
	}
	if err := propose(ed, "", "Yes, at noon"); err != nil {
		t.Fatal(err)
	}
	if err := propose(team, "", "Hello team"); err != nil {
		t.Fatal(err)
	}
	runs := waiting(t, e)
	if len(runs) != 2 || runs[0].WorkflowName != "Claude" || runs[1].WorkflowName != "Claude" {
		t.Fatalf("waiting = %v", runs)
	}
	if sent := e.Sent(); len(sent) != 0 {
		t.Fatalf("a message left without the user: %v", sent)
	}
	for _, r := range runs {
		if r.TargetName == "Ed" {
			Must(e.ApproveRun(ctx, &v1.ApproveRunRequest{RunId: r.Id, Body: r.Body}))(t)
		} else {
			Must(e.DismissRun(ctx, &v1.DismissRunRequest{RunId: r.Id}))(t)
		}
	}
	e.Eventually("the message leaves", func() bool { return len(e.Sent()) == 1 })
	if sent := e.Sent(); sent[0] != "sms:Yes, at noon" {
		t.Errorf("sent = %v", sent)
	}
	for n := range 10 {
		if err := propose(ed, "sms", fmt.Sprint(n)); err != nil {
			t.Fatal(err)
		}
	}
	if err := propose(ed, "sms", "one more"); err == nil || !strings.Contains(err.Error(), "wait for the user") {
		t.Errorf("error = %v", err)
	}
}

func TestMaximumOfAgents(t *testing.T) {
	t.Parallel()
	e := Start(t)
	for range 20 {
		Must(e.AddAgent(t.Context(), &v1.AddAgentRequest{Name: "Agent"}))(t)
	}
	_, err := e.AddAgent(t.Context(), &v1.AddAgentRequest{Name: "one more"})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestAPIHasASwitch(t *testing.T) {
	t.Parallel()
	e := Start(t)
	changeSettings(t, e, func(s *v1.Settings) { s.NoApi = true })
	_, err := e.ListChats(t.Context(), &v1.ListChatsRequest{})
	wantCode(t, err, connect.CodePermissionDenied)
	if got := status(t, e.HTTP, e.URL+"/export", ""); got != http.StatusForbidden {
		t.Errorf("the export of a program = %d", got)
	}
	users := tuttiv1connect.NewUserServiceClient(e.HTTP, e.URL)
	_, err = users.ListUsers(t.Context(), &v1.ListUsersRequest{})
	wantCode(t, err, connect.CodePermissionDenied)
	_, err = users.ListDevices(t.Context(), &v1.ListDevicesRequest{})
	wantCode(t, err, connect.CodePermissionDenied)
	r := Must(http.NewRequestWithContext(t.Context(), http.MethodPost, e.URL+"/tutti.v1.TuttiService/ListChats", strings.NewReader("{}")))(t)
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: "tutti_" + r.URL.Port(), Value: e.Token})
	res := Must(http.DefaultClient.Do(r))(t)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("the page = %d", res.StatusCode)
	}
}

func TestLogHasNoPrivateText(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	log := slog.New(e.Logs).With("network", "sms").WithGroup("send")
	log.Warn("not sent", "error", `refused "a secret text" for +33 6 12 34 56 78`)
	log.Info("the last line")
	lines := Must(e.ListLogs(ctx, &v1.ListLogsRequest{}))(t).Lines
	if len(lines) != 2 || lines[0].Text != "the last line, network: sms" || lines[1].Text != "not sent, network: sms, error: refused … for …" || lines[1].Level != "WARN" {
		t.Errorf("lines = %v", lines)
	}
	for range 600 {
		log.Info("more")
	}
	if n := len(Must(e.ListLogs(ctx, &v1.ListLogsRequest{}))(t).Lines); n != 500 {
		t.Errorf("Tutti keeps %d lines", n)
	}
}
