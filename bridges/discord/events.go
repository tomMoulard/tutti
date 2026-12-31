package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	page = 100 // The largest number of messages in one answer.
	// usualChats and moreChats are how many chats Tutti reads at the start, for
	// the usual period and for a longer one.
	usualChats = 30
	moreChats  = 200
	// maxTries is how many times in a row Tutti connects again without the hub.
	maxTries = 5
)

// Run implements connector.Connector. It connects again by itself after the end
// of a connection, because only this program knows where the session continues.
func (d *discord) Run(ctx context.Context, sink connector.Sink) error {
	d.connected = false
	d.place.forget()
	for try := 0; ; try++ {
		last := d.place.sequence.Load()
		err := d.follow(ctx, sink)
		if d.place.sequence.Load() != last {
			try = 0 // The last connection gave something new.
		}
		if !d.connected || errors.Is(err, connector.ErrLogin) || try == maxTries {
			return err
		}
		if err := sleep(ctx, d.pause<<try); err != nil {
			return err
		}
	}
}

// follow delivers the events of one connection.
func (d *discord) follow(ctx context.Context, sink connector.Sink) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l, err := d.dial(ctx, &d.place)
	if err != nil {
		return err
	}
	defer func() { _ = l.CloseNow() }()
	l.heard.Store(time.Now().UnixMilli())
	go l.live(ctx)
	packets, end := l.packets(ctx)
	for p := range packets {
		switch p.Op {
		case opEvent:
			if err := d.handle(ctx, p, sink); err != nil {
				return err
			}
			d.place.sequence.Store(p.Sequence) // The hub has this event now.
		case opHeartbeat:
			if err := l.beat(ctx); err != nil {
				return err
			}
		case opReconnect:
			return errors.New("the server of Discord asks for a new connection")
		case opInvalid:
			if string(p.Data) != "true" {
				d.place.forget()
			}
			return errors.New("the server of Discord ended the connection")
		}
	}
	return end()
}

// handle gives one event to the hub. It ignores the events that Tutti cannot
// read, because one of them must not stop the others.
func (d *discord) handle(ctx context.Context, p packet, sink connector.Sink) error {
	if p.Type == "READY" {
		return d.begin(ctx, p, sink)
	}
	all, err := d.convert(ctx, p)
	if err != nil {
		return err
	}
	return deliver(ctx, sink, all)
}

func deliver(ctx context.Context, sink connector.Sink, all []connector.Event) error {
	for _, e := range all {
		if err := connector.Deliver(ctx, sink, e); err != nil {
			return err
		}
	}
	return nil
}

func decode[T any](p packet) (T, error) {
	var out T
	err := json.Unmarshal(p.Data, &out)
	return out, err
}

// begin takes the start of a new session.
func (d *discord) begin(ctx context.Context, p packet, sink connector.Sink) error {
	r, err := decode[ready](p)
	if err != nil {
		return err
	}
	d.learn(r)
	if r.Token != "" {
		if err := d.save(d.renew(r.Token)); err != nil {
			return err
		}
	}
	if err := d.connect(ctx, sink); err != nil {
		return err
	}
	if err := d.catchUp(ctx, r, sink); err != nil {
		return err
	}
	// Only now, because a session that continues does not read the chats again.
	d.place.url, d.place.session = r.ResumeURL, r.SessionID
	return nil
}

// connect tells the hub one time that the account works.
func (d *discord) connect(ctx context.Context, sink connector.Sink) error {
	if d.connected {
		return nil
	}
	d.connected = true
	return connector.Deliver(ctx, sink, connector.Connected{})
}

