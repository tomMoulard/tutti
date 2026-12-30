package main

import (
	"cmp"
	"context"
	"errors"
	"mime"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
	"go.mau.fi/util/variationselector"

	"github.com/tomMoulard/tutti/internal/connector"
)

// The methods of this file need the lock, except translate.

// meet stores a person.
func (g *instagram) meet(u *slidetypes.User) {
	if u == nil || u.InteropMessagingUserFBID == 0 {
		return
	}
	name := u.FullName
	if name == "" && u.Username != "" {
		name = "@" + u.Username
	}
	id := u.InteropMessagingUserFBID
	g.people[id] = person{
		contact: connector.Contact{Address: strconv.FormatInt(id, 10), Name: cmp.Or(name, g.people[id].contact.Name, "Instagram user")},
		web:     cmp.Or(u.ID, g.people[id].web),
		photo:   cmp.Or(u.ProfilePicURL, g.people[id].photo),
	}
}

func (g *instagram) contact(id int64) connector.Contact {
	if p, ok := g.people[id]; ok {
		return p.contact
	}
	return connector.Contact{Address: strconv.FormatInt(id, 10), Name: "Instagram user"}
}

// keep stores a chat.
func (g *instagram) keep(t *slidetypes.ThreadInfo) *chat {
	key := t.ThreadKey
	if key == 0 {
		key, _ = strconv.ParseInt(t.ID, 10, 64)
	}
	c := g.chats[key]
	if c == nil {
		c = &chat{key: key}
		g.chats[key] = c
	}
	c.short, c.long, c.folder = t.ID, cmp.Or(t.ThreadID, c.long), t.SystemFolder
	if c.accepted && c.folder == "PENDING" {
		c.folder = ""
	}
	c.group, c.title = t.IsGroup || len(t.Users) > 1, t.ThreadTitle
	c.photo = ""
	if c.group {
		c.photo = t.ThreadImageURL
	}
	g.threads[c.short] = key
	if c.long != "" {
		g.threads[c.long] = key
	}
	g.meet(t.Viewer)
	g.members(c, t.Users)
	return c
}

func (g *instagram) members(c *chat, users []*slidetypes.User) {
	c.members = nil
	for _, u := range users {
		if g.meet(u); u.InteropMessagingUserFBID != g.me {
			c.members = append(c.members, u.InteropMessagingUserFBID)
		}
	}
}

func (g *instagram) conversation(c *chat) connector.Conversation {
	out := connector.Conversation{ID: strconv.FormatInt(c.key, 10)}
	if !c.group {
		peer := g.contact(c.key)
		out.Peer = &peer
		return out
	}
	out.Title = cmp.Or(c.title, "Instagram group")
	for _, id := range c.members {
		out.Members = append(out.Members, g.contact(id))
	}
	return out
}

func (c *chat) remember(id string, at time.Time) {
	if !slices.ContainsFunc(c.marks, func(m mark) bool { return m.id == id }) {
		c.marks = append(c.marks, mark{id, at})
		slices.SortStableFunc(c.marks, func(a, b mark) int { return a.at.Compare(b.at) })
		c.marks = c.marks[max(0, len(c.marks)-maxMarks):]
	}
}

// read translates a time to the last message before it.
func (c *chat) read(at time.Time, byOwner bool) []connector.Event {
	for _, m := range slices.Backward(c.marks) {
		if !m.at.After(at) {
			return []connector.Event{connector.MessagesRead{ConversationID: strconv.FormatInt(c.key, 10), ExternalID: m.id, ByOwner: byOwner, At: at}}
		}
	}
	return nil
}

func (g *instagram) react(c *chat, message string, r slidetypes.Reaction, removed bool) connector.Event {
	e := connector.ReactionChanged{
		ConversationID: strconv.FormatInt(c.key, 10), ExternalID: message, Emoji: variationselector.FullyQualify(r.Reaction), Removed: removed, At: r.ReactionTimestampMS.Time,
	}
	if e.At.IsZero() {
		e.At = time.Now()
	}
	if r.SenderFBID != g.me {
		from := g.contact(r.SenderFBID)
		e.From = &from
	}
	return e
}

