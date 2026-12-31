package main

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// stickerPrefix starts the place of a sticker. Other files have an ID.
const stickerPrefix = "sticker/"

// envelope is one event of signal-cli.
type envelope struct {
	SourceUUID, SourceNumber, SourceName string
	Timestamp                            int64
	DataMessage                          *dataMessage
	EditMessage                          *editMessage
	SyncMessage                          *syncMessage
	ReceiptMessage                       *receiptMessage
	TypingMessage                        *typingMessage
}

type dataMessage struct {
	Timestamp int64
	Message   string
	ViewOnce  bool
	// ExpiresInSeconds is the timer of the conversation.
	ExpiresInSeconds   int64
	IsExpirationUpdate bool
	Reaction           *reaction
	Quote              *struct {
		ID                       int64
		AuthorUUID, AuthorNumber string
		Text                     string
	}
	Payment     *struct{}
	Mentions    []mention
	Attachments []attachment
	Sticker     *struct {
		PackID    string
		StickerID int
	}
	RemoteDelete *struct{ TargetTimestamp int64 }
	AdminDelete  *struct {
		TargetTimestamp                      int64
		TargetAuthorUUID, TargetAuthorNumber string
	}
	Contacts   []sharedContact
	PollCreate *struct {
		Question      string
		AllowMultiple bool
		Options       []string
	}
	PollVote *struct {
		AuthorUUID, AuthorNumber string
		TargetSentTimestamp      int64
		OptionIndexes            []int
		VoteCount                int
	}
	GroupInfo *struct{ GroupID, GroupName, Type string }
}

type reaction struct {
	Emoji                                string
	TargetAuthorUUID, TargetAuthorNumber string
	TargetSentTimestamp                  int64
	IsRemove                             bool
}

// mention is a place in the text that stands for the name of a person. Signal
// counts in UTF-16 units.
type mention struct {
	UUID, Number  string
	Start, Length int
}

type attachment struct {
	ContentType, Filename, ID string
	Size                      int64
	IsVoiceNote               bool
}

type editMessage struct {
	TargetSentTimestamp int64
	DataMessage         *dataMessage
}

// syncMessage is news from the other devices of the owner.
type syncMessage struct {
	SentMessage *struct {
		DestinationUUID, DestinationNumber string
		EditMessage                        *editMessage
		dataMessage
	}
	ReadMessages []struct {
		SenderUUID, SenderNumber string
		Timestamp                int64
	}
	// BlockedNumbers is not nil when the owner blocked or unblocked somebody.
	BlockedNumbers []string
	Type           string
}

type receiptMessage struct {
	When       int64
	IsDelivery bool
	IsRead     bool
	Timestamps []int64
}

type typingMessage struct{ Action, GroupID string }

func (s *signal) translate(ctx context.Context, e envelope) []connector.Event {
	source := cmp.Or(e.SourceUUID, e.SourceNumber)
	if source != "" {
		s.remember(source, e.SourceNumber, e.SourceName)
	}
	switch {
	case e.SyncMessage != nil:
		return s.sync(ctx, e.SyncMessage, e.Timestamp)
	case e.EditMessage != nil:
		return s.edit(ctx, source, source, e.EditMessage)
	case e.DataMessage != nil:
		return s.message(ctx, source, source, e.DataMessage)
	case e.ReceiptMessage != nil:
		return s.receipt(ctx, source, e.ReceiptMessage)
	case e.TypingMessage != nil && e.TypingMessage.Action == "STARTED" && time.Since(time.UnixMilli(e.Timestamp)) < 15*time.Second:
		chat := source
		if e.TypingMessage.GroupID != "" {
			chat = groupPrefix + e.TypingMessage.GroupID
		}
		return []connector.Event{connector.Typing{ConversationID: chat, From: s.contact(ctx, source)}}
	}
	return nil
}

func (s *signal) sync(ctx context.Context, m *syncMessage, at int64) []connector.Event {
	if m.Type != "" { // The phone sent the names of the contacts or the groups.
		s.forget()
	}
	if m.BlockedNumbers != nil {
		return []connector.Event{connector.BlocksChanged{}}
	}
	if sent := m.SentMessage; sent != nil {
		chat := cmp.Or(sent.DestinationUUID, sent.DestinationNumber)
		if chat != "" {
			s.remember(chat, sent.DestinationNumber, "")
		}
		if sent.EditMessage != nil {
			return s.edit(ctx, chat, s.own, sent.EditMessage)
		}
		return s.message(ctx, chat, s.own, &sent.dataMessage)
	}
	var ids []string
	for _, r := range m.ReadMessages {
		ids = append(ids, idOf(cmp.Or(r.SenderUUID, r.SenderNumber), r.Timestamp))
	}
	return s.read(ctx, ids, nil, at)
}