// catchUp reads the chats that have a new message since the last connection. It
// waits between two chats, because Discord closes an account that is too fast.
func (d *discord) catchUp(ctx context.Context, r ready, sink connector.Sink) error {
	for i, c := range d.unread(r) {
		if i > 0 {
			if err := sleep(ctx, d.pause); err != nil {
				return err
			}
		}
		all, err := d.newest(ctx, c.ID)
		if err != nil {
			return err
		}
		for _, m := range all {
			if d.isNew(m) {
				if err := deliver(ctx, sink, d.received(m, c)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// newest returns the last messages of a chat, or nothing when Discord refuses
// them, because the other chats must arrive. It waits as long as Discord asks: a
// new login instead can close the account.
func (d *discord) newest(ctx context.Context, chat string) ([]message, error) {
	for {
		all, err := d.messages(ctx, chat, "")
		var r *refused
		if !errors.As(err, &r) {
			return all, err
		}
		if r.wait() <= 0 {
			return nil, nil
		}
		if err := sleep(ctx, r.wait()); err != nil {
			return nil, err
		}
	}
}

// unread returns the chats that catchUp reads, the newest first.
func (d *discord) unread(r ready) []channel {
	mentions := map[string]bool{}
	for _, x := range r.ReadState.Entries {
		mentions[x.ID] = mentions[x.ID] || x.Type == 0 && x.Mentions > 0
	}
	all := slices.Clone(r.Private)
	for _, g := range r.Guilds {
		for _, c := range slices.Concat(g.Channels, g.Threads) {
			c.GuildID = g.ID
			if mentions[c.ID] || d.level(c) == allMessages {
				all = append(all, c)
			}
		}
	}
	all = slices.DeleteFunc(all, func(c channel) bool {
		return c.LastMessageID == "" || c.IsSpam || !d.isNew(message{ID: c.LastMessageID, ChannelID: c.ID})
	})
	slices.SortFunc(all, func(a, b channel) int { return cmp.Compare(orderOf(b.LastMessageID), orderOf(a.LastMessageID)) })
	return all[:min(len(all), d.Limit(usualChats, moreChats))]
}

// isNew tells if the hub does not have a message yet.
func (d *discord) isNew(m message) bool {
	return !d.Before(timeOf(m.ID)) && orderOf(m.ID) > d.arrived[m.ChannelID]
}

// messages returns the messages of a chat from before one of them, the oldest
// first. Without an ID, it returns the newest ones.
func (d *discord) messages(ctx context.Context, chat, before string) ([]message, error) {
	q := url.Values{"limit": {strconv.Itoa(page)}}
	if before != "" {
		q.Set("before", before)
	}
	var out []message
	err := d.call(ctx, http.MethodGet, "/channels/"+chat+"/messages?"+q.Encode(), nil, &out)
	slices.Reverse(out)
	return out, err
}

// received returns a message with its reactions, or nothing when Tutti does not
// show it.
func (d *discord) received(m message, c channel) []connector.Event {
	d.arrived[m.ChannelID] = max(d.arrived[m.ChannelID], orderOf(m.ID))
	if !d.shows(m, c) {
		return nil
	}
	return d.events(m, c)
}

// events converts a message with its reactions. Discord writes a message also for a change of a
// group, and Tutti has no text for it.
func (d *discord) events(m message, c channel) []connector.Event {
	d.meet(m.Author)
	e := connector.MessageReceived{
		Conversation: d.conversation(c), Sender: d.sender(m.Author.ID), ExternalID: m.ID, At: timeOf(m.ID), ReplyTo: m.Reference.MessageID,
		Seen: d.isRead(c.ID, m.ID), Mentioned: c.GuildID != "" && d.names(m, c.GuildID),
	}
	if ref, ok := d.sent.Load(string(m.Nonce)); ok {
		e.Ref = ref.(string) //nolint:forcetypeassert // It has only texts.
	}
	switch m.Type {
	case plainMessage, replyMessage, slashCommand, contextAction:
	case callMessage:
		e.Body = "[Call]"
		return []connector.Event{e}
	default:
		return nil
	}
	if len(m.Forwarded) > 0 {
		m.content = m.Forwarded[0].Message
		e.ForwardedFrom, e.ReplyTo = user{}.name(), "" // Discord does not tell the author.
	}
	e.Body, e.Mentions = d.readText(m)
	e.Files = readFiles(m.content)
	return append([]connector.Event{e}, d.reactions(m, c)...)
}

// reactions returns the reactions of an older message. Discord tells only their
// number, so the other person is known only in a direct chat.
func (d *discord) reactions(m message, c channel) []connector.Event {
	var out []connector.Event
	for _, r := range m.Reactions {
		e := connector.ReactionChanged{ConversationID: c.ID, ExternalID: m.ID, Emoji: r.Emoji.String(), At: timeOf(m.ID)}
		others := r.Count
		if r.Me {
			out = append(out, e)
			others--
		}
		if e.From = d.conversation(c).Peer; e.From != nil && others > 0 {
			out = append(out, e)
		}
	}
	return out
}

// convert returns an event for the hub, and learns what it tells.
func (d *discord) convert(ctx context.Context, p packet) ([]connector.Event, error) {
	switch p.Type {
	case "MESSAGE_CREATE", "MESSAGE_UPDATE":
		return d.convertMessage(ctx, p)
	case "MESSAGE_DELETE", "MESSAGE_DELETE_BULK", "MESSAGE_REACTION_ADD", "MESSAGE_REACTION_REMOVE", "MESSAGE_ACK", "TYPING_START":
		x, err := decode[action](p)
		if err != nil {
			return nil, nil //nolint:nilerr // See handle.
		}
		d.meet(x.Member.User)
		return d.convertAction(p.Type, x), nil
	case "RELATIONSHIP_ADD", "RELATIONSHIP_REMOVE":
		x, err := decode[relationship](p)
		if err != nil {
			return nil, nil //nolint:nilerr // See handle.
		}
		if p.Type == "RELATIONSHIP_REMOVE" {
			x.Type = 0
		}
		d.meet(x.User)
		d.relate(x.ID, x.Type)
		return []connector.Event{connector.BlocksChanged{}}, nil
	}
	return d.convertPlace(p), nil
}

func (d *discord) convertMessage(ctx context.Context, p packet) ([]connector.Event, error) {
	m, err := decode[message](p)
	if err != nil {
		return nil, nil //nolint:nilerr // See handle.
	}
	if p.Type == "MESSAGE_UPDATE" {
		if m.EditedAt == nil { // Discord added the preview of a link.
			return nil, nil
		}
		text, mentions := d.readText(m)
		return []connector.Event{connector.MessageEdited{ConversationID: m.ChannelID, ExternalID: m.ID, Body: text, Mentions: mentions, At: *m.EditedAt}}, nil
	}
	c, err := d.find(ctx, m.ChannelID)
	if is(err, http.StatusForbidden) || is(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return d.received(m, c), nil
}

// find returns a chat. Discord does not tell each thread and each new group.
func (d *discord) find(ctx context.Context, id string) (channel, error) {
	if c, ok := d.channel(id); ok {
		return c, nil
	}
	var c channel
	if err := d.call(ctx, http.MethodGet, "/channels/"+id, nil, &c); err != nil {
		return c, err
	}
	return d.keep(c), nil
}

// action is an event about a message, or about a person who writes.
type action struct {
	ID        string   `json:"id"`
	IDs       []string `json:"ids"`
	ChannelID string   `json:"channel_id"`
	GuildID   string   `json:"guild_id"`
	MessageID string   `json:"message_id"`
	UserID    string   `json:"user_id"`
	Emoji     emoji    `json:"emoji"`
	Member    struct {
		User user `json:"user"`
	} `json:"member"` // Only in a server.
}

func (d *discord) convertAction(kind string, x action) []connector.Event {
	now := time.Now()
	switch kind {
	case "MESSAGE_DELETE", "MESSAGE_DELETE_BULK":
		var out []connector.Event
		for _, id := range x.IDs {
			out = append(out, connector.MessageDeleted{ConversationID: x.ChannelID, ExternalID: id, At: now})
		}
		if x.ID != "" {
			out = append(out, connector.MessageDeleted{ConversationID: x.ChannelID, ExternalID: x.ID, At: now})
		}
		return out
	case "MESSAGE_ACK":
		d.markRead(x.ChannelID, x.MessageID)
		return []connector.Event{connector.MessagesRead{ConversationID: x.ChannelID, ExternalID: x.MessageID, SentAt: timeOf(x.MessageID), ByOwner: true, At: now}}
	case "TYPING_START":
		if x.GuildID != "" || x.UserID == d.me {
			return nil
		}
		return []connector.Event{connector.Typing{ConversationID: x.ChannelID, From: *d.sender(x.UserID)}}
	}
	return []connector.Event{connector.ReactionChanged{
		ConversationID: x.ChannelID, ExternalID: x.MessageID, From: d.sender(x.UserID), Emoji: x.Emoji.String(), Removed: kind == "MESSAGE_REACTION_REMOVE", At: now,
	}}
}

// convertPlace learns a change of a chat or of a server.
func (d *discord) convertPlace(p packet) []connector.Event {
	switch p.Type {
	case "CHANNEL_CREATE", "CHANNEL_UPDATE", "THREAD_CREATE", "THREAD_UPDATE":
		c, err := decode[channel](p)
		if err != nil {
			return nil
		}
		old, known := d.channel(c.ID)
		d.keep(c)
		if known && old.Icon != c.Icon {
			return []connector.Event{connector.PhotoChanged{ConversationID: c.ID}}
		}
	case "CHANNEL_RECIPIENT_ADD", "CHANNEL_RECIPIENT_REMOVE":
		x, err := decode[struct {
			ChannelID string `json:"channel_id"`
			User      user   `json:"user"`
		}](p)
		if err != nil {
			return nil
		}
		d.meet(x.User)
		d.change(x.ChannelID, func(people []string) []string {
			people = slices.DeleteFunc(people, func(id string) bool { return id == x.User.ID })
			if p.Type == "CHANNEL_RECIPIENT_ADD" {
				people = append(people, x.User.ID)
			}
			return people
		})
	case "GUILD_CREATE", "GUILD_UPDATE":
		if g, err := decode[guild](p); err == nil {
			d.keepGuild(g)
		}
	case "USER_GUILD_SETTINGS_UPDATE":
		if s, err := decode[guildSettings](p); err == nil {
			d.keepSettings(s)
		}
	}
	return nil
}

// Older implements connector.Historian. In a server, it returns all the
// messages, because the user asks for them.
func (d *discord) Older(ctx context.Context, chat string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	c, err := d.find(ctx, chat)
	if err != nil {
		return out, err
	}
	all, err := d.messages(ctx, chat, cmp.Or(before.ID, idAt(before.At)))
	if err != nil {
		return out, err
	}
	for _, m := range all {
		out.Events = append(out.Events, d.events(m, c)...)
	}
	if len(all) == page {
		out.Next = &connector.Place{ID: all[0].ID, At: timeOf(all[0].ID)}
	}
	return out, nil
}
