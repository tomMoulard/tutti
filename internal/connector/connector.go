// Package connector is the contract between the hub and a network. Each network
// is one implementation that passes the contracttest suite.
package connector

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/core"
)

// ErrUnsupported is the error for an operation that Capabilities excludes.
var ErrUnsupported = errors.New("the network does not support this operation")

// ErrLogin is the error when the network refuses the login. The hub does not
// try again, because many wrong logins can block the account.
var ErrLogin = errors.New("the network refused the login")

// ErrNotSent is in an error of Send after which it is certain that nothing left.
var ErrNotSent = errors.New("the message did not leave")

type notSent struct{ error }

func (e notSent) Unwrap() []error { return []error{e.error, ErrNotSent} }

// NotSent adds ErrNotSent to an error, and keeps its text.
func NotSent(err error) error { return notSent{err} }

// DidNotLeave tells if it is certain that nothing left. A server that Tutti
// could not connect to got nothing.
func DidNotLeave(err error) bool {
	var dial *net.OpError
	return errors.Is(err, ErrNotSent) || errors.As(err, &dial) && dial.Op == "dial"
}

// Capabilities declares what a connector can do.
type Capabilities struct {
	Groups bool // CreateGroup works.
	Calls  bool // PlaceCall, AnswerCall, and EndCall work.
	// Mute and Video tell what the CallController can change in a call.
	Mute, Video bool
	Files       bool // Send carries files.
	// OneFile tells that a message carries one file at most.
	OneFile bool
	// NoCaption tells that a message carries a file or a text, not both.
	NoCaption bool
	// NoVoiceCaption tells the same of a voice message only.
	NoVoiceCaption bool
	// MediaOnly tells that a file is a picture, a video, or a sound. Send
	// refuses the other files before it sends something.
	MediaOnly bool
	// FillsClear tells that the clear background of a PNG becomes white on the network.
	FillsClear bool
	// VoiceType is the media type of a voice message, for example "audio/ogg".
	// The hub changes a recording to it. Empty means that each type is good.
	VoiceType string
	// Reactions tells that React works.
	Reactions bool
	// OneReaction tells that a new reaction replaces the last one.
	OneReaction bool
	// Replies tells that the network links a message with its question.
	Replies bool
	// Threads tells that the replies to a message are apart from the chat.
	Threads bool
	// Receipts tells that MarkRead works.
	Receipts bool
	// OwnReceipts tells that only the other apps of the owner see MarkRead, and
	// that the network never tells when a person read a message.
	OwnReceipts bool
	// TellsReceived and TellsRead tell that the network reports when a message
	// is on the device of a person, and when a person read it.
	TellsReceived, TellsRead bool
	// Typing tells that Typing works.
	Typing bool
	// Numbers tells that the connector is a Finder.
	Numbers bool
	// History tells that the connector is a Historian.
	History bool
	// Mentions tells that Send carries the mentions of persons in a group.
	Mentions bool
	// Everyone tells that a mention can be for all the members of a group.
	Everyone bool
	// NamedGroups tells that a mention can be for a named group, and that the
	// connector is a Grouper.
	NamedGroups bool
	// Photos tells that the connector is a Photographer.
	Photos bool
	// EditFor and DeleteFor tell how long after the message the owner can
	// change it, or delete it for everyone. The connector is then an Editor.
	// Zero means never.
	EditFor, DeleteFor time.Duration
	// RenameGroups, AddMembers, RemoveMembers, and LeaveGroups tell what the
	// connector can do as a GroupEditor. The network can still refuse a change,
	// for example when the owner is not an administrator of the group.
	RenameGroups, AddMembers, RemoveMembers, LeaveGroups bool
	// Timed tells that a message can delete itself after a time.
	Timed bool
	// Timers are the times that SetTimer accepts, the shortest first. The
	// connector is then a TimerSetter.
	Timers []time.Duration
	// TimerAfterRead tells that the time of a received message starts when the
	// owner reads it, and not when its author sent it.
	TimerAfterRead bool
	// Block tells that the connector is a Blocker, and Unblock that it can also
	// end a block.
	Block, Unblock bool
	// Presence tells that the connector is a Watcher.
	Presence bool
	// Profile tells that the connector is a Profiler.
	Profile bool
	// Places tells that Send carries a place.
	Places bool
	// Live tells that Send carries a live location. The connector is then a
	// Locator.
	Live bool
	// PollAnswers is the most answers of a poll that Send carries. Zero means that
	// the network has no polls. With polls or with Events, the connector is an
	// Answerer.
	PollAnswers int
	// Events tells that Send carries an event with a time.
	Events bool
	// CardReplies tells that a poll and an event can answer a message. If not,
	// such an answer leaves as text.
	CardReplies bool
	// GIFType is the media type of a GIF on the network, for example "video/mp4".
	// The hub changes a picture that moves to it. Empty means that the picture
	// can stay as it is.
	GIFType string
}