// receipt translates what another person did with the messages of the owner.
func (s *signal) receipt(ctx context.Context, source string, r *receiptMessage) []connector.Event {
	from := s.contact(ctx, source)
	var ids []string
	for _, t := range r.Timestamps {
		ids = append(ids, idOf(s.own, t))
	}
	if r.IsRead {
		return s.read(ctx, ids, &from, r.When)
	}
	if !r.IsDelivery {
		return nil
	}
	var out []connector.Event
	for _, id := range ids {
		if m, ok := s.store.get(ctx, s.store.original(ctx, id)); ok {
			out = append(out, connector.MessagesArrived{ConversationID: m.chat, ExternalID: m.id, Only: true, From: &from, At: time.UnixMilli(r.When)})
		}
	}
	return out
}

// read finds the latest of the messages in each chat. from is nil when the
// owner read them.
func (s *signal) read(ctx context.Context, ids []string, from *connector.Contact, at int64) []connector.Event {
	last := map[string]entry{}
	for _, id := range ids {
		if m, ok := s.store.get(ctx, s.store.original(ctx, id)); ok && !m.at.Before(last[m.chat].at) {
			last[m.chat] = m
		}
	}
	var out []connector.Event
	for chat, m := range last {
		if from == nil {
			_ = s.store.markSeen(ctx, chat, m.at) // Without it, a person gets the receipt again.
		}
		out = append(out, connector.MessagesRead{ConversationID: chat, ExternalID: m.id, From: from, ByOwner: from == nil, At: time.UnixMilli(at)})
	}
	return out
}

// place returns the conversation of a message. other is the person of a direct
// conversation.
func place(other string, m *dataMessage) string {
	if m.GroupInfo != nil {
		return groupPrefix + m.GroupInfo.GroupID
	}
	return other
}

func (s *signal) edit(ctx context.Context, other, author string, e *editMessage) []connector.Event {
	m := e.DataMessage
	if m == nil {
		return nil
	}
	id := s.store.original(ctx, idOf(author, e.TargetSentTimestamp))
	// Without this, a later change of the message has no effect.
	_ = s.store.edited(ctx, idOf(author, m.Timestamp), id)
	body, mentions := s.text(ctx, m)
	return []connector.Event{connector.MessageEdited{
		ConversationID: place(other, m), ExternalID: id, Body: body, Mentions: mentions, At: time.UnixMilli(m.Timestamp),
	}}
}

