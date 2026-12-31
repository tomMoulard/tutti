package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // The size of a picture.
	_ "image/jpeg" // The size of a picture.
	_ "image/png"  // The size of a picture.
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/methods"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waArmadilloApplication"
	"go.mau.fi/whatsmeow/proto/waArmadilloXMA"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waConsumerApplication"
	"go.mau.fi/whatsmeow/proto/waMediaTransport"
	"go.mau.fi/whatsmeow/proto/waMsgApplication"
	watypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/bridges/internal/meta"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

const (
	noticePrefix = "notice:"
	secretFile   = "secret:"  // The start of Remote for an encrypted file.
	stickerFile  = "sticker:" // The same for a sticker of the store.

	noticeText = "[The older messages of this chat have end-to-end encryption, and a new device such as Tutti cannot read them. Open Messenger to see them. New messages show here.]"
	lateText   = "[Tutti has no key for this encrypted message. Open Messenger to see it.]"
	everyone   = "@everyone"
)

func parseID(s string) int64 {
	id, _ := strconv.ParseInt(s, 10, 64)
	return id
}

// secretID is the ID of an encrypted message. The website makes it this way.
func secretID(otid int64) string { return number(otid &^ (0x1f << 17)) }

// notice tells why an encrypted chat shows no older messages.
func (g *messenger) notice(c chat, since time.Time) connector.Event {
	g.mu.Lock()
	defer g.mu.Unlock()
	return connector.MessageReceived{
		Conversation: g.conversation(&c), ExternalID: noticePrefix + number(since.UnixMilli()), Body: noticeText, At: c.activity, Seen: true, Notice: true,
	}
}

// openSecret connects to the encrypted chats. The first time, it registers
// Tutti as a device of the account. It returns the time of this registration.
func (g *messenger) openSecret(ctx context.Context) (secret, time.Time, error) {
	fail := func(what string, err error) (secret, time.Time, error) {
		return nil, time.Time{}, fmt.Errorf("the encrypted chats of Messenger do not open: %s: %w", what, explain(err))
	}
	jid, since, err := g.store.device(ctx)
	if err != nil {
		return fail("the keys", err)
	}
	device, err := g.store.devices.GetDevice(ctx, jid)
	if err != nil {
		return fail("the keys", err)
	}
	if device == nil {
		if time.Since(since) < time.Hour {
			return nil, since, fmt.Errorf("%w: Tutti asked to be a device of your account less than one hour ago, and it is not one now. Look at your devices on Messenger, wait one hour, then connect again", connector.ErrLogin)
		}
		device = g.store.devices.NewDevice()
		g.site.SetDevice(device)
		if err := g.register(ctx, since); errors.Is(err, connector.ErrLogin) {
			return nil, since, err
		} else if err != nil {
			return fail("no new device", err)
		}
		old, err := g.store.devices.GetDevice(ctx, *device.ID)
		if err == nil && old != nil { // Messenger can give the number of an old device again.
			err = g.store.devices.DeleteDevice(ctx, old)
		}
		if err == nil {
			err = device.Save(ctx)
		}
		if since = time.Now(); err == nil {
			err = g.store.setDevice(ctx, *device.ID, since)
		}
		if err != nil {
			return fail("the keys", err)
		}
	} else {
		g.site.SetDevice(device)
	}
	s, err := g.site.Secret()
	if err != nil {
		return fail("no session", err)
	}
	g.mu.Lock()
	g.secret = s
	g.mu.Unlock()
	s.AddEventHandlerWithSuccessStatus(g.handleSecret)
	if err := s.Connect(); err != nil {
		return fail("no connection", err)
	}
	return s, since, nil
}

// register asks Messenger to accept a new device. It stores the time first, so
// that no problem makes Tutti ask again and again. A connection
// problem does not count.
func (g *messenger) register(ctx context.Context, last time.Time) error {
	if err := g.store.setDevice(ctx, watypes.JID{}, time.Now()); err != nil {
		return err
	}
	err := g.site.RegisterE2EE(ctx, g.me)
	var network *url.Error
	switch {
	case errors.As(err, &network):
		return errors.Join(err, g.store.setDevice(context.WithoutCancel(ctx), watypes.JID{}, last))
	case err != nil:
		return fmt.Errorf("%w: Messenger did not accept Tutti as a device: %w", connector.ErrLogin, err)
	}
	return nil
}

// lateMessage is a message that the keys did not open. The library asks the
// sender for a second copy.
type lateMessage struct{ info watypes.MessageInfo }

