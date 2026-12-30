package hub_test

import (
	"slices"
	"strings"
	"testing"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector/irc"
	"github.com/tomMoulard/tutti/internal/connector/irc/irctest"
	"github.com/tomMoulard/tutti/internal/connector/zulip"
	"github.com/tomMoulard/tutti/internal/connector/zulip/zuliptest"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func formLogin(network string, values map[string]string) *v1.ConnectAccountRequest {
	return &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Form{Form: &v1.FormLogin{Network: network, Values: values}}}
}

func startZulip(t *testing.T) (*zuliptest.Server, *v1.ConnectAccountRequest) {
	t.Helper()
	s := Must(zuliptest.Start("me@example.com", "key"))(t)
	t.Cleanup(s.Close)
	return s, formLogin("zulip", map[string]string{"server": s.URL, "email": "me@example.com", "key": "key"})
}

func startIRC(t *testing.T, o irctest.Options) (*irctest.Server, *v1.ConnectAccountRequest) {
	t.Helper()
	s := Must(irctest.Start(o))(t)
	t.Cleanup(s.Close)
	return s, formLogin("irc", map[string]string{"server": s.Addr, "nick": "sam", "channels": "#tutti"})
}

// zulipAndIRC starts a server of each network, and returns their logins.
func zulipAndIRC(t *testing.T) (zulipLogin, ircLogin *v1.ConnectAccountRequest) {
	t.Helper()
	_, zulipLogin = startZulip(t)
	_, ircLogin = startIRC(t, irctest.Options{})
	return zulipLogin, ircLogin
}

// messagesIn waits for the team with this name, and returns its messages.
func messagesIn(t *testing.T, e *Env, name string, n int) (id string, out []*v1.Message) {
	t.Helper()
	e.Eventually(name+" has its messages", func() bool {
		for _, c := range Must(e.ListChats(t.Context(), &v1.ListChatsRequest{}))(t).Chats {
			if c.Title == name {
				id = c.GetTeamId()
			}
		}
		if id == "" {
			return false
		}
		out = Must(e.GetTeamChat(t.Context(), &v1.GetTeamChatRequest{TeamId: id}))(t).Messages
		return len(out) == n
	})
	return id, out
}

func TestZulipTopicsAreThreads(t *testing.T) {
	t.Parallel()
	s, login := startZulip(t)
	s.SayIn(zuliptest.Bob, "release", "Who writes the notes?")
	s.SayIn(zuliptest.Alice, "release", "I do.")
	s.SayIn(zuliptest.Alice, "", "Good morning")
	s.Say(zuliptest.Alice, "Hello")
	e, ctx := StartReal(t, zulip.Driver{}), t.Context()
	Must(e.ConnectAccount(ctx, login))(t)

	// The chat has the first message of a topic. The other ones are in its thread.
	team, all := messagesIn(t, e, "#general", 2)
	root := all[0]
	if root.Body != "Who writes the notes?" || root.Subject != "release" || all[1].Body != "Good morning" {
		t.Fatalf("messages = %v", all)
	}
	thread := func(want ...string) func() bool {
		return func() bool {
			var got []string
			for _, m := range Must(e.GetThread(ctx, &v1.GetThreadRequest{MessageId: root.Id}))(t).Messages {
				got = append(got, m.Body)
			}
			return slices.Equal(got, want)
		}
	}
	e.Eventually("the topic is a thread", thread("Who writes the notes?", "I do."))
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{ClientId: "a", TeamId: team, Body: "Thank you", ReplyTo: root.Id}))(t)
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{ClientId: "b", TeamId: team, Body: "Hi all"}))(t)
	e.Eventually("the messages leave", func() bool { return len(s.Topics()) == 6 })
	if topics := s.Topics(); topics["Thank you"] != "release" || topics["Hi all"] != "" {
		t.Errorf("topics = %v", topics)
	}
	// The echo of a message is not a second message, and the topic continues.
	s.SayIn(zuliptest.Bob, "release", "Good")
	e.Eventually("the topic continues", thread("Who writes the notes?", "I do.", "Thank you", "Good"))
	messagesIn(t, e, "#general", 3)
}

func TestIRC(t *testing.T) {
	t.Parallel()
	s, login := startIRC(t, irctest.Options{Modern: true, History: true})
	e, ctx := StartReal(t, irc.Driver{}), t.Context()
	Must(e.ConnectAccount(ctx, login))(t)
	// The user can write in a channel where nobody writes.
	team, _ := messagesIn(t, e, "#tutti", 1)
	sender := func() string {
		chats := Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats
		return chats[slices.IndexFunc(chats, func(c *v1.Chat) bool { return c.GetTeamId() == team })].LastSender
	}
	if who := sender(); who != "Tutti" {
		t.Errorf("the text of Tutti is from %q", who)
	}
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{ClientId: "a", TeamId: team, Body: "one\ntwo"}))(t)
	if who := sender(); who != "You" {
		t.Errorf("the message of the user is from %q", who)
	}
	e.Eventually("the message leaves", func() bool {
		return slices.Contains(s.Received(), "PRIVMSG #tutti :two")
	})
	s.Say("alice", "#tutti", "sam: hello")
	_, all := messagesIn(t, e, "#tutti", 3)
	if m := all[2]; m.Body != "sam: hello" || m.SenderName != "alice" {
		t.Errorf("message = %v", m)
	}
	// After a new start, the history of the server adds nothing again.
	e.Restart()
	s.Say("alice", "sam", "a private word")
	e.Eventually("the direct message is there", func() bool {
		return slices.ContainsFunc(Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats, func(c *v1.Chat) bool { return c.LastBody == "a private word" })
	})
	s.Say("bob", "#tutti", "last")
	_, all = messagesIn(t, e, "#tutti", 4)
	var texts []string
	for _, m := range all {
		texts = append(texts, m.Body)
	}
	if got := strings.Join(texts, "|"); got != "[You joined this channel]|one\ntwo|sam: hello|last" {
		t.Errorf("messages = %q", got)
	}
	if !all[0].Notice || all[2].Notice {
		t.Errorf("the text of Tutti is a notice: %v, a message is one: %v", all[0].Notice, all[2].Notice)
	}
}