func (s *signal) message(ctx context.Context, other, author string, m *dataMessage) (events []connector.Event) {
	chat, at := place(other, m), time.UnixMilli(m.Timestamp)
	if chat == "" || author == "" {
		return nil
	}
	if m.GroupInfo != nil && m.GroupInfo.Type == "UPDATE" {
		s.mu.Lock()
		delete(s.groups, chat)
		s.mu.Unlock()
		// Signal does not tell what changed. It is the picture or the timer, possibly.
		news := []connector.Event{connector.PhotoChanged{ConversationID: chat}}
		if timer, ok := s.timer(ctx, chat); ok {
			news = append(news, connector.TimerChanged{ConversationID: chat, Timer: timer, At: at})
		}
		defer func() { events = append(news, events...) }()
	}
	var from *connector.Contact
	sender := ""
	if author != s.own {
		c := s.contact(ctx, author)
		from, sender = &c, author
	}
	deleted := func(author string, timestamp int64) []connector.Event {
		return []connector.Event{connector.MessageDeleted{ConversationID: chat, ExternalID: s.store.original(ctx, idOf(author, timestamp)), At: at}}
	}
	switch {
	case m.Reaction != nil:
		r := m.Reaction
		return []connector.Event{connector.ReactionChanged{
			ConversationID: chat, ExternalID: s.store.original(ctx, idOf(cmp.Or(r.TargetAuthorUUID, r.TargetAuthorNumber), r.TargetSentTimestamp)),
			From: from, Emoji: r.Emoji, Removed: r.IsRemove, At: at,
		}}
	case m.PollVote != nil:
		v := m.PollVote
		poll := s.store.original(ctx, idOf(cmp.Or(v.AuthorUUID, v.AuthorNumber), v.TargetSentTimestamp))
		if from == nil {
			_ = s.store.voted(ctx, poll, v.VoteCount) // Without it, the next vote of Tutti has no effect.
		}
		return []connector.Event{connector.CardAnswered{ConversationID: chat, ExternalID: poll, From: from, Choices: append([]int{}, v.OptionIndexes...), At: at}}
	case m.RemoteDelete != nil:
		return deleted(author, m.RemoteDelete.TargetTimestamp)
	case m.AdminDelete != nil:
		return deleted(cmp.Or(m.AdminDelete.TargetAuthorUUID, m.AdminDelete.TargetAuthorNumber), m.AdminDelete.TargetTimestamp)
	}
	timer := time.Duration(m.ExpiresInSeconds) * time.Second
	body, mentions := s.text(ctx, m)
	out := connector.MessageReceived{ExternalID: idOf(author, m.Timestamp), Sender: from, Body: body, Mentions: mentions, Files: filesOf(m), Card: cardOf(m), At: at, Timer: timer}
	if out.Body == "" && out.Files == nil && out.Card == nil {
		if m.IsExpirationUpdate {
			return []connector.Event{connector.TimerChanged{ConversationID: chat, Timer: timer, At: at}}
		}
		return nil // A change of a group, or a call.
	}
	title := ""
	if m.GroupInfo != nil {
		title = m.GroupInfo.GroupName
	}
	out.Conversation = s.conversation(ctx, chat, title)
	inGroup := m.GroupInfo != nil && from != nil
	if q := m.Quote; q != nil {
		asker := cmp.Or(q.AuthorUUID, q.AuthorNumber)
		out.ReplyTo = s.store.original(ctx, idOf(asker, q.ID))
		out.Quote = &connector.Quote{Body: q.Text, Author: s.contact(ctx, asker).Name, Mine: asker == s.own}
		out.Mentioned = inGroup && asker == s.own
	}
	out.Mentioned = out.Mentioned || inGroup && connector.ForOwner(mentions)
	// Without this entry, the receipts of the message fail. The message itself is
	// more important.
	_ = s.store.add(ctx, entry{id: out.ExternalID, chat: chat, sender: sender, text: cmp.Or(out.Body, out.Card.Title()), at: at}, false)
	return []connector.Event{out}
}

// text returns the text of a message, with the names of the people in it.
func (s *signal) text(ctx context.Context, m *dataMessage) (string, []connector.Mention) {
	mentions := make([]connector.Mention, len(m.Mentions)) // They are in the order of the text.
	names := make([]string, len(m.Mentions))
	for i, x := range m.Mentions {
		who := s.contact(ctx, cmp.Or(x.UUID, x.Number))
		mentions[i] = connector.Mention{Part: core.Part{Start: x.Start, Length: x.Length}, Address: who.Address, Owner: x.UUID == s.own}
		names[i] = "@" + who.Name
	}
	text, mentions := connector.ReplaceMentions(m.Message, mentions, func(i int, _ string) string { return names[i] })
	if text == "" || m.ViewOnce {
		return special(m), nil
	}
	return text, mentions
}

// special returns a text for a message that has none.
func special(m *dataMessage) string {
	switch {
	case m.ViewOnce:
		return "[Open Signal on the phone to see this one time]"
	case m.Payment != nil:
		return "[Payment in Signal]"
	}
	return ""
}

func filesOf(m *dataMessage) []connector.File {
	if m.ViewOnce {
		return nil
	}
	var out []connector.File
	for _, a := range m.Attachments {
		major, sub, _ := strings.Cut(a.ContentType, "/")
		sub, _, _ = strings.Cut(sub, ";")
		kind := map[string]string{"image": "picture", "video": "video", "audio": "sound"}[major]
		out = append(out, connector.File{
			Name: cmp.Or(a.Filename, cmp.Or(kind, "file")+"."+cmp.Or(sub, "bin")), MediaType: a.ContentType, Size: a.Size, Voice: a.IsVoiceNote, Remote: a.ID,
		})
	}
	if x := m.Sticker; x != nil {
		out = append(out, connector.File{Name: "sticker.webp", MediaType: "image/webp", Remote: fmt.Sprint(stickerPrefix, x.PackID, "/", x.StickerID)})
	}
	return out
}