// handleSecret gets the events of the encrypted chats. Messenger repeats an
// event until the answer is true.
func (g *messenger) handleSecret(e any) bool {
	g.mu.Lock()
	ctx, stop := g.ctx, g.stop
	wait := job{event: e, done: make(chan bool, 1)}
	switch e := e.(type) {
	case *events.Connected:
		up(g.secretUp)
	case *events.Disconnected:
		g.unlink()
		g.linked, g.unlink = context.WithCancel(context.Background())
	case *events.UndecryptableMessage:
		if e.DecryptFailMode != events.DecryptFailHide {
			time.AfterFunc(lateWait, func() {
				g.mu.Lock()
				defer g.mu.Unlock()
				g.push(job{event: lateMessage{e.Info}})
			})
		}
	case *events.FBMessage, *events.Receipt, *events.GroupInfo:
		g.push(wait)
		g.mu.Unlock()
		select {
		case <-wait.done:
			return true
		case <-ctx.Done():
			return false
		}
	case events.PermanentDisconnect: // Also a key that Messenger does not renew.
		if g.removed(e) {
			if err := g.forgetDevice(ctx); err != nil {
				stop(err)
			}
		}
		stop(closed(e))
	}
	g.mu.Unlock()
	return true
}

// closed explains the end of the connection. When a new try cannot help, or can
// harm the account, the user decides.
func closed(e events.PermanentDisconnect) error {
	switch e.(type) {
	case *events.TemporaryBan:
		return fmt.Errorf("%w: Messenger blocked this account for a time. Open Messenger to see the reason, then connect again later", connector.ErrLogin)
	case *events.ClientOutdated:
		return fmt.Errorf("%w: this version of Tutti is too old for the encrypted chats of Messenger. Install a new version", connector.ErrLogin)
	case *events.StreamReplaced:
		return fmt.Errorf("%w: another program uses the encrypted chats with the keys of Tutti. Stop it, then connect again", connector.ErrLogin)
	}
	return fmt.Errorf("Messenger closed the connection of the encrypted chats: %s", e.PermanentDisconnectDescription()) //nolint:staticcheck // Messenger is a name.
}

// removed tells that Messenger does not know this device now.
func (*messenger) removed(e events.PermanentDisconnect) bool {
	switch e := e.(type) {
	case *events.LoggedOut:
		return true
	case *events.ConnectFailure:
		return e.Reason == events.ConnectFailureNotFound || e.Reason == events.ConnectFailureClientUnknown
	}
	return false
}

// forgetDevice makes the next Run register a new device. The time stays, so
// that Tutti does not register again and again.
func (g *messenger) forgetDevice(ctx context.Context) error {
	jid, since, err := g.store.device(ctx)
	if err != nil {
		return err
	}
	device, err := g.store.devices.GetDevice(ctx, jid)
	if err == nil && device != nil {
		err = g.store.devices.DeleteDevice(ctx, device)
	}
	return errors.Join(err, g.store.setDevice(ctx, watypes.JID{}, since))
}

// secretEvent translates an event of the encrypted chats.
func (g *messenger) secretEvent(ctx context.Context, e any) ([]connector.Event, error) {
	var where watypes.MessageSource
	switch e := e.(type) {
	case *events.FBMessage:
		where = e.Info.MessageSource
	case lateMessage:
		where = e.info.MessageSource
	case *events.Receipt:
		return g.receipt(ctx, e)
	case *events.GroupInfo:
		g.mu.Lock()
		defer g.mu.Unlock()
		if c := g.chats[g.key(parseID(e.JID.User))]; c != nil {
			c.group = true
			for _, id := range e.Join {
				if who := parseID(id.User); who != g.me && !slices.Contains(c.members, who) {
					c.members = append(slices.Clone(c.members), who)
				}
			}
			c.members = slices.DeleteFunc(slices.Clone(c.members), func(id int64) bool {
				return slices.ContainsFunc(e.Leave, func(j watypes.JID) bool { return parseID(j.User) == id })
			})
		}
		return nil, nil
	default:
		return nil, errors.New("this event has no translation")
	}
	id, sender := parseID(where.Chat.User), parseID(where.Sender.User)
	if where.IsFromMe {
		sender = g.me
	}
	if id == 0 || sender == 0 {
		return nil, nil
	}
	g.mu.Lock()
	c := g.get(id)
	c.group = where.Chat.Server == watypes.GroupServer
	err := g.encrypt(ctx, c, id)
	g.mu.Unlock()
	if err == nil {
		err = g.ask(ctx, g.missing(id, sender))
	}
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if c = g.shown(id); c == nil {
		return nil, nil
	}
	if e, ok := e.(lateMessage); ok {
		if _, err := g.store.get(ctx, e.info.ID); !errors.Is(err, errUnknown) {
			return nil, err // The second copy arrived.
		}
		out, err := g.received(ctx, c, connector.MessageReceived{ExternalID: e.info.ID, Body: lateText, At: e.info.Timestamp}, sender, e.info.ID)
		if err == nil {
			err = g.store.addLate(ctx, e.info.ID)
		}
		return out, err
	}
	return g.secretMessage(ctx, c, e.(*events.FBMessage), sender) //nolint:forcetypeassert // The first switch tells it.
}

