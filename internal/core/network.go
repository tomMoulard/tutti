// Package core holds the product rules. It does no I/O and imports no other
// package of this repository.
package core

import (
	"cmp"
	"net/url"
	"slices"
)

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

// Networks lists all the known networks in display order. The first ones also get
// the Alt+number keys, so a new network goes at the end.
var Networks = []NetworkInfo{
	{ID: "whatsapp", Label: "WhatsApp", CallLabel: "WhatsApp"},
	{ID: "sms", Label: "SMS", CallLabel: "Phone", handoff: func(a string) string {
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
	{ID: "imessage", Label: "Apple Messages", CallLabel: "Phone", handoff: func(a string) string {
		return "tel:" + url.PathEscape(a)
	}},
	{ID: "signal", Label: "Signal", CallLabel: "Signal"},
	{ID: "discord", Label: "Discord"},
	{ID: "instagram", Label: "Instagram"},
	{ID: "zulip", Label: "Zulip", Work: true},
	{ID: "irc", Label: "IRC"},
	{ID: "messenger", Label: "Messenger"},
	{ID: "bluesky", Label: "Bluesky"},
	{ID: "gvoice", Label: "Google Voice"},
	{ID: "x", Label: "X"},
	{ID: "googlechat", Label: "Google Chat"},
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

// NetworkIDs returns the IDs of all the networks in display order.
func NetworkIDs() []string {
	out := make([]string, len(Networks))
	for i, n := range Networks {
		out[i] = n.ID
	}
	return out
}

// OrderNetworks sorts networks in the order of the user. A network that is not
// in this order comes after the others, and keeps its place there.
func OrderNetworks(ids, order []string) []string {
	place := func(id string) int {
		if i := slices.Index(order, id); i >= 0 {
			return i
		}
		return len(order)
	}
	out := slices.Clone(ids)
	slices.SortStableFunc(out, func(a, b string) int { return cmp.Compare(place(a), place(b)) })
	return out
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