// noteReaction stores a reaction for the time when a person removes it.
func (g *instagram) noteReaction(message string, r slidetypes.Reaction) {
	note := reaction{message, r.Reaction, r.SenderFBID}
	if r.LogMessageID != "" {
		g.reactions[r.LogMessageID] = note
	}
	g.reactions[message+" "+strconv.FormatInt(r.SenderFBID, 10)] = note
}

// removed finds the reaction that a person removed. Instagram can give only
// the ID of the reaction.
func (g *instagram) removed(e *slidetypes.DeleteReactionEvent) (string, slidetypes.Reaction, bool) {
	note, ok := g.reactions[e.Reaction.LogMessageID]
	if !ok {
		note, ok = g.reactions[e.MessageID+" "+strconv.FormatInt(e.Reaction.SenderFBID, 10)]
	}
	r := e.Reaction
	r.SenderFBID, r.Reaction = note.from, note.emoji
	return note.message, r, ok
}

// translate can ask Instagram for a chat that is new.
func (g *instagram) translate(ctx context.Context, e slidetypes.ClientEvent) ([]connector.Event, error) {
	if e, ok := e.(*slidetypes.TypingNotification); ok {
		return g.typing(e), nil
	}
	d, ok := e.(*slidetypes.Delta)
	if !ok {
		return nil, errors.New("this event has no translation")
	}
	thread := d.ThreadIGID
	received, isMessage := d.Data.(*slidetypes.NewMessageEvent)
	if isMessage && received.Message == nil {
		return nil, nil
	}
	if isMessage {
		thread = cmp.Or(thread, received.Message.ThreadFBID)
	}
	g.mu.Lock()
	c := g.chats[g.threads[thread]]
	isNew := c == nil || !c.group && len(c.members) == 0
	g.mu.Unlock()
	if isMessage && thread != "" && isNew {
		all, err := g.open(ctx, thread)
		if err != nil {
			return nil, err
		}
		g.mu.Lock()
		c = g.chats[g.threads[thread]]
		g.mu.Unlock()
		if c == nil {
			return nil, nil
		}
		return append(all, g.change(c, d)...), nil
	}
	if c == nil {
		return nil, nil // Tutti has no message of this chat.
	}
	return g.change(c, d), nil
}

func (g *instagram) typing(e *slidetypes.TypingNotification) []connector.Event {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := g.chats[g.threads[e.ThreadID]]
	if c == nil || e.ActivityStatus == 0 {
		return nil
	}
	for id, p := range g.people {
		if p.web == strconv.FormatInt(e.SenderID, 10) && id != g.me {
			return []connector.Event{connector.Typing{ConversationID: strconv.FormatInt(c.key, 10), From: p.contact}}
		}
	}
	return nil
}

func (g *instagram) change(c *chat, d *slidetypes.Delta) []connector.Event {
	g.mu.Lock()
	defer g.mu.Unlock()
	if e, ok := d.Data.(*slidetypes.UpdateThreadFolderEvent); ok {
		c.folder = e.Folder
	}
	if c.folder == "SPAM" {
		return nil
	}
	id := strconv.FormatInt(c.key, 10)
	switch e := d.Data.(type) {
	case *slidetypes.NewMessageEvent:
		return g.message(c, e.Message, false)
	case *slidetypes.AdminMessageEvent:
		if e.Message != nil {
			return g.message(c, e.Message, false)
		}
	case *slidetypes.EditMessageEvent:
		return []connector.Event{connector.MessageEdited{ConversationID: id, ExternalID: e.MessageID, Body: e.TextBody, At: e.SlideEditHistoryEntry.TimestampMS.Time}}
	case *slidetypes.DeleteMessageEvent:
		return []connector.Event{connector.MessageDeleted{ConversationID: id, ExternalID: e.MessageID, At: time.Now()}}
	case *slidetypes.CreateReactionEvent:
		g.noteReaction(e.MessageID, e.Reaction)
		return []connector.Event{g.react(c, e.MessageID, e.Reaction, false)}
	case *slidetypes.DeleteReactionEvent:
		if message, r, ok := g.removed(e); ok {
			return []connector.Event{g.react(c, message, r, true)}
		}
	case *slidetypes.MarkReadEvent:
		return c.read(e.ReadTimestampMS.Time, true)
	case *slidetypes.ReadReceiptEvent:
		return c.read(e.ReadReceipt.WatermarkTimestampMS.Time, e.ReadReceipt.ParticipantFBID == g.me)
	case *slidetypes.UpdateThreadNameEvent:
		c.title = e.ThreadName
	case *slidetypes.UpdateThreadImageEvent:
		if c.group {
			c.photo = e.ThreadImage.URI
			return []connector.Event{connector.PhotoChanged{ConversationID: id}}
		}
	case *slidetypes.ParticipantJoinEvent:
		if t := e.Thread.AsIGDirectThread; t != nil {
			c.title = t.ThreadTitle
			g.members(c, t.Users)
		}
	case *slidetypes.ParticipantLeaveEvent:
		c.members = slices.DeleteFunc(slices.Clone(c.members), func(id int64) bool { return id == e.LeftParticipantFBID })
	}
	return nil
}