func (g *messenger) receipt(ctx context.Context, e *events.Receipt) ([]connector.Event, error) {
	if e.Type == watypes.ReceiptTypeDelivered && !e.IsFromMe {
		return g.arrived(ctx, e)
	}
	own := e.Type == watypes.ReceiptTypeReadSelf || e.IsFromMe && e.Type == watypes.ReceiptTypeRead
	if !own && e.Type != watypes.ReceiptTypeRead || len(e.MessageIDs) == 0 {
		return nil, nil
	}
	last, err := g.store.newest(ctx, e.MessageIDs)
	if errors.Is(err, errUnknown) {
		return nil, nil
	}
	if err == nil && own {
		err = g.store.markSeen(ctx, last.chat, last.at)
	}
	return []connector.Event{connector.MessagesRead{ConversationID: number(last.chat), ExternalID: last.id, From: g.reader(e), ByOwner: own, At: e.Timestamp}}, err
}

// arrived tells which messages are on the device of another person.
func (g *messenger) arrived(ctx context.Context, e *events.Receipt) ([]connector.Event, error) {
	var out []connector.Event
	for _, id := range e.MessageIDs {
		m, err := g.store.get(ctx, id)
		if errors.Is(err, errUnknown) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, connector.MessagesArrived{ConversationID: number(m.chat), ExternalID: id, Only: true, From: g.reader(e), At: e.Timestamp})
	}
	return out, nil
}

// reader is the person of a receipt.
func (g *messenger) reader(e *events.Receipt) *connector.Contact {
	g.mu.Lock()
	defer g.mu.Unlock()
	c := g.contact(parseID(e.Sender.User))
	return &c
}

// wrote tells that a person is the author of a message in a chat. The servers of
// Messenger cannot read a change of an encrypted message, so only the receiver
// can check that nobody changes the message of another person.
func (g *messenger) wrote(ctx context.Context, c *chat, sender int64, id string) (bool, error) {
	e, err := g.store.get(ctx, id)
	if errors.Is(err, errUnknown) {
		return false, nil
	}
	return e.sender == sender && g.key(e.chat) == c.key, err
}

func (g *messenger) secretMessage(ctx context.Context, c *chat, e *events.FBMessage, sender int64) ([]connector.Event, error) {
	chatID, at := number(c.key), e.Info.Timestamp
	about := e.FBApplication.GetMetadata().GetQuotedMessage()
	m := connector.MessageReceived{ExternalID: e.Info.ID, At: at, ReplyTo: about.GetStanzaID()}
	if jid, err := watypes.ParseJID(about.GetParticipant()); err == nil {
		m.Mentioned = m.ReplyTo != "" && parseID(jid.User) == g.me
	}
	change := func(id string, x connector.Event) ([]connector.Event, error) {
		if own, err := g.wrote(ctx, c, sender, id); err != nil || !own {
			return nil, err
		}
		return []connector.Event{x}, nil
	}
	var p parts
	switch x := e.Message.(type) {
	case *waConsumerApplication.ConsumerApplication:
		payload := x.GetPayload()
		if key := payload.GetApplicationData().GetRevoke().GetKey(); key != nil {
			return change(key.GetID(), connector.MessageDeleted{ConversationID: chatID, ExternalID: key.GetID(), At: at})
		}
		content := payload.GetContent()
		if r := content.GetReactionMessage(); r != nil {
			return []connector.Event{g.react(c.key, r.GetKey().GetID(), sender, r.GetText(), at)}, nil
		}
		if r := content.GetEditMessage(); r != nil {
			body, mentions := g.readText(r.GetMessage())
			return change(r.GetKey().GetID(), connector.MessageEdited{ConversationID: chatID, ExternalID: r.GetKey().GetID(), Body: body, Mentions: mentions, At: at})
		}
		if content == nil {
			return nil, nil
		}
		p = g.consumer(content, sender == g.me)
	case *waArmadilloApplication.Armadillo:
		content := x.GetPayload().GetContent()
		if content == nil { // The devices of the owner speak to each other.
			return nil, nil
		}
		p = g.armadillo(content, sender == g.me)
		if key := content.GetBumpExistingMessage().GetKey(); key != nil {
			m.ReplyTo = key.GetID()
		}
	default: // For example a new time for the messages that disappear.
		return nil, nil
	}
	if len(p.text) == 0 && len(p.files) == 0 {
		p.text.add(onlyThere)
	}
	m.Body, m.Files, m.Mentions = strings.Join(p.text, "\n"), p.files, p.mentions
	late, err := g.store.isLate(ctx, m.ExternalID)
	if err != nil {
		return nil, err
	}
	if late { // The hub has a text that Tutti wrote.
		return change(m.ExternalID, connector.MessageEdited{ConversationID: chatID, ExternalID: m.ExternalID, Body: cmp.Or(m.Body, noFile), Mentions: m.Mentions, At: at})
	}
	return g.received(ctx, c, m, sender, e.Info.ID)
}

