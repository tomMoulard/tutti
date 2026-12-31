package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/util/variationselector"
	watypes "go.mau.fi/whatsmeow/types"

	"github.com/tomMoulard/tutti/bridges/internal/meta"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// The methods of this file need the lock, except table and ask.

// key returns the chat of an ID. A chat has at most three IDs.
func (g *messenger) key(id int64) int64 {
	for range 2 {
		if k, ok := g.alias[id]; ok {
			id = k
		}
	}
	return id
}

func (g *messenger) contact(id int64) connector.Contact {
	return connector.Contact{Address: number(id), Name: cmp.Or(g.people[id].name, "Messenger user")}
}

func (g *messenger) meet(id int64, name, photo string) {
	if id != 0 {
		g.people[id] = person{cmp.Or(name, g.people[id].name), cmp.Or(photo, g.people[id].photo)}
	}
}

// link stores another ID of a chat.
func (g *messenger) link(ctx context.Context, id, key int64) error {
	if key = g.key(key); id == 0 || key == 0 || g.key(id) == key {
		return nil
	}
	g.alias[id] = key
	if c := g.chats[id]; c != nil && !c.saved {
		delete(g.chats, id)
	}
	return g.store.saveAlias(ctx, id, key)
}

func (g *messenger) get(id int64) *chat {
	key := g.key(id)
	c := g.chats[key]
	if c == nil {
		c = &chat{key: key}
		g.chats[key] = c
	}
	return c
}

// encrypt moves a chat to encryption. id is the encrypted chat, or zero.
func (g *messenger) encrypt(ctx context.Context, c *chat, id int64) error {
	jid := c.jid
	switch {
	case !c.group:
		jid = watypes.NewJID(number(c.key), watypes.MessengerServer)
	case id != 0:
		jid = watypes.NewJID(number(id), watypes.GroupServer)
	}
	if c.secret && c.jid == jid {
		return nil
	}
	c.secret, c.jid = true, jid
	return g.persist(ctx, c)
}

func (g *messenger) persist(ctx context.Context, c *chat) error {
	c.saved = true
	return g.store.saveChat(ctx, c)
}

// ignored are the threads that are no chats of the user: folders, stories, and
// the channels of a community.
func ignored(k table.ThreadType) bool {
	return !k.IsOneToOne() && !slices.Contains([]table.ThreadType{
		table.GROUP_THREAD, table.ROOM, table.MARKETPLACE, table.ENCRYPTED_OVER_WA_GROUP, table.LWG, table.XAC_GROUP,
	}, k)
}

// thread is a line about a chat. Messenger has some forms of it.
type thread struct {
	id           int64
	kind         table.ThreadType
	folder       string
	title, photo string
	activity     int64
	seen         int64
	left         bool
	full         bool // The line has also the title and the times.
}

func (g *messenger) keep(ctx context.Context, t thread) error {
	if ignored(t.kind) {
		return nil
	}
	c := g.get(t.id)
	c.group = !t.kind.IsOneToOne()
	if at := time.UnixMilli(t.activity); t.full && (c.kind == 0 || !at.Before(c.activity)) {
		c.title, c.photo, c.left = t.title, t.photo, t.left
		if t.activity > 0 {
			c.activity = at
		}
	}
	if at := time.UnixMilli(t.seen); at.After(c.seen) {
		c.seen = at
	}
	if t.folder != "" {
		c.pending, c.spam = t.folder == "pending" && !c.accepted, t.folder == "spam"
	}
	if c.kind == 0 || !c.kind.IsWhatsApp() {
		c.kind = t.kind
	}
	if t.kind.IsWhatsApp() {
		id := t.id
		if id == c.hybrid || id == c.open {
			id = 0
		}
		return g.encrypt(ctx, c, id)
	}
	if t.id != c.hybrid && c.open != t.id {
		c.open = t.id
		if err := g.persist(ctx, c); err != nil {
			return err
		}
	}
	if strings.HasPrefix(t.folder, "e2ee_cutover") {
		return g.encrypt(ctx, c, 0)
	}
	return nil
}

