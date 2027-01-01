// Package fake simulates a network. It needs no account, so agents and tests
// can use every feature of Tutti.
package fake

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// Sent is a message that left on the network.
type Sent struct {
	Network        string
	ConversationID string
	To             []string
	Body           string
	Group          bool
	ExternalID     string
	ReplyTo        string
	Files          []string
	Data           [][]byte // The content of each file.
	NewThread      bool
	Copy           []string // The part of To that only gets a copy.
	Names          []string // The names in the header of an email.
	Subject        string
	Mentions       []connector.Mention
	Place          *core.Place
	LiveFor        time.Duration
	Card           *core.MessageCard
}

// Log records the messages of all the fake networks in order.
type Log struct {
	mu   sync.Mutex
	sent []Sent
	// signals holds the receipts, the typing signals, and the changes of the
	// messages.
	signals []string
}

func (l *Log) signal(network, kind, conversationID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.signals = append(l.signals, network+" "+kind+" "+conversationID)
}

// Signals returns the receipts, the typing signals, and the changes of the
// messages that left.
func (l *Log) Signals() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.signals...)
}

func (l *Log) add(s Sent) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sent = append(l.sent, s)
}

// All returns a copy of the log.
func (l *Log) All() []Sent {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Sent(nil), l.sent...)
}

type group struct {
	title   string
	members []connector.Contact
}

// Network is one simulated network.
type Network struct {
	connector.Period

	id   string
	name string // The name in the log.
	caps connector.Capabilities
	log  *Log
	// AnswerAfter is the time before a simulated person answers a call.
	answerAfter time.Duration
	events      chan connector.Event

	mu       sync.Mutex
	sendErr  string
	notSent  bool // It is certain that nothing left after sendErr.
	delay    time.Duration
	groups   map[string]group
	contacts map[string]connector.Contact
	calls    map[string]context.CancelFunc
	files    map[string][]byte
	old      []connector.MessageReceived // The history, the oldest first.
	broken   error                       // Not nil when there is no connection.
	changed  chan struct{}               // Closed when broken changes.
	photos   map[string]connector.Photo
	hold     chan struct{} // Not nil while the downloads wait.
	waiting  int           // The downloads that started.
	timers   map[string]time.Duration
	blocked  []connector.Contact
	online   map[string]connector.Presence
	profile  connector.Profile
}

var (
	_ connector.Connector      = (*Network)(nil)
	_ connector.Editor         = (*Network)(nil)
	_ connector.Historian      = (*Network)(nil)
	_ connector.CallController = (*Network)(nil)
	_ connector.TimerSetter    = (*Network)(nil)
	_ connector.Blocker        = (*Network)(nil)
	_ connector.Watcher        = (*Network)(nil)
	_ connector.Profiler       = (*Network)(nil)
	_ connector.Locator        = (*Network)(nil)
	_ connector.Answerer       = (*Network)(nil)
	_ connector.Grouper        = (*Network)(nil)
)

// New creates a network. All networks that share a log appear in one order.
func New(id string, caps connector.Capabilities, log *Log, answerAfter time.Duration) *Network {
	return &Network{
		id: id, name: id, caps: caps, log: log, answerAfter: answerAfter,
		events:   make(chan connector.Event, 256),
		groups:   map[string]group{},
		contacts: map[string]connector.Contact{},
		calls:    map[string]context.CancelFunc{},
		files:    map[string][]byte{},
		changed:  make(chan struct{}),
		photos:   map[string]connector.Photo{},
		timers:   map[string]time.Duration{},
		online:   map[string]connector.Presence{},
		profile:  connector.Profile{Name: "Owner", Status: "Hello", CanName: true, CanStatus: true, CanPhoto: true, MaxStatus: 70},
	}
}

// Second returns a second account on the same network. The log shows it as
// "network:address".
func (n *Network) Second(address string) *Network {
	out := New(n.id, n.caps, n.log, n.answerAfter)
	out.name += ":" + address
	return out
}