// parts is what a message contains.
type parts struct {
	text     lines
	files    []connector.File
	mentions []connector.Mention
}

// carried is the part that each kind of encrypted file has.
type carried interface {
	GetTransport() *waMediaTransport.WAMediaTransport
}

func (p *parts) file(kind whatsmeow.MediaType, x carried, err error, name, mediaType string) *connector.File {
	t := x.GetTransport()
	data, e := proto.Marshal(t.GetIntegral())
	if err != nil || e != nil || t.GetIntegral().GetDirectPath() == "" {
		p.text.add(noFile)
		return &connector.File{}
	}
	mediaType = cmp.Or(t.GetAncillary().GetMimetype(), mediaType)
	if name == "" {
		major, minor, _ := strings.Cut(mediaType, "/")
		minor, _, _ = strings.Cut(minor, ";")
		name = map[string]string{"image": "picture", "video": "video", "audio": "sound"}[major] + "." + strings.Replace(minor, "jpeg", "jpg", 1)
	}
	remote := secretFile + mediaKinds[kind] + ":" + base64.RawURLEncoding.EncodeToString(data)
	p.files = append(p.files, connector.File{Name: name, MediaType: mediaType, Size: int64(t.GetAncillary().GetFileLength()), Remote: remote}) //nolint:gosec // A size is small.
	return &p.files[len(p.files)-1]
}

// once marks the last file as a file that opens one time.
func (p *parts) once(mine bool) {
	if len(p.files) == 0 {
		return
	}
	if mine {
		p.files = nil
		p.text.add(ownOnce)
		return
	}
	p.files[0].Once = true
}

func (g *messenger) text(p *parts, m *waCommon.MessageText) {
	if m.GetText() != "" {
		body, mentions := g.readText(m)
		p.text.add(body)
		if len(p.text) == 1 {
			p.mentions = mentions
		}
	}
}

func (g *messenger) image(p *parts, m *waConsumerApplication.ConsumerApplication_ImageMessage) {
	x, err := m.Decode()
	p.file(whatsmeow.MediaImage, x.GetIntegral(), err, "", "image/jpeg")
	g.text(p, m.GetCaption())
}

func (g *messenger) video(p *parts, m *waConsumerApplication.ConsumerApplication_VideoMessage) {
	x, err := m.Decode()
	f := p.file(whatsmeow.MediaVideo, x.GetIntegral(), err, "", "video/mp4") // A GIF is also here.
	f.Duration = time.Duration(x.GetAncillary().GetSeconds()) * time.Second
	g.text(p, m.GetCaption())
}

func place(name, address string, at *waCommon.MessageText, l interface {
	GetDegreesLatitude() float64
	GetDegreesLongitude() float64
},
) []string {
	return []string{name, address, at.GetText(), fmt.Sprintf("https://www.openstreetmap.org/?mlat=%f&mlon=%f", l.GetDegreesLatitude(), l.GetDegreesLongitude())}
}

