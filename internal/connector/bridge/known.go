package bridge

import (
	"path/filepath"
	"time"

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

// copyRequest tells how to copy the session of a website.
func copyRequest(name, host string) string {
	return "Tutti uses the session of your browser. Log in to " + name + " in the browser of a computer, then open the developer tools (F12), then \"Network\", and load the page again. " +
		"Click the first request to " + host + " with the right button, and select \"Copy as cURL\". Then paste the text here. The text of its header \"Cookie\" is also good."
}

const day = 24 * time.Hour

var all = []Driver{
	{
		Name: "whatsapp",
		Login: connector.Form{
			Help: "Tutti becomes a linked device of your phone, like WhatsApp Web. " +
				"To scan a QR code with the phone, leave the number empty. If you have only this phone, enter its number, and Tutti shows a code of 8 characters for WhatsApp. WhatsApp then lists Tutti as Chrome.",
			Warning: "This connection is not official. WhatsApp can block an account that uses it. The keys of the device are in a file on this computer, without encryption.",
			Fields:  []connector.Field{{Key: "phone", Label: "Phone number", Placeholder: "+33 6 12 34 56 78", Optional: true}},
			Action:  "Show the code",
		},
		// WhatsApp tells its users "a little over 2 days" (August 2022). The bridge of
		// the authors of the library gives 48 hours: DeleteMaxAge in
		// mautrix-whatsapp, pkg/connector/capabilities.go.
		Capabilities: connector.Capabilities{Places: true, PollAnswers: 12, Events: true, CardReplies: true, GIFType: "video/mp4", Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, VoiceType: "audio/ogg; codecs=opus", Files: true, OneFile: true, NoVoiceCaption: true, Reactions: true, OneReaction: true, Replies: true, TellsReceived: true, TellsRead: true, Receipts: true, Numbers: true, Mentions: true, Everyone: true, EditFor: 15 * time.Minute, DeleteFor: 48 * time.Hour, Timed: true, Timers: []time.Duration{day, 7 * day, 90 * day}, Block: true, Unblock: true, Profile: true},
	},
	{
		Name: "sms",
		Login: connector.Form{
			Help: "For an Android phone with Google Messages. The phone sends and receives the messages, so it must stay online. " +
				"First, on the phone, open Google Messages, then your picture, then \"Device pairing\", and use your Google account there. " +
				"Then log in to Google here with the same account. Tutti then shows an emoji, and you select the same one on the phone.",
			Copy: "On a computer, open the page below in a private window and log in with the same account. The page shows only code. " +
				"If it shows something else, open messages.google.com/web/config in the same window. " +
				"Open the developer tools (F12), then \"Network\", select \"All\", and load the page again. The list then has one request with the name \"config\". " +
				"Click it with the right button, and select \"Copy as cURL\". " +
				"Then close the private window without a log out, and paste the text here.",
			Window:  windows["sms"],
			Warning: "This connection is not official. Google can change it at any time. The login opens your complete Google account, so give it only to a Tutti that you trust.",
			Links:   []connector.Link{{Label: "Open Google", URL: "https://accounts.google.com/AccountChooser?continue=https://messages.google.com/web/config"}},
			Fields: []connector.Field{
				{Key: "request", Label: "The copied request", Placeholder: "curl 'https://messages.google.com/web/config'...", Secret: true},
			},
			Action: "Connect the phone",
			Renew:  "Tutti uses your last Google session, if Google still accepts it. Open Google Messages on the phone. Tutti then shows an emoji, and you select the same one on the phone.",
		},
		Capabilities: connector.Capabilities{Photos: true, History: true, Groups: true, Files: true, OneFile: true, NoCaption: true, Reactions: true, OneReaction: true, TellsReceived: true, Receipts: true, Typing: true, Numbers: true},
	},
	{
		Name: "signal",
		Login: connector.Form{
			Help: "Tutti becomes a linked device of your phone, like Signal Desktop. " +
				"On the phone, open Signal, then \"Settings\", then \"Linked devices\", then \"Link a new device\", and scan the code. " +
				"Tutti shows only the messages that arrive after this.",
			Warning: "This connection is not official. Signal can change it or block it at any time. The keys of the device are in a folder on this computer, without encryption.",
			Action:  "Show the QR code",
		},
		// Signal deletes a message "within the past 24 hours" for everyone:
		// https://support.signal.org/hc/articles/360050426432.
		Capabilities: connector.Capabilities{PollAnswers: 10, Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, Groups: true, Files: true, Reactions: true, OneReaction: true, Replies: true, TellsReceived: true, TellsRead: true, Receipts: true, Typing: true, Numbers: true, Mentions: true, EditFor: 24 * time.Hour, DeleteFor: 24 * time.Hour, Timed: true, Timers: []time.Duration{time.Hour, day, 7 * day}, TimerAfterRead: true, Block: true, Unblock: true, Profile: true},
		Forgets:      true,
	},
	{
		Name: "linkedin",
		Login: connector.Form{
			Copy: "Tutti uses a session of your browser. Open a private window and log in to LinkedIn there. Open the developer tools (F12), then \"Network\", then the messages of LinkedIn. " +
				"Find a request with \"graphql\" in its name, click it with the right button, and select \"Copy as cURL\". " +
				"Then close the private window without a log out, and paste the text here. Two programs cannot share one session.",
			Window:  windows["linkedin"],
			Warning: "LinkedIn does not permit this. It can restrict or close your account. Tutti reads slowly to reduce the danger, but it cannot remove it.",
			Links:   []connector.Link{{Label: "Open LinkedIn", URL: "https://www.linkedin.com/messaging/"}},
			Fields: []connector.Field{
				{Key: "request", Label: "The copied request", Placeholder: "curl 'https://www.linkedin.com/...", Secret: true},
			},
			Action: "Connect LinkedIn",
		},
		// LinkedIn deletes a message up to 60 minutes after it left:
		// https://www.linkedin.com/help/linkedin/answer/a550661.
		Capabilities: connector.Capabilities{Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, History: true, VoiceType: "audio/mp4", Files: true, OneFile: true, Reactions: true, TellsRead: true, Receipts: true, Typing: true, EditFor: time.Hour, DeleteFor: time.Hour, Block: true},
	},
	{
		Name: "instagram",
		Login: connector.Form{
			Copy:    copyRequest("Instagram", "www.instagram.com"),
			Window:  windows["instagram"],
			Warning: "Instagram does not permit this. It can restrict or close your account. Tutti reads slowly to reduce the danger, but it cannot remove it.",
			Links:   []connector.Link{{Label: "Open Instagram", URL: "https://www.instagram.com/direct/inbox/"}},
			Fields: []connector.Field{
				{Key: "request", Label: "The copied request", Placeholder: "curl 'https://www.instagram.com/...", Secret: true},
			},
			Action: "Connect Instagram",
		},
		// The library names no limit: pkg/igconnector/capabilities.go of mautrix-meta.
		Capabilities: connector.Capabilities{
			Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, Groups: true, VoiceType: "audio/mp4", Files: true, OneFile: true, NoCaption: true, MediaOnly: true, Reactions: true, OneReaction: true, Replies: true, TellsRead: true, Receipts: true, Typing: true,
			History: true, Mentions: true, Everyone: true, EditFor: 15 * time.Minute, DeleteFor: connector.Always, Block: true, Unblock: true,
		},
	},
	{
		Name: "messenger",
		Login: connector.Form{
			Copy:   copyRequest("Messenger", "www.facebook.com"),
			Window: windows["messenger"],
			Help:   "Tutti becomes a new device of your account for the chats with end-to-end encryption. A new device cannot read the older messages of these chats.",
			Warning: "Meta does not permit this. It can restrict or close your account, on Facebook too. Tutti reads slowly to reduce the danger, but it cannot remove it. " +
				"The keys of the encrypted chats are in a folder on the computer of Tutti, without encryption.",
			Links: []connector.Link{{Label: "Open Messenger", URL: "https://www.facebook.com/messages/"}},
			Fields: []connector.Field{
				{Key: "request", Label: "The copied request", Placeholder: "curl 'https://www.facebook.com/...", Secret: true},
			},
			Action: "Connect Messenger",
		},
		// The library names no limit: pkg/connector/capabilities.go of mautrix-meta.
		Capabilities: connector.Capabilities{
			Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, Groups: true, VoiceType: "audio/mp4", Files: true, OneFile: true, NoCaption: true, Reactions: true, OneReaction: true, Replies: true, TellsReceived: true, TellsRead: true, Receipts: true, Typing: true,
			History: true, Mentions: true, Everyone: true, EditFor: 15 * time.Minute, DeleteFor: connector.Always,
		},
		Forgets: true,
	},
	{
		Name: "gvoice",
		Login: connector.Form{
			Help: "For a Google account that has a Google Voice number. This is a number of the United States, and it reaches only numbers of the United States and Canada. " +
				"A message can have one picture of 2 MB at most, and Tutti sends no video and no voice message. A chat that you read in Tutti stays unread on the website of Google Voice.",
			Window: windows["gvoice"],
			Copy: "On a computer, open the page below in a private window of Firefox, and log in to Google there. In Chrome, Google can bind the session to that computer, and it then ends soon. " +
				"Open the developer tools (F12), then \"Network\", select \"All\", and load the page again. " +
				"Click the first request to voice.google.com with the right button, and select \"Copy as cURL\". " +
				"Then close the private window without a log out, and paste the text here.",
			Warning: "This connection is not official. Google can change it, or refuse messages that do not come from its website. The login opens your complete Google account, so give it only to a Tutti that you trust.",
			Links:   []connector.Link{{Label: "Open Google Voice", URL: "https://voice.google.com/messages"}},
			Fields: []connector.Field{
				{Key: "request", Label: "The copied request", Placeholder: "curl 'https://voice.google.com/...", Secret: true},
			},
			Action: "Connect Google Voice",
		},
		Capabilities: connector.Capabilities{Photos: true, History: true, Groups: true, Files: true, OneFile: true, MediaOnly: true, Numbers: true},
	},
	{
		Name: "x",
		Login: connector.Form{
			Help: "Tutti reads and answers the direct messages that X does not encrypt. These are the message requests, the chats with a person who has no X Chat, and the older messages. " +
				"X encrypts the other chats from January 2027, and their keys need your passcode. Tutti never asks for it. It shows that a new encrypted message is there, and you read it in the app of X. " +
				"A new message can arrive two minutes late. " +
				"A message can have one JPEG, PNG, or WebP picture of 5 MB at most. Tutti sends no GIF, no video, and no voice message to X, and it cannot create a group there.",
			Copy:    copyRequest("X", "x.com"),
			Window:  windows["x"],
			Warning: "X does not permit this. It can lock or close your account. Tutti reads slowly to reduce the danger, but it cannot remove it.",
			Links:   []connector.Link{{Label: "Open X", URL: "https://x.com/messages"}},
			Fields: []connector.Field{
				{Key: "request", Label: "The copied request", Placeholder: "curl 'https://x.com/...", Secret: true},
			},
			Action: "Connect X",
		},
		Capabilities: connector.Capabilities{Photos: true, History: true, Files: true, OneFile: true, MediaOnly: true, Reactions: true, Replies: true, TellsRead: true, Receipts: true, Typing: true},
	},
	{
		Name: "googlechat",
		Login: connector.Form{
			Help:   "Tutti shows the newest messages of your chats, and it cannot load older ones.",
			Window: windows["googlechat"],
			Copy: "Tutti uses a session of your browser. Open a private window of Firefox and log in to Google Chat there, because Chrome can bind a session to one computer. " +
				"Open the developer tools (F12), then \"Network\", and load the page again. " +
				"Click the first request to chat.google.com with the right button, and select \"Copy as cURL\". " +
				"Then close the private window without a log out, and paste the text here. Two programs cannot share one session.",
			Warning: "This connection is not official. Google can change it at any time. It can end the session, and it can restrict your account. " +
				"The login opens your complete Google account, so give it only to a Tutti that you trust.",
			Links: []connector.Link{{Label: "Open Google Chat", URL: "https://chat.google.com/"}},
			Fields: []connector.Field{
				{Key: "request", Label: "The copied request", Placeholder: "curl 'https://chat.google.com/...", Secret: true},
			},
			Action: "Connect Google Chat",
		},
		Capabilities: connector.Capabilities{
			Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, Groups: true, Files: true, OneFile: true, Reactions: true, Replies: true, TellsRead: true, Receipts: true, Typing: true,
			Mentions: true, Everyone: true, EditFor: connector.Always, DeleteFor: connector.Always,
		},
	},
	{
		Name: "discord",
		Login: connector.Form{
			Help: "Tutti shows your direct messages and your groups. From a channel of a server, it shows only the messages that Discord notifies you about. " +
				"To get all the messages of a channel, select \"All Messages\" in its notification settings in Discord.",
			Copy: "Tutti uses the session of your browser. Log in to Discord in the browser of a computer, open the developer tools (F12), then \"Network\", and then open a chat of Discord. " +
				"Click the request with the name \"messages\" with the right button, and select \"Copy as cURL\". Then paste the text here. Do not log out in the browser, because this also ends the session of Tutti.",
			Warning: "Discord does not permit this. It can close your account. Tutti reads slowly to reduce the danger, but it cannot remove it. " +
				"The copied text opens your complete Discord account, so give it only to a Tutti that you trust.",
			Links: []connector.Link{{Label: "Open Discord", URL: "https://discord.com/channels/@me"}},
			Fields: []connector.Field{
				{Key: "request", Label: "The copied request", Placeholder: "curl 'https://discord.com/...", Secret: true},
			},
			Action: "Connect Discord",
		},
		// Only the deletion of many messages has a limit:
		// https://docs.discord.com/developers/resources/message#delete-message.
		Capabilities: connector.Capabilities{
			Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, Groups: true, Files: true, Reactions: true, Replies: true, Receipts: true, OwnReceipts: true, Typing: true,
			History: true, Mentions: true, Everyone: true, EditFor: connector.Always, DeleteFor: connector.Always, Block: true, Unblock: true,
		},
	},
}
