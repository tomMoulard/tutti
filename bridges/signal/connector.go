package main

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

// groupPrefix starts the ID of a group. The ID of a direct conversation is the
// account ID of the person, because a person can change or hide the number.
const groupPrefix = "group:"

// cli is the part of signal-cli that the connector uses. A test replaces it.
type cli interface {
	call(ctx context.Context, method string, params, result any) error
	// wait returns a channel that closes when signal-cli ends.
	wait() <-chan struct{}
	reason() error
}

func (p *process) wait() <-chan struct{} { return p.ended }
func (p *process) reason() error         { return p.err }

type signal struct {
	own   string // The account ID of the owner.
	store *store
	start func(ctx context.Context, receive func(line []byte) error) (cli, error)
	wake  chan struct{}

	mu     sync.Mutex
	cli    cli               // Nil when signal-cli does not run.
	echoes []connector.Event // Signal does not send back what this device sends.
	last   int64             // The time of the last message.
	people map[string]connector.Contact
	groups map[string]connector.Conversation
}

var _ connector.Connector = (*signal)(nil)

func newConnector(own string, s *store, start func(context.Context, func([]byte) error) (cli, error)) *signal {
	return &signal{
		own: own, store: s, start: start, wake: make(chan struct{}, 1),
		people: map[string]connector.Contact{}, groups: map[string]connector.Conversation{},
	}
}

func (*signal) Network() string { return "signal" }

// Capabilities must be the same as in bridge.Known.
func (*signal) Capabilities() connector.Capabilities { return bridge.Capabilities("signal") }

func (*signal) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

func (*signal) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

func (*signal) EndCall(context.Context, string) error { return connector.ErrUnsupported }

func (s *signal) set(c cli) {
	s.mu.Lock()
	s.cli = c
	s.mu.Unlock()
}

func (s *signal) call(ctx context.Context, method string, params, result any) error {
	for range 100 { // signal-cli needs some seconds to start.
		s.mu.Lock()
		c := s.cli
		s.mu.Unlock()
		if c != nil {
			return c.call(ctx, method, params, result)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return errors.New("the connection to Signal is not ready")
}

func (s *signal) Run(ctx context.Context, sink connector.Sink) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	c, err := s.start(ctx, func(line []byte) error {
		defer s.ring()
		return s.store.keep(line)
	})
	if err != nil {
		return err
	}
	defer func() { stop(); <-c.wait() }()
	// This is the only question that needs an answer from the server, so it
	// shows that the device is still linked.
	if err := c.call(ctx, "listDevices", nil, nil); err != nil {
		return err
	}
	if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
		return err
	}
	s.set(c)
	defer s.set(nil)
	for {
		more, err := s.deliver(ctx, sink)
		if err != nil {
			return err
		}
		if more {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.wait():
			return c.reason()
		case <-s.wake:
		}
	}
}

// deliver gives the next events to the hub. It returns false when there is none.
func (s *signal) deliver(ctx context.Context, sink connector.Sink) (bool, error) {
	s.mu.Lock()
	echoes := s.echoes
	s.echoes = nil
	s.mu.Unlock()
	for _, e := range echoes {
		if err := connector.Deliver(ctx, sink, e); err != nil {
			return false, err
		}
	}
	n, line, err := s.store.next(ctx)
	if err != nil || n == 0 {
		return false, err
	}
	var in struct {
		Envelope  envelope
		Exception *struct{ Type string }
	}
	if err := json.Unmarshal(line, &in); err != nil {
		fmt.Fprintln(os.Stderr, "signal: an event is not valid:", err)
	} else if in.Exception != nil {
		fmt.Fprintln(os.Stderr, "signal: cannot read a message:", in.Exception.Type)
	}
	for _, e := range s.translate(ctx, in.Envelope) {
		if err := connector.Deliver(ctx, sink, e); err != nil {
			return false, err
		}
	}
	return true, s.store.done(ctx, n)
}

func (s *signal) echo(e connector.Event) {
	s.mu.Lock()
	s.echoes = append(s.echoes, e)
	s.mu.Unlock()
	s.ring()
}