// learn reads what a table tells about the persons and the chats.
func (g *messenger) learn(ctx context.Context, t *table.LSTable) error {
	for _, x := range t.LSDeleteThenInsertContact {
		g.meet(x.Id, x.Name, x.ProfilePictureUrl)
	}
	for _, x := range t.LSVerifyContactRowExists {
		g.meet(x.ContactId, x.Name, x.ProfilePictureUrl)
	}
	var problem error
	check := func(err error) { problem = errors.Join(problem, err) }
	for _, x := range t.LSCreateOpenToE2EEThreadLink {
		if x.OpenThreadID == 0 || x.ArmadilloThreadID == 0 {
			continue
		}
		// The chat keeps the ID that the hub knows.
		id, key := x.ArmadilloThreadID, x.OpenThreadID
		if c := g.chats[g.key(id)]; c != nil && c.saved && g.chats[g.key(key)] == nil {
			id, key = key, id
		}
		check(g.link(ctx, id, key))
		c := g.get(key)
		c.open, c.group = x.OpenThreadID, c.group || x.OpenThreadID != x.ArmadilloThreadID
		check(g.encrypt(ctx, c, x.ArmadilloThreadID))
	}
	hybrid := func(thread, id int64, kind table.ThreadType) {
		if thread == 0 || id == 0 || thread == id {
			return
		}
		check(g.link(ctx, thread, id))
		c := g.get(id)
		c.group = c.group || kind == table.ENCRYPTED_OVER_WA_GROUP
		if c.hybrid != thread {
			c.hybrid = thread
			check(g.persist(ctx, c))
		}
		check(g.encrypt(ctx, c, id))
	}
	for _, x := range t.LSVerifyHybridThreadExists {
		hybrid(x.ThreadKey, x.ThreadJID, x.ThreadType)
	}
	for _, x := range t.LSUpdateThreadAuthorityAndMappingWithOTIDFromJID {
		hybrid(x.ThreadKey, x.ThreadJID, 0)
	}
	for _, x := range t.LSVerifyThreadExists {
		check(g.keep(ctx, thread{id: x.ThreadKey, kind: x.ThreadType, folder: x.FolderName}))
	}
	for _, x := range t.LSDeleteThenInsertThread {
		check(g.keep(ctx, thread{x.ThreadKey, x.ThreadType, x.FolderName, x.ThreadName, x.ThreadPictureUrl, x.LastActivityTimestampMs, x.LastReadWatermarkTimestampMs, gone(x.CannotReplyReason), true}))
	}
	for _, x := range t.LSUpdateOrInsertThread {
		check(g.keep(ctx, thread{x.ThreadKey, x.ThreadType, x.FolderName, x.ThreadName, x.ThreadPictureUrl, x.LastActivityTimestampMs, x.LastReadWatermarkTimestampMs, gone(x.CannotReplyReason), true}))
	}
	for _, x := range t.LSMoveThreadToE2EECutoverFolder {
		if c := g.chats[g.key(x.ThreadKey)]; c != nil {
			check(g.encrypt(ctx, c, 0))
		}
	}
	for _, x := range t.LSAddParticipantIdToGroupThread {
		if c := g.chats[g.key(x.ThreadKey)]; c != nil {
			switch {
			case x.ContactId == g.me:
				c.left = false
			case c.group && !slices.Contains(c.members, x.ContactId):
				c.members = append(slices.Clone(c.members), x.ContactId)
			}
		}
	}
	for _, x := range t.LSRemoveParticipantFromThread {
		if c := g.chats[g.key(x.ThreadKey)]; c != nil {
			c.left = c.left || x.ParticipantId == g.me
			c.members = slices.DeleteFunc(slices.Clone(c.members), func(id int64) bool { return id == x.ParticipantId })
		}
	}
	for _, x := range t.LSSyncUpdateThreadName {
		if c := g.chats[g.key(x.ThreadKey)]; c != nil {
			c.title = x.ThreadName
		}
	}
	return problem
}

// gone tells that the owner is not a member of the group now.
func gone(reason string) bool { return reason == "viewer_not_subscribed" }