// Defaults returns one fake for each network of Tutti.
func Defaults(answerAfter time.Duration) ([]*Network, *Log) {
	log := &Log{}
	const day = 24 * time.Hour
	caps := map[string]connector.Capabilities{
		"whatsapp": {Places: true, PollAnswers: 12, Events: true, CardReplies: true, Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, Calls: true, Mute: true, Video: true, Files: true, NoVoiceCaption: true, Reactions: true, OneReaction: true, Replies: true, TellsReceived: true, TellsRead: true, Receipts: true, Typing: true, Numbers: true, Mentions: true, Everyone: true, EditFor: 15 * time.Minute, DeleteFor: 60 * time.Hour, Timed: true, Timers: []time.Duration{day, 7 * day, 90 * day}, Block: true, Unblock: true, Profile: true},
		"signal":   {PollAnswers: 10, Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, Groups: true, Files: true, Reactions: true, OneReaction: true, Replies: true, TellsReceived: true, TellsRead: true, Receipts: true, Typing: true, Numbers: true, Mentions: true, EditFor: 24 * time.Hour, DeleteFor: 24 * time.Hour, Timed: true, Timers: []time.Duration{time.Hour, day, 7 * day}, TimerAfterRead: true, Block: true, Unblock: true, Profile: true},
		"sms":      {Photos: true, History: true, Calls: true, Mute: true, TellsReceived: true, Numbers: true},
		"telegram": {FillsClear: true, PollAnswers: 10, CardReplies: true, Places: true, Live: true, Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, Calls: true, Mute: true, Files: true, Reactions: true, OneReaction: true, Replies: true, TellsRead: true, Receipts: true, Typing: true, Numbers: true, Mentions: true, EditFor: 48 * time.Hour, DeleteFor: connector.Always, Timed: true, Timers: []time.Duration{day, 7 * day, 30 * day}, Block: true, Unblock: true, Presence: true, Profile: true},
		"email":    {History: true, Files: true, Replies: true, Threads: true},
		"slack":    {NamedGroups: true, Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, Files: true, Reactions: true, Replies: true, Threads: true, Typing: true, Mentions: true, Everyone: true, EditFor: connector.Always, DeleteFor: connector.Always, Presence: true},
		"teams":    {Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, Files: true, Reactions: true, Replies: true, Threads: true, TellsRead: true, Receipts: true, Typing: true, Mentions: true, Everyone: true, EditFor: connector.Always, DeleteFor: connector.Always},
		"imessage": {History: true, Files: true, OneFile: true, NoCaption: true, TellsReceived: true, TellsRead: true, Numbers: true},
		"linkedin": {Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, History: true, Files: true, Reactions: true, Replies: true, TellsRead: true, Receipts: true, Typing: true, EditFor: time.Hour, DeleteFor: time.Hour, Block: true},
		"zulip":    {Photos: true, History: true, Groups: true, Files: true, Reactions: true, Replies: true, Threads: true, Receipts: true, Typing: true, Mentions: true, Everyone: true, EditFor: 10 * time.Minute, DeleteFor: 10 * time.Minute},
		"irc":      {History: true},
		"gvoice":   {Photos: true, History: true, Groups: true, Files: true, OneFile: true, Numbers: true},
		"x":        {Photos: true, History: true, Files: true, OneFile: true, Reactions: true, Replies: true, TellsRead: true, Receipts: true, Typing: true},
		"instagram": {
			Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, VoiceType: "audio/mp4", Files: true, OneFile: true, NoCaption: true, Reactions: true, OneReaction: true, Replies: true, TellsRead: true, Receipts: true, Typing: true, Mentions: true, Everyone: true, EditFor: 15 * time.Minute, DeleteFor: connector.Always, Timed: true, Block: true, Unblock: true,
		},
		"messenger": {
			Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, VoiceType: "audio/mp4", Files: true, OneFile: true, NoCaption: true, Reactions: true, OneReaction: true, Replies: true, TellsReceived: true, TellsRead: true, Receipts: true, Typing: true, Mentions: true, Everyone: true, EditFor: 15 * time.Minute, DeleteFor: connector.Always,
		},
		"bluesky": {Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, Reactions: true, Replies: true, Receipts: true, OwnReceipts: true, Mentions: true},
		"googlechat": {
			Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, Groups: true, Files: true, OneFile: true, Reactions: true, Replies: true, TellsRead: true, Receipts: true, Typing: true, Mentions: true, Everyone: true, EditFor: connector.Always, DeleteFor: connector.Always,
		},
		"discord": {
			Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, Files: true, Reactions: true, Replies: true, Receipts: true, OwnReceipts: true, Typing: true, Mentions: true, Everyone: true, EditFor: connector.Always, DeleteFor: connector.Always, Block: true, Unblock: true,
		},
	}
	var out []*Network
	for _, n := range core.Networks {
		out = append(out, New(n.ID, caps[n.ID], log, answerAfter))
	}
	return out, log
}

