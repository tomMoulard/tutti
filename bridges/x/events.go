package main

import (
	"cmp"
	"encoding/json"
	"html"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"go.mau.fi/mautrix-twitter/pkg/twittermeow"
	"go.mau.fi/mautrix-twitter/pkg/twittermeow/crypto"
	"go.mau.fi/mautrix-twitter/pkg/twittermeow/data/payload"
	"go.mau.fi/mautrix-twitter/pkg/twittermeow/data/response"
	"go.mau.fi/mautrix-twitter/pkg/twittermeow/data/types"
	"go.mau.fi/mautrix-twitter/pkg/twittermeow/methods"
	"go.mau.fi/util/ptr"

	"github.com/tomMoulard/tutti/internal/connector"
)

// chatID returns the ID of a chat in the service without encryption. The
// encrypted service writes the same chat in a different way.
func chatID(id string) string {
	return strings.ReplaceAll(strings.TrimPrefix(id, "g"), ":", "-")
}

// serviceID returns the ID of the same chat in the encrypted service.
func serviceID(id string) string {
	if strings.Contains(id, "-") {
		return strings.ReplaceAll(id, "-", ":")
	}
	return "g" + id
}

// entry is an event with its place in the order of X.
type entry struct {
	event types.TwitterEvent
	order int64
}

func (e entry) message() *types.Message {
	m, _ := e.event.(*types.Message)
	return m
}

// events returns the events that Tutti knows, the oldest first.
func events(inbox *response.TwitterInboxData) []entry {
	var out []entry
	for _, raw := range inbox.Entries {
		var ids map[string]struct {
			ID string `json:"id"`
		}
		event, _, err := raw.Parse()
		if err != nil || event == nil || json.Unmarshal(raw, &ids) != nil {
			continue
		}
		for _, x := range ids {
			out = append(out, entry{event, methods.ParseInt64(x.ID)})
		}
	}
	slices.SortStableFunc(out, func(a, b entry) int { return cmp.Compare(a.order, b.order) })
	return out
}

func (x *xcom) meet(id, name, photo string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.people[id] = person{cmp.Or(name, x.people[id].name), cmp.Or(photo, x.people[id].photo)}
}

func (x *xcom) contact(id string) *connector.Contact {
	x.mu.Lock()
	defer x.mu.Unlock()
	return &connector.Contact{Address: id, Name: cmp.Or(x.people[id].name, "X user")}
}

// sender returns nil for the owner.
func (x *xcom) sender(id string) *connector.Contact {
	if id == x.me {
		return nil
	}
	return x.contact(id)
}

// chat returns a chat that Tutti knows, or a chat that has only its ID.
func (x *xcom) chat(id string) connector.Conversation {
	x.mu.Lock()
	c, ok := x.chats[id]
	x.mu.Unlock()
	if ok {
		return c
	}
	return x.keep(id, "", nil)
}