// ask gets a chat, or a person, that no table described. It asks one time for
// each one, and an answer without it is not an error.
func (g *messenger) ask(ctx context.Context, tasks map[int64]socket.Task) error {
	var all []socket.Task
	g.mu.Lock()
	for id, t := range tasks {
		if !g.asked[id] {
			g.asked[id] = true
			all = append(all, t)
		}
	}
	g.mu.Unlock()
	if len(all) == 0 {
		return nil
	}
	t, err := g.site.ExecuteTasks(ctx, all...)
	if err != nil || t == nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.learn(ctx, t)
}

// missing returns the questions about a message. It needs no lock.
func (g *messenger) missing(chatID, sender int64) map[int64]socket.Task {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := map[int64]socket.Task{}
	c := g.chats[g.key(chatID)]
	if c == nil || c.kind == 0 || c.group && len(c.members) == 0 {
		out[chatID] = &socket.CreateThreadTask{ThreadFBID: chatID, SyncGroup: 1}
	}
	if sender != g.me && g.people[sender].name == "" {
		out[sender] = &socket.GetContactsFullTask{ContactID: sender}
	}
	return out
}

// table translates the changes of the website. online tells that it can ask
// for a chat that is new.
func (g *messenger) table(ctx context.Context, t *table.LSTable, online bool) ([]connector.Event, error) {
	if t == nil {
		return nil, nil
	}
	upsert, all := t.WrapMessages()
	for _, x := range upsert {
		all = append(all, x.Messages...)
	}
	slices.SortStableFunc(all, func(a, b *table.WrappedMessage) int { return cmp.Compare(a.TimestampMs, b.TimestampMs) })
	all = slices.CompactFunc(all, func(a, b *table.WrappedMessage) bool { return a.MessageId == b.MessageId })
	g.mu.Lock()
	err := g.learn(ctx, t)
	g.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for _, m := range all {
		if online && !m.IsAdminMessage {
			if err := g.ask(ctx, g.missing(m.ThreadKey, m.SenderId)); err != nil {
				return nil, err
			}
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for thread, x := range upsert {
		c := g.chats[g.key(thread)]
		if at := time.UnixMilli(x.Range.MinTimestampMs); c != nil && c.open == thread && (c.oldest.At.IsZero() || at.Before(c.oldest.At)) {
			c.oldest = connector.Place{At: at}
			if x.Range.HasMoreBefore {
				c.oldest.ID = x.Range.MinMessageId
			}
		}
	}
	var out []connector.Event
	for _, m := range all {
		if g.Before(time.UnixMilli(m.TimestampMs)) {
			continue
		}
		events, err := g.message(ctx, m)
		if err != nil {
			return nil, err
		}
		out = append(out, events...)
	}
	changes, err := g.changes(ctx, t)
	return append(out, changes...), err
}

// changes translates the changes of the messages that exist.
func (g *messenger) changes(ctx context.Context, t *table.LSTable) ([]connector.Event, error) {
	var out []connector.Event
	for _, x := range t.LSEditMessage {
		e, err := g.store.get(ctx, x.MessageID)
		if err == nil {
			out = append(out, connector.MessageEdited{ConversationID: number(e.chat), ExternalID: x.MessageID, Body: x.Text, At: time.Now()})
		} else if !errors.Is(err, errUnknown) {
			return nil, err
		}
	}
	for _, x := range t.LSUpsertReaction {
		if c := g.shown(x.ThreadKey); c != nil {
			out = append(out, g.react(c.key, x.MessageId, x.ActorId, x.Reaction, time.UnixMilli(x.TimestampMs)))
		}
	}
	for _, x := range t.LSDeleteReaction {
		if c := g.shown(x.ThreadKey); c != nil {
			out = append(out, g.react(c.key, x.MessageId, x.ActorId, "", time.Now()))
		}
	}
	remove := func(thread int64, id string) {
		if c := g.shown(thread); c != nil {
			out = append(out, connector.MessageDeleted{ConversationID: number(c.key), ExternalID: id, At: time.Now()})
		}
	}
	for _, x := range t.LSDeleteMessage {
		remove(x.ThreadKey, x.MessageId)
	}
	for _, x := range t.LSDeleteThenInsertMessage {
		if x.IsUnsent {
			remove(x.ThreadKey, x.MessageId)
		}
	}
	// until gives an event for the last message before a time.
	until := func(thread, ms, person int64, event func(c *chat, last string, from connector.Contact, at time.Time) connector.Event) error {
		c, at := g.shown(thread), time.UnixMilli(ms)
		if c == nil || ms == 0 {
			return nil
		}
		e, err := g.store.before(ctx, c.key, at)
		if errors.Is(err, errUnknown) {
			return nil
		}
		out = append(out, event(c, e.id, g.contact(person), at))
		return err
	}
	read := func(c *chat, last string, from connector.Contact, at time.Time) connector.Event {
		return connector.MessagesRead{ConversationID: number(c.key), ExternalID: last, From: &from, ByOwner: from.Address == number(g.me), At: at}
	}
	arrived := func(c *chat, last string, from connector.Contact, at time.Time) connector.Event {
		return connector.MessagesArrived{ConversationID: number(c.key), ExternalID: last, From: &from, At: at}
	}
	ownRead := func(thread, ms int64) error {
		if c, at := g.shown(thread), time.UnixMilli(ms); c != nil && ms != 0 {
			if at.After(c.seen) {
				c.seen = at
			}
			if err := g.store.markSeen(ctx, c.key, at); err != nil {
				return err
			}
		}
		return until(thread, ms, g.me, read)
	}
	for _, x := range t.LSUpdateDeliveryReceipt {
		if x.ContactId == g.me {
			continue
		}
		if err := until(x.ThreadKey, x.DeliveredWatermarkTimestampMs, x.ContactId, arrived); err != nil {
			return nil, err
		}
	}
	for _, x := range t.LSUpdateReadReceipt {
		var err error
		if x.ContactId == g.me {
			err = ownRead(x.ThreadKey, x.ReadWatermarkTimestampMs)
		} else {
			err = until(x.ThreadKey, x.ReadWatermarkTimestampMs, x.ContactId, read)
		}
		if err != nil {
			return nil, err
		}
	}
	for _, x := range t.LSMarkThreadReadV2 {
		if err := ownRead(x.ThreadKey, x.LastReadWatermarkTimestampMs); err != nil {
			return nil, err
		}
	}
	for _, x := range t.LSUpdateTypingIndicator {
		if c := g.shown(x.ThreadKey); c != nil && x.IsTyping && x.SenderId != g.me {
			out = append(out, connector.Typing{ConversationID: number(c.key), From: g.contact(x.SenderId)})
		}
	}
	for _, x := range t.LSSetThreadImageURL {
		if c := g.shown(x.ThreadKey); c != nil && c.group {
			c.photo = x.ImageURL
			out = append(out, connector.PhotoChanged{ConversationID: number(c.key)})
		}
	}
	return out, nil
}

// shown returns a chat that Tutti shows, or nil.
func (g *messenger) shown(id int64) *chat {
	if c := g.chats[g.key(id)]; c != nil && !c.spam {
		return c
	}
	return nil
}

func (g *messenger) conversation(c *chat) connector.Conversation {
	out := connector.Conversation{ID: number(c.key)}
	if !c.group {
		peer := g.contact(c.key)
		out.Peer = &peer
		return out
	}
	out.Title = cmp.Or(c.title, "Messenger group")
	for _, id := range c.members {
		if id != g.me {
			out.Members = append(out.Members, g.contact(id))
		}
	}
	return out
}

// react translates a reaction. An empty emoji removes the last one, and
// Messenger does not repeat which one it was.
func (g *messenger) react(chat int64, message string, from int64, emoji string, at time.Time) connector.Event {
	note := message + " " + number(from)
	e := connector.ReactionChanged{ConversationID: number(chat), ExternalID: message, Emoji: variationselector.FullyQualify(cmp.Or(emoji, g.reactions[note])), Removed: emoji == "", At: at}
	g.reactions[note] = emoji
	if from != g.me {
		who := g.contact(from)
		e.From = &who
	}
	return e
}

// message translates a message without encryption.
func (g *messenger) message(ctx context.Context, m *table.WrappedMessage) ([]connector.Event, error) {
	c := g.shown(m.ThreadKey)
	// The text of the website about the chat, for example "Alice left the group".
	if c == nil || m.MessageId == "" || m.IsAdminMessage || m.IsUnsent {
		return nil, nil
	}
	body, files := content(m, m.SenderId == g.me)
	at := time.UnixMilli(m.TimestampMs)
	e := connector.MessageReceived{ExternalID: m.MessageId, Body: body, Files: files, ReplyTo: m.ReplySourceId, At: at, Seen: !at.After(c.seen), Mentions: g.readMentions(m)}
	e.Mentioned = m.ReplySourceId != "" && m.ReplyToUserId == g.me
	c.shown++
	return g.received(ctx, c, e, m.SenderId, m.OfflineThreadingId)
}

// received completes a message, and stores who wrote it.
func (g *messenger) received(ctx context.Context, c *chat, e connector.MessageReceived, sender int64, clientID string) ([]connector.Event, error) {
	e.Conversation = g.conversation(c)
	e.Mentioned = e.Mentioned || connector.ForOwner(e.Mentions)
	if sender == g.me {
		e.Ref = g.sent[clientID]
	} else {
		who := g.contact(sender)
		e.Sender = &who
	}
	if !c.saved {
		if err := g.persist(ctx, c); err != nil {
			return nil, err
		}
	}
	if e.At.After(c.activity) {
		c.activity = e.At
	}
	return []connector.Event{e}, g.store.add(ctx, entry{e.ExternalID, c.key, sender, e.At}, e.Seen || sender == g.me)
}

// readMentions returns the persons that a text names. Messenger writes their
// names, and "@everyone" for all the members.
func (g *messenger) readMentions(m *table.WrappedMessage) []connector.Mention {
	all, err := (&socket.MentionData{MentionIDs: m.MentionIds, MentionOffsets: m.MentionOffsets, MentionLengths: m.MentionLengths, MentionTypes: m.MentionTypes}).Parse()
	if err != nil {
		return nil // The names stay a text.
	}
	var out []connector.Mention
	for _, x := range all {
		y := connector.Mention{Part: core.Part{Start: x.Offset, Length: x.Length}}
		switch {
		case x.Type == socket.MentionTypeThread:
			y.Everyone = true
		case x.Type != socket.MentionTypePerson:
			continue
		default:
			y.Address, y.Owner = number(x.ID), x.ID == g.me
		}
		out = append(out, y)
	}
	slices.SortFunc(out, func(a, b connector.Mention) int { return cmp.Compare(a.Start, b.Start) })
	return out
}

const (
	onlyThere = "[This message is only on Messenger]"
	// Tutti does not show the sender a picture that opens one time.
	ownOnce = "[A picture or a video that the other person can open one time]"
	noFile  = "[A file that is only on Messenger]"
)

// thumbs are the stickers of the button beside the text field.
var thumbs = []int64{369239263222822, 369239343222814, 369239383222810}

// lines collects different lines of a text.
type lines []string

func (l *lines) add(parts ...string) {
	for _, s := range parts {
		if s != "" && !slices.Contains(*l, s) {
			*l = append(*l, s)
		}
	}
}

// names are the names of the files that have none.
var names = map[table.AttachmentType][2]string{
	table.AttachmentTypeSticker: {"sticker.webp", "image/webp"}, table.AttachmentTypeImage: {"picture.jpg", "image/jpeg"}, table.AttachmentTypeAnimatedImage: {"animation.gif", "image/gif"},
	table.AttachmentTypeVideo: {"video.mp4", "video/mp4"}, table.AttachmentTypeAudio: {"sound.m4a", "audio/mp4"},
	table.AttachmentTypeEphemeralImage: {"picture.jpg", "image/jpeg"}, table.AttachmentTypeEphemeralVideo: {"video.mp4", "video/mp4"},
}

// content returns the text and the files of a message without encryption.
func content(m *table.WrappedMessage, mine bool) (string, []connector.File) {
	var text lines
	var files []connector.File
	if m.ReplySnippet != "" && len(m.XMAAttachments) > 0 { // For example an answer to a story.
		text.add(m.ReplySnippet)
	}
	text.add(m.Text)
	file := func(kind table.AttachmentType, name string, addresses, types []string) *connector.File {
		address := cmp.Or(addresses...)
		if address == "" {
			text.add(noFile)
			return &connector.File{}
		}
		usual := names[kind]
		f := meta.Describe(address, cmp.Or(name, usual[0], "file"), cmp.Or(cmp.Or(types...), usual[1], "application/octet-stream"))
		if name != "" {
			f.Name = name
		}
		files = append(files, f)
		return &files[len(files)-1]
	}
	seen := map[string]bool{}
	for _, a := range m.BlobAttachments {
		if a.AttachmentFbid != "" && seen[a.AttachmentFbid] {
			continue // Messenger can give the same file two times.
		}
		seen[a.AttachmentFbid] = true
		f := file(a.AttachmentType, a.Filename, []string{a.PlayableUrl, a.PlayableUrlFallback, a.PreviewUrl, a.PreviewUrlFallback}, playable(a.PlayableUrl+a.PlayableUrlFallback, a.PlayableUrlMimeType, a.AttachmentMimeType, a.PreviewUrlMimeType))
		f.Voice, f.Duration = a.AttachmentType == table.AttachmentTypeAudio, time.Duration(a.PlayableDurationMs)*time.Millisecond
		f.Size = a.Filesize
	}
	for _, a := range m.Attachments {
		once := a.EphemeralMediaViewMode != table.EphemeralMediaPermanent && (a.AttachmentType == table.AttachmentTypeEphemeralImage || a.AttachmentType == table.AttachmentTypeEphemeralVideo)
		if once && mine {
			text.add(ownOnce)
			continue
		}
		addresses := []string{a.PlayableUrl, a.PreviewUrl}
		if once && a.AttachmentType == table.AttachmentTypeEphemeralVideo {
			addresses = addresses[:1] // The preview of a video is only a picture.
		}
		if once && cmp.Or(addresses...) == "" { // It opens only on Messenger.
			usual := names[a.AttachmentType]
			files = append(files, connector.File{Name: usual[0], MediaType: usual[1], Once: true})
			continue
		}
		f := file(a.AttachmentType, a.Filename, addresses, playable(a.PlayableUrl, a.PlayableUrlMimeType, a.AttachmentMimeType, a.PreviewUrlMimeType))
		f.Once, f.Duration = once, time.Duration(a.PlayableDurationMs)*time.Millisecond
		f.Voice = a.AttachmentType == table.AttachmentTypeAudio
	}
	if slices.Contains(thumbs, m.StickerId) && len(m.Stickers) == 1 {
		text.add("👍")
	} else {
		for _, a := range m.Stickers {
			file(table.AttachmentTypeSticker, "", []string{a.PlayableUrl, a.PreviewUrl, a.ImageUrl}, playable(a.PlayableUrl, a.PlayableUrlMimeType, "", a.PreviewUrlMimeType))
		}
	}
	for _, a := range m.XMAAttachments { // A post, a place, or a link.
		address := ""
		if a.CTA != nil {
			address = meta.Link(cmp.Or(a.CTA.ActionUrl, a.CTA.NativeUrl))
		}
		if address = cmp.Or(address, meta.Link(a.ActionUrl)); address == "" || !strings.Contains(m.Text, address) {
			text.add(a.TitleText, a.SubtitleText, address)
		}
	}
	if len(text) == 0 && len(files) == 0 {
		text.add(onlyThere)
	}
	return strings.Join(text, "\n"), files
}

// playable returns the types of the file, or the type of its preview when
// Messenger gives only this.
func playable(address, mediaType, second, preview string) []string {
	if address == "" {
		return []string{preview}
	}
	return []string{mediaType, second}
}

func writeMentions(thread int64, all []connector.Mention) *socket.MentionData {
	var out socket.Mentions
	for _, m := range all {
		x := socket.Mention{ID: thread, Offset: m.Start, Length: m.Length, Type: socket.MentionTypeThread}
		if !m.Everyone {
			id := parseID(m.Address)
			if id == 0 {
				continue // The name stays a text.
			}
			x.ID, x.Type = id, socket.MentionTypePerson
		}
		out = append(out, x)
	}
	if len(out) == 0 {
		return nil
	}
	return out.ToData()
}