// Network implements connector.Connector.
func (n *Network) Network() string { return n.id }

// Workspace implements connector.Worker.
func (n *Network) Workspace() string {
	return map[string]string{"slack": "Northlight", "teams": "Halden AG"}[n.id]
}

// Capabilities implements connector.Connector.
func (n *Network) Capabilities() connector.Capabilities { return n.caps }

// Run implements connector.Connector.
func (n *Network) Run(ctx context.Context, sink connector.Sink) error {
	if _, problem := n.health(); problem != nil {
		return problem
	}
	if err := sink(ctx, connector.Connected{}); err != nil {
		return err
	}
	for _, e := range n.recent() {
		if err := deliver(ctx, sink, e); err != nil {
			return err
		}
	}
	for {
		changed, problem := n.health()
		if problem != nil {
			return problem
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		case e := <-n.events:
			if err := deliver(ctx, sink, e); err != nil {
				return err
			}
		}
	}
}

func directID(address string) string { return "direct:" + address }

// OpenDirect implements connector.Connector.
func (n *Network) OpenDirect(_ context.Context, address string) (string, error) {
	return directID(address), nil
}

// NamedGroup implements connector.Grouper. Each group of AddGroup is also one that
// a message can name, and the owner is in none of them.
func (n *Network) NamedGroup(_ context.Context, id string) ([]connector.Contact, int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.broken != nil {
		return nil, 0, n.broken
	}
	g, ok := n.groups[id]
	if !ok || !n.caps.NamedGroups {
		return nil, 0, connector.ErrUnsupported
	}
	return g.members, len(g.members), nil
}

// FindNumber implements connector.Finder. A number that ends with 0404 does not
// use the network.
func (n *Network) FindNumber(_ context.Context, phone string) (connector.Contact, error) {
	if !n.caps.Numbers {
		return connector.Contact{}, connector.ErrUnsupported
	}
	if strings.HasSuffix(phone, "0404") {
		return connector.Contact{}, fmt.Errorf("%s does not use %s", phone, core.Label(n.id))
	}
	return connector.Contact{Address: phone, Phone: phone}, nil
}