// Shows tells if the network shows this card itself.
func (c Capabilities) Shows(x *core.MessageCard) bool {
	return x.Poll != nil && len(x.Poll.Answers) <= c.PollAnswers || x.Event != nil && c.Events && !x.Event.AllDay
}

// CarriesCalendar tells if a calendar file can leave together with a text.
func (c Capabilities) CarriesCalendar() bool { return c.Files && !c.NoCaption && !c.MediaOnly }

// VoiceWithText tells if one message carries a recording together with a text.
func (c Capabilities) VoiceWithText() bool { return !c.NoCaption && !c.NoVoiceCaption }

// Always is the time of a network that has no limit.
const Always time.Duration = math.MaxInt64

// File is a file of a message.
type File struct {
	Name      string
	MediaType string
	Size      int64
	// Voice is true for a recording from a microphone.
	Voice    bool
	Duration time.Duration
	// GIF is true for a video that the network shows as a GIF.
	GIF bool
	// Data is nil when Remote tells how to download the file.
	Data   []byte
	Remote string
	// Once is true for a file that the person sent to open one time. The hub
	// keeps no copy of it. Without Remote, it opens only in the app of the
	// network.
	Once bool
}

// Finder is a connector that finds a person by the phone number.
type Finder interface {
	// FindNumber sends nothing to the person. phone is an international number.
	// The address of the contact is the same as in the messages of the person.
	FindNumber(ctx context.Context, phone string) (Contact, error)
}

// Grouper is a connector of a network with named groups of persons, such as
// "@design" in Slack. Such a group is not a conversation.
type Grouper interface {
	// NamedGroup returns the members without the owner, and how many there are
	// with the owner. The error is ErrUnsupported when the network does not tell
	// them.
	NamedGroup(ctx context.Context, id string) (members []Contact, count int, err error)
}

// Photographer is a connector that gives the photos of the persons.
type Photographer interface {
	// Photo sends nothing to the person. The answer is empty when there is no
	// photo, also when the owner is not permitted to see it.
	Photo(ctx context.Context, r PhotoRequest) (Photo, error)
}

// GroupEditor is a connector that changes a group after its creation.
type GroupEditor interface {
	// ChangeGroup does one change. The members can see it on the network.
	ChangeGroup(ctx context.Context, c GroupChange) error
}

// GroupChange has exactly one change of a group.
type GroupChange struct {
	ConversationID string
	Rename         string // The new title.
	Add, Remove    string // The address of a member.
	Leave          bool
}

// Permits tells if the network has this change.
func (c Capabilities) Permits(x GroupChange) bool {
	return x.Rename != "" && c.RenameGroups || x.Add != "" && c.AddMembers || x.Remove != "" && c.RemoveMembers || x.Leave && c.LeaveGroups
}

// PhotoRequest asks for the photo of a person, or of a group.
type PhotoRequest struct {
	Address string
	// ConversationID is a group. Address is empty then.
	ConversationID string
	// Version is the photo that the hub has already, or empty.
	Version string
}

// Photo is a picture file. Data is empty when Version is the one of the request.
type Photo struct {
	Data    []byte
	Version string
}

// NewPhoto is the answer of a network that gives no version of a photo. The
// version is then a hash of the data.
func NewPhoto(data []byte, r PhotoRequest) Photo {
	if len(data) == 0 {
		return Photo{}
	}
	sum := sha256.Sum256(data)
	p := Photo{Data: data, Version: hex.EncodeToString(sum[:])}
	if p.Version == r.Version {
		p.Data = nil
	}
	return p
}

// Editor is a connector that changes the messages that the owner sent.
type Editor interface {
	// Edit replaces the text of a message. The network can echo it as an event.
	Edit(ctx context.Context, e Edit) error
	// Delete removes a message for everyone. It is not an error if the message
	// is not there now.
	Delete(ctx context.Context, conversationID, externalID string) error
}

