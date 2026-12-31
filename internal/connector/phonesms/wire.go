package phonesms

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// What the phone and the hub tell each other. apps/android/src/app/tutti/Texts.java
// is the other end. The times are in milliseconds.

// report is a request of the phone.
type report struct {
	// Region is the country of the SIM card. It completes the local numbers.
	Region   string    `json:"region"`
	Messages []message `json:"messages"`
	Results  []result  `json:"results"`
}

// answer is the answer to a report.
type answer struct {
	// Refused tells that the hub did not take all the messages, so the phone
	// gives them again. The orders are valid: the hub refuses a message of a chat
	// while it sends there, and this send is possibly one of them.
	Refused bool `json:"refused"`
	// Since is the time of the first message that the phone gives by itself.
	Since  int64   `json:"since"`
	Orders []order `json:"orders"`
}

// order asks the phone to send Body, or to give the messages until Before.
type order struct {
	// ID is the Ref of a message to send.
	ID     string `json:"id"`
	To     string `json:"to"`
	Body   string `json:"body,omitempty"`
	Before int64  `json:"before,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// result is the end of an order.
type result struct {
	ID    string `json:"id"`
	Error string `json:"error"`
	// Unsure tells that a part of the message possibly left before the error.
	Unsure bool `json:"unsure"`
	// Message is the one that the phone sent, as its list has it.
	Message *message `json:"message"`
	// Messages are the older ones, the newest first.
	Messages []message `json:"messages"`

	region string // The one of the report.
}

// message is an SMS in the list of the phone.
type message struct {
	Address string `json:"address"`
	Body    string `json:"body"`
	At      int64  `json:"at"`
	Mine    bool   `json:"mine"`
	Read    bool   `json:"read"`
	// Ref is the ID of the order when Tutti sent it.
	Ref string `json:"ref"`
}

// id stays the same when the messages move to a new phone. The number of a
// message in the list of the phone does not.
func (m message) id() string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%t %d %q %q", m.Mine, m.At, m.Address, m.Body))
	return hex.EncodeToString(sum[:])
}

func (m message) event(region string) connector.MessageReceived {
	address := strings.TrimSpace(m.Address)
	phone := core.FullPhone(address, region)
	peer := connector.Contact{Address: cmp.Or(phone, address), Phone: phone}
	e := connector.MessageReceived{
		Conversation: connector.Conversation{ID: peer.Address, Peer: &peer},
		ExternalID:   m.id(), Ref: m.Ref, Body: m.Body, At: time.UnixMilli(m.At), Seen: m.Read,
	}
	if !m.Mine {
		e.Sender = &peer
	}
	return e
}