// SetPhoto changes the photo of a person or of a group. nil means no photo.
func (n *Network) SetPhoto(address string, data []byte) error {
	if !n.caps.Photos {
		return connector.ErrUnsupported
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.photos[address] = connector.Photo{Data: data, Version: uuid.NewString()}
	return nil
}

// TellPhoto tells the hub that a person or a group changed the photo, as some
// networks do. Without it, the hub sees the change some days later.
func (n *Network) TellPhoto(address string) {
	n.mu.Lock()
	_, group := n.groups[address]
	n.mu.Unlock()
	if group {
		n.Emit(connector.PhotoChanged{ConversationID: address})
		return
	}
	n.Emit(connector.PhotoChanged{Address: address})
}

// Photo implements connector.Photographer.
func (n *Network) Photo(_ context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.sendErr != "" {
		return connector.Photo{}, errors.New(n.sendErr)
	}
	p := n.photos[r.Address+r.ConversationID]
	switch {
	case !n.caps.Photos:
		return connector.Photo{}, connector.ErrUnsupported
	case len(p.Data) == 0:
		return connector.Photo{}, nil
	case p.Version == r.Version:
		p.Data = nil
	}
	return p, nil
}

// SetBehavior makes later sends fail (when sendErr is not empty) or wait.
func (n *Network) SetBehavior(sendErr string, delay time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sendErr, n.delay = sendErr, delay
}

// SetNotSent makes it certain, or not, that a message that failed did not leave.
func (n *Network) SetNotSent(certain bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notSent = certain
}

// Send implements connector.Connector. Like many real networks, it echoes the
// message back as an event.
func (n *Network) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	n.mu.Lock()
	sendErr, delay, notSent := n.sendErr, n.delay, n.notSent
	g, isGroup := n.groups[m.ConversationID]
	n.mu.Unlock()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(delay):
	}
	if sendErr != "" && notSent {
		return "", connector.NotSent(errors.New(sendErr))
	}
	if sendErr != "" {
		return "", errors.New(sendErr)
	}
	if _, problem := n.health(); problem != nil {
		return "", connector.NotSent(problem)
	}
	sent := Sent{Network: n.name, ConversationID: m.ConversationID, Body: m.Body, Group: isGroup, ReplyTo: m.ReplyTo, NewThread: m.NewThread, Subject: m.Subject, Mentions: m.Mentions, Place: m.Place, LiveFor: m.LiveFor, Card: m.Card}
	if m.LiveFor > 0 && !n.caps.Live || m.Place != nil && !n.caps.Places || m.Card != nil && (!n.caps.Shows(m.Card) || m.ReplyTo != "" && !n.caps.CardReplies) {
		return "", connector.ErrUnsupported
	}
	if len(m.Files) > 0 && !n.caps.Files {
		return "", connector.ErrUnsupported
	}
	files := make([]connector.File, len(m.Files))
	for i, f := range m.Files {
		files[i] = n.store(f)
		sent.Files = append(sent.Files, f.Name)
		sent.Data = append(sent.Data, f.Data)
	}
	conv := connector.Conversation{ID: m.ConversationID}
	if isGroup {
		conv.Title, conv.Members = g.title, g.members
		for _, c := range g.members {
			sent.To = append(sent.To, c.Address)
		}
	} else {
		address, ok := strings.CutPrefix(m.ConversationID, "direct:")
		if !ok {
			return "", fmt.Errorf("unknown conversation %q", m.ConversationID)
		}
		peer := n.contact(address)
		conv.Peer, sent.To = &peer, []string{address}
	}
	if len(m.Receivers) > 0 {
		sent.To = nil
		for _, r := range m.Receivers {
			sent.To, sent.Names = append(sent.To, r.Contact.Address), append(sent.Names, r.Contact.Name)
			if r.Copy {
				sent.Copy = append(sent.Copy, r.Contact.Address)
			}
		}
	}
	id := uuid.NewString()
	sent.ExternalID = id
	n.log.add(sent)
	echo := connector.MessageReceived{
		Conversation: conv, ExternalID: id, Ref: m.Ref, Body: m.Body, At: time.Now(),
		ReplyTo: m.ReplyTo, Files: files, Mentions: m.Mentions, Timer: n.timer(m.ConversationID), Place: m.Place, Card: m.Card,
	}
	if m.LiveFor > 0 {
		echo.LiveUntil = echo.At.Add(m.LiveFor)
	}
	n.events <- echo
	return id, nil
}

