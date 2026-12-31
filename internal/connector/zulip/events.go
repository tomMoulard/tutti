package zulip

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

// Run implements connector.Connector. Zulip forgets the queue of a client that
// was away for some minutes, and Tutti then reads the last messages again.
func (c *Connector) Run(ctx context.Context, sink connector.Sink) error {
	for first := true; ; first = false {
		if err := c.session(ctx, sink, first); !hasCode(err, "BAD_EVENT_QUEUE_ID") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
	}
}

func (c *Connector) session(ctx context.Context, sink connector.Sink, first bool) error {
	var q struct {
		Queue     string `json:"queue_id"`
		Last      int64  `json:"last_event_id"`
		MaxLength int    `json:"max_message_length"`
		Emojis    string `json:"server_emoji_data_url"`
		CanEdit   *bool  `json:"realm_allow_message_editing"`
		Edit      *int64 `json:"realm_message_content_edit_limit_seconds"`
		Delete    *int64 `json:"realm_message_content_delete_limit_seconds"`
	}
	err := c.change(ctx, "POST", "register", url.Values{
		"event_types":         {jsonOf([]string{"message", "update_message", "delete_message", "reaction", "update_message_flags", "typing"})},
		"fetch_event_types":   {jsonOf([]string{"realm"})},
		"apply_markdown":      {"false"},
		"client_gravatar":     {"false"},
		"client_capabilities": {jsonOf(map[string]bool{"notification_settings_null": true, "bulk_message_deletion": true, "empty_topic_name": true})},
	}, &q)
	if err != nil {
		return err
	}
	var me user
	if err := c.read(ctx, "users/me", nil, &me); err != nil {
		return err
	}
	var all struct{ Members []user }
	if err := c.read(ctx, "users", url.Values{"client_gravatar": {"false"}}, &all); err != nil {
		return err
	}
	// The emojis have a usual name without this list.
	names, codes := c.readEmojis(ctx, q.Emojis)
	c.mu.Lock()
	c.self, c.queue, c.names, c.codes = me.ID, q.Queue, names, codes
	clear(c.members)
	for _, u := range append(all.Members, me) {
		c.users[u.ID] = u
	}
	if q.MaxLength > 0 {
		c.maxLength = q.MaxLength
	}
	c.edit, c.remove = limit(q.Edit), limit(q.Delete)
	if q.CanEdit != nil && !*q.CanEdit {
		c.edit = 0
	}
	c.mu.Unlock()
	if first {
		if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
			return err
		}
	}
	recent, err := c.readHistory(ctx, sink)
	if err != nil {
		return fmt.Errorf("read the last messages: %w", err)
	}
	for {
		var page struct{ Events []event }
		wait, stop := context.WithTimeout(ctx, eventTime)
		err := c.read(wait, "events", url.Values{"queue_id": {q.Queue}, "last_event_id": {strconv.FormatInt(q.Last, 10)}}, &page)
		stop()
		if err != nil {
			return err
		}
		for _, e := range page.Events {
			if err := c.receive(ctx, sink, e, recent); err != nil {
				return err
			}
			q.Last = max(q.Last, e.ID)
		}
	}
}

// limit is the time to change a message. Zulip has no limit when it gives no
// number.
func limit(seconds *int64) time.Duration {
	if seconds == nil || *seconds <= 0 {
		return connector.Always
	}
	return time.Duration(*seconds) * time.Second
}

func (c *Connector) readEmojis(ctx context.Context, address string) (names, codes map[string]string) {
	names, codes = map[string]string{}, map[string]string{}
	path, ok := strings.CutPrefix(address, c.login.Server)
	if !ok || !strings.HasPrefix(path, "/") {
		return names, codes
	}
	data, err := c.get(ctx, path, 5<<20)
	var list struct {
		Names map[string][]string `json:"code_to_names"`
	}
	if err != nil || json.Unmarshal(data, &list) != nil {
		return names, codes
	}
	for code, all := range list.Names {
		for i, name := range all {
			if i == 0 {
				names[code] = name
			}
			codes[name] = code
		}
	}
	return names, codes
}

