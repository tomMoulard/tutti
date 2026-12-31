package core

import (
	"math"
	"time"
)

// ImportSoFar is what a network gave of the period that the user selected.
type ImportSoFar struct {
	Messages int32
	Chats    int32
	// ChatsDone are complete, and MessagesDone are in them.
	ChatsDone, MessagesDone int32
}

// AboutMessages tells how many messages the period has. The other chats count
// as the complete ones. It returns 0 while these are less than a tenth, because
// the last active chats come first and are the largest.
func (i ImportSoFar) AboutMessages() int32 {
	if i.ChatsDone == i.Chats {
		return i.Messages
	}
	if i.ChatsDone == 0 || i.ChatsDone*10 < i.Chats {
		return 0
	}
	all := float64(i.MessagesDone) * float64(i.Chats) / float64(i.ChatsDone)
	return max(i.Messages, twoDigits(all))
}

// twoDigits rounds a number, for example 8 963 to 9 000.
func twoDigits(n float64) int32 {
	unit := math.Pow(10, max(0, math.Floor(math.Log10(max(n, 1)))-1))
	return int32(min(math.Round(n/unit)*unit, math.MaxInt32))
}

// MinutesLeft tells the time for some chats, when each one needs perChat. It is
// 0 only when nobody knows it.
func MinutesLeft(chats int, perChat time.Duration) int32 {
	return int32(math.Ceil((time.Duration(chats) * perChat).Minutes()))
}
