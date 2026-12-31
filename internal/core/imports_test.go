package core

import (
	"testing"
	"time"
)

func TestAboutMessages(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		so   ImportSoFar
		want int32
	}{
		"nothing yet":               {ImportSoFar{}, 0},
		"no complete chat":          {ImportSoFar{Messages: 40, Chats: 9}, 0},
		"too few complete chats":    {ImportSoFar{Messages: 400, Chats: 62, ChatsDone: 6, MessagesDone: 300}, 0},
		"a third of the chats":      {ImportSoFar{Messages: 3100, Chats: 62, ChatsDone: 20, MessagesDone: 2891}, 9000},
		"a small number":            {ImportSoFar{Messages: 4, Chats: 4, ChatsDone: 2, MessagesDone: 3}, 6},
		"empty complete chats":      {ImportSoFar{Messages: 7, Chats: 4, ChatsDone: 2}, 7},
		"less than what is here":    {ImportSoFar{Messages: 950, Chats: 4, ChatsDone: 2, MessagesDone: 50}, 950},
		"everything is here":        {ImportSoFar{Messages: 18_213, Chats: 4, ChatsDone: 4, MessagesDone: 18_213}, 18_213},
		"more than a number can be": {ImportSoFar{Messages: 2e9, Chats: 9, ChatsDone: 1, MessagesDone: 2e9}, 1<<31 - 1},
	} {
		if got := c.so.AboutMessages(); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

func TestMinutesLeft(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		chats   int
		perChat time.Duration
		want    int32
	}{
		{0, time.Minute, 0},
		{9, 0, 0},
		{1, time.Second, 1},
		{40, 12 * time.Second, 8},
	} {
		if got := MinutesLeft(c.chats, c.perChat); got != c.want {
			t.Errorf("%d chats of %s: %d minutes, want %d", c.chats, c.perChat, got, c.want)
		}
	}
}
