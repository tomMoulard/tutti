package telegram

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"github.com/tomMoulard/tutti/internal/connector"
)

func TestTimers(t *testing.T) {
	s := newServer()
	timed := from(alice, "soon gone")
	timed.SetTTLPeriod(86400)
	s.add(timed)
	c := newConnector(s.dial)
	next := listen(t, c)
	next() // Connected.
	if m := next().(connector.MessageReceived); m.Timer != day {
		t.Errorf("the timer of a message = %s", m.Timer)
	}
	time.Sleep(100 * time.Millisecond)
	if err := c.SetTimer(t.Context(), "user:2", 7*day); err != nil {
		t.Fatal(err)
	}
	if e, ok := next().(connector.TimerChanged); !ok || e.ConversationID != "user:2" || e.Timer != 7*day {
		t.Errorf("event = %+v", e)
	}
	// Another person changes the timer.
	note := &tg.MessageService{ID: 90, PeerID: &tg.PeerUser{UserID: alice}, Date: 1000, Action: &tg.MessageActionSetMessagesTTL{Period: 86400}}
	s.push(&tg.UpdateNewMessage{Message: note, Pts: s.step(), PtsCount: 1})
	if e, ok := next().(connector.TimerChanged); !ok || e.ConversationID != "user:2" || e.Timer != day || e.At.Unix() != 1000 {
		t.Errorf("event = %+v", e)
	}
}

func TestBlockedPeople(t *testing.T) {
	s := newServer()
	c := newConnector(s.dial)
	next := listen(t, c)
	next() // Connected.
	time.Sleep(100 * time.Millisecond)
	if err := c.SetBlocked(t.Context(), strconv.Itoa(alice), true); err != nil {
		t.Fatal(err)
	}
	if e, ok := next().(connector.BlocksChanged); !ok {
		t.Errorf("event = %+v", e)
	}
	s.blocked = blockedPage + 1
	if people, err := c.Blocked(t.Context()); err != nil || len(people) != blockedPage+1 || people[0].Name != "Alice" || people[0].Address != "2" {
		t.Errorf("blocked = %d, %v", len(people), err)
	}
}

func TestPresence(t *testing.T) {
	s := newServer()
	c := newConnector(s.dial)
	next := listen(t, c)
	next() // Connected.
	time.Sleep(100 * time.Millisecond)
	now := int(time.Now().Unix())
	for name, x := range map[string]struct {
		status tg.UserStatusClass
		want   connector.Presence
	}{
		"online":       {&tg.UserStatusOnline{Expires: now + 100}, connector.Presence{Known: true, Online: true}},
		"online once":  {&tg.UserStatusOnline{Expires: 1000}, connector.Presence{Known: true, LastSeen: time.Unix(1000, 0)}},
		"offline":      {&tg.UserStatusOffline{WasOnline: 2000}, connector.Presence{Known: true, LastSeen: time.Unix(2000, 0)}},
		"a hidden one": {&tg.UserStatusRecently{}, connector.Presence{}},
	} {
		s.status = x.status
		if p, err := c.Presence(t.Context(), "2"); err != nil || p != x.want {
			t.Errorf("%s = %+v, %v", name, p, err)
		}
		s.push(&tg.UpdateUserStatus{UserID: alice, Status: x.status})
		if e, ok := next().(connector.PresenceChanged); !ok || e.Address != "2" || e.Presence != x.want {
			t.Errorf("%s = %+v", name, e)
		}
	}
}

func TestProfile(t *testing.T) {
	s := newServer()
	c := newConnector(s.dial)
	next := listen(t, c)
	next() // Connected.
	name, about, photo := "Tom van Dam", "At sea", []byte("jpeg")
	if err := c.SetProfile(t.Context(), connector.ProfileChange{Name: &name, Status: &about, Photo: &photo}); err != nil {
		t.Fatal(err)
	}
	p, err := c.Profile(t.Context())
	if err != nil || p.Name != name || p.Status != about || p.MaxStatus != maxAbout || s.picture != 4 {
		t.Errorf("profile = %+v with a photo of %d bytes, %v", p, s.picture, err)
	}
	none := []byte{}
	if err := c.SetProfile(t.Context(), connector.ProfileChange{Photo: &none}); err != nil || s.picture != 0 {
		t.Errorf("no photo = %d bytes, %v", s.picture, err)
	}
	if p, err := c.Profile(t.Context()); err != nil || p.Name != name || p.Status != about {
		t.Errorf("profile = %+v, %v", p, err)
	}
}

func TestSafetyProblems(t *testing.T) {
	s := newServer()
	c := newConnector(s.dial)
	name, photo, none := "x", []byte("jpeg"), []byte{}
	calls := map[string]func(context.Context) error{
		"timer":     func(ctx context.Context) error { return c.SetTimer(ctx, "user:2", day) },
		"block":     func(ctx context.Context) error { return c.SetBlocked(ctx, "2", true) },
		"list":      func(ctx context.Context) error { _, err := c.Blocked(ctx); return err },
		"presence":  func(ctx context.Context) error { _, err := c.Presence(ctx, "2"); return err },
		"profile":   func(ctx context.Context) error { _, err := c.Profile(ctx); return err },
		"new name":  func(ctx context.Context) error { return c.SetProfile(ctx, connector.ProfileChange{Name: &name}) },
		"new photo": func(ctx context.Context) error { return c.SetProfile(ctx, connector.ProfileChange{Photo: &photo}) },
		"no photo":  func(ctx context.Context) error { return c.SetProfile(ctx, connector.ProfileChange{Photo: &none}) },
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	for what, call := range calls {
		if err := call(stopped); !errors.Is(err, context.Canceled) {
			t.Errorf("%s without a connection = %v", what, err)
		}
	}
	var broken atomic.Bool // The connector asks at the same time.
	s.before = func(bin.Encoder) (bin.Encoder, error) {
		if broken.Load() {
			return nil, errors.New("boom")
		}
		return nil, nil //nolint:nilnil // The server answers.
	}
	next := listen(t, c)
	next() // Connected.
	time.Sleep(100 * time.Millisecond)
	broken.Store(true)
	for what, call := range calls {
		if err := call(t.Context()); err == nil {
			t.Errorf("%s works without an answer", what)
		}
	}
	if err := c.SetBlocked(t.Context(), "99", true); !errors.Is(err, connector.ErrStranger) {
		t.Errorf("the block of a person that the account never met = %v", err)
	}
	if err := c.SetTimer(t.Context(), "user:99", day); err == nil {
		t.Error("the timer of an unknown chat works")
	}
}
