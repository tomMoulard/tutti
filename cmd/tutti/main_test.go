package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/hubtest"
)

type object = map[string]any

// cli runs one command against the test hub and decodes its JSON.
func cli(t *testing.T, e *hubtest.Env, args ...string) object {
	t.Helper()
	var out bytes.Buffer
	if err := run(args, &out, func(name string) string {
		return map[string]string{"TUTTI_URL": e.URL, "TUTTI_TOKEN": e.Token}[name]
	}); err != nil {
		t.Fatalf("tutti %s: %v", strings.Join(args, " "), err)
	}
	var v object
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func list(o object, key string) []object {
	var out []object
	for _, v := range o[key].([]any) {
		out = append(out, v.(object))
	}
	return out
}

// TestPlanScenario does the steps 3 to 7 of the plan with the command only.
func TestPlanScenario(t *testing.T) {
	t.Parallel()
	e := hubtest.Start(t)
	sent := func() (out []string) {
		for _, m := range list(cli(t, e, "ListSent"), "messages") {
			out = append(out, m["network"].(string)+":"+m["body"].(string))
		}
		return out
	}

	// Step 3: one friend, SMS for personal matters and WhatsApp for work.
	sam := e.Receive("sms", "+33600000001", "Sam", "beer?")
	e.Receive("whatsapp", "+33600000001", "Sam", "contract?")
	s := list(cli(t, e, "ListMergeSuggestions"), "suggestions")[0]
	cli(t, e, "MergePersons", "keepPersonId="+s["keep"].(object)["id"].(string), "mergePersonId="+s["merge"].(object)["id"].(string))
	c := cli(t, e, "GetPersonChat", "personId="+sam, "networks=whatsapp")
	if m := list(c, "messages"); len(m) != 1 || m[0]["body"] != "contract?" || c["defaultNetwork"] != "whatsapp" {
		t.Errorf("filtered chat = %v", c)
	}

	// Step 4: a failure stays on WhatsApp.
	cli(t, e, "SetBehavior", "network=whatsapp", "sendError=offline")
	cli(t, e, "SendMessage", "personId="+sam, "network=whatsapp", "body=signed")
	e.Eventually("failure", func() bool {
		m := list(cli(t, e, "GetPersonChat", "personId="+sam), "messages")
		return list(m[2], "deliveries")[0]["error"] == "offline"
	})
	if len(sent()) != 0 {
		t.Errorf("sent %v", sent())
	}
	cli(t, e, "SetBehavior", "network=whatsapp")

	// Step 5: a relay team.
	alice := e.Receive("whatsapp", "+33600000002", "Alice", "a")
	bob := e.Receive("sms", "+33600000003", "Bob", "b")
	carol := e.Receive("slack", "U0CAROL", "Carol", "c")
	members := func(ids ...string) string {
		var out []object
		for _, id := range ids {
			out = append(out, object{"personId": id})
		}
		raw, _ := json.Marshal(out)
		return "members=" + string(raw)
	}
	team := cli(t, e, "CreateTeam", "name=Trip", members(alice, bob, carol), "acceptRelay=true")["team"].(object)
	if team["mode"] != "TEAM_MODE_RELAY" {
		t.Errorf("team = %v", team)
	}
	e.Eventually("notices", func() bool { return len(sent()) == 3 })
	group := ""
	for _, m := range list(cli(t, e, "ListSent"), "messages") {
		if m["network"] == "whatsapp" {
			group = m["conversationId"].(string)
		}
	}
	cli(t, e, "Receive", "network=whatsapp", "fromAddress=+33600000002", "groupId="+group, "body=at 8?")
	e.Eventually("relay", func() bool { return len(sent()) == 5 })
	if got := strings.Join(sent()[3:], "|"); strings.Count(got, "Alice: at 8?") != 2 || strings.Contains(got, "whatsapp") {
		t.Errorf("relay = %s", got)
	}

	// Step 6: a native group.
	native := cli(t, e, "CreateTeam", "name=Duo", members(sam, alice))["team"].(object)
	if native["mode"] != "TEAM_MODE_NATIVE" {
		t.Errorf("team = %v", native)
	}

	// Step 7: a call.
	call := cli(t, e, "StartCall", "personId="+sam, "network=sms")["call"].(object)
	state := func() any { return cli(t, e, "GetCall", "callId="+call["id"].(string))["call"].(object)["state"] }
	if call["state"] != "CALL_STATE_RINGING" && call["state"] != "CALL_STATE_CONNECTED" {
		t.Errorf("call = %v", call)
	}
	e.Eventually("answer", func() bool { return state() == "CALL_STATE_CONNECTED" })
	cli(t, e, "EndCall", "callId="+call["id"].(string))
	if state() != "CALL_STATE_ENDED" {
		t.Errorf("state = %v", state())
	}
}

func TestErrors(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]string{
		"Nope":                       "unknown method",
		"SendMessage body":           "not field=value",
		"SendMessage color=red":      "no field",
		"GetPersonChat limit=many":   "invalid value",
		"Subscribe":                  "stream",
		"CreateTeam members=[broken": "not valid JSON",
	} {
		err := run(strings.Fields(args), &bytes.Buffer{}, func(string) string { return "" })
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("tutti %s: %v, want %q", args, err, want)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"help"}, &out, nil); err != nil || !strings.Contains(out.String(), "SendMessage personId network body topicId clientId sendAt") {
		t.Errorf("help = %s", out.String())
	}
}