func (c *Connector) receive(ctx context.Context, sink connector.Sink, e event, recent map[int64]bool) error {
	at := time.Now()
	switch e.Type {
	case "message":
		var m message
		if err := json.Unmarshal(e.Message, &m); err != nil {
			return err
		}
		if recent[m.ID] {
			return nil // The history had it.
		}
		m.Flags = e.Flags
		return c.deliver(ctx, sink, m, e.Local, c.last, true)
	case "update_message":
		if err := c.move(ctx, e); err != nil {
			return err
		}
		if e.Content == nil || e.Rendering {
			return nil
		}
		where, ok, err := c.placeOf(ctx, e.MessageID)
		if err != nil || !ok {
			return err
		}
		if e.Edited > 0 {
			at = time.Unix(e.Edited, 0)
		}
		body, mentions := c.textOf(split(*e.Content), where.topic)
		return connector.Deliver(ctx, sink, connector.MessageEdited{ConversationID: where.conversation, ExternalID: strconv.FormatInt(e.MessageID, 10), Body: body, Mentions: mentions, At: at})
	case "delete_message":
		if e.MessageID != 0 {
			e.IDs = append(e.IDs, e.MessageID)
		}
		for _, id := range e.IDs {
			c.mu.Lock()
			where, ok := c.places[id]
			c.mu.Unlock()
			if !ok && e.Stream != 0 {
				where.conversation, ok = fmt.Sprintf("stream:%d", e.Stream), true
			}
			if !ok {
				continue // Zulip does not tell where an old direct message was.
			}
			if err := connector.Deliver(ctx, sink, connector.MessageDeleted{ConversationID: where.conversation, ExternalID: strconv.FormatInt(id, 10), At: at}); err != nil {
				return err
			}
		}
	case "reaction":
		where, ok, err := c.placeOf(ctx, e.MessageID)
		if err != nil || !ok {
			return err
		}
		return connector.Deliver(ctx, sink, c.reactionEvent(where.conversation, e.MessageID, e.reaction, e.Op == "remove", at))
	case "update_message_flags":
		return c.ownerRead(ctx, sink, e, at)
	case "typing":
		if e.Op != "start" || e.Kind == "stream" || e.Sender.ID == c.me() {
			return nil
		}
		var people []int64
		for _, r := range e.Recipients {
			if r.ID != c.me() {
				people = append(people, r.ID)
			}
		}
		return connector.Deliver(ctx, sink, connector.Typing{ConversationID: directID(people), From: c.contact(e.Sender.ID, "")})
	}
	return nil
}

// ownerRead tells what the owner read in the app of Zulip. In a stream, the
// owner reads one topic, and the other ones stay unread, so this is for the
// direct messages only.
func (c *Connector) ownerRead(ctx context.Context, sink connector.Sink, e event, at time.Time) error {
	if e.Op != "add" || e.Flag != "read" {
		return nil
	}
	read := map[string]int64{}
	c.mu.Lock()
	for _, id := range e.Messages {
		if where := c.places[id].conversation; strings.HasPrefix(where, "dm:") {
			read[where] = max(read[where], id)
		}
	}
	c.mu.Unlock()
	for where, id := range read {
		if err := connector.Deliver(ctx, sink, connector.MessagesRead{ConversationID: where, ExternalID: strconv.FormatInt(id, 10), ByOwner: true, At: at}); err != nil {
			return err
		}
	}
	return nil
}