// keep stores a chat. The ID of a direct chat has the two persons.
func (x *xcom) keep(id, title string, members []string) connector.Conversation {
	c := connector.Conversation{ID: id, Title: title}
	if a, b, ok := strings.Cut(id, "-"); ok {
		if a == x.me {
			a = b
		}
		c.Title, c.Peer = "", x.contact(a)
	} else {
		var names []string
		for _, m := range members {
			if m != x.me {
				c.Members = append(c.Members, *x.contact(m))
				names = append(names, c.Members[len(c.Members)-1].Name)
			}
		}
		c.Title = cmp.Or(title, strings.Join(names, ", "), "Group on X")
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.chats[id] = c
	return c
}

// convert returns the events of an answer for the hub.
func (x *xcom) convert(inbox *response.TwitterInboxData) []connector.Event {
	for id, u := range inbox.Users {
		x.meet(id, u.Name, u.ProfileImageURLHTTPS)
	}
	read := map[string]int64{} // The last message that the owner read in each chat.
	for id, c := range inbox.Conversations {
		members := make([]string, len(c.Participants))
		for i, p := range c.Participants {
			members[i] = p.UserID
		}
		x.keep(chatID(id), c.Name, members)
		read[chatID(id)] = methods.ParseInt64(c.LastReadEventID)
	}
	var out []connector.Event
	for _, e := range events(inbox) {
		switch e := e.event.(type) {
		case *types.Message:
			m := x.message(e)
			m.Seen = methods.ParseInt64(m.ExternalID) <= read[m.Conversation.ID]
			out = append(out, m)
			for _, r := range e.MessageReactions {
				r.ConversationID, r.MessageID = e.ConversationID, m.ExternalID
				out = append(out, x.reaction(r, false))
			}
		case *types.MessageEdit:
			text, _ := content(&e.MessageData)
			out = append(out, connector.MessageEdited{ConversationID: chatID(e.ConversationID), ExternalID: idOf((*types.Message)(e)), Body: text, At: timeOf(e.Time)})
		case *types.MessageDelete:
			for _, m := range e.Messages {
				out = append(out, connector.MessageDeleted{ConversationID: chatID(e.ConversationID), ExternalID: m.MessageID, At: timeOf(e.Time)})
			}
		case *types.MessageReactionCreate:
			out = append(out, x.reaction(types.MessageReaction(*e), false))
		case *types.MessageReactionDelete:
			out = append(out, x.reaction(types.MessageReaction(*e), true))
		case *types.ConversationRead:
			out = append(out, connector.MessagesRead{
				ConversationID: chatID(e.ConversationID), ExternalID: e.LastReadEventID, From: x.sender(e.SenderID), ByOwner: e.SenderID == "" || e.SenderID == x.me, At: timeOf(e.Time),
			})
		}
	}
	return out
}

func (x *xcom) reaction(r types.MessageReaction, removed bool) connector.ReactionChanged {
	return connector.ReactionChanged{
		ConversationID: chatID(r.ConversationID), ExternalID: r.MessageID, From: x.sender(r.SenderID), Emoji: r.EmojiReaction, Removed: removed, At: timeOf(r.Time),
	}
}

func timeOf(msec string) time.Time { return methods.ParseMsecTimestamp(msec) }

// idOf returns the ID of a message. After an edit, the event has a different ID.
func idOf(m *types.Message) string { return cmp.Or(m.MessageData.ID, m.ID) }

func (x *xcom) message(m *types.Message) connector.MessageReceived {
	x.mu.Lock()
	ref := x.sent[m.RequestID]
	x.mu.Unlock()
	e := connector.MessageReceived{
		Conversation: x.chat(chatID(m.ConversationID)), Sender: x.sender(m.MessageData.SenderID), ExternalID: idOf(m), Ref: ref,
		At: timeOf(cmp.Or(m.MessageData.Time, m.Time)), ReplyTo: m.MessageData.ReplyData.ID,
	}
	e.Body, e.Files = content(&m.MessageData)
	return e
}

// content returns the text with the complete addresses in place of the short
// ones of X, and the files.
func content(m *types.MessageData) (string, []connector.File) {
	text := m.Text
	if m.Entities != nil {
		for _, u := range m.Entities.URLs {
			text = strings.ReplaceAll(text, u.URL, cmp.Or(u.ExpandedURL, u.URL))
		}
	}
	text = html.UnescapeString(text)
	var files []connector.File
	attachments := m.Attachments
	if len(attachments) == 0 && m.Attachment != nil {
		attachments = []*types.Attachment{m.Attachment}
	}
	for _, a := range attachments {
		file, info := fileOf(a)
		switch {
		case info == nil: // A card or a post, and its address is in the text.
		case file.Remote == "":
			text += "\n[A file that only the app of X can show]"
		default:
			files = append(files, file)
			// The text ends with the address of the file.
			text = strings.TrimSuffix(strings.TrimSuffix(text, info.ExpandedURL), info.URL)
		}
	}
	return strings.TrimSpace(text), files
}

// fileOf returns no Remote for a file that X encrypts.
func fileOf(a *types.Attachment) (connector.File, *types.AttachmentInfo) {
	info, kind := a.Photo, "image/jpeg"
	switch {
	case a.Video != nil:
		info, kind = a.Video, "video/mp4"
	case a.AnimatedGif != nil:
		info, kind = a.AnimatedGif, "video/mp4"
	case a.File != nil:
		info, kind = a.File, "application/octet-stream"
	}
	if info == nil {
		return connector.File{}, nil
	}
	f := connector.File{MediaType: kind, Remote: info.MediaURLHTTPS, Size: info.FilesizeBytes}
	if v, err := info.VideoInfo.GetHighestBitrateVariant(); err == nil {
		f.Remote, f.Duration = v.URL, time.Duration(info.VideoInfo.DurationMillis)*time.Millisecond
	}
	if info.AudioOnly {
		f.MediaType, f.Voice = "audio/mp4", true
	}
	if u, err := url.Parse(f.Remote); err == nil {
		f.Name = cmp.Or(info.Filename, path.Base(u.Path))
	}
	return f, info
}

// unreadable is the text for what Tutti cannot read. It can also be a reaction.
const unreadable = "[Encrypted by X. Only the app of X can show this.]"

// service returns the new messages of a chat from the encrypted service, the
// oldest first. For all the encrypted ones, it returns only the last one.
func (x *xcom) service(item response.XChatInboxItem) []connector.MessageReceived {
	if item.ConversationDetail.ConversationID == "" {
		return nil
	}
	id := chatID(item.ConversationDetail.ConversationID)
	x.learn(id, item)
	fresh := x.fresh(id, item.LatestMessageEvents)
	var newest *payload.MessageEvent // The last encrypted one.
	for _, e := range fresh {
		if hasKey(e) {
			newest = e
		}
	}
	read := x.readUntil(item)
	var out []connector.MessageReceived
	for _, e := range fresh {
		if hasKey(e) && e != newest {
			continue
		}
		if m, ok := x.decode(id, e); ok {
			m.Seen = orderOf(e) <= read
			out = append(out, m)
		}
	}
	return out
}

// learn stores what the encrypted service tells about a chat.
func (x *xcom) learn(id string, item response.XChatInboxItem) {
	var members []string
	for _, u := range slices.Concat(item.ConversationDetail.ParticipantsResults, item.ConversationDetail.GroupMembersResults) {
		if r := u.Result; r != nil && r.Core != nil {
			photo := ""
			if r.Avatar != nil {
				photo = r.Avatar.ImageURL
			}
			x.meet(u.RestID, r.Core.Name, photo)
		}
		members = append(members, u.RestID)
	}
	x.mu.Lock()
	_, known := x.chats[id]
	if isEncrypted(item) { // X never goes back from this.
		x.encrypted[id] = true
	}
	x.mu.Unlock()
	if !known {
		x.keep(id, "", members) // X encrypts the title of a group.
	}
}

func isEncrypted(item response.XChatInboxItem) bool {
	return len(item.LatestConversationKeyChangeEvents) > 0 || slices.ContainsFunc(slices.Concat(item.LatestMessageEvents, item.EncodedMessageEvents), func(text string) bool {
		e, err := twittermeow.DecodeMessageEvent(text)
		return err == nil && e.Detail != nil && (e.Detail.ConversationKeyChangeEvent != nil || hasKey(e))
	})
}

// hasKey tells if a message needs a key of the chat.
func hasKey(e *payload.MessageEvent) bool {
	m := e.Detail.MessageCreateEvent
	return m != nil && ptr.Val(m.ConversationKeyVersion) != ""
}

func orderOf(e *payload.MessageEvent) int64 { return methods.ParseInt64(ptr.Val(e.SequenceId)) }

// decoded returns the events about a new message, or about its reactions.
func decoded(texts []string) []*payload.MessageEvent {
	var out []*payload.MessageEvent
	for _, text := range texts {
		if e, err := twittermeow.DecodeMessageEvent(text); err == nil && e.Detail != nil && e.Detail.MessageCreateEvent != nil {
			out = append(out, e)
		}
	}
	return out
}

// fresh returns the events that Tutti did not read before, the oldest first.
func (x *xcom) fresh(id string, texts []string) []*payload.MessageEvent {
	out := slices.DeleteFunc(decoded(texts), func(e *payload.MessageEvent) bool {
		// A message can be younger than the changes. The next read gets it from
		// there, with its files.
		return orderOf(e) <= x.last[id] || timeOf(ptr.Val(e.CreatedAtMsec)).After(x.asked)
	})
	slices.SortFunc(out, func(a, b *payload.MessageEvent) int { return cmp.Compare(orderOf(a), orderOf(b)) })
	if len(out) > 0 {
		x.last[id] = orderOf(out[len(out)-1])
	}
	return out
}

// decode returns a message of the encrypted service. ok is false for an event
// that is not a message.
func (x *xcom) decode(id string, event *payload.MessageEvent) (m connector.MessageReceived, ok bool) {
	if hasKey(event) {
		return connector.MessageReceived{
			Conversation: x.chat(id), Sender: x.sender(ptr.Val(event.SenderId)), ExternalID: ptr.Val(event.SequenceId), At: timeOf(ptr.Val(event.CreatedAtMsec)), Body: unreadable,
		}, true
	}
	contents, err := crypto.ParseMessageEntryContentsBytes(event.Detail.MessageCreateEvent.Contents)
	if err != nil || contents.Message == nil {
		return m, false
	}
	return x.message(twittermeow.ConvertXChatMessageContentsToMessage(event, contents.Message, "")), true
}

// readUntil returns the last message that the owner read.
func (x *xcom) readUntil(item response.XChatInboxItem) int64 {
	for _, r := range item.LatestReadEventsPerParticipant {
		if r.ParticipantID.RestID != x.me {
			continue
		}
		if e, err := twittermeow.DecodeMessageEvent(r.LatestMarkConversationReadEvent); err == nil && e.Detail != nil && e.Detail.MarkConversationReadEvent != nil {
			return methods.ParseInt64(ptr.Val(e.Detail.MarkConversationReadEvent.SeenUntilSequenceId))
		}
	}
	return 0
}