// ring tells Run that there is an event.
func (s *signal) ring() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// target returns the parameters that name a conversation.
func target(conversationID string) map[string]any {
	if group, ok := strings.CutPrefix(conversationID, groupPrefix); ok {
		return map[string]any{"groupId": []string{group}}
	}
	return map[string]any{"recipient": []string{conversationID}}
}

func (s *signal) OpenDirect(ctx context.Context, address string) (string, error) {
	if id, err := uuid.Parse(address); err == nil {
		return id.String(), nil
	}
	s.mu.Lock()
	for id, c := range s.people {
		if c.Phone == address {
			s.mu.Unlock()
			return id, nil
		}
	}
	s.mu.Unlock()
	var found []struct{ UUID string }
	if err := s.call(ctx, "getUserStatus", map[string]any{"recipient": []string{address}}, &found); err != nil {
		return "", err
	}
	if len(found) == 0 || found[0].UUID == "" {
		return "", fmt.Errorf("%s does not use Signal, or hides the number", address)
	}
	return found[0].UUID, nil
}

// FindNumber implements connector.Finder.
func (s *signal) FindNumber(ctx context.Context, phone string) (connector.Contact, error) {
	id, err := s.OpenDirect(ctx, phone)
	if err != nil {
		return connector.Contact{}, err
	}
	s.remember(id, phone, "")
	return s.contact(ctx, id), nil
}

// groupName cuts a title at the limit of Signal.
func groupName(title string) string {
	name := []rune(title)
	return string(name[:min(len(name), 32)])
}

// ChangeGroup implements connector.GroupEditor.
func (s *signal) ChangeGroup(ctx context.Context, g connector.GroupChange) error {
	// These two commands take one group, not a list as in target.
	params, method := map[string]any{"groupId": strings.TrimPrefix(g.ConversationID, groupPrefix)}, "updateGroup"
	switch {
	case g.Rename != "":
		params["name"] = groupName(g.Rename)
	case g.Leave:
		method = "quitGroup"
	default:
		id, err := s.OpenDirect(ctx, g.Add+g.Remove)
		if err != nil {
			return err
		}
		if g.Add != "" {
			params["member"] = []string{id}
		} else {
			params["removeMember"] = []string{id}
		}
	}
	err := s.call(ctx, method, params, nil)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.groups, g.ConversationID)
	return err
}

func (s *signal) CreateGroup(ctx context.Context, title string, addresses []string) (string, error) {
	var members []string
	for _, a := range addresses {
		id, err := s.OpenDirect(ctx, a)
		if err != nil {
			return "", err
		}
		members = append(members, id)
	}
	var made struct{ GroupID string }
	err := s.call(ctx, "updateGroup", map[string]any{"name": groupName(title), "member": members}, &made)
	if err == nil && made.GroupID == "" {
		err = errors.New("it is not known if the group exists: look at Signal on the phone")
	}
	return groupPrefix + made.GroupID, err
}

// stamp returns the time of a new message. This time is its name, so two
// messages never have the same one. signal-cli refuses a time that is not past.
func (s *signal) stamp() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = max(s.last+1, time.Now().UnixMilli()-10)
	return s.last
}

// written returns the parameters of a text.
func written(conversationID, body string, all []connector.Mention) map[string]any {
	params := target(conversationID)
	params["message"] = body
	var mentions []string // "start:length:person", in UTF-16 units.
	for _, x := range all {
		mentions = append(mentions, fmt.Sprintf("%d:%d:%s", x.Start, x.Length, x.Address))
	}
	if mentions != nil {
		params["mention"] = mentions
	}
	return params
}

// Edit implements connector.Editor. Signal names a message with its last time,
// so a second change names the first change.
func (s *signal) Edit(ctx context.Context, e connector.Edit) error {
	author, timestamp, err := parseID(s.store.latest(ctx, e.ExternalID))
	if err != nil {
		return err
	}
	params, now := written(e.ConversationID, e.Body, e.Mentions), s.stamp()
	params["editTimestamp"], params["timestamp"] = timestamp, now
	if err := s.call(ctx, "send", params, nil); err != nil {
		return err
	}
	if err := s.store.edited(ctx, idOf(author, now), e.ExternalID); err != nil {
		return err
	}
	s.echo(connector.MessageEdited{ConversationID: e.ConversationID, ExternalID: e.ExternalID, Body: e.Body, Mentions: e.Mentions, At: time.UnixMilli(now)})
	return nil
}