// move follows messages that go to a different topic. A message that goes to a
// different stream stays where Tutti has it.
//
// The thread of Tutti belongs to its first message. So the thread goes to the
// new topic only when no message before the moved ones stays in the old topic.
// Without this, an answer goes to the wrong topic, see Send.
func (c *Connector) move(ctx context.Context, e event) error {
	topic := e.Topic
	if topic == nil {
		topic = e.Subject
	}
	if topic == nil || e.NewStream != 0 || len(e.IDs) == 0 {
		return nil
	}
	old := place{fmt.Sprintf("stream:%d", e.Stream), e.OldTopic}
	c.mu.Lock()
	for _, id := range e.IDs {
		if where, ok := c.places[id]; ok {
			old = where
			where.topic = *topic
			c.places[id] = where
		}
	}
	c.mu.Unlock()
	now := place{old.conversation, *topic}
	if old == now || old.conversation == "stream:0" {
		return nil
	}
	first, last := slices.Min(e.IDs), slices.Max(e.IDs)
	if !outside(old.topic) {
		stays, err := c.lastIn(ctx, old, first, []int64{first})
		if err != nil {
			return err
		}
		if stays != 0 {
			return c.divide(ctx, old, now, e.IDs)
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.last[now] = max(c.last[now], last)
	c.last[old] = 0 // The next message there starts a thread.
	return nil
}

// divide corrects the last message of two topics, after some messages went from
// the old one to the new one.
func (c *Connector) divide(ctx context.Context, old, now place, moved []int64) error {
	// A message that Tutti does not know yet comes with its own event.
	newest := slices.Max(moved)
	c.mu.Lock()
	for id := range c.places {
		newest = max(newest, id)
	}
	c.mu.Unlock()
	for _, where := range []place{old, now} {
		c.mu.Lock()
		id := c.last[where]
		c.mu.Unlock()
		if id != 0 && !slices.Contains(moved, id) {
			continue
		}
		id, err := c.lastIn(ctx, where, newest, moved)
		if err != nil {
			return err
		}
		c.mu.Lock()
		c.last[where] = id
		c.mu.Unlock()
	}
	return nil
}

// lastIn returns the last message of a topic up to an ID, without some of them,
// or 0.
func (c *Connector) lastIn(ctx context.Context, where place, upTo int64, without []int64) (int64, error) {
	stream, _, err := target(where.conversation)
	if err != nil {
		return 0, err
	}
	page, err := c.messages(ctx, []filter{{"stream", stream}, {"topic", where.topic}}, strconv.FormatInt(upTo, 10), min(len(without)+1, 1000))
	if err != nil {
		return 0, err
	}
	for _, m := range slices.Backward(page.Messages) {
		if m.ID <= upTo && !slices.Contains(without, m.ID) {
			return m.ID, nil
		}
	}
	return 0, nil
}

// at is the time of a message. Zulip gives only the second, so the ID puts the
// messages of one second in their order. A message that arrives now gets the
// present time, because an answer can come in the second of its question.
func (m message) at(live bool) time.Time {
	at := time.Unix(m.Timestamp, 0)
	if age := time.Since(at); live && age >= 0 && age < 3*time.Second {
		return time.Now()
	}
	return at.Add(time.Duration(m.ID%100000) * 10 * time.Microsecond)
}

func conversationOf(m message, self int64) (id string, others []int64, names map[int64]string) {
	if m.StreamID != 0 {
		return fmt.Sprintf("stream:%d", m.StreamID), nil, nil
	}
	var people []struct {
		ID   int64  `json:"id"`
		Name string `json:"full_name"`
	}
	_ = json.Unmarshal(m.Recipient, &people)
	names = map[int64]string{}
	for _, p := range people {
		if p.ID != self {
			others = append(others, p.ID)
			names[p.ID] = p.Name
		}
	}
	if len(others) == 0 {
		others = []int64{self} // A note of the owner.
	}
	return directID(others), others, names
}

// placeOf tells where a message is. ok is false for a message that is not there
// now.
func (c *Connector) placeOf(ctx context.Context, id int64) (where place, ok bool, err error) {
	c.mu.Lock()
	where, ok = c.places[id]
	c.mu.Unlock()
	if ok {
		return where, true, nil
	}
	m, err := c.one(ctx, strconv.FormatInt(id, 10))
	if hasCode(err, "BAD_REQUEST") {
		return where, false, nil
	}
	if err != nil {
		return where, false, err
	}
	where.conversation, _, _ = conversationOf(m, c.me())
	where.topic = m.Topic
	c.keep(id, where)
	return where, true, nil
}

func (c *Connector) keep(id int64, where place) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.places) >= maxPlaces {
		clear(c.places) // Tutti asks Zulip for the ones that it needs again.
	}
	c.places[id] = where
}