// consumer reads the messages that WhatsApp also has.
func (g *messenger) consumer(content *waConsumerApplication.ConsumerApplication_Content, mine bool) parts {
	var p parts
	switch m := content.GetContent().(type) {
	case *waConsumerApplication.ConsumerApplication_Content_MessageText:
		g.text(&p, m.MessageText)
	case *waConsumerApplication.ConsumerApplication_Content_ExtendedTextMessage:
		g.text(&p, m.ExtendedTextMessage.GetText())
	case *waConsumerApplication.ConsumerApplication_Content_ImageMessage:
		g.image(&p, m.ImageMessage)
	case *waConsumerApplication.ConsumerApplication_Content_VideoMessage:
		g.video(&p, m.VideoMessage)
	case *waConsumerApplication.ConsumerApplication_Content_ViewOnceMessage:
		if x := m.ViewOnceMessage.GetImageMessage(); x != nil {
			g.image(&p, x)
		} else if x := m.ViewOnceMessage.GetVideoMessage(); x != nil {
			g.video(&p, x)
		}
		p.once(mine)
	case *waConsumerApplication.ConsumerApplication_Content_AudioMessage:
		x, err := m.AudioMessage.Decode()
		f := p.file(whatsmeow.MediaAudio, x.GetIntegral(), err, "", "audio/mp4")
		f.Voice, f.Duration = m.AudioMessage.GetPTT(), time.Duration(x.GetAncillary().GetSeconds())*time.Second
	case *waConsumerApplication.ConsumerApplication_Content_DocumentMessage:
		x, err := m.DocumentMessage.Decode()
		p.file(whatsmeow.MediaDocument, x.GetIntegral(), err, cmp.Or(m.DocumentMessage.GetFileName(), "file"), "application/octet-stream")
	case *waConsumerApplication.ConsumerApplication_Content_StickerMessage:
		x, err := m.StickerMessage.Decode()
		if id := x.GetAncillary().GetReceiverFetchID(); err == nil && id != "" {
			p.files = append(p.files, connector.File{Name: "sticker.webp", MediaType: "image/webp", Remote: stickerFile + id})
		} else {
			p.file(whatsmeow.MediaImage, x.GetIntegral(), err, "sticker.webp", "image/webp")
		}
	case *waConsumerApplication.ConsumerApplication_Content_LocationMessage:
		p.text.add(place(m.LocationMessage.GetLocation().GetName(), m.LocationMessage.GetAddress(), nil, m.LocationMessage.GetLocation())...)
	case *waConsumerApplication.ConsumerApplication_Content_LiveLocationMessage:
		p.text.add(place("", "", m.LiveLocationMessage.GetCaption(), m.LiveLocationMessage.GetLocation())...)
	}
	return p
}

// armadillo reads the messages that only Messenger has.
func (g *messenger) armadillo(content *waArmadilloApplication.Armadillo_Content, mine bool) parts {
	var p parts
	raven := func(m *waArmadilloApplication.Armadillo_Content_RavenMessage) {
		if m.GetVideoMessage() != nil {
			x, err := m.DecodeVideoMessage()
			p.file(whatsmeow.MediaVideo, x.GetIntegral(), err, "", "video/mp4")
		} else if m.GetImageMessage() != nil {
			x, err := m.DecodeImageMessage()
			p.file(whatsmeow.MediaImage, x.GetIntegral(), err, "", "image/jpeg")
		}
		if k := m.GetEphemeralType(); k == waArmadilloApplication.Armadillo_Content_RavenMessage_VIEW_ONCE || k == waArmadilloApplication.Armadillo_Content_RavenMessage_ALLOW_REPLAY {
			p.once(mine)
		}
	}
	switch m := content.GetContent().(type) {
	case *waArmadilloApplication.Armadillo_Content_ExtendedContentMessage: // A post, a place, or a link.
		g.extended(&p, m.ExtendedContentMessage)
	case *waArmadilloApplication.Armadillo_Content_BumpExistingMessage_:
		p.text.add("[This message is in the chat again]")
	case *waArmadilloApplication.Armadillo_Content_RavenMessage_:
		raven(m.RavenMessage)
	case *waArmadilloApplication.Armadillo_Content_RavenMessageMsgr:
		raven(m.RavenMessageMsgr)
	case *waArmadilloApplication.Armadillo_Content_ImageGalleryMessage_:
		all, err := m.ImageGalleryMessage.Decode()
		if err != nil {
			p.text.add(noFile)
		}
		for _, x := range all {
			p.file(whatsmeow.MediaImage, x.GetIntegral(), nil, "", "image/jpeg")
		}
	case *waArmadilloApplication.Armadillo_Content_ScreenshotAction_:
		p.text.add("[A screenshot of this chat]")
	}
	return p
}

func (g *messenger) extended(p *parts, m *waArmadilloXMA.ExtendedContentMessage) {
	g.text(p, &waCommon.MessageText{Text: m.MessageText, MentionedJID: m.GetMentionedJID(), Commands: m.GetCommands()})
	address := ""
	for _, x := range m.GetCtas() {
		address = cmp.Or(address, meta.Link(x.GetActionURL()), meta.Link(x.GetNativeURL()))
	}
	if address == "" || !strings.Contains(m.GetMessageText(), address) {
		p.text.add(m.GetTitleText(), m.GetSubtitleText(), address)
	}
}