// Delete implements connector.Editor.
func (s *signal) Delete(ctx context.Context, conversationID, externalID string) error {
	_, timestamp, err := parseID(externalID)
	if err != nil {
		return err
	}
	params := target(conversationID)
	params["targetTimestamp"] = timestamp
	if err := s.call(ctx, "remoteDelete", params, nil); err != nil {
		return err
	}
	s.echo(connector.MessageDeleted{ConversationID: conversationID, ExternalID: externalID, At: time.Now()})
	return nil
}

func (s *signal) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	if m.Card != nil {
		return s.sendPoll(ctx, m)
	}
	params := written(m.ConversationID, m.Body, m.Mentions)
	if m.ReplyTo != "" {
		author, timestamp, err := parseID(m.ReplyTo)
		if err != nil {
			return "", err
		}
		question, _ := s.store.get(ctx, m.ReplyTo) // Without it, the quote has no text.
		params["quoteTimestamp"], params["quoteAuthor"], params["quoteMessage"] = timestamp, author, question.text
	}
	var attachments []string
	for _, f := range m.Files {
		mediaType, _, _ := strings.Cut(f.MediaType, ";")
		attachments = append(attachments, fmt.Sprintf("data:%s;filename=%s;base64,%s",
			cmp.Or(mediaType, "application/octet-stream"), url.QueryEscape(f.Name), base64.StdEncoding.EncodeToString(f.Data)))
		if f.Voice {
			params["voiceNote"] = true
		}
	}
	if attachments != nil {
		params["attachment"] = attachments
	}
	timestamp := s.stamp()
	params["timestamp"] = timestamp
	id, at := idOf(s.own, timestamp), time.UnixMilli(timestamp)
	// The other person can read the message before the answer of signal-cli.
	if err := s.store.add(ctx, entry{id: id, chat: m.ConversationID, text: m.Body, at: at}, true); err != nil {
		return "", err
	}
	if err := s.call(ctx, "send", params, nil); err != nil {
		return "", err
	}
	timer, _ := s.timer(ctx, m.ConversationID) // Without it, Tutti never deletes the message.
	s.echo(connector.MessageReceived{
		Conversation: s.conversation(ctx, m.ConversationID, ""), ExternalID: id, Ref: m.Ref, Body: m.Body, Mentions: m.Mentions, At: at, ReplyTo: m.ReplyTo, Files: m.Files, Seen: true, Timer: timer,
	})
	return id, nil
}

func (s *signal) React(ctx context.Context, r connector.Reaction) error {
	author, timestamp, err := parseID(r.ExternalID)
	if err != nil {
		return err
	}
	params := target(r.ConversationID)
	params["emoji"], params["targetAuthor"], params["targetTimestamp"], params["remove"] = r.Emoji, author, timestamp, r.Remove
	if err := s.call(ctx, "sendReaction", params, nil); err != nil {
		return err
	}
	s.echo(connector.ReactionChanged{ConversationID: r.ConversationID, ExternalID: r.ExternalID, Emoji: r.Emoji, Removed: r.Remove, At: time.Now()})
	return nil
}

// MarkRead also tells the phone. If the owner turned the read receipts off on
// the phone, only the phone gets them.
func (s *signal) MarkRead(ctx context.Context, conversationID, externalID string) error {
	_, timestamp, err := parseID(externalID)
	if err != nil {
		return err
	}
	until := time.UnixMilli(timestamp)
	unseen, err := s.store.unseen(ctx, conversationID, until)
	if err != nil {
		return err
	}
	for sender, timestamps := range unseen {
		if err := s.call(ctx, "sendReceipt", map[string]any{"recipient": sender, "targetTimestamp": timestamps, "type": "read"}, nil); err != nil {
			return err
		}
	}
	return s.store.markSeen(ctx, conversationID, until)
}

func (s *signal) Typing(ctx context.Context, conversationID string) error {
	return s.call(ctx, "sendTyping", target(conversationID), nil)
}