// Named is a connector of a network where the person can change the name of the
// account. The address of the account is then an ID that stays.
type Named interface {
	// AccountName returns the present name, or nothing when it is not known.
	AccountName() string
}

// Worker is a connector of a network where the account is in one workspace, or
// in one company.
type Worker interface {
	// Workspace returns its name, or nothing when it is not known.
	Workspace() string
}

// Locator is a connector that moves a live location that the owner sent.
type Locator interface {
	// MoveLive gives the new position, or ends the live location. The network can
	// echo it as an event.
	MoveLive(ctx context.Context, p PositionChanged) error
}

// Answerer is a connector that answers a poll or an event.
type Answerer interface {
	// AnswerCard replaces the last answer of the owner. The network can echo it as
	// an event.
	AnswerCard(ctx context.Context, a Answer) error
}

// Answer is the answer of the owner to a card. No choice takes it back.
type Answer struct {
	ConversationID, ExternalID string
	Card                       core.MessageCard
	Choices                    []int
}

// Edit is a new text for a message of the owner.
type Edit struct {
	ConversationID, ExternalID, Body string
	Mentions                         []Mention // See Outgoing.
}

// CallController is a connector that changes the microphone and the camera of
// the owner in a call.
type CallController interface {
	SetCallMedia(ctx context.Context, callID string, muted, video bool) error
}

// Contact is a person as the network describes them.
type Contact struct {
	Address string
	Name    string
	Phone   string // Optional.
	Email   string // Optional.
}

// Mention is a part of a text that names a person, with its "@".
type Mention struct {
	core.Part
	// Address is the person. It is empty for the other ones.
	Address  string
	Owner    bool
	Everyone bool
	// Group is a group of persons that the network has, see Grouper.
	Group string
}

// ForOwner tells if one of the mentions is for the owner.
func ForOwner(mentions []Mention) bool {
	return slices.ContainsFunc(mentions, func(m Mention) bool { return m.Owner || m.Everyone })
}

// Parts returns the places of the mentions.
func Parts(mentions []Mention) []core.Part {
	out := make([]core.Part, len(mentions))
	for i, m := range mentions {
		out[i] = m.Part
	}
	return out
}

// PlaceMentions removes the marks of core.Mark from a text, and gives each
// mention its place.
func PlaceMentions(text string, mentions []Mention) (string, []Mention) {
	text, parts := core.ReadMarks(text, len(mentions))
	for i, p := range parts {
		mentions[i].Part = p
	}
	return text, mentions
}

// ReplaceMentions writes a new text at each mention, and keeps their places. A
// mention that is not in the text has no effect, and is not in the result.
func ReplaceMentions(text string, mentions []Mention, with func(i int, old string) string) (string, []Mention) {
	mentions = slices.Clone(mentions)
	text, parts := core.ReplaceParts(text, Parts(mentions), with)
	var out []Mention
	for i, p := range parts {
		if p.Length > 0 {
			mentions[i].Part = p
			out = append(out, mentions[i])
		}
	}
	return text, out
}

// ShowLink returns a link with its real address, because a person can hide it
// behind a different text.
func ShowLink(shown, address string) string {
	if strings.Contains(address, strings.TrimSuffix(shown, "...")) {
		return address
	}
	return shown + " (" + address + ")"
}

// Outgoing is one message to send.
type Outgoing struct {
	// Ref is unique for each message. If the network echoes the message, the
	// event must carry the same Ref or the same external ID.
	Ref            string
	ConversationID string
	Body           string
	// ReplyTo is the external ID of the message to answer, or empty.
	ReplyTo string
	Files   []File
	// NewThread starts a new conversation on a network with threads, and does
	// not answer the last message.
	NewThread bool
	// Receivers are the people who get an email, in place of all the people of
	// the conversation. Empty on the other networks.
	Receivers []Receiver
	// Subject is the subject of the discussion, when the network has one.
	Subject string
	// Mentions are in the order of the text. Capabilities tells which ones can
	// be here. The hub gives them only for a group.
	Mentions []Mention
	// Timer is the time after which the messages of the conversation delete
	// themselves, as far as the hub knows. The echo tells the time that the
	// message really has.
	Timer time.Duration
	// Place takes the place of the text and the files. With LiveFor, it is the
	// first position of a live location that ends after this time.
	Place   *core.Place
	LiveFor time.Duration
	// Card takes the place of the text and the files.
	Card *core.MessageCard
}

