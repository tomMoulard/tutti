package bluesky

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	pageSize = "100"
	// At each start, Tutti reads the last messages again. The hub ignores what
	// it has already. The second number is for a longer period.
	usualChats, longChats       = 50, 300
	usualMessages, longMessages = 100, 1000
	// cursorMark is before a cursor of Bluesky in the place of a message.
	cursorMark = "cursor:"
)

// poll is the time between two looks. Bluesky sends no events, and its own app
// also looks each four seconds in an open chat. A test changes it.
var poll = 5 * time.Second

// kind is the type of an object, such as "chat.bsky.convo.defs#messageView".
type kind string

func (k kind) is(name string) bool { return strings.HasSuffix(string(k), "#"+name) }

type convo struct {
	ID      string    `json:"id"`
	Members []profile `json:"members"`
	Last    *message  `json:"lastMessage"`
	Unread  int       `json:"unreadCount"`
	Details struct {
		Kind kind   `json:"$type"`
		Name string `json:"name"`
	} `json:"kind"`
}

type sender struct {
	DID string `json:"did"`
}

type message struct {
	Kind      kind       `json:"$type"`
	ID        string     `json:"id"`
	Text      string     `json:"text"`
	Facets    []facet    `json:"facets"`
	Embed     *embed     `json:"embed"`
	Reactions []reaction `json:"reactions"`
	ReplyTo   *message   `json:"replyTo"`
	Sender    sender     `json:"sender"`
	SentAt    time.Time  `json:"sentAt"`
}

// hasText is false for a message that the owner deleted, and for one that tells
// about a change of the group.
func (m message) hasText() bool { return m.Kind.is("messageView") }

type reaction struct {
	Value  string    `json:"value"`
	Sender sender    `json:"sender"`
	At     time.Time `json:"createdAt"`
}

// change is one entry of the log of the account.
type change struct {
	Kind     kind      `json:"$type"`
	Rev      string    `json:"rev"`
	ConvoID  string    `json:"convoId"`
	Message  message   `json:"message"`
	Reaction reaction  `json:"reaction"`
	People   []profile `json:"relatedProfiles"`
}

type changes struct {
	Cursor string   `json:"cursor"`
	Logs   []change `json:"logs"`
}

// log returns the changes after a cursor. Without one, it returns the cursor of
// the present time.
func (c *Connector) log(ctx context.Context, cursor string) (changes, error) {
	query := url.Values{}
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	var out changes
	err := c.read(ctx, "chat.bsky.convo.getLog", query, &out)
	return out, err
}

// Run implements connector.Connector. The log starts before the history, so no
// message is lost between the two.
func (c *Connector) Run(ctx context.Context, sink connector.Sink) error {
	start, err := c.log(ctx, "")
	if err != nil {
		return err
	}
	if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
		return err
	}
	recent, err := c.readHistory(ctx, sink)
	if err != nil {
		return fmt.Errorf("read the last messages: %w", err)
	}
	for last := start.Cursor; ; {
		next, err := c.log(ctx, last)
		if err != nil {
			return err
		}
		before := last
		for _, e := range next.Logs {
			if e.Rev <= last {
				continue
			}
			last = e.Rev
			if e.Kind.is("logCreateMessage") && recent[e.Message.ID] {
				continue // The history had it.
			}
			if err := c.receive(ctx, sink, e); err != nil {
				return err
			}
		}
		if last != before {
			continue // The log can have a next page.
		}
		if err := sleep(ctx, poll); err != nil {
			return err
		}
	}
}

func (c *Connector) receive(ctx context.Context, sink connector.Sink, e change) error {
	c.meet(e.People)
	switch {
	case e.Kind.is("logCreateMessage"):
		return c.deliver(ctx, sink, e.ConvoID, e.Message, false)
	case e.Kind.is("logAddReaction"), e.Kind.is("logRemoveReaction"):
		r := c.reactionEvent(ctx, e.ConvoID, e.Message.ID, e.Reaction)
		if r.Removed = e.Kind.is("logRemoveReaction"); r.Removed {
			r.At = time.Now()
		}
		return connector.Deliver(ctx, sink, r)
	case e.Kind.is("logReadConvo"):
		return connector.Deliver(ctx, sink, connector.MessagesRead{ConversationID: e.ConvoID, ExternalID: e.Message.ID, SentAt: e.Message.SentAt, ByOwner: true, At: time.Now()})
	case e.Kind.is("logAddMember"), e.Kind.is("logRemoveMember"), e.Kind.is("logMemberJoin"), e.Kind.is("logMemberLeave"), e.Kind.is("logEditGroup"):
		c.forget(e.ConvoID)
	}
	// A deletion in Bluesky is for the owner only, so the message stays in Tutti.
	return nil
}