// readText writes the names of persons in a text, because an encrypted message
// has only the ID of a person there.
func (g *messenger) readText(m *waCommon.MessageText) (string, []connector.Mention) {
	var mentions []connector.Mention
	for _, id := range slices.Compact(slices.Sorted(slices.Values(m.GetMentionedJID()))) {
		jid, err := watypes.ParseJID(id)
		if err != nil || jid.User == "" {
			continue
		}
		who := parseID(jid.User)
		all := meta.Places(m.GetText(), "@"+id)
		if len(all) == 0 {
			all = meta.Places(m.GetText(), "@"+jid.User)
		}
		for _, p := range all {
			mentions = append(mentions, connector.Mention{Part: p, Address: number(who), Owner: who == g.me})
		}
	}
	for _, c := range m.GetCommands() {
		if c.GetCommandType() == waCommon.Command_EVERYONE {
			mentions = append(mentions, connector.Mention{Part: core.Part{Start: int(c.GetOffset()), Length: int(c.GetLength())}, Everyone: true})
		}
	}
	slices.SortFunc(mentions, func(a, b connector.Mention) int { return cmp.Compare(a.Start, b.Start) })
	return connector.ReplaceMentions(m.GetText(), mentions, func(i int, old string) string {
		if mentions[i].Everyone {
			return old
		}
		return "@" + g.contact(parseID(mentions[i].Address)).Name
	})
}

// writeText changes the names in a text to the IDs of the persons. The other
// devices show the name that they know.
func writeText(body string, mentions []connector.Mention) *waCommon.MessageText {
	m := &waCommon.MessageText{}
	text, places := core.ReplaceParts(body, connector.Parts(mentions), func(i int, old string) string {
		if mentions[i].Everyone {
			return everyone
		}
		id := parseID(mentions[i].Address)
		if id == 0 {
			return old
		}
		jid := watypes.NewJID(number(id), watypes.MessengerServer).String()
		if !slices.Contains(m.MentionedJID, jid) {
			m.MentionedJID = append(m.MentionedJID, jid)
		}
		return "@" + jid
	})
	for i, p := range places {
		if mentions[i].Everyone {
			m.Commands = append(m.Commands, &waCommon.Command{CommandType: waCommon.Command_EVERYONE.Enum(), Offset: proto.Uint32(uint32(p.Start)), Length: proto.Uint32(uint32(p.Length))}) //nolint:gosec // A place in a short text.
		}
	}
	m.Text = &text
	return m
}

func wrap(content waConsumerApplication.ConsumerApplication_Content_Content) *waConsumerApplication.ConsumerApplication {
	return &waConsumerApplication.ConsumerApplication{Payload: &waConsumerApplication.ConsumerApplication_Payload{Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
		Content: &waConsumerApplication.ConsumerApplication_Content{Content: content},
	}}}
}

func messageKey(c chat, e entry, me int64) *waCommon.MessageKey {
	k := &waCommon.MessageKey{RemoteJID: proto.String(c.jid.String()), FromMe: proto.Bool(e.sender == me), ID: &e.id}
	if c.group {
		k.Participant = proto.String(watypes.NewJID(number(e.sender), watypes.MessengerServer).String())
	}
	return k
}

func reactionTo(key *waCommon.MessageKey, emoji string) *waConsumerApplication.ConsumerApplication {
	return wrap(&waConsumerApplication.ConsumerApplication_Content_ReactionMessage{ReactionMessage: &waConsumerApplication.ConsumerApplication_ReactionMessage{
		Key: key, Text: &emoji, SenderTimestampMS: proto.Int64(time.Now().UnixMilli()),
	}})
}

func editOf(key *waCommon.MessageKey, text *waCommon.MessageText) *waConsumerApplication.ConsumerApplication {
	return wrap(&waConsumerApplication.ConsumerApplication_Content_EditMessage{EditMessage: &waConsumerApplication.ConsumerApplication_EditMessage{
		Key: key, Message: text, TimestampMS: proto.Int64(time.Now().UnixMilli()),
	}})
}

func removalOf(key *waCommon.MessageKey) *waConsumerApplication.ConsumerApplication {
	return &waConsumerApplication.ConsumerApplication{Payload: &waConsumerApplication.ConsumerApplication_Payload{Payload: &waConsumerApplication.ConsumerApplication_Payload_ApplicationData{
		ApplicationData: &waConsumerApplication.ConsumerApplication_ApplicationData{ApplicationContent: &waConsumerApplication.ConsumerApplication_ApplicationData_Revoke{
			Revoke: &waConsumerApplication.ConsumerApplication_RevokeMessage{Key: key},
		}},
	}}}
}

var errUnlinked = errors.New("the connection to the encrypted chats ended before the answer")

// send gives a message to the library. After a lost connection, the library
// sends the same message again, so the end of the connection also ends the send.
func (g *messenger) send(ctx context.Context, s secret, c chat, m *waConsumerApplication.ConsumerApplication, about *waMsgApplication.MessageApplication_Metadata, id string) (whatsmeow.SendResponse, error) {
	g.mu.Lock()
	linked := g.linked
	g.mu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(linked, cancel)()
	res, err := s.SendFBMessage(ctx, c.jid, m, about, whatsmeow.SendRequestExtra{ID: id})
	if err != nil && linked.Err() != nil {
		err = errUnlinked // The first copy can have left.
	}
	return res, err
}