func (g *instagram) message(c *chat, m *slidetypes.Message, seen bool) []connector.Event {
	id := cmp.Or(m.ID, m.MessageID)
	body, files := content(m, m.SenderFBID == g.me)
	if id == "" || body == "" && len(files) == 0 {
		return nil
	}
	if m.Sender != nil {
		g.meet(&m.Sender.UserDict)
	}
	c.remember(id, m.TimestampMS.Time)
	e := connector.MessageReceived{
		Conversation: g.conversation(c), ExternalID: id, Body: body, Files: files, ReplyTo: m.RepliedToMessageID, At: m.TimestampMS.Time, Seen: seen,
		Mentioned: m.RepliedToMessage != nil && m.RepliedToMessage.SenderFBID == g.me,
	}
	e.Mentions = g.readMentions(m.Mentions)
	e.Mentioned = e.Mentioned || connector.ForOwner(e.Mentions)
	if m.SenderFBID != g.me {
		from := g.contact(m.SenderFBID)
		e.Sender = &from
	} else {
		e.Ref = g.sent[m.OfflineThreadingID]
	}
	out := []connector.Event{e}
	if n := len(m.SlideEditHistory); n > 0 {
		// The hub ignores the first event if it has the message.
		out = append(out, connector.MessageEdited{ConversationID: e.Conversation.ID, ExternalID: id, Body: body, Mentions: e.Mentions, At: m.SlideEditHistory[n-1].TimestampMS.Time})
	}
	for _, r := range m.Reactions {
		g.noteReaction(id, *r)
		out = append(out, g.react(c, id, *r, false))
	}
	return out
}

const (
	onlyThere = "[This message is only on Instagram]"
	// Instagram does not show the sender a picture that opens one time.
	ownOnce = "[A picture or a video that the other person can open one time]"
)