func (c *Connector) reactionEvent(conversation string, id int64, r reaction, removed bool, at time.Time) connector.ReactionChanged {
	e := connector.ReactionChanged{ConversationID: conversation, ExternalID: strconv.FormatInt(id, 10), Removed: removed, At: at}
	if r.Type == "unicode_emoji" {
		e.Emoji = fromCode(r.Code)
	}
	if e.Emoji == "" {
		e.Emoji = ":" + r.Name + ":"
	}
	if r.User != c.me() {
		from := c.contact(r.User, "")
		e.From = &from
	}
	return e
}

func (c *Connector) conversation(ctx context.Context, m message) (connector.Conversation, error) {
	id, others, names := conversationOf(m, c.me())
	out := connector.Conversation{ID: id}
	if m.StreamID == 0 {
		var title []string
		for _, p := range others {
			out.Members = append(out.Members, c.contact(p, names[p]))
			title = append(title, out.Members[len(out.Members)-1].Name)
		}
		if len(others) == 1 {
			out.Peer, out.Members = &out.Members[0], nil
			return out, nil
		}
		out.Title = strings.Join(title, ", ")
		return out, nil
	}
	var name string
	_ = json.Unmarshal(m.Recipient, &name)
	out.Title = "#" + name
	c.mu.Lock()
	members, ok := c.members[m.StreamID]
	c.mu.Unlock()
	if !ok {
		var list struct{ Subscribers []int64 }
		err := c.read(ctx, fmt.Sprintf("streams/%d/members", m.StreamID), nil, &list)
		if err != nil && !hasCode(err, "BAD_REQUEST") { // The owner cannot see the list of each stream.
			return out, err
		}
		for _, p := range list.Subscribers {
			if p != c.me() && len(members) < maxMembers {
				members = append(members, c.contact(p, ""))
			}
		}
		c.mu.Lock()
		c.members[m.StreamID] = members
		c.mu.Unlock()
	}
	out.Members = members
	out.Partial = len(members) == maxMembers // The list stops there.
	return out, nil
}

// textOf returns the text for the user. In a topic, the answer is already a part
// of the thread, so the quote stays in the text.
func (c *Connector) textOf(parts content, topic string) (string, []connector.Mention) {
	if outside(topic) {
		return c.readText(parts.body)
	}
	return c.readText(strings.TrimSpace(parts.quote + parts.body))
}

// deliver gives one message. A topic is a thread: its first message is in the
// chat, and each other one answers the message before it, which last
// holds. ask looks for it on the server when last does not have it.
func (c *Connector) deliver(ctx context.Context, sink connector.Sink, m message, ref string, last map[place]int64, ask bool) error {
	conv, err := c.conversation(ctx, m)
	if err != nil {
		return err
	}
	parts := split(m.Content)
	body, mentions := c.textOf(parts, m.Topic)
	e := connector.MessageReceived{
		Conversation: conv, ExternalID: strconv.FormatInt(m.ID, 10), Ref: ref, Body: body, At: m.at(ask), Files: parts.files, Mentions: mentions,
		InChat: true, Seen: slices.Contains(m.Flags, "read"),
		Mentioned: slices.ContainsFunc(m.Flags, func(f string) bool { return f == "mentioned" || strings.HasSuffix(f, "wildcard_mentioned") }),
	}
	if parts.answers != 0 {
		e.ReplyTo = strconv.FormatInt(parts.answers, 10)
	}
	where := place{conv.ID, m.Topic}
	if m.StreamID != 0 && !outside(m.Topic) {
		before, err := c.before(ctx, where, m, last, ask, ref != "")
		if err != nil {
			return err
		}
		e.Subject, e.InChat, e.ReplyTo = m.Topic, false, ""
		if before != 0 {
			e.ReplyTo = strconv.FormatInt(before, 10)
		}
	}
	if m.Sender != c.me() {
		sender := c.contact(m.Sender, m.SenderName)
		e.Sender = &sender
	}
	if e.Body == "" && len(e.Files) == 0 {
		e.Body = "[This message is only in Zulip]"
	}
	if err := connector.Deliver(ctx, sink, e); err != nil {
		return err
	}
	c.keep(m.ID, where)
	for _, r := range m.Reactions {
		if err := connector.Deliver(ctx, sink, c.reactionEvent(conv.ID, m.ID, r, false, e.At)); err != nil {
			return err
		}
	}
	return nil
}

