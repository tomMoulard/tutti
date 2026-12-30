package core

import "time"

// KeepsCopy tells if Tutti keeps a message when its time is over. The value of
// the chat wins, then the one of the network. Nil means no value.
func KeepsCopy(chat, network *bool, all bool) bool {
	if chat != nil {
		return *chat
	}
	if network != nil {
		return *network
	}
	return all
}

// TimerEnd returns the end of the time of a message, or nil when it does not
// start now. On some networks, the time of a received message starts when the
// owner reads it.
func TimerEnd(sentAt time.Time, timer time.Duration, received, unread, afterRead bool, now time.Time) *time.Time {
	if timer <= 0 {
		return nil
	}
	end := sentAt.Add(timer)
	if received && afterRead {
		if unread {
			return nil
		}
		// The network did not tell when the owner read it, so this is the latest
		// possible end.
		end = now.Add(timer)
	}
	return &end
}