// The channels change with a new login. Tutti itself has the nickname, so it
// leaves the server first.
func TestIRCNewChannels(t *testing.T) {
	t.Parallel()
	s, login := startIRC(t, irctest.Options{Modern: true, History: true})
	e, ctx := StartReal(t, irc.Driver{}), t.Context()
	Must(e.ConnectAccount(ctx, login))(t)
	team, _ := messagesIn(t, e, "#tutti", 1)
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{ClientId: "a", TeamId: team, Body: "one\ntwo"}))(t)
	e.Eventually("the message leaves", func() bool { return slices.Contains(s.Received(), "PRIVMSG #tutti :two") })
	s.Say("alice", "#tutti", "hello")
	messagesIn(t, e, "#tutti", 3)

	values := login.GetForm().Values
	values["nick"], values["channels"] = "Sam", "#tutti, #help"
	Must(e.ConnectAccount(ctx, login))(t)
	messagesIn(t, e, "#help", 1)
	s.Say("bob", "#tutti", "after")
	// The history gives the second line of the long message again, and Tutti
	// still knows it.
	if _, all := messagesIn(t, e, "#tutti", 4); all[2].Body != "hello" || !all[2].Unread {
		t.Errorf("messages = %v", all)
	}
	accounts := func() (out []*v1.Account) {
		for _, a := range Must(e.ListAccounts(ctx, &v1.ListAccountsRequest{}))(t).Accounts {
			if a.Network == "irc" {
				out = append(out, a)
			}
		}
		return out
	}
	if all := accounts(); len(all) != 1 || all[0].Address != "sam on 127.0.0.1" {
		t.Errorf("accounts = %v", all)
	}
	if slices.Contains(s.Received(), "NICK Sam_") {
		t.Error("the nickname was in use")
	}

	// After a login that fails, the account works as before.
	s.Take("sam")
	if _, err := e.ConnectAccount(ctx, login); err == nil || !strings.Contains(err.Error(), "a person uses this nickname") {
		t.Fatalf("a used nickname = %v", err)
	}
	s.Take("")
	e.Eventually("the account is connected again", func() bool { return accounts()[0].State == v1.AccountState_ACCOUNT_STATE_CONNECTED })
	e.Eventually("the message arrives", func() bool {
		s.Say("bob", "#help", "still here")
		return slices.ContainsFunc(Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats, func(c *v1.Chat) bool { return c.LastBody == "still here" })
	})
}

// A text of Tutti in a channel does not make the other messages read, also when
// the option to delete old messages removed the first one.
func TestIRCNoticeReadsNothing(t *testing.T) {
	t.Parallel()
	s, login := startIRC(t, irctest.Options{Modern: true})
	e, ctx := StartReal(t, irc.Driver{}), t.Context()
	Must(e.ConnectAccount(ctx, login))(t)
	messagesIn(t, e, "#tutti", 1)
	s.Say("alice", "#tutti", "unread")
	messagesIn(t, e, "#tutti", 2)
	if _, err := e.Pool.Exec(ctx, "DELETE FROM message WHERE body = '[You joined this channel]'"); err != nil {
		t.Fatal(err)
	}
	s.Refuse("#tutti", ":x 473 sam #tutti :Cannot join channel (+i)")
	s.Drop()
	_, all := messagesIn(t, e, "#tutti", 2)
	if all[0].Body != "unread" || !all[0].Unread || !strings.Contains(all[1].Body, "Cannot join channel (+i)") {
		t.Errorf("messages = %v", all)
	}
	s.Refuse("#tutti", "")
	s.Drop()
	s.Say("alice", "sam", "private")
	e.Eventually("the account is back", func() bool {
		s.Say("alice", "#tutti", "back")
		return slices.ContainsFunc(Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats, func(c *v1.Chat) bool { return c.LastBody == "back" })
	})
	for _, c := range Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats {
		if c.GetTeamId() == "" {
			continue
		}
		for _, m := range Must(e.GetTeamChat(ctx, &v1.GetTeamChatRequest{TeamId: c.GetTeamId()}))(t).Messages {
			if m.Body == "[You joined this channel]" {
				t.Error("the first message of the channel came again")
			}
		}
	}
}