// before returns the message that comes before m in its topic, or 0. A message
// that Tutti sent is never this one, because the hub stores its ID only some
// moments later, and the next message can come before that.
func (c *Connector) before(ctx context.Context, where place, m message, last map[place]int64, ask, sent bool) (int64, error) {
	c.mu.Lock()
	id, known := last[where]
	if !sent {
		last[where] = max(id, m.ID)
	}
	c.mu.Unlock()
	if id >= m.ID {
		return 0, nil // The message comes again.
	}
	if known || !ask {
		return id, nil
	}
	return c.lastIn(ctx, where, m.ID, []int64{m.ID})
}

type page struct {
	Messages []message
	Oldest   bool `json:"found_oldest"`
}

// messages returns the messages before an anchor, the oldest first.
func (c *Connector) messages(ctx context.Context, where []filter, anchor string, n int) (page, error) {
	var out page
	err := c.read(ctx, "messages", url.Values{
		"anchor": {anchor}, "num_before": {strconv.Itoa(n)}, "num_after": {"0"}, "narrow": {jsonOf(where)},
		"apply_markdown": {"false"}, "client_gravatar": {"false"}, "allow_empty_topic_name": {"true"},
	}, &out)
	slices.SortFunc(out.Messages, func(a, b message) int { return int(a.ID - b.ID) })
	return out, err
}

// readHistory gives the last messages, and returns their IDs. The direct
// messages have their own request, because the streams can be very large.
func (c *Connector) readHistory(ctx context.Context, sink connector.Sink) (map[int64]bool, error) {
	recent := map[int64]bool{}
	var all []message
	for _, x := range []struct {
		where []filter
		n     int
	}{
		{[]filter{{"is", "private"}}, c.Limit(directHistory, longDirect)},
		{[]filter{}, c.Limit(streamHistory, longStream)},
	} {
		p, err := c.messages(ctx, x.where, "newest", x.n)
		if err != nil {
			return nil, err
		}
		for _, m := range p.Messages {
			if !recent[m.ID] && !c.Before(time.Unix(m.Timestamp, 0)) {
				recent[m.ID] = true
				all = append(all, m)
			}
		}
	}
	slices.SortFunc(all, func(a, b message) int { return int(a.ID - b.ID) })
	for _, m := range all {
		if err := c.deliver(ctx, sink, m, "", c.last, false); err != nil {
			return nil, err
		}
	}
	return recent, nil
}

// Older implements connector.Historian.
func (c *Connector) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	where, err := narrow(conversationID)
	if err != nil || before.ID == "" {
		return out, err
	}
	p, err := c.messages(ctx, where, before.ID, olderPage)
	if err != nil {
		return out, err
	}
	// The topics of this page start again, because their next messages are in
	// Tutti already.
	last := map[place]int64{}
	out.Events, err = connector.Collect(func(sink connector.Sink) error {
		for _, m := range p.Messages {
			if strconv.FormatInt(m.ID, 10) == before.ID {
				continue
			}
			if err := c.deliver(ctx, sink, m, "", last, false); err != nil {
				return err
			}
			if out.Next == nil && !p.Oldest {
				out.Next = &connector.Place{ID: strconv.FormatInt(m.ID, 10), At: time.Unix(m.Timestamp, 0)}
			}
		}
		return nil
	})
	return out, err
}