// Receiver is a person who gets an email.
type Receiver struct {
	// Contact is nil for the owner.
	Contact *Contact
	Copy    bool
}

// Reaction is a change of the reaction of the owner.
type Reaction struct {
	ConversationID, ExternalID, Emoji string
	Remove                            bool
}

// Connector connects Tutti to one network, for one login. All methods are safe
// for concurrent use.
type Connector interface {
	Network() string
	Capabilities() Capabilities

	// Run delivers events to sink until ctx ends or the connection fails. The
	// first event is Connected. After a failure, the hub calls Run again. If
	// sink returns an error, the connector must deliver the same event again, so
	// sink is idempotent.
	Run(ctx context.Context, sink Sink) error

	// OpenDirect returns the ID of the direct conversation with an address. The
	// same address always gives the same ID.
	OpenDirect(ctx context.Context, address string) (string, error)

	// Send returns the ID of the message on the network. After an error, the
	// message is not sent, or its state is unknown. DidNotLeave tells when it is
	// certain.
	Send(ctx context.Context, m Outgoing) (string, error)

	// React adds or removes a reaction. The network can echo it as an event.
	React(ctx context.Context, r Reaction) error

	// MarkRead tells the network that the owner read a conversation, up to a
	// message. The other people can see it.
	MarkRead(ctx context.Context, conversationID, externalID string) error

	// Typing tells the other people that the owner writes now. The network
	// forgets it after some seconds.
	Typing(ctx context.Context, conversationID string) error

	// Download returns the content of a file, from its Remote field.
	Download(ctx context.Context, remote string) ([]byte, error)

	// CreateGroup returns the ID of the new conversation.
	CreateGroup(ctx context.Context, title string, addresses []string) (string, error)

	// PlaceCall starts a call. All later news arrives as CallChanged events
	// with this callID.
	PlaceCall(ctx context.Context, callID, address string) error
	AnswerCall(ctx context.Context, callID string) error
	EndCall(ctx context.Context, callID string) error
}

// Sink receives the events of a connector.
type Sink func(ctx context.Context, e Event) error

// Deliver repeats an event until the hub accepts it.
func Deliver(ctx context.Context, sink Sink, e Event) error {
	for wait := 50 * time.Millisecond; sink(ctx, e) != nil; wait = min(2*wait, 10*time.Second) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	return nil
}

// Event is one of Connected, MessageReceived, MessageEdited, MessageDeleted,
// ReactionChanged, ReactionsCounted, MessagesArrived, MessagesRead, Typing,
// CallReceived, CallChanged, PhotoChanged, TimerChanged, BlocksChanged, PresenceChanged,
// PositionChanged, CardAnswered, or CardCounted.
type Event interface{ event() }

// Connected tells that the login succeeded.
type Connected struct{}

// Conversation describes where a message is.
type Conversation struct {
	ID string
	// Peer is the other person of a direct conversation, and nil for a group.
	Peer *Contact
	// Title and Members describe a group. Members excludes the owner.
	Title   string
	Members []Contact
	// Partial tells that the group has more people than Members.
	Partial bool
}

// MessageReceived is a message from another person, or a message that the owner
// wrote in the native app.
type MessageReceived struct {
	Conversation Conversation
	// Sender is nil when the owner wrote the message.
	Sender     *Contact
	ExternalID string
	Ref        string
	Body       string
	At         time.Time
	// ReplyTo is the external ID of the question, or empty.
	ReplyTo string
	// Quote is the question, when the network gives it together with the answer.
	Quote *Quote
	// InChat is true when the network shows a reply also outside of its thread.
	InChat bool
	// Mentioned is true when the network tells that the message is for the
	// owner: it has the name of the owner, or it answers the owner.
	Mentioned bool
	// Mentions tells where the text names a person. The hub writes the name that
	// it knows there, so the text can have a number.
	Mentions []Mention
	// ForwardedFrom is the name of the first author of a forwarded message.
	ForwardedFrom string
	Files         []File
	// Subject and Receivers are for an email. Receivers is empty in a direct
	// conversation.
	Subject   string
	Receivers []Receiver
	// Seen is true when the owner read the message in a different app.
	Seen bool
	// Notice is true when the connector wrote the text, and Sender is nil. It
	// does not tell that the owner read the other messages.
	Notice bool
	// Timer is the time after which the message deletes itself. Zero means
	// never, or that the network did not tell it.
	Timer time.Duration
	// Place is set when the message is a place. The body is then empty.
	Place *core.Place
	// LiveUntil is the end of a live location. It is zero for a place that stays.
	LiveUntil time.Time
	// Card is set when the message is a poll, an event, or contacts. The body is
	// then empty.
	Card *core.MessageCard
}