// MoveLive implements connector.Locator.
func (n *Network) MoveLive(_ context.Context, p connector.PositionChanged) error {
	if !n.caps.Live {
		return connector.ErrUnsupported
	}
	if err := n.problem(); err != nil {
		return err
	}
	what := fmt.Sprintf("move %.4f,%.4f", p.Place.Latitude, p.Place.Longitude)
	if p.Ended {
		what = "stop"
	}
	n.log.signal(n.name, what, p.ConversationID)
	p.At = time.Now()
	n.events <- p
	return nil
}

// AnswerCard implements connector.Answerer.
func (n *Network) AnswerCard(_ context.Context, a connector.Answer) error {
	if !n.caps.Shows(&a.Card) {
		return connector.ErrUnsupported
	}
	if err := n.problem(); err != nil {
		return err
	}
	n.log.signal(n.name, fmt.Sprintf("answer %v", a.Choices), a.ConversationID)
	n.events <- connector.CardAnswered{ConversationID: a.ConversationID, ExternalID: a.ExternalID, Choices: a.Choices, At: time.Now()}
	return nil
}

// store keeps the content of a file, as the server of a network does.
func (n *Network) store(f connector.File) connector.File {
	n.mu.Lock()
	defer n.mu.Unlock()
	f.Remote, f.Size = uuid.NewString(), int64(len(f.Data))
	n.files[f.Remote], f.Data = f.Data, nil
	return f
}

// HoldDownloads makes each download wait, as a slow network does. started
// tells how many downloads began, and release lets them all continue.
func (n *Network) HoldDownloads() (started func() int, release func()) {
	n.mu.Lock()
	defer n.mu.Unlock()
	hold := make(chan struct{})
	n.hold, n.waiting = hold, 0
	started = func() int {
		n.mu.Lock()
		defer n.mu.Unlock()
		return n.waiting
	}
	return started, func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.hold = nil
		close(hold)
	}
}

// Download implements connector.Connector.
func (n *Network) Download(_ context.Context, remote string) ([]byte, error) {
	n.mu.Lock()
	hold := n.hold
	n.waiting++
	n.mu.Unlock()
	if hold != nil {
		<-hold
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	data, ok := n.files[remote]
	if !ok {
		return nil, errors.New("the file is not on the network")
	}
	return data, nil
}

// RefusedEmoji is a reaction that no simulated network accepts.
const RefusedEmoji = "🚱"

// React implements connector.Connector.
func (n *Network) React(_ context.Context, r connector.Reaction) error {
	if !n.caps.Reactions {
		return connector.ErrUnsupported
	}
	if err := n.problem(); err != nil {
		return err
	}
	if r.Emoji == RefusedEmoji {
		return errors.New("this emoji is unknown")
	}
	n.events <- connector.ReactionChanged{
		ConversationID: r.ConversationID, ExternalID: r.ExternalID, Emoji: r.Emoji, Removed: r.Remove, At: time.Now(),
	}
	return nil
}

func (n *Network) problem() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.sendErr != "" {
		return errors.New(n.sendErr)
	}
	return nil
}

// Edit implements connector.Editor.
func (n *Network) Edit(_ context.Context, e connector.Edit) error {
	if n.caps.EditFor == 0 {
		return connector.ErrUnsupported
	}
	if err := n.problem(); err != nil {
		return err
	}
	n.log.signal(n.name, "edit", e.ConversationID+" "+e.Body)
	n.events <- connector.MessageEdited{ConversationID: e.ConversationID, ExternalID: e.ExternalID, Body: e.Body, Mentions: e.Mentions, At: time.Now()}
	return nil
}

// Delete implements connector.Editor.
func (n *Network) Delete(_ context.Context, conversationID, externalID string) error {
	if n.caps.DeleteFor == 0 {
		return connector.ErrUnsupported
	}
	if err := n.problem(); err != nil {
		return err
	}
	n.log.signal(n.name, "delete", conversationID)
	n.events <- connector.MessageDeleted{ConversationID: conversationID, ExternalID: externalID, At: time.Now()}
	return nil
}