// forget makes Tutti read the name and the people of a group again.
func (c *Connector) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.places, id)
}

// keep remembers a direct conversation and its person. Bluesky gives only some
// of the people of a group here.
func (c *Connector) keep(v convo) {
	c.meet(v.Members)
	if v.Details.Kind.is("groupConvo") {
		return
	}
	peer := profile{DID: c.session().DID} // A note of the owner has nobody else.
	for _, p := range v.Members {
		if p.DID != peer.DID || len(v.Members) == 1 {
			peer = p
			break
		}
	}
	contact := peer.contact()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.direct[peer.DID] = v.ID
	c.places[v.ID] = connector.Conversation{ID: v.ID, Peer: &contact}
}

// conversation describes a conversation.
func (c *Connector) conversation(ctx context.Context, id string) (connector.Conversation, error) {
	known := func() (connector.Conversation, bool) {
		c.mu.Lock()
		defer c.mu.Unlock()
		place, ok := c.places[id]
		return place, ok
	}
	if place, ok := known(); ok {
		return place, nil
	}
	var out struct{ Convo convo }
	if err := c.read(ctx, "chat.bsky.convo.getConvo", url.Values{"convoId": {id}}, &out); err != nil {
		return connector.Conversation{}, err
	}
	c.keep(out.Convo)
	if place, ok := known(); ok {
		return place, nil
	}
	members, err := c.members(ctx, id)
	if err != nil {
		return connector.Conversation{}, err
	}
	place := connector.Conversation{ID: id, Title: out.Convo.Details.Name, Members: members}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.places[id] = place
	return place, nil
}

// members returns the people of a group without the owner.
func (c *Connector) members(ctx context.Context, id string) ([]connector.Contact, error) {
	var out []connector.Contact
	self := c.session().DID
	for cursor := ""; ; {
		var page struct {
			Cursor  string
			Members []profile
		}
		if err := c.read(ctx, "chat.bsky.convo.getConvoMembers", pageOf(cursor, id), &page); err != nil {
			return nil, err
		}
		c.meet(page.Members)
		for _, p := range page.Members {
			if p.DID != self {
				out = append(out, p.contact())
			}
		}
		if cursor = page.Cursor; cursor == "" || len(page.Members) == 0 {
			return out, nil
		}
	}
}

// pageOf asks for one page, of a conversation when conversation is not empty.
func pageOf(cursor, conversation string) url.Values {
	query := url.Values{"limit": {pageSize}}
	if cursor != "" {
		query.Set("cursor", cursor)
	}
	if conversation != "" {
		query.Set("convoId", conversation)
	}
	return query
}

// contact describes a person, or nobody for the owner.
func (c *Connector) contact(ctx context.Context, did string) *connector.Contact {
	if did == c.session().DID {
		return nil
	}
	p, err := c.person(ctx, did)
	if err != nil {
		return &connector.Contact{Address: did} // The account can be closed.
	}
	contact := p.contact()
	return &contact
}

func (c *Connector) reactionEvent(ctx context.Context, conversation, id string, r reaction) connector.ReactionChanged {
	return connector.ReactionChanged{ConversationID: conversation, ExternalID: id, From: c.contact(ctx, r.Sender.DID), Emoji: r.Value, At: r.At}
}

// deliver gives one message with its reactions.
func (c *Connector) deliver(ctx context.Context, sink connector.Sink, conversation string, m message, seen bool) error {
	if !m.hasText() {
		return nil
	}
	place, err := c.conversation(ctx, conversation)
	if hasCode(err, "InvalidConvo") {
		return nil // The owner left the group.
	}
	if err != nil {
		return err
	}
	self := c.session().DID
	e := connector.MessageReceived{Conversation: place, Sender: c.contact(ctx, m.Sender.DID), ExternalID: m.ID, At: m.SentAt, Seen: seen}
	e.Body, e.Mentions = readText(m.Text, m.Facets, self)
	e.Body = strings.TrimSpace(e.Body + "\n" + m.Embed.link())
	if e.Body == "" {
		e.Body = "[This message is only in Bluesky]"
	}
	e.Mentioned = connector.ForOwner(e.Mentions)
	if m.ReplyTo != nil {
		e.ReplyTo = m.ReplyTo.ID
		e.Mentioned = e.Mentioned || m.ReplyTo.Sender.DID == self
	}
	if err := connector.Deliver(ctx, sink, e); err != nil {
		return err
	}
	for _, r := range m.Reactions {
		if err := connector.Deliver(ctx, sink, c.reactionEvent(ctx, conversation, m.ID, r)); err != nil {
			return err
		}
	}
	return nil
}

