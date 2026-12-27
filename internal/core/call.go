package core

// CallState is the state of a call.
type CallState string

// The call states.
const (
	Ringing   CallState = "ringing"
	Connected CallState = "connected"
	Ended     CallState = "ended"
	Failed    CallState = "failed"
)

// StatesBefore returns the states that can change to this state. An event that
// does not match is late or repeated, and the hub ignores it.
func StatesBefore(to CallState) []string {
	switch to {
	case Connected:
		return []string{string(Ringing)}
	case Ended, Failed:
		return []string{string(Ringing), string(Connected)}
	default:
		return nil
	}
}
