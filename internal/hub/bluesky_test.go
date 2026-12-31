package hub_test

import (
	"slices"
	"strings"
	"testing"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector/bluesky"
	"github.com/tomMoulard/tutti/internal/connector/bluesky/blueskytest"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

func startBluesky(t *testing.T) (*blueskytest.Server, *v1.ConnectAccountRequest) {
	t.Helper()
	s := Must(blueskytest.Start())(t)
	t.Cleanup(s.Close)
	return s, formLogin("bluesky", map[string]string{"server": s.URL, "handle": blueskytest.Handle, "password": blueskytest.Password})
}

func TestBluesky(t *testing.T) {
	t.Parallel()
	s, login := startBluesky(t)
	alice := s.Direct(blueskytest.Alice)
	s.Say(alice, blueskytest.Alice, "Hello", nil)
	s.Say(s.Group("Climbing", blueskytest.Alice, blueskytest.Bob), blueskytest.Bob, "Who has a rope?", nil)
	e, ctx := StartReal(t, bluesky.Driver{}), t.Context()
	Must(e.ConnectAccount(ctx, login))(t)
	messagesIn(t, e, "Climbing", 1)
	var person string
	e.Eventually("the direct message is there", func() bool {
		for _, c := range Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats {
			if c.LastBody == "Hello" {
				person = c.GetPersonId()
			}
		}
		return person != ""
	})

	// The new session of an old token is stored, so it works after a new start.
	s.Expire()
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{ClientId: "a", PersonId: person, Network: "bluesky", Body: "Hi Alice"}))(t)
	bodies := func() (out []string) {
		for _, m := range Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person}))(t).Messages {
			out = append(out, m.Body)
		}
		return out
	}
	e.Eventually("the message leaves", func() bool { return len(s.Messages(alice)) == 2 })
	e.Restart()
	s.Say(alice, blueskytest.Alice, "How are you?", nil)
	want := []string{"Hello", "Hi Alice", "How are you?"}
	e.Eventually("each message is there one time", func() bool { return slices.Equal(bodies(), want) })

	s.End()
	e.Eventually("the user must log in again", func() bool {
		a := Must(e.ListAccounts(ctx, &v1.ListAccountsRequest{}))(t).Accounts
		i := slices.IndexFunc(a, func(a *v1.Account) bool { return a.Network == "bluesky" })
		return a[i].SignedOut && strings.Contains(a[i].Error, "make a new app password")
	})
	Must(e.ConnectAccount(ctx, login))(t)
	s.Say(alice, blueskytest.Alice, "Are you there?", nil)
	e.Eventually("the chat continues", func() bool { return slices.Equal(bodies(), append(want, "Are you there?")) })
}

func TestANewHandleIsTheSameBlueskyAccount(t *testing.T) {
	t.Parallel()
	s, login := startBluesky(t)
	group := s.Group("Climbing", blueskytest.Alice)
	s.Say(group, blueskytest.Alice, "Hello", nil)
	e, ctx := StartReal(t, bluesky.Driver{}), t.Context()
	Must(e.ConnectAccount(ctx, login))(t)
	messagesIn(t, e, "Climbing", 1)
	addresses := func() (out []string) {
		for _, n := range Must(e.ListNetworks(ctx, &v1.ListNetworksRequest{}))(t).Networks {
			for _, a := range n.Accounts {
				out = append(out, a.Address)
			}
		}
		return out
	}
	if got := addresses(); !slices.Equal(got, []string{blueskytest.Handle}) {
		t.Errorf("accounts = %q", got)
	}

	for handle, shown := range map[string]string{"sam.example.com": "sam.example.com", "handle.invalid": blueskytest.Me} {
		s.ChangeHandle(handle)
		login.GetForm().Values["handle"] = handle
		Must(e.ConnectAccount(ctx, login))(t)
		if got := addresses(); !slices.Equal(got, []string{shown}) {
			t.Errorf("accounts with the handle %s = %q", handle, got)
		}
	}
	s.Say(group, blueskytest.Alice, "Are you there?", nil)
	messagesIn(t, e, "Climbing", 2)
}

func TestAGroupThatIsReadInBlueskyUntilItsNewName(t *testing.T) {
	t.Parallel()
	s, login := startBluesky(t)
	group := s.Group("Climbing", blueskytest.Bob)
	s.Say(group, blueskytest.Bob, "Who has a rope?", nil)
	e, ctx := StartReal(t, bluesky.Driver{}), t.Context()
	Must(e.ConnectAccount(ctx, login))(t)
	messagesIn(t, e, "Climbing", 1)
	unread := func() int32 { return Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats[0].Unread }
	if n := unread(); n != 1 {
		t.Fatalf("%d unread messages, want 1", n)
	}
	s.Rename(group, "Bouldering")
	s.ReadAll(group)
	e.Eventually("the message is read", func() bool { return unread() == 0 })
}