// MarkRead implements connector.Connector.
func (n *Network) MarkRead(_ context.Context, conversationID, _ string) error {
	if !n.caps.Receipts {
		return connector.ErrUnsupported
	}
	n.log.signal(n.name, "read", conversationID)
	return nil
}

// Typing implements connector.Connector.
func (n *Network) Typing(_ context.Context, conversationID string) error {
	if !n.caps.Typing {
		return connector.ErrUnsupported
	}
	n.log.signal(n.name, "typing", conversationID)
	return nil
}

// ReceiveTyping simulates a person who writes. An empty groupID means the
// direct conversation.
func (n *Network) ReceiveTyping(address, groupID string) {
	conversationID := groupID
	if conversationID == "" {
		conversationID = directID(address)
	}
	n.events <- connector.Typing{ConversationID: conversationID, From: connector.Contact{Address: address}}
}

func (n *Network) contact(address string) connector.Contact {
	n.mu.Lock()
	defer n.mu.Unlock()
	if c, ok := n.contacts[address]; ok {
		return c
	}
	return connector.Contact{Address: address, Name: address}
}

func (n *Network) remember(c connector.Contact) connector.Contact {
	n.mu.Lock()
	defer n.mu.Unlock()
	if c.Name == "" {
		c.Name = c.Address
		if old, ok := n.contacts[c.Address]; ok {
			return old
		}
	}
	n.contacts[c.Address] = c
	return c
}

// CreateGroup implements connector.Connector.
func (n *Network) CreateGroup(_ context.Context, title string, addresses []string) (string, error) {
	members := make([]connector.Contact, len(addresses))
	for i, a := range addresses {
		members[i] = n.contact(a)
	}
	return n.AddGroup(title, members)
}

// ChangeGroup implements connector.GroupEditor.
func (n *Network) ChangeGroup(_ context.Context, c connector.GroupChange) error {
	if !n.caps.Permits(c) {
		return connector.ErrUnsupported
	}
	added := n.contact(c.Add)
	n.mu.Lock()
	defer n.mu.Unlock()
	g, ok := n.groups[c.ConversationID]
	is := func(address string) func(connector.Contact) bool {
		return func(m connector.Contact) bool { return m.Address == address }
	}
	switch {
	case n.sendErr != "":
		return errors.New(n.sendErr)
	case !ok:
		return fmt.Errorf("unknown group %q", c.ConversationID)
	case c.Rename != "":
		g.title = c.Rename
	case c.Add != "":
		g.members = append(slices.DeleteFunc(slices.Clone(g.members), is(c.Add)), added)
	case c.Remove != "":
		g.members = slices.DeleteFunc(slices.Clone(g.members), is(c.Remove))
	case c.Leave:
		delete(n.groups, c.ConversationID)
		return nil
	}
	n.groups[c.ConversationID] = g
	return nil
}

// AddGroup simulates a group that exists already.
func (n *Network) AddGroup(title string, members []connector.Contact) (string, error) {
	if !n.caps.Groups {
		return "", connector.ErrUnsupported
	}
	for i := range members {
		members[i] = n.remember(members[i])
	}
	id := "group:" + uuid.NewString()
	n.mu.Lock()
	defer n.mu.Unlock()
	n.groups[id] = group{title: title, members: members}
	return id, nil
}

// Receive simulates a message from another person. An empty groupID means the
// direct conversation.
func (n *Network) Receive(from connector.Contact, groupID, body string) (connector.MessageReceived, error) {
	return n.ReceiveMessage(from, groupID, connector.MessageReceived{Body: body, At: time.Now()})
}