func TestAnswersOfTheHub(t *testing.T) {
	t.Parallel()
	answer, status := "", http.StatusOK
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Tutti-Unlock") != "token" {
			t.Error("the token is missing")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer s.Close()
	at := func(url string) error {
		return run([]string{"ListChats"}, &bytes.Buffer{}, func(name string) string {
			return map[string]string{"TUTTI_URL": url, "TUTTI_UNLOCK": "token"}[name]
		})
	}
	for _, x := range []struct {
		status       int
		answer, want string
	}{
		{http.StatusOK, "{}", ""},
		{http.StatusOK, "[", "syntax error"},
		{http.StatusBadRequest, `{"code": "invalid_argument", "message": "no"}`, "invalid_argument: no"},
		{http.StatusBadGateway, "sorry", "502 Bad Gateway: sorry"},
	} {
		status, answer = x.status, x.answer
		if err := at(s.URL); (x.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), x.want)) {
			t.Errorf("%d %s: %v", x.status, x.answer, err)
		}
	}
	if err := at("http://127.0.0.1:1"); err == nil || !strings.Contains(err.Error(), "does not answer") {
		t.Errorf("no hub = %v", err)
	}
	if err := at("http://a b"); err == nil {
		t.Error("a wrong address works")
	}
}

func TestShortNames(t *testing.T) {
	t.Parallel()
	e := hubtest.Start(t)
	sam := e.Receive("sms", "+33600000001", "Sam", "the invoice")
	cli(t, e, "send", "personId="+sam, "network=sms", "2+2=4, see you")
	e.Eventually("the message leaves", func() bool {
		sent := e.Sent()
		return len(sent) == 1 && sent[0] == "sms:2+2=4, see you"
	})
	if m := list(cli(t, e, "search", "invoice"), "messages"); len(m) != 1 {
		t.Errorf("found %v", m)
	}
}

// The switch of the command and the one of the API are separate.
func TestCommandHasItsOwnSwitch(t *testing.T) {
	t.Parallel()
	e := hubtest.Start(t)
	ctx := t.Context()
	s := hubtest.Must(e.GetSettings(ctx, &tuttiv1.GetSettingsRequest{}))(t).Settings
	s.NoCommandLine = true
	hubtest.Must(e.UpdateSettings(ctx, &tuttiv1.UpdateSettingsRequest{Settings: s}))(t)
	err := run([]string{"ListChats"}, io.Discard, func(name string) string {
		return map[string]string{"TUTTI_URL": e.URL, "TUTTI_TOKEN": e.Token}[name]
	})
	if err == nil || !strings.Contains(err.Error(), "the command line is off") {
		t.Errorf("error = %v", err)
	}
	s.NoCommandLine, s.NoApi = false, true
	hubtest.Must(e.UpdateSettings(ctx, &tuttiv1.UpdateSettingsRequest{Settings: s}))(t)
	cli(t, e, "ListChats")
	if _, err := e.ListChats(ctx, &tuttiv1.ListChatsRequest{}); err == nil {
		t.Error("the API works while it is off")
	}
}