// content returns nothing for a message that is only news about the chat. A
// picture that opens one time is a file with Once. The hub downloads it only
// when the user opens it, and keeps no copy. Its address is empty when
// Instagram does not give it to the website: it then opens only on Instagram.
func content(m *slidetypes.Message, mine bool) (string, []connector.File) {
	var lines []string
	line := func(parts ...string) {
		for _, s := range parts {
			if s != "" && !slices.Contains(lines, s) {
				lines = append(lines, s)
			}
		}
	}
	var files []connector.File
	file := func(address, name, mediaType string) *connector.File {
		if address == "" {
			line("[A file that is only on Instagram]")
			return &connector.File{}
		}
		files = append(files, describe(address, name, mediaType))
		return &files[len(files)-1]
	}
	media := func(all []*slidetypes.Attachment, video bool) {
		for _, a := range all {
			address := cmp.Or(a.AttachmentCDNURL, a.AttachmentCDNFallbackURL)
			if video || a.DashManifest != "" || strings.HasPrefix(describe(address, "", "").MediaType, "video/") {
				file(address, "video.mp4", "video/mp4")
			} else {
				file(cmp.Or(address, a.PreviewCDNURL), "picture.jpg", "image/jpeg")
			}
		}
	}
	once := func(a *slidetypes.Attachment, mode slidetypes.RavenViewMode, video bool) {
		if mode == slidetypes.RavenViewModeKeepInChat {
			media([]*slidetypes.Attachment{cmp.Or(a, &slidetypes.Attachment{})}, video)
			return
		}
		if mine {
			line(ownOnce)
			return
		}
		f := connector.File{Name: "picture.jpg", MediaType: "image/jpeg", Once: true}
		if video {
			f.Name, f.MediaType = "video.mp4", "video/mp4"
		}
		if a != nil {
			f.Remote = cmp.Or(a.AttachmentCDNURL, a.AttachmentCDNFallbackURL)
			if !video {
				f.Remote = cmp.Or(f.Remote, a.PreviewCDNURL, a.PreviewCDNFallbackURL)
			}
		}
		files = append(files, f)
	}
	switch c := m.Content.Content.(type) {
	case *slidetypes.MessageContentText:
		line(cmp.Or(c.TextBody, m.TextBody))
	case *slidetypes.MessageContentAdminText:
		if m.ContentType != "IG_VIDEO_CALL_XMAT" { // For example "Alice left the group".
			return "", nil
		}
		line(m.IGDSnippet)
	case *slidetypes.MessageContentImage:
		media(c.Attachments, false)
	case *slidetypes.MessageContentVideo:
		media(c.Videos, true)
	case *slidetypes.MessageContentMultiMedia:
		media(c.Attachments, false)
	case *slidetypes.MessageContentRavenImage:
		once(c.Attachment, c.ViewMode, false)
	case *slidetypes.MessageContentRavenVideo:
		once(c.Attachment, c.ViewMode, true)
	case *slidetypes.MessageContentAudio:
		for _, a := range c.AudioAttachments {
			f := file(a.AttachmentCDNURL, "sound.m4a", "audio/mp4")
			f.Voice, f.Duration = true, time.Duration(a.PlayableDurationMS)*time.Millisecond
		}
	case *slidetypes.MessageContentAnimatedMedia:
		for _, a := range c.AnimatedMedia {
			if a.AttachmentWebpURL != "" {
				file(a.AttachmentWebpURL, "animation.webp", "image/webp")
			} else {
				file(a.AttachmentMP4URL, "animation.mp4", "video/mp4")
			}
		}
	case *slidetypes.MessageContentSticker:
		file(c.PreviewURL, "sticker.webp", "image/webp")
	case *slidetypes.MessageContentMusicSticker:
		line(strings.Trim(c.AudioTrack.DisplayArtist+": "+c.AudioTrack.Title, ": "), link(c.AttributionLink))
	case *slidetypes.MessageContentXMA: // A post, a story, or a link.
		line(c.XMATextBody)
		if x := c.XMA; x != nil {
			line(cmp.Or(x.HeaderTitleText, x.EyebrowText), x.TitleText, x.CaptionBodyText)
			if address := link(x.TargetURL); !strings.Contains(c.XMATextBody, address) {
				line(address)
			}
		}
	case *slidetypes.MessageContentAIRichResponse:
		line(c.UnifiedResponse)
	case *slidetypes.MessageContentAISearchResponse:
		line(c.MessageTextBody)
	}
	if len(lines) == 0 && len(files) == 0 {
		line(onlyThere)
	}
	return strings.Join(lines, "\n"), files
}

// link returns an address of the web, without the redirection of Meta.
func link(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	if u.Host == "l.facebook.com" || u.Host == "l.instagram.com" {
		return link(u.Query().Get("u"))
	}
	return address
}

// describe takes the name and the type of a file from its address, because
// Instagram does not give them.
func describe(address, name, mediaType string) connector.File {
	f := connector.File{Name: name, MediaType: mediaType, Remote: address}
	u, err := url.Parse(address)
	if err != nil {
		return f
	}
	base := path.Base(u.Path)
	ext := strings.ToLower(path.Ext(base))
	kind := map[string]string{".mp4": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm"}[ext]
	if kind == "" {
		kind = mime.TypeByExtension(ext)
	}
	if ext == "" || kind == "" {
		return f
	}
	f.Name = base
	if major, _, _ := strings.Cut(mediaType, "/"); strings.HasPrefix(kind, major) {
		f.MediaType = kind // A sound can have the extension of a video.
	}
	return f
}
