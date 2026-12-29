// Package core holds the product rules. It does no I/O and imports no other
// package of this repository.
package core

import "net/url"

// NetworkInfo is what Tutti knows about a network, with or without a login.
type NetworkInfo struct {
	ID        string
	Label     string
	CallLabel string
	// Work is true when messages usually belong to a company.
	Work bool
	// handoff builds the address that opens a call in the native app.
	handoff func(address string) string
}

// Networks lists all the known networks in display order. The order also gives
// the Alt+number keys, so a new network goes at the end.
var Networks = []NetworkInfo{
	{ID: "whatsapp", Label: "WhatsApp", CallLabel: "WhatsApp"},
	{ID: "sms", Label: "SMS", CallLabel: "Phone", handoff: func(a string) string {
		return "tel:" + url.PathEscape(a)
	}},
	{ID: "imessage", Label: "Apple Messages", CallLabel: "Phone", handoff: func(a string) string {
		return "tel:" + url.PathEscape(a)
	}},
	{ID: "telegram", Label: "Telegram", CallLabel: "Telegram"},
	{ID: "email", Label: "Email"},
	{ID: "slack", Label: "Slack", CallLabel: "Slack", Work: true, handoff: func(a string) string {
		return "https://slack.com/app_redirect?channel=" + url.QueryEscape(a)
	}},
	{ID: "teams", Label: "Teams", CallLabel: "Teams", Work: true, handoff: func(a string) string {
		return "https://teams.microsoft.com/l/call/0/0?users=" + url.QueryEscape(a)
	}},
	{ID: "linkedin", Label: "LinkedIn"},
	{ID: "instagram", Label: "Instagram"},
	{ID: "signal", Label: "Signal", CallLabel: "Signal"},
}

// FindNetwork returns the network with this ID.
func FindNetwork(id string) (NetworkInfo, bool) {
	for _, n := range Networks {
		if n.ID == id {
			return n, true
		}
	}
	return NetworkInfo{}, false
}

// Label returns the display name of a network.
func Label(id string) string {
	if n, ok := FindNetwork(id); ok {
		return n.Label
	}
	return id
}

// HandoffURL returns the address that opens a call in the native app, or an
// empty string when the network has no such address.
func (n NetworkInfo) HandoffURL(address string) string {
	if n.handoff == nil {
		return ""
	}
	return n.handoff(address)
}