// change sends a reaction, an edit, or a deletion.
func (g *messenger) change(ctx context.Context, c chat, m *waConsumerApplication.ConsumerApplication) error {
	s, err := g.connection(ctx)
	if err != nil {
		return err
	}
	_, err = g.send(ctx, s, c, m, &waMsgApplication.MessageApplication_Metadata{}, secretID(methods.GenerateEpochID()))
	return explain(err)
}

func (g *messenger) sendSecret(ctx context.Context, c chat, m connector.Outgoing, id string) (string, error) {
	if c.jid.IsEmpty() {
		return "", errors.New("this group moved to end-to-end encryption, and Messenger did not tell its new address yet: try again later")
	}
	s, err := g.connection(ctx)
	if err != nil {
		return "", err
	}
	message := wrap(&waConsumerApplication.ConsumerApplication_Content_MessageText{MessageText: writeText(m.Body, m.Mentions)})
	if len(m.Files) > 0 {
		if message, err = uploadSecret(ctx, s, m.Files[0]); err != nil {
			return "", fmt.Errorf("the file did not leave: %w", explain(err))
		}
	}
	about := &waMsgApplication.MessageApplication_Metadata{}
	// An encrypted message cannot answer a message from before the encryption.
	if m.ReplyTo != "" && inSecret(m.ReplyTo) {
		if e, err := g.store.get(ctx, m.ReplyTo); err == nil {
			about.QuotedMessage = &waMsgApplication.MessageApplication_Metadata_QuotedMessage{
				StanzaID: &e.id, Participant: proto.String(watypes.NewJID(number(e.sender), watypes.MessengerServer).String()),
			}
		}
	}
	g.expect(id, m.Ref)
	res, err := g.send(ctx, s, c, message, about, id)
	if err != nil {
		if slices.ContainsFunc(refusals, func(x error) bool { return errors.Is(err, x) }) {
			return "", fmt.Errorf("the message did not leave: %w", err)
		}
		return "", fmt.Errorf("%w (%w)", meta.Lost("Messenger"), explain(err))
	}
	return id, g.store.add(ctx, entry{id, c.key, g.me, cmp.Or(res.Timestamp, time.Now())}, true)
}

func (g *messenger) readSecret(ctx context.Context, c chat, senders map[int64][]string) error {
	s, err := g.connection(ctx)
	if err != nil {
		return err
	}
	for sender, ids := range senders {
		from := watypes.EmptyJID
		if c.group {
			from = watypes.NewJID(number(sender), watypes.MessengerServer)
		}
		if err := s.MarkRead(ctx, ids, time.Now(), c.jid, from); err != nil {
			return explain(err)
		}
	}
	return nil
}

func (g *messenger) changeMembers(ctx context.Context, c chat, x connector.GroupChange, who int64) error {
	s, err := g.connection(ctx)
	if err != nil {
		return err
	}
	if x.Leave {
		return explain(s.LeaveGroup(ctx, c.jid))
	}
	action := whatsmeow.ParticipantChangeAdd
	if x.Remove != "" {
		action = whatsmeow.ParticipantChangeRemove
	}
	all, err := s.UpdateGroupParticipants(ctx, c.jid, []watypes.JID{watypes.NewJID(number(who), watypes.MessengerServer)}, action)
	if err != nil {
		return explain(err)
	}
	if len(all) == 0 || all[0].Error != 0 {
		return errors.New("Messenger refused this change of the group") //nolint:staticcheck // Messenger is a name.
	}
	return nil
}

// mediaKinds are the kinds of the encrypted files. Each kind has its own key.
var mediaKinds = map[whatsmeow.MediaType]string{
	whatsmeow.MediaImage: "image", whatsmeow.MediaVideo: "video", whatsmeow.MediaAudio: "audio", whatsmeow.MediaDocument: "document",
}

func (g *messenger) downloadSecret(ctx context.Context, remote string) ([]byte, error) {
	kind, text, _ := strings.Cut(strings.TrimPrefix(remote, secretFile), ":")
	data, err := base64.RawURLEncoding.DecodeString(text)
	x := &waMediaTransport.WAMediaTransport_Integral{}
	if err == nil {
		err = proto.Unmarshal(data, x)
	}
	if err != nil {
		return nil, errors.New("this file has no safe address")
	}
	s, err := g.connection(ctx)
	if err != nil {
		return nil, err
	}
	for k, name := range mediaKinds {
		if name == kind {
			if data, err = s.DownloadFB(ctx, x, k); err != nil {
				return nil, fmt.Errorf("the file does not arrive, maybe because it is too old: %w", explain(err))
			}
			return data, nil
		}
	}
	return nil, errors.New("this file has no safe address")
}

