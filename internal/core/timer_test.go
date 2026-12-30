package core

import (
	"testing"
	"time"
)

func TestKeepsCopy(t *testing.T) {
	t.Parallel()
	yes, no := new(true), new(false)
	for name, x := range map[string]struct {
		chat, network *bool
		all, want     bool
	}{
		"nothing":             {},
		"everywhere":          {all: true, want: true},
		"the network wins":    {network: no, all: true},
		"the network keeps":   {network: yes, want: true},
		"the chat wins":       {chat: no, network: yes, all: true},
		"only the chat keeps": {chat: yes, network: no, want: true},
	} {
		if got := KeepsCopy(x.chat, x.network, x.all); got != x.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestTimerEnd(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	sent := now.Add(-30 * time.Minute)
	for name, x := range map[string]struct {
		timer                       time.Duration
		received, unread, afterRead bool
		want                        time.Time
	}{
		"no timer":              {},
		"sent":                  {timer: time.Hour, afterRead: true, want: sent.Add(time.Hour)},
		"received":              {timer: time.Hour, received: true, unread: true, want: sent.Add(time.Hour)},
		"received, not read":    {timer: time.Hour, received: true, unread: true, afterRead: true},
		"received, read before": {timer: time.Hour, received: true, afterRead: true, want: now.Add(time.Hour)},
	} {
		got := TimerEnd(sent, x.timer, x.received, x.unread, x.afterRead, now)
		if (got == nil) != x.want.IsZero() || (got != nil && !got.Equal(x.want)) {
			t.Errorf("%s: %v, want %v", name, got, x.want)
		}
	}
}