func (s *signal) Download(ctx context.Context, remote string) ([]byte, error) {
	var content struct{ Data []byte }
	if sticker, ok := strings.CutPrefix(remote, stickerPrefix); ok {
		pack, number, _ := strings.Cut(sticker, "/")
		err := s.call(ctx, "getSticker", map[string]any{"packId": pack, "stickerId": json.Number(number)}, &content)
		return content.Data, err
	}
	err := s.call(ctx, "getAttachment", map[string]any{"id": remote}, &content)
	return content.Data, err
}

// Photo implements connector.Photographer. The profile comes first, and then the
// address book of the phone.
func (s *signal) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	places := []map[string]any{{"profile": r.Address}, {"contact": r.Address}}
	if r.Address == "" {
		places = []map[string]any{{"groupId": strings.TrimPrefix(r.ConversationID, groupPrefix)}}
	}
	for _, place := range places {
		var content struct{ Data []byte }
		err := s.call(ctx, "getAvatar", place, &content)
		var no *problem
		if errors.As(err, &no) && strings.Contains(no.Message, "Could not find avatar") {
			continue
		}
		if err != nil {
			return connector.Photo{}, err
		}
		if len(content.Data) > 0 {
			return connector.NewPhoto(content.Data, r), nil
		}
	}
	return connector.Photo{}, nil
}

// person is a contact in an answer of signal-cli.
type person struct {
	UUID, Number, Username, Name, NickName string
	Profile                                struct{ GivenName, FamilyName, About string }
}

func (p person) name() string {
	return cmp.Or(p.NickName, p.Name, strings.TrimSpace(p.Profile.GivenName+" "+p.Profile.FamilyName), p.Username)
}

// learn asks for the names of the people that the bridge does not know.
func (s *signal) learn(ctx context.Context, ids []string) {
	s.mu.Lock()
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == "" || s.people[id].Name != "" })
	s.mu.Unlock()
	if len(ids) == 0 {
		return
	}
	var found []person
	// Without an answer, the people have no name. The message is more important.
	_ = s.call(ctx, "listContacts", map[string]any{"recipient": ids, "allRecipients": true}, &found)
	for _, p := range found {
		s.remember(cmp.Or(p.UUID, p.Number), p.Number, p.name())
	}
}

// remember keeps what is known about a person.
func (s *signal) remember(id, number, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.people[id]
	c.Phone, c.Name = cmp.Or(number, c.Phone), cmp.Or(name, c.Name)
	c.Address = cmp.Or(c.Phone, id) // A person can hide the number.
	s.people[id] = c
}

func (s *signal) contact(ctx context.Context, id string) connector.Contact {
	s.learn(ctx, []string{id})
	s.mu.Lock()
	c := s.people[id]
	s.mu.Unlock()
	c.Address = cmp.Or(c.Address, id)
	c.Name = cmp.Or(c.Name, c.Phone, "Signal user")
	return c
}

// conversation describes a chat. title is the name in the message, for a group
// that Signal does not describe.
func (s *signal) conversation(ctx context.Context, chat, title string) connector.Conversation {
	group, ok := strings.CutPrefix(chat, groupPrefix)
	if !ok {
		peer := s.contact(ctx, chat)
		if chat == s.own {
			peer.Name = "Note to Self" // The same name as in Signal.
		}
		return connector.Conversation{ID: chat, Peer: &peer}
	}
	s.mu.Lock()
	known, ok := s.groups[chat]
	s.mu.Unlock()
	if ok {
		return known
	}
	var found []struct {
		Name    string
		Members []struct{ UUID, Number string }
	}
	err := s.call(ctx, "listGroups", map[string]any{"groupId": []string{group}}, &found)
	if err != nil || len(found) == 0 {
		// Without members, the hub keeps the members that it knows.
		return connector.Conversation{ID: chat, Title: cmp.Or(title, "Signal group")}
	}
	known = connector.Conversation{ID: chat, Title: cmp.Or(found[0].Name, "Signal group")}
	var ids []string
	for _, m := range found[0].Members {
		if id := cmp.Or(m.UUID, m.Number); id != s.own {
			ids = append(ids, id)
		}
	}
	s.learn(ctx, ids)
	for _, id := range ids {
		known.Members = append(known.Members, s.contact(ctx, id))
	}
	s.mu.Lock()
	s.groups[chat] = known
	s.mu.Unlock()
	return known
}

// forget makes the bridge ask again, for example after a change of a name.
func (s *signal) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.people)
	clear(s.groups)
}