// fit makes a size not larger than the preview of a chat.
func fit(w, h int) (uint32, uint32) {
	const side = 400
	if w <= 0 || h <= 0 {
		return side, side
	}
	if m := max(w, h); m > side {
		w, h = max(1, w*side/m), max(1, h*side/m)
	}
	return uint32(w), uint32(h) //nolint:gosec // At most 400.
}

// uploadSecret encrypts a file, and makes the message that has its key.
func uploadSecret(ctx context.Context, s secret, f connector.File) (*waConsumerApplication.ConsumerApplication, error) {
	major, _, _ := strings.Cut(f.MediaType, "/")
	kind := map[string]whatsmeow.MediaType{"image": whatsmeow.MediaImage, "video": whatsmeow.MediaVideo, "audio": whatsmeow.MediaAudio}[major]
	if f.MediaType == "image/gif" {
		kind = whatsmeow.MediaVideo // Messenger shows an animation as a video.
	}
	kind = cmp.Or(kind, whatsmeow.MediaDocument)
	up, err := s.Upload(ctx, f.Data, kind)
	if err != nil {
		return nil, err
	}
	size, _, _ := image.DecodeConfig(bytes.NewReader(f.Data)) // Zero for a file that is not a picture.
	w, h := fit(size.Width, size.Height)
	now := time.Now().Unix()
	t := &waMediaTransport.WAMediaTransport{
		Integral: &waMediaTransport.WAMediaTransport_Integral{FileSHA256: up.FileSHA256, MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256, DirectPath: &up.DirectPath, MediaKeyTimestamp: &now},
		// The apps of Messenger do not show a file without the thumbnail.
		Ancillary: &waMediaTransport.WAMediaTransport_Ancillary{
			FileLength: proto.Uint64(uint64(len(f.Data))), Mimetype: &f.MediaType, ObjectID: &up.ObjectID,
			Thumbnail: &waMediaTransport.WAMediaTransport_Ancillary_Thumbnail{ThumbnailWidth: &w, ThumbnailHeight: &h},
		},
	}
	var seconds *uint32
	if f.Duration > 0 {
		seconds = proto.Uint32(uint32(f.Duration / time.Second)) //nolint:gosec // A file is short.
	}
	none := &waCommon.MessageText{}
	switch kind {
	case whatsmeow.MediaImage:
		m := &waConsumerApplication.ConsumerApplication_ImageMessage{Caption: none}
		err = m.Set(&waMediaTransport.ImageTransport{
			Integral: &waMediaTransport.ImageTransport_Integral{Transport: t}, Ancillary: &waMediaTransport.ImageTransport_Ancillary{Width: &w, Height: &h},
		})
		return wrap(&waConsumerApplication.ConsumerApplication_Content_ImageMessage{ImageMessage: m}), err
	case whatsmeow.MediaVideo:
		m := &waConsumerApplication.ConsumerApplication_VideoMessage{Caption: none}
		more := &waMediaTransport.VideoTransport_Ancillary{Width: &w, Height: &h, Seconds: seconds, GifPlayback: proto.Bool(f.MediaType == "image/gif")}
		if f.MediaType != "image/gif" {
			t.Ancillary.FileLength, more.Sidecar = nil, up.StreamingSidecar
		}
		err = m.Set(&waMediaTransport.VideoTransport{Integral: &waMediaTransport.VideoTransport_Integral{Transport: t}, Ancillary: more})
		return wrap(&waConsumerApplication.ConsumerApplication_Content_VideoMessage{VideoMessage: m}), err
	case whatsmeow.MediaAudio:
		m := &waConsumerApplication.ConsumerApplication_AudioMessage{PTT: &f.Voice}
		err = m.Set(&waMediaTransport.AudioTransport{
			Integral: &waMediaTransport.AudioTransport_Integral{Transport: t}, Ancillary: &waMediaTransport.AudioTransport_Ancillary{Seconds: seconds},
		})
		return wrap(&waConsumerApplication.ConsumerApplication_Content_AudioMessage{AudioMessage: m}), err
	default:
		m := &waConsumerApplication.ConsumerApplication_DocumentMessage{FileName: &f.Name}
		err = m.Set(&waMediaTransport.DocumentTransport{
			Integral: &waMediaTransport.DocumentTransport_Integral{Transport: t}, Ancillary: &waMediaTransport.DocumentTransport_Ancillary{},
		})
		return wrap(&waConsumerApplication.ConsumerApplication_Content_DocumentMessage{DocumentMessage: m}), err
	}
}