// readHistory gives the last messages of the last conversations, and returns
// their IDs.
func (c *Connector) readHistory(ctx context.Context, sink connector.Sink) (map[string]bool, error) {
	convos, err := c.lastConvos(ctx)
	if err != nil {
		return nil, err
	}
	recent := map[string]bool{}
	for _, v := range convos {
		c.keep(v)
		messages, err := c.lastMessages(ctx, v.ID)
		if err != nil {
			return nil, err
		}
		if err := c.deliverPage(ctx, sink, v.ID, messages, v.Unread); err != nil {
			return nil, err
		}
		for _, m := range messages {
			recent[m.ID] = true
		}
	}
	return recent, nil
}

// lastConvos returns the conversations of the period, the newest first.
func (c *Connector) lastConvos(ctx context.Context) ([]convo, error) {
	var out []convo
	limit := c.Limit(usualChats, longChats)
	for cursor := ""; ; {
		var page struct {
			Cursor string
			Convos []convo
		}
		if err := c.read(ctx, "chat.bsky.convo.listConvos", pageOf(cursor, ""), &page); err != nil {
			return nil, err
		}
		for _, v := range page.Convos {
			if v.Last != nil && !c.Before(v.Last.SentAt) && len(out) < limit {
				out = append(out, v)
			}
		}
		if cursor = page.Cursor; cursor == "" || len(page.Convos) == 0 || len(out) == limit {
			return out, nil
		}
	}
}

type history struct {
	Cursor   string    `json:"cursor"`
	Messages []message `json:"messages"` // The newest first.
	People   []profile `json:"relatedProfiles"`
}

func (c *Connector) page(ctx context.Context, conversation, cursor string) (history, error) {
	var out history
	err := c.read(ctx, "chat.bsky.convo.getMessages", pageOf(cursor, conversation), &out)
	c.meet(out.People)
	if len(out.Messages) == 0 {
		out.Cursor = ""
	}
	return out, err
}

// lastMessages returns the messages of the period, the newest first.
func (c *Connector) lastMessages(ctx context.Context, conversation string) ([]message, error) {
	var out []message
	limit := c.Limit(usualMessages, longMessages)
	for cursor := ""; ; {
		page, err := c.page(ctx, conversation, cursor)
		if err != nil {
			return nil, err
		}
		for _, m := range page.Messages {
			if c.Before(m.SentAt) {
				return out, nil
			}
			out = append(out, m)
		}
		if cursor = page.Cursor; cursor == "" || len(out) >= limit {
			return out, nil
		}
	}
}

// deliverPage gives messages, the oldest first. The owner did not read the last
// ones of the other people.
func (c *Connector) deliverPage(ctx context.Context, sink connector.Sink, conversation string, messages []message, unread int) error {
	self := c.session().DID
	firstRead := slices.IndexFunc(messages, func(m message) bool {
		if m.hasText() && m.Sender.DID != self {
			unread--
		}
		return unread < 0
	})
	for i, m := range slices.Backward(messages) {
		if err := c.deliver(ctx, sink, conversation, m, firstRead >= 0 && i >= firstRead); err != nil {
			return err
		}
	}
	return nil
}

// Older implements connector.Historian. A cursor of Bluesky is not the ID of a
// message, so the first search in a conversation starts at the newest message.
func (c *Connector) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	cursor, ok := strings.CutPrefix(before.ID, cursorMark)
	if !ok {
		cursor = ""
	}
	for {
		page, err := c.page(ctx, conversationID, cursor)
		if err != nil {
			return connector.Page{}, err
		}
		older := slices.DeleteFunc(page.Messages, func(m message) bool { return m.ID == before.ID || m.SentAt.After(before.At) })
		cursor = page.Cursor
		if len(older) == 0 && cursor != "" {
			continue
		}
		var out connector.Page
		out.Events, err = connector.Collect(func(sink connector.Sink) error {
			return c.deliverPage(ctx, sink, conversationID, older, 0)
		})
		if cursor != "" {
			out.Next = &connector.Place{ID: cursorMark + cursor, At: older[len(older)-1].SentAt}
		}
		return out, err
	}
}
