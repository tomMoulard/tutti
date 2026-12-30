package main

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

func TestTimers(t *testing.T) {
	t.Parallel()
	s, f := connected(t)
	if e := one[connector.MessageReceived](t, s.line(t, from(alice, `{"timestamp":1000,"message":"hi","expiresInSeconds":3600}`))); e.Timer != time.Hour {
		t.Errorf("the timer of a message = %s", e.Timer)
	}
	for text, want := range map[string]time.Duration{`"expiresInSeconds":60,`: time.Minute, "": 0} {
		e := one[connector.TimerChanged](t, s.line(t, from(alice, `{"timestamp":1000,`+text+`"isExpirationUpdate":true}`)))
		if e.ConversationID != alice || e.Timer != want || !e.At.Equal(time.UnixMilli(1000)) {
			t.Errorf("a new timer = %+v", e)
		}
	}
	if err := s.SetTimer(t.Context(), alice, 24*time.Hour); err != nil || f.params("updateContact")["recipient"] != alice {
		t.Errorf("the timer of a person: %v, %v", f.params("updateContact"), err)
	}
	if err := s.SetTimer(t.Context(), group, 24*time.Hour); err != nil || f.params("updateGroup")["groupId"] != "R3JvdXA=" || f.timer != 86400 {
		t.Errorf("the timer of a group: %v, %v", f.params("updateGroup"), err)
	}
	// Signal gives a new message the timer of its conversation.
	for _, chat := range []string{alice, group} {
		if _, err := s.Send(t.Context(), connector.Outgoing{ConversationID: chat, Body: "x"}); err != nil {
			t.Fatal(err)
		}
		if e := s.echoes[len(s.echoes)-1].(connector.MessageReceived); e.Timer != 24*time.Hour {
			t.Errorf("the timer of a sent message = %s", e.Timer)
		}
	}
}

func TestBlock(t *testing.T) {
	t.Parallel()
	s, f := connected(t)
	if err := s.SetBlocked(t.Context(), "+33600000001", true); err != nil || fmt.Sprint(f.params("block")["recipient"]) != "["+alice+"]" {
		t.Errorf("block: %v, %v", f.params("block"), err)
	}
	if people, err := s.Blocked(t.Context()); err != nil || len(people) != 1 || people[0].Name != "Alice" || people[0].Address != "+33600000001" {
		t.Errorf("blocked = %+v, %v", people, err)
	}
	if err := s.SetBlocked(t.Context(), alice, false); err != nil || f.blocked {
		t.Errorf("unblock: %v", err)
	}
	if err := s.SetBlocked(t.Context(), "+1", true); err == nil {
		t.Error("a person without Signal works")
	}
	// The owner blocks a person on the phone.
	one[connector.BlocksChanged](t, s.line(t, `{"sourceUuid":"`+me+`","syncMessage":{"blockedNumbers":[]}}`))
	f.fail["listContacts"] = errors.New("boom")
	if _, err := s.Blocked(t.Context()); err == nil {
		t.Error("no error")
	}
}

func TestProfile(t *testing.T) {
	t.Parallel()
	s, f := connected(t)
	name, about, photo, none := "Tom van Dam", "At sea", []byte("jpeg"), []byte{}
	if err := s.SetProfile(t.Context(), connector.ProfileChange{Name: &name, Status: &about, Photo: &photo}); err != nil || f.avatar != "jpeg" || f.profile["familyName"] != "van Dam" {
		t.Errorf("profile = %v, %q, %v", f.profile, f.avatar, err)
	}
	if p, err := s.Profile(t.Context()); err != nil || p.Name != name || p.Status != about || p.MaxStatus != maxAbout {
		t.Errorf("profile = %+v, %v", p, err)
	}
	if err := s.SetProfile(t.Context(), connector.ProfileChange{Photo: &none}); err != nil || len(f.profile) != 1 || f.profile["removeAvatar"] != true {
		t.Errorf("no photo = %v, %v", f.profile, err)
	}
	f.fail["listContacts"] = errors.New("boom")
	if _, err := s.Profile(t.Context()); err == nil {
		t.Error("no error")
	}
}