// CardAnswered is the complete answer of a person to a poll or an event. Without
// a choice, the person took it back.
type CardAnswered struct {
	ConversationID, ExternalID string
	// From is nil when the owner answered.
	From    *Contact
	Choices []int
	At      time.Time
}

// CardCounted tells how many people selected each choice, with the owner and
// with the people that the network names.
type CardCounted struct {
	ConversationID, ExternalID string
	Counts                     []int
	People                     int
}

// Quote is a question as an answer shows it. The hub uses it only when it does
// not have the message.
type Quote struct {
	Body   string
	Author string // Empty when nobody knows it.
	Mine   bool   // The owner wrote it.
}

// PositionChanged is a new position of a live location, or its end.
type PositionChanged struct {
	ConversationID, ExternalID string
	Place                      core.Place
	Ended                      bool // Place has no meaning then.
	At                         time.Time
}

// ReactionChanged is a new reaction, or a reaction that a person removed.
type ReactionChanged struct {
	ConversationID, ExternalID string
	// From is nil when the owner reacted in the native app.
	From    *Contact
	Emoji   string
	Removed bool
	At      time.Time
}

// ReactionsCounted tells how many people put each emoji on a message, with the
// owner and with the people that the network names. It comes after their
// ReactionChanged, and only from a network that does not name each person.
type ReactionsCounted struct {
	ConversationID, ExternalID string
	Counts                     map[string]int
}

// MessageEdited replaces the text of a message.
type MessageEdited struct {
	ConversationID, ExternalID, Body string
	At                               time.Time
	Mentions                         []Mention // See MessageReceived.
}

// MessageDeleted removes the text of a message.
type MessageDeleted struct {
	ConversationID, ExternalID string
	At                         time.Time
}

// MessagesArrived tells that the messages of the owner are on the device of a
// person, up to a message.
type MessagesArrived struct {
	ConversationID, ExternalID string
	// Only is true when the network tells it about this message alone.
	Only bool
	// From is the member of a group. It is nil when the network does not tell it.
	From *Contact
	At   time.Time
}

// MessagesRead tells that a person read a conversation, up to a message.
type MessagesRead struct {
	ConversationID, ExternalID string
	// SentAt is the time of the message, when the network tells it. The hub
	// needs it for a message that it does not have, such as a new group name.
	SentAt time.Time
	// From is the member of a group. It is nil when the network does not tell it.
	From *Contact
	// ByOwner is true when the owner read it in the native app.
	ByOwner bool
	At      time.Time
}

// Typing tells that a person writes a message now.
type Typing struct {
	ConversationID string
	From           Contact
}

// CallReceived is a new incoming call. CallID is unique across all networks.
type CallReceived struct {
	CallID string
	From   Contact
	At     time.Time
}

// CallChanged is a new state of a call.
type CallChanged struct {
	CallID string
	State  core.CallState
	Error  string
	At     time.Time
}

// PhotoChanged tells that a person or a group has a different photo, or none.
// The hub then asks for it with the usual limits. A network that does not tell
// it gets the new photo some days later.
type PhotoChanged struct {
	Address string
	// ConversationID is a group. Address is empty then.
	ConversationID string
}

func (Connected) event()       {}
func (MessageReceived) event() {}
func (MessageEdited) event()   {}
func (MessageDeleted) event()  {}
func (ReactionChanged) event() {}

func (ReactionsCounted) event() {}
func (MessagesArrived) event()  {}
func (MessagesRead) event()     {}
func (Typing) event()           {}
func (CallReceived) event()     {}
func (CallChanged) event()      {}
func (PhotoChanged) event()     {}
func (PositionChanged) event()  {}
func (CardAnswered) event()     {}
func (CardCounted) event()      {}