// ReceiveMessage is Receive with files, a question, or a time.
func (n *Network) ReceiveMessage(from connector.Contact, groupID string, e connector.MessageReceived) (connector.MessageReceived, error) {
	e, err := n.complete(from, groupID, e)
	if err == nil {
		n.events <- e
	}
	return e, err
}

func (n *Network) conversation(peer connector.Contact, groupID string) (connector.Conversation, error) {
	if groupID == "" {
		return connector.Conversation{ID: directID(peer.Address), Peer: &peer}, nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	g, ok := n.groups[groupID]
	if !ok {
		return connector.Conversation{}, fmt.Errorf("unknown group %q", groupID)
	}
	return connector.Conversation{ID: groupID, Title: g.title, Members: g.members}, nil
}

// ReceiveMail simulates an email to the owner and to other people. The same
// people are always the same conversation. The receivers of e have the owner, or
// nobody when the owner gets a hidden copy.
func (n *Network) ReceiveMail(from connector.Contact, to, copies []connector.Contact, e connector.MessageReceived) (connector.MessageReceived, error) {
	members := []connector.Contact{n.remember(from)}
	for i, c := range slices.Concat(to, copies) {
		c = n.remember(c)
		members = append(members, c)
		e.Receivers = append(e.Receivers, connector.Receiver{Contact: &c, Copy: i >= len(to)})
	}
	addresses := make([]string, len(members))
	for i, m := range members {
		addresses[i] = m.Address
	}
	slices.Sort(addresses)
	id := "group:" + strings.Join(addresses, ",")
	n.mu.Lock()
	n.groups[id] = group{title: e.Subject, members: members}
	n.mu.Unlock()
	return n.ReceiveMessage(from, id, e)
}

// Emit delivers any event, for example to repeat one.
func (n *Network) Emit(e connector.Event) { n.events <- e }

// PlaceCall implements connector.Connector. The person answers after a delay.
func (n *Network) PlaceCall(_ context.Context, callID, _ string) error {
	if !n.caps.Calls {
		return connector.ErrUnsupported
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.sendErr != "" {
		return errors.New(n.sendErr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	n.calls[callID] = cancel
	go func() {
		select {
		case <-ctx.Done():
		case <-time.After(n.answerAfter):
			n.events <- connector.CallChanged{CallID: callID, State: core.Connected, At: time.Now()}
		}
	}()
	return nil
}

// ReceiveCall simulates an incoming call.
func (n *Network) ReceiveCall(from connector.Contact) (string, error) {
	if !n.caps.Calls {
		return "", connector.ErrUnsupported
	}
	from = n.remember(from)
	id := uuid.NewString()
	n.mu.Lock()
	n.calls[id] = func() {}
	n.mu.Unlock()
	n.events <- connector.CallReceived{CallID: id, From: from, At: time.Now()}
	return id, nil
}

// AnswerCall implements connector.Connector.
func (n *Network) AnswerCall(_ context.Context, callID string) error {
	n.mu.Lock()
	_, ok := n.calls[callID]
	n.mu.Unlock()
	if !ok {
		return fmt.Errorf("unknown call %q", callID)
	}
	n.events <- connector.CallChanged{CallID: callID, State: core.Connected, At: time.Now()}
	return nil
}

// SetCallMedia implements connector.CallController. A simulated call has no
// sound and no picture, so only the state changes.
func (n *Network) SetCallMedia(_ context.Context, callID string, _, _ bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, ok := n.calls[callID]; !ok {
		return fmt.Errorf("unknown call %q", callID)
	}
	return nil
}

// EndCall implements connector.Connector.
func (n *Network) EndCall(_ context.Context, callID string) error {
	n.mu.Lock()
	cancel, ok := n.calls[callID]
	delete(n.calls, callID)
	n.mu.Unlock()
	if !ok {
		return fmt.Errorf("unknown call %q", callID)
	}
	cancel()
	n.events <- connector.CallChanged{CallID: callID, State: core.Ended, At: time.Now()}
	return nil
}
