package bridge

import (
	"path/filepath"

	"github.com/tomMoulard/tutti/internal/connector"
)

// Known returns the bridges of Tutti that are installed in a folder. Each one
// keeps its files in its own folder inside data.
func Known(programs, data string) []connector.Driver {
	var out []connector.Driver
	for _, d := range all {
		d.Program, d.Data = filepath.Join(programs, d.Name), filepath.Join(data, d.Name)
		if d.Installed() {
			out = append(out, d)
		}
	}
	return out
}

// Capabilities returns what a bridge can do. The hub needs it before the
// program runs.
func Capabilities(network string) connector.Capabilities {
	for _, d := range all {
		if d.Name == network {
			return d.Capabilities
		}
	}
	return connector.Capabilities{}
}

var all = []Driver{
	{
		Name: "whatsapp",
		Login: connector.Form{
			Help: "Tutti becomes a linked device of your phone, like WhatsApp Web. " +
				"On the phone, open WhatsApp, then \"Linked devices\", then \"Link a device\", and scan the code.",
			Warning: "This connection is not official. WhatsApp can block an account that uses it. The keys of the device are in a file on this computer, without encryption.",
			Action:  "Show the QR code",
		},
		Capabilities: connector.Capabilities{Groups: true, Files: true, OneFile: true, Reactions: true, Replies: true, Receipts: true},
	},
	{
		Name: "sms",
		Login: connector.Form{
			Help: "For an Android phone with Google Messages. The phone sends and receives the messages, so it must stay online. " +
				"On the phone, open Google Messages, then your picture, then \"Device pairing\", then \"QR code scanner\", and scan the code.",
			Warning: "This connection is not official. Google can change it at any time.",
			Action:  "Show the QR code",
			Single:  true, // The login has no number, so two phones look the same.
		},
		Capabilities: connector.Capabilities{Groups: true, Files: true, OneFile: true, NoCaption: true, Reactions: true, Receipts: true, Typing: true},
	},
	{
		Name: "linkedin",
		Login: connector.Form{
			Help: "Tutti uses a session of your browser. Open a private window and log in to LinkedIn there. Open the developer tools (F12), then \"Network\", then the messages of LinkedIn. " +
				"Find a request with \"graphql\" in its name, click it with the right button, and select \"Copy as cURL\". " +
				"Then close the private window without a log out, and paste the text here. Two programs cannot share one session.",
			Warning: "LinkedIn does not permit this. It can restrict or close your account. Tutti reads slowly to reduce the danger, but it cannot remove it.",
			Links:   []connector.Link{{Label: "Open LinkedIn", URL: "https://www.linkedin.com/messaging/"}},
			Fields: []connector.Field{
				{Key: "request", Label: "The copied request", Placeholder: "curl 'https://www.linkedin.com/...", Secret: true},
			},
			Action: "Connect LinkedIn",
		},
		Capabilities: connector.Capabilities{Files: true, OneFile: true, Reactions: true, Receipts: true, Typing: true},
	},
}
