package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waHistorySync"
	"go.mau.fi/whatsmeow/proto/waWeb"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
	"github.com/tomMoulard/tutti/internal/core"
)

// pageSize is the number of old messages in one answer of the phone.
const pageSize = 50

// phoneWait is how long the phone has to give older messages.
var phoneWait = 30 * time.Second

// phone is the part of the WhatsApp library that the connector uses. A test
// replaces it.
type phone interface {
	AddEventHandler(handler whatsmeow.EventHandler) uint32
	Connect() error
	Disconnect()
	SendMessage(ctx context.Context, to types.JID, message *waE2E.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error)
	GenerateMessageID() types.MessageID
	BuildReaction(chat, sender types.JID, id types.MessageID, reaction string) *waE2E.Message
	BuildEdit(chat types.JID, id types.MessageID, message *waE2E.Message) *waE2E.Message
	BuildRevoke(chat, sender types.JID, id types.MessageID) *waE2E.Message
	BuildPollCreation(name string, answers []string, selectable int) *waE2E.Message
	BuildPollVote(ctx context.Context, poll *types.MessageInfo, answers []string) (*waE2E.Message, error)
	DecryptPollVote(ctx context.Context, vote *events.Message) (*waE2E.PollVoteMessage, error)
	buildEventAnswer(ctx context.Context, event *types.MessageInfo, r waE2E.EventResponseMessage_EventResponseType) (*waE2E.Message, error)
	readEventAnswer(ctx context.Context, e *events.Message) (waE2E.EventResponseMessage_EventResponseType, error)
	Upload(ctx context.Context, data []byte, kind whatsmeow.MediaType) (whatsmeow.UploadResponse, error)
	DownloadAny(ctx context.Context, msg *waE2E.Message) ([]byte, error)
	MarkRead(ctx context.Context, ids []types.MessageID, at time.Time, chat, sender types.JID, extra ...types.ReceiptType) error
	IsOnWhatsApp(ctx context.Context, phones []string) ([]types.IsOnWhatsAppResponse, error)
	CreateGroup(ctx context.Context, req whatsmeow.ReqCreateGroup) (*types.GroupInfo, error)
	SetGroupName(ctx context.Context, group types.JID, name string) error
	UpdateGroupParticipants(ctx context.Context, group types.JID, people []types.JID, change whatsmeow.ParticipantChange) ([]types.GroupParticipant, error)
	LeaveGroup(ctx context.Context, group types.JID) error
	GetGroupInfo(ctx context.Context, jid types.JID) (*types.GroupInfo, error)
	GetSubGroups(ctx context.Context, community types.JID) ([]*types.GroupLinkTarget, error)
	ParseWebMessage(chat types.JID, m *waWeb.WebMessageInfo) (*events.Message, error)

	SetDisappearingTimer(ctx context.Context, chat types.JID, timer time.Duration, at time.Time) error
	GetBlocklist(ctx context.Context, version string) (*types.Blocklist, error)
	UpdateBlocklist(ctx context.Context, jid types.JID, action events.BlocklistChangeAction, version string) (*types.Blocklist, error)
	GetUserInfo(ctx context.Context, people []types.JID) (map[types.JID]types.UserInfo, error)
	SetStatusMessage(ctx context.Context, status types.SetStatusInput) error
	SetGroupPhoto(ctx context.Context, jid types.JID, photo []byte) (string, error)
	pushName() string
	setPushName(ctx context.Context, name string) error
	// askOlder asks the phone for the messages from before one. The answer is an
	// event of the type ON_DEMAND.
	askOlder(ctx context.Context, before *types.MessageInfo, count int) error
	own() (number, hidden types.JID)
	numberOf(ctx context.Context, hidden types.JID) types.JID
	nameOf(ctx context.Context, jid types.JID) string
	GetProfilePictureInfo(ctx context.Context, jid types.JID, p *whatsmeow.GetProfilePictureParams) (*types.ProfilePictureInfo, error)
}

type client struct{ *whatsmeow.Client }

func (c client) askOlder(ctx context.Context, before *types.MessageInfo, count int) error {
	_, err := c.SendPeerMessage(ctx, c.BuildHistorySyncRequest(before, count))
	return err
}

func (c client) own() (types.JID, types.JID) {
	return c.Store.GetJID().ToNonAD(), c.Store.GetLID().ToNonAD()
}

func (c client) numberOf(ctx context.Context, hidden types.JID) types.JID {
	number, _ := c.Store.LIDs.GetPNForLID(ctx, hidden)
	return number.ToNonAD()
}

func (c client) nameOf(ctx context.Context, jid types.JID) string {
	i, _ := c.Store.Contacts.GetContact(ctx, jid)
	return cmp.Or(i.FullName, i.FirstName, i.BusinessName, i.PushName)
}

type whatsApp struct {
	connector.Period

	phone   phone
	history *history
	// photos is the start of the address of each photo.
	photos string

	mu     sync.Mutex
	groups map[types.JID]connector.Conversation
	// members holds the ID that a group uses for each address.
	members map[types.JID]map[string]types.JID
	// failed holds the groups that WhatsApp did not describe, and when.
	failed map[types.JID]time.Time
	// communities holds the community that gives the picture of a group: the
	// group itself, or the one above the group for the announcements.
	communities map[types.JID]types.JID

	// connected is closed when the first connection is ready.
	connected   chan struct{}
	online      sync.Once
	connectWait time.Duration

	// asked holds the requests for older messages of each chat.
	asked map[types.JID]chan *waHistorySync.Conversation

	// echoes holds what this device sent, until the hub has it.
	echoes []connector.Event
	wake   chan struct{}
}

// groupRetry is the time before the bridge asks again for a group that
// WhatsApp did not describe.
const groupRetry = 5 * time.Minute

var errNoGroup = errors.New("WhatsApp did not describe this group a short time ago")

var _ connector.Finder = (*whatsApp)(nil)

var (
	_ connector.Connector = (*whatsApp)(nil)
	_ connector.Historian = (*whatsApp)(nil)
)

func newConnector(p phone, h *history) *whatsApp {
	return &whatsApp{
		phone: p, history: h, photos: "https://", groups: map[types.JID]connector.Conversation{}, members: map[types.JID]map[string]types.JID{},
		failed: map[types.JID]time.Time{}, communities: map[types.JID]types.JID{}, asked: map[types.JID]chan *waHistorySync.Conversation{}, connected: make(chan struct{}), wake: make(chan struct{}, 1), connectWait: 10 * time.Second,
	}
}

// ready waits a short time for the first connection. The hub can give a
// message to the bridge before WhatsApp answered.
func (w *whatsApp) ready(ctx context.Context) error {
	select {
	case <-w.connected:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(w.connectWait):
		return errors.New("WhatsApp is not connected: the message did not leave")
	}
}

func (*whatsApp) Network() string { return "whatsapp" }

// Capabilities must be the same as in bridge.Known. WhatsApp tells who writes
// only to a device that is online, and then the phone stops its notifications.
// Thus there is no typing signal.
func (*whatsApp) Capabilities() connector.Capabilities { return bridge.Capabilities("whatsapp") }

func (*whatsApp) Typing(context.Context, string) error { return connector.ErrUnsupported }

func (*whatsApp) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

func (*whatsApp) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

func (*whatsApp) EndCall(context.Context, string) error { return connector.ErrUnsupported }

// person returns the phone number of a person. WhatsApp also uses a hidden ID.
func (w *whatsApp) person(ctx context.Context, jid, other types.JID) types.JID {
	jid, other = jid.ToNonAD(), other.ToNonAD()
	if jid.Server != types.HiddenUserServer {
		return jid
	}
	if other.Server == types.DefaultUserServer {
		return other
	}
	if number := w.phone.numberOf(ctx, jid); !number.IsEmpty() {
		return number
	}
	return jid
}

func (w *whatsApp) contact(ctx context.Context, jid types.JID, name string) connector.Contact {
	c := connector.Contact{Address: jid.String(), Name: cmp.Or(w.phone.nameOf(ctx, jid), name)}
	if jid.Server == types.DefaultUserServer {
		c.Phone = "+" + jid.User
		c.Address = c.Phone
	}
	c.Name = cmp.Or(c.Name, c.Phone, "WhatsApp user")
	return c
}

func (w *whatsApp) conversation(ctx context.Context, chat types.JID, name string) (connector.Conversation, error) {
	if chat.Server != types.GroupServer {
		peer := w.contact(ctx, chat, name)
		return connector.Conversation{ID: chat.String(), Peer: &peer}, nil
	}
	w.mu.Lock()
	known, ok := w.groups[chat]
	w.mu.Unlock()
	if ok {
		return known, nil
	}
	info, err := w.phone.GetGroupInfo(ctx, chat)
	if err != nil {
		return known, err
	}
	me, hidden := w.phone.own()
	known = connector.Conversation{ID: chat.String(), Title: info.Name}
	ids := map[string]types.JID{}
	for _, p := range info.Participants {
		jid := w.person(ctx, p.JID, p.PhoneNumber)
		if jid != me && jid != hidden {
			member := w.contact(ctx, jid, p.DisplayName)
			known.Members, ids[member.Address] = append(known.Members, member), p.JID.ToNonAD()
		}
	}
	w.mu.Lock()
	w.groups[chat], w.members[chat] = known, ids
	delete(w.communities, chat)
	switch {
	case info.IsParent:
		w.communities[chat] = chat
	case info.IsDefaultSubGroup && !info.LinkedParentJID.IsEmpty():
		w.communities[chat] = info.LinkedParentJID.ToNonAD()
	}
	w.mu.Unlock()
	return known, nil
}

// describe is conversation for a message that arrives. Each request waits in
// the handler of the events, so a group that WhatsApp did not describe is not
// asked again for some minutes.
func (w *whatsApp) describe(ctx context.Context, chat types.JID, name string) (connector.Conversation, error) {
	w.mu.Lock()
	at, bad := w.failed[chat]
	w.mu.Unlock()
	if bad && time.Since(at) < groupRetry {
		return connector.Conversation{}, errNoGroup
	}
	conv, err := w.conversation(ctx, chat, name)
	w.mu.Lock()
	defer w.mu.Unlock()
	if err != nil {
		w.failed[chat] = time.Now()
	} else {
		delete(w.failed, chat)
	}
	return conv, err
}

func (w *whatsApp) OpenDirect(ctx context.Context, address string) (string, error) {
	if strings.Contains(address, "@") {
		jid, err := types.ParseJID(address)
		return jid.String(), err
	}
	found, err := w.phone.IsOnWhatsApp(ctx, []string{address})
	if err != nil {
		return "", err
	}
	if len(found) == 0 || !found[0].IsIn {
		return "", fmt.Errorf("%s does not use WhatsApp", address)
	}
	return w.person(ctx, found[0].JID, found[0].PhoneNumber).String(), nil
}

// FindNumber implements connector.Finder.
func (w *whatsApp) FindNumber(ctx context.Context, phone string) (connector.Contact, error) {
	id, err := w.OpenDirect(ctx, phone)
	if err != nil {
		return connector.Contact{}, err
	}
	jid, err := types.ParseJID(id)
	return w.contact(ctx, jid, ""), err
}

// groupName cuts a title at the limit of WhatsApp.
func groupName(title string) string {
	name := []rune(title)
	return string(name[:min(len(name), 25)])
}

// ChangeGroup implements connector.GroupEditor.
func (w *whatsApp) ChangeGroup(ctx context.Context, g connector.GroupChange) error {
	group, err := types.ParseJID(g.ConversationID)
	if err != nil {
		return err
	}
	switch {
	case g.Rename != "":
		err = w.phone.SetGroupName(ctx, group, groupName(g.Rename))
	case g.Leave:
		err = w.phone.LeaveGroup(ctx, group)
	default:
		change := whatsmeow.ParticipantChangeAdd
		if g.Remove != "" {
			change = whatsmeow.ParticipantChangeRemove
		}
		err = w.changeMember(ctx, group, g.Add+g.Remove, change)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.groups, group)
	return err
}

func (w *whatsApp) changeMember(ctx context.Context, group types.JID, address string, change whatsmeow.ParticipantChange) error {
	w.mu.Lock()
	jid, ok := w.members[group][address] // The ID that this group uses.
	w.mu.Unlock()
	if !ok {
		id, err := w.OpenDirect(ctx, address)
		if err != nil {
			return err
		}
		if jid, err = types.ParseJID(id); err != nil {
			return err
		}
	}
	people, err := w.phone.UpdateGroupParticipants(ctx, group, []types.JID{jid}, change)
	if err != nil {
		return err
	}
	for _, p := range people {
		if p.Error != 0 {
			return fmt.Errorf("WhatsApp refused %s: try it on the phone", w.person(ctx, p.JID, p.PhoneNumber).User)
		}
	}
	return nil
}

func (w *whatsApp) CreateGroup(ctx context.Context, title string, addresses []string) (string, error) {
	req := whatsmeow.ReqCreateGroup{Name: groupName(title)}
	for _, a := range addresses {
		id, err := w.OpenDirect(ctx, a)
		if err != nil {
			return "", err
		}
		jid, err := types.ParseJID(id)
		if err != nil {
			return "", err
		}
		req.Participants = append(req.Participants, jid)
	}
	info, err := w.phone.CreateGroup(ctx, req)
	if err != nil {
		return "", err
	}
	for _, p := range info.Participants {
		if p.Error != 0 {
			return "", fmt.Errorf("WhatsApp made the group, but it refused %s: add this person on the phone", w.person(ctx, p.JID, p.PhoneNumber).User)
		}
	}
	return info.JID.String(), nil
}

func (w *whatsApp) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	chat, err := types.ParseJID(m.ConversationID)
	if err != nil {
		return "", err
	}
	// A name in a group and a file ask WhatsApp before the message leaves.
	if err := w.ready(ctx); err != nil {
		return "", err
	}
	quote, err := w.quote(ctx, chat, m.ReplyTo)
	if err != nil {
		return "", err
	}
	if m.Body, quote, err = w.writeMentions(ctx, chat, m, quote); err != nil {
		return "", err
	}
	quote = expire(quote, m.Timer)
	msg := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: &m.Body, ContextInfo: quote}}
	if m.Place != nil {
		msg = &waE2E.Message{LocationMessage: locationMessage(*m.Place, quote)}
	}
	if m.Card != nil {
		msg = w.cardMessage(*m.Card, quote)
	}
	if len(m.Files) > 0 {
		if msg, err = w.media(ctx, m.Files[0], m.Body, quote); err != nil {
			return "", err
		}
	}
	id := w.phone.GenerateMessageID()
	// The phone can show the message before the answer of the server.
	if err := w.history.add(ctx, entry{id: id, chat: chat, text: cmp.Or(m.Body, m.Card.Title()), at: time.Now()}, true); err != nil {
		return "", err
	}
	return id, w.send(ctx, chat, msg, m.Ref, whatsmeow.SendRequestExtra{ID: id})
}

// send sends a message, a reaction, or a change. The library gives no event for
// it, because WhatsApp sends it only to the other devices. The hub learns here
// what left, with its time and its timer.
func (w *whatsApp) send(ctx context.Context, chat types.JID, msg *waE2E.Message, ref string, extra ...whatsmeow.SendRequestExtra) error {
	sent, err := w.phone.SendMessage(ctx, chat, msg, extra...)
	if err != nil {
		return err
	}
	me, _ := w.phone.own()
	if sent.Sender.IsEmpty() {
		sent.Sender = me
	}
	events := w.message(ctx, &events.Message{Message: msg, Info: types.MessageInfo{ID: sent.ID, Timestamp: sent.Timestamp, MessageSource: types.MessageSource{
		Chat: chat, Sender: sent.Sender.ToNonAD(), IsFromMe: true, IsGroup: chat.Server == types.GroupServer,
	}}}, true, "")
	for i, e := range events {
		if m, ok := e.(connector.MessageReceived); ok {
			m.Ref = ref
			events[i] = m
		}
	}
	w.echo(events...)
	return nil
}

// echo keeps events of this device for the hub.
func (w *whatsApp) echo(events ...connector.Event) {
	w.mu.Lock()
	w.echoes = append(w.echoes, events...)
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default: // Run looks already.
	}
}

// giveEchoes gives the hub what this device sent, until ctx ends.
func (w *whatsApp) giveEchoes(ctx context.Context, sink connector.Sink) {
	for {
		w.mu.Lock()
		events := w.echoes
		w.mu.Unlock()
		for _, e := range events {
			if connector.Deliver(ctx, sink, e) != nil {
				return // The next connection gives it.
			}
			w.mu.Lock()
			w.echoes = w.echoes[1:]
			w.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		}
	}
}

func locationMessage(p core.Place, quote *waE2E.ContextInfo) *waE2E.LocationMessage {
	return &waE2E.LocationMessage{
		DegreesLatitude: &p.Latitude, DegreesLongitude: &p.Longitude, Name: optional(p.Name), Address: optional(p.Address), ContextInfo: quote,
	}
}

// placeOf reads the place of a message. A linked device gets only the first
// position of a live location, so this one is a place that stays.
func placeOf(m *waE2E.Message) *core.Place {
	var p core.Place
	switch {
	case m.GetLocationMessage() != nil:
		x := m.GetLocationMessage()
		p = core.Place{Name: x.GetName(), Address: x.GetAddress(), Latitude: x.GetDegreesLatitude(), Longitude: x.GetDegreesLongitude()}
	case m.GetLiveLocationMessage() != nil:
		x := m.GetLiveLocationMessage()
		p = core.Place{
			Name: "Live location, only its start", Address: "WhatsApp shows the next positions on your phone only.",
			Latitude: x.GetDegreesLatitude(), Longitude: x.GetDegreesLongitude(), Accuracy: float64(x.GetAccuracyInMeters()),
		}
	default:
		return nil
	}
	// The name can be long, but a point that is not a number cannot go to the hub.
	if !(core.Place{Latitude: p.Latitude, Longitude: p.Longitude}).Valid() {
		return nil
	}
	return &p
}

// lostPlace is the text of a location without a point on the map.
func lostPlace(m *waE2E.Message) string {
	if placeOf(m) == nil {
		return "[Location in WhatsApp]"
	}
	return ""
}

func (w *whatsApp) quote(ctx context.Context, chat types.JID, id string) (*waE2E.ContextInfo, error) {
	if id == "" {
		return nil, nil
	}
	q, err := w.history.get(ctx, chat, id)
	if err != nil {
		return nil, err
	}
	if q.sender.IsEmpty() {
		q.sender, _ = w.phone.own()
	}
	return &waE2E.ContextInfo{
		StanzaID: &id, Participant: proto.String(q.sender.String()), QuotedMessage: &waE2E.Message{Conversation: &q.text},
	}, nil
}

// optional keeps an empty text out of a message.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

const opus = "audio/ogg; codecs=opus"

// sound returns the media type of a sound that the phones play in the chat, or
// nothing for the other types.
func sound(f connector.File) string {
	switch base, _, _ := strings.Cut(f.MediaType, ";"); base {
	case "audio/ogg":
		if bytes.Contains(f.Data[:min(len(f.Data), 200)], []byte("OpusHead")) {
			return opus
		}
	case "audio/aac", "audio/mp4", "audio/amr", "audio/mpeg":
		return base
	}
	return ""
}

func (w *whatsApp) media(ctx context.Context, f connector.File, caption string, quote *waE2E.ContextInfo) (*waE2E.Message, error) {
	kind := whatsmeow.MediaDocument
	switch {
	case f.MediaType == "image/jpeg" || f.MediaType == "image/png":
		kind = whatsmeow.MediaImage
	case f.MediaType == "video/mp4":
		kind = whatsmeow.MediaVideo
	case sound(f) != "" && caption == "": // A sound has no place for a text.
		kind, f.MediaType = whatsmeow.MediaAudio, sound(f)
	}
	up, err := w.phone.Upload(ctx, f.Data, kind)
	if err != nil {
		return nil, err
	}
	text := optional(caption)
	switch kind {
	case whatsmeow.MediaImage:
		return &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
			Caption: text, Mimetype: &f.MediaType, ContextInfo: quote, URL: &up.URL, DirectPath: &up.DirectPath,
			MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256, FileLength: &up.FileLength,
		}}, nil
	case whatsmeow.MediaVideo:
		return &waE2E.Message{VideoMessage: &waE2E.VideoMessage{
			GifPlayback: &f.GIF, Caption: text, Mimetype: &f.MediaType, ContextInfo: quote, URL: &up.URL, DirectPath: &up.DirectPath,
			MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256, FileLength: &up.FileLength,
		}}, nil
	case whatsmeow.MediaAudio:
		// WhatsApp plays only this format as a voice message.
		voice := f.Voice && f.MediaType == opus
		return &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
			PTT: &voice, Seconds: proto.Uint32(uint32(math.Ceil(f.Duration.Seconds()))), Mimetype: &f.MediaType, ContextInfo: quote, URL: &up.URL, DirectPath: &up.DirectPath,
			MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256, FileLength: &up.FileLength,
		}}, nil
	}
	return &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{
		Caption: text, FileName: &f.Name, Title: &f.Name, Mimetype: &f.MediaType, ContextInfo: quote, URL: &up.URL, DirectPath: &up.DirectPath,
		MediaKey: up.MediaKey, FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256, FileLength: &up.FileLength,
	}}, nil
}

func (w *whatsApp) React(ctx context.Context, r connector.Reaction) error {
	chat, err := types.ParseJID(r.ConversationID)
	if err != nil {
		return err
	}
	m, err := w.history.get(ctx, chat, r.ExternalID)
	if err != nil {
		return err
	}
	if r.Remove {
		r.Emoji = ""
	}
	return w.send(ctx, chat, w.phone.BuildReaction(chat, m.sender, r.ExternalID, r.Emoji), "")
}

// Edit implements connector.Editor.
func (w *whatsApp) Edit(ctx context.Context, e connector.Edit) error {
	chat, err := types.ParseJID(e.ConversationID)
	if err != nil {
		return err
	}
	body, info, err := w.writeMentions(ctx, chat, connector.Outgoing{Body: e.Body, Mentions: e.Mentions}, nil)
	if err != nil {
		return err
	}
	msg := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: &body, ContextInfo: info}}
	return w.send(ctx, chat, w.phone.BuildEdit(chat, e.ExternalID, msg), "")
}

// Delete implements connector.Editor.
func (w *whatsApp) Delete(ctx context.Context, conversationID, externalID string) error {
	chat, err := types.ParseJID(conversationID)
	if err != nil {
		return err
	}
	return w.send(ctx, chat, w.phone.BuildRevoke(chat, types.EmptyJID, externalID), "")
}

func (w *whatsApp) MarkRead(ctx context.Context, conversationID, externalID string) error {
	chat, err := types.ParseJID(conversationID)
	if err != nil {
		return err
	}
	m, err := w.history.get(ctx, chat, externalID)
	if err != nil {
		return err
	}
	unseen, err := w.history.unseen(ctx, chat, m.at)
	if err != nil {
		return err
	}
	for sender, ids := range unseen {
		if err := w.phone.MarkRead(ctx, ids, time.Now(), chat, sender); err != nil {
			return err
		}
	}
	return w.history.markSeen(ctx, chat, m.at)
}

func (w *whatsApp) Download(ctx context.Context, remote string) ([]byte, error) {
	data, err := base64.RawURLEncoding.DecodeString(remote)
	if err != nil {
		return nil, err
	}
	var m waE2E.Message
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return w.phone.DownloadAny(ctx, &m)
}

// maxPhoto is more than the size of a photo of WhatsApp.
const maxPhoto = 2 << 20

// Photo implements connector.Photographer. WhatsApp does not tell the person.
func (w *whatsApp) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	var none connector.Photo
	jid, err := parseAddress(cmp.Or(r.ConversationID, r.Address))
	if err != nil {
		return none, err
	}
	info, err := w.picture(ctx, jid, r.Version)
	switch {
	case errors.Is(err, whatsmeow.ErrProfilePictureNotSet), errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized):
		return none, nil
	case err != nil:
		return none, err
	case info == nil || info.ID == r.Version:
		return connector.Photo{Version: r.Version}, nil
	case !strings.HasPrefix(info.URL, w.photos):
		return none, errors.New("this photo has no safe address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.URL, nil)
	if err != nil {
		return none, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return none, errors.New("the photo does not arrive") // The error has the address.
	}
	defer res.Body.Close() //nolint:errcheck // Nothing is left to read.
	if res.StatusCode != http.StatusOK {
		return none, fmt.Errorf("the photo does not arrive: %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxPhoto))
	return connector.Photo{Data: data, Version: info.ID}, err
}

// picture asks WhatsApp where the picture of a person or of a group is. A
// community answers only a question for a community, and its group for the
// announcements shows the picture of the community.
func (w *whatsApp) picture(ctx context.Context, jid types.JID, version string) (*types.ProfilePictureInfo, error) {
	info, err := w.phone.GetProfilePictureInfo(ctx, jid, &whatsmeow.GetProfilePictureParams{ExistingID: version})
	none := errors.Is(err, whatsmeow.ErrProfilePictureNotSet) || errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized)
	if jid.Server != types.GroupServer || !none {
		return info, err
	}
	switch _, unknown := w.conversation(ctx, jid, ""); {
	case errors.Is(unknown, whatsmeow.ErrNotInGroup), errors.Is(unknown, whatsmeow.ErrGroupNotFound):
		return info, err // The owner left the group, or the group is gone.
	case unknown != nil:
		// WhatsApp did not say if a community gives the picture. The hub keeps
		// the picture that it has, and asks again later.
		return nil, fmt.Errorf("the group of this picture is not known: %w", unknown)
	}
	w.mu.Lock()
	community, ok := w.communities[jid]
	w.mu.Unlock()
	if !ok {
		return info, err
	}
	return w.phone.GetProfilePictureInfo(ctx, community, &whatsmeow.GetProfilePictureParams{ExistingID: version, IsCommunity: true})
}

// newPicture tells the hub whose picture changed. The hub asks for it later,
// with its limits.
func (w *whatsApp) newPicture(ctx context.Context, e *events.Picture) []connector.Event {
	jid := e.JID.ToNonAD()
	if jid.Server != types.GroupServer {
		me, hidden := w.phone.own()
		if jid = w.person(ctx, jid, types.EmptyJID); jid == me || jid == hidden {
			return nil
		}
		return []connector.Event{connector.PhotoChanged{Address: w.contact(ctx, jid, "").Address}}
	}
	out := []connector.Event{connector.PhotoChanged{ConversationID: jid.String()}}
	for _, group := range w.announcements(ctx, jid) {
		out = append(out, connector.PhotoChanged{ConversationID: group.String()})
	}
	return out
}

// announcements gives the groups that show the picture of a community. After a
// start, the bridge does not know them, so it asks WhatsApp one time. For a
// group that is not a community, the answer is empty.
func (w *whatsApp) announcements(ctx context.Context, community types.JID) []types.JID {
	known := func() (out []types.JID) {
		w.mu.Lock()
		defer w.mu.Unlock()
		for group, above := range w.communities {
			if above == community && group != community {
				out = append(out, group)
			}
		}
		return out
	}
	if out := known(); len(out) != 0 {
		return out
	}
	if _, err := w.describe(ctx, community, ""); err != nil {
		return nil
	}
	w.mu.Lock()
	parent := w.communities[community] == community
	w.mu.Unlock()
	if !parent {
		return nil
	}
	below, err := w.phone.GetSubGroups(ctx, community)
	if err != nil {
		return nil // The check of each week gets the picture.
	}
	w.mu.Lock()
	for _, group := range below {
		if group.IsDefaultSubGroup {
			w.communities[group.JID.ToNonAD()] = community
		}
	}
	w.mu.Unlock()
	return known()
}

func (w *whatsApp) Run(ctx context.Context, sink connector.Sink) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	give := func(e connector.Event) { _ = connector.Deliver(ctx, sink, e) }
	connected := make(chan struct{})
	var once sync.Once
	w.phone.AddEventHandler(func(raw any) {
		if _, ok := raw.(*events.Connected); ok {
			once.Do(func() { give(connector.Connected{}); close(connected) })
			w.online.Do(func() { close(w.connected) })
			return
		}
		if err := problem(raw); err != nil {
			stop(err)
			return
		}
		// The first event of the hub must be Connected.
		select {
		case <-connected:
		case <-ctx.Done():
			return
		}
		for _, e := range w.translate(ctx, raw) {
			give(e)
		}
	})
	if err := w.phone.Connect(); err != nil {
		return err
	}
	defer w.phone.Disconnect()
	select {
	case <-connected:
		w.giveEchoes(ctx, sink)
	case <-ctx.Done():
	}
	<-ctx.Done()
	return context.Cause(ctx)
}

// problem returns the error of an event that ends the connection.
func problem(raw any) error {
	switch e := raw.(type) {
	case *events.LoggedOut:
		return fmt.Errorf("%w: the phone removed this device, so link it again", connector.ErrLogin)
	case *events.TemporaryBan:
		return fmt.Errorf("%w: WhatsApp blocks this account for %s: %s", connector.ErrLogin, e.Expire, e.Code)
	case *events.ClientOutdated:
		return errors.New("WhatsApp refuses this version of the bridge: update Tutti")
	case *events.StreamReplaced:
		return errors.New("a different program uses the same device")
	}
	return nil
}

func (w *whatsApp) translate(ctx context.Context, raw any) []connector.Event {
	switch e := raw.(type) {
	case *events.Message:
		return w.message(ctx, e, false, "")
	case *events.HistorySync:
		return w.old(ctx, e)
	case *events.GroupInfo:
		w.mu.Lock()
		delete(w.groups, e.JID)
		delete(w.failed, e.JID)
		w.mu.Unlock()
		return groupTimer(e)
	case *events.Blocklist:
		return []connector.Event{connector.BlocksChanged{}}
	case *events.Receipt:
		return w.receipt(ctx, e)
	case *events.Picture:
		return w.newPicture(ctx, e)
	}
	return nil
}

func (w *whatsApp) receipt(ctx context.Context, e *events.Receipt) []connector.Event {
	own := e.IsFromMe && e.Type == types.ReceiptTypeRead || e.Type == types.ReceiptTypeReadSelf
	arrived := e.Type == types.ReceiptTypeDelivered && !e.IsFromMe
	if !own && !arrived && e.Type != types.ReceiptTypeRead {
		return nil
	}
	chat := w.person(ctx, e.Chat, e.RecipientAlt)
	if !own && !e.IsGroup {
		chat = w.person(ctx, e.Chat, e.SenderAlt)
	}
	var from *connector.Contact
	if !own && e.IsGroup {
		member := w.contact(ctx, w.person(ctx, e.Sender, e.SenderAlt), "")
		from = &member
	}
	if arrived {
		var out []connector.Event
		for _, id := range e.MessageIDs {
			out = append(out, connector.MessagesArrived{ConversationID: chat.String(), ExternalID: id, Only: true, From: from, At: e.Timestamp})
		}
		return out
	}
	var last entry
	for _, id := range e.MessageIDs {
		if m, err := w.history.get(ctx, chat, id); err == nil && !m.at.Before(last.at) {
			last = m
		}
	}
	if last.id == "" {
		return nil
	}
	if own {
		_ = w.history.markSeen(ctx, chat, last.at)
	}
	return []connector.Event{connector.MessagesRead{ConversationID: chat.String(), ExternalID: last.id, From: from, ByOwner: own, At: e.Timestamp}}
}

// old gives the messages that the phone sends after the login. It sends them one
// time only, so Tutti keeps all of them, also from before the usual period.
func (w *whatsApp) old(ctx context.Context, e *events.HistorySync) []connector.Event {
	var out []connector.Event
	for _, c := range e.Data.GetConversations() {
		chat, err := types.ParseJID(c.GetID())
		if err != nil {
			continue
		}
		if e.Data.GetSyncType() == waHistorySync.HistorySync_ON_DEMAND {
			w.answer(w.person(ctx, chat, types.EmptyJID), c)
			continue
		}
		all, _ := w.page(ctx, chat, c)
		out = append(out, all...)
	}
	return out
}

// answer gives older messages to the request that waits for them.
func (w *whatsApp) answer(chat types.JID, c *waHistorySync.Conversation) {
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case w.asked[chat] <- c:
	default: // Nobody waits now.
	}
}

// page reads the messages of a chat, and returns the place of the oldest one.
func (w *whatsApp) page(ctx context.Context, chat types.JID, c *waHistorySync.Conversation) (out []connector.Event, first *connector.Place) {
	unread := int(c.GetUnreadCount())
	for _, m := range c.GetMessages() { // The newest message is first.
		msg, err := w.phone.ParseWebMessage(chat, m.GetMessage())
		if err != nil {
			continue
		}
		seen := unread <= 0
		if !msg.Info.IsFromMe {
			unread--
		}
		got := append(w.message(ctx, msg, seen, c.GetName()), w.oldReactions(ctx, msg.Info, m.GetMessage().GetReactions())...)
		out = append(got, out...)
		first = &connector.Place{ID: msg.Info.ID, At: msg.Info.Timestamp}
	}
	return out, first
}

// oldReactions gives the reactions that the history has with a message.
func (w *whatsApp) oldReactions(ctx context.Context, i types.MessageInfo, all []*waWeb.Reaction) []connector.Event {
	var out []connector.Event
	for _, r := range all {
		from := types.MessageSource{Chat: i.Chat, Sender: i.Chat, IsFromMe: r.GetKey().GetFromMe(), IsGroup: i.IsGroup}
		if i.IsGroup && !from.IsFromMe {
			var err error
			if from.Sender, err = types.ParseJID(r.GetKey().GetParticipant()); err != nil || from.Sender.IsEmpty() {
				continue
			}
		}
		out = append(out, w.message(ctx, &events.Message{
			Info:    types.MessageInfo{MessageSource: from, Timestamp: time.UnixMilli(r.GetSenderTimestampMS())},
			Message: &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Key: &waCommon.MessageKey{ID: &i.ID}, Text: r.Text}},
		}, true, "")...)
	}
	return out
}

// Older implements connector.Historian. Only the phone has the old messages, so
// it must be online.
func (w *whatsApp) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	chat, err := types.ParseJID(conversationID)
	if err != nil {
		return out, err
	}
	if before.ID == "" {
		return out, nil // The phone needs a message to start from.
	}
	info := &types.MessageInfo{ID: before.ID, Timestamp: before.At, MessageSource: types.MessageSource{Chat: chat, IsGroup: chat.Server == types.GroupServer}}
	if m, err := w.history.get(ctx, chat, before.ID); err == nil {
		info.Sender, info.IsFromMe = m.sender, m.sender.IsEmpty()
	}
	answer := make(chan *waHistorySync.Conversation, 1)
	w.mu.Lock()
	w.asked[chat] = answer
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.asked, chat)
	}()
	if err := w.phone.askOlder(ctx, info, pageSize); err != nil {
		return out, err
	}
	select {
	case <-ctx.Done():
		return out, ctx.Err()
	case <-time.After(phoneWait):
		return out, errors.New("the phone did not answer: open WhatsApp on it and try again")
	case c := <-answer:
		out.Events, out.Next = w.page(ctx, chat, c)
		switch c.GetEndOfHistoryTransferType() {
		case waHistorySync.Conversation_COMPLETE_AND_NO_MORE_MESSAGE_REMAIN_ON_PRIMARY,
			waHistorySync.Conversation_COMPLETE_ON_DEMAND_SYNC_WITH_MORE_MSG_ON_PRIMARY_BUT_NO_ACCESS:
			out.Next = nil
		}
	}
	return out, nil
}

// message gives the events of one message. title is the name of the group in
// the history of the phone, for a group that WhatsApp does not describe.
func (w *whatsApp) message(ctx context.Context, e *events.Message, seen bool, title string) []connector.Event {
	i := e.Info
	if i.Chat.Server != types.GroupServer && i.Chat.Server != types.DefaultUserServer && i.Chat.Server != types.HiddenUserServer {
		return nil // The status page, a channel, or a list.
	}
	chat, author := i.Chat, types.EmptyJID
	if !i.IsFromMe {
		author = w.person(ctx, i.Sender, i.SenderAlt)
	}
	if !i.IsGroup {
		other := i.SenderAlt
		if i.IsFromMe {
			other = i.RecipientAlt
		}
		chat = w.person(ctx, i.Chat, other)
	}
	var from *connector.Contact
	if !author.IsEmpty() {
		c := w.contact(ctx, author, i.PushName)
		from = &c
	}
	m := e.Message
	if r := m.GetReactionMessage(); r != nil {
		return w.reaction(chat, from, r, i.Timestamp)
	}
	if m.GetPollUpdateMessage() != nil || m.GetEncEventResponseMessage() != nil {
		return w.answered(ctx, chat, from, e)
	}
	if p := m.GetProtocolMessage(); p != nil {
		id := p.GetKey().GetID()
		switch p.GetType() {
		case waE2E.ProtocolMessage_REVOKE:
			return []connector.Event{connector.MessageDeleted{ConversationID: chat.String(), ExternalID: id, At: i.Timestamp}}
		case waE2E.ProtocolMessage_MESSAGE_EDIT:
			body, info, _ := content(p.GetEditedMessage())
			body, mentions := w.readMentions(ctx, body, info)
			return []connector.Event{connector.MessageEdited{ConversationID: chat.String(), ExternalID: id, Body: body, Mentions: mentions, At: i.Timestamp}}
		case waE2E.ProtocolMessage_EPHEMERAL_SETTING:
			return []connector.Event{connector.TimerChanged{ConversationID: chat.String(), Timer: timerOf(p.GetEphemeralExpiration()), At: i.Timestamp}}
		}
		return nil // Keys and settings of the devices.
	}
	body, info, file := content(m)
	place := placeOf(m)
	card, about := cardOf(m)
	if card != nil {
		info = about
	}
	if body == "" && file == nil && place == nil && card == nil {
		return nil
	}
	body, mentions := w.readMentions(ctx, body, info)
	conv, err := w.describe(ctx, chat, i.PushName)
	if err != nil {
		// Without members, the hub keeps the members that it knows.
		conv = connector.Conversation{ID: chat.String(), Title: cmp.Or(title, "WhatsApp group")}
	}
	if i.IsFromMe && conv.Peer != nil {
		conv.Peer.Name = cmp.Or(w.phone.nameOf(ctx, chat), conv.Peer.Phone, conv.Peer.Name) // The push name is mine.
	}
	// Without this entry, an answer to the message fails. The message itself is more important.
	_ = w.history.add(ctx, entry{id: i.ID, chat: chat, sender: author, text: cmp.Or(body, card.Title()), at: i.Timestamp}, seen)
	if card != nil && card.Choices() > 0 {
		_ = w.history.addCard(ctx, chat, i.ID, i.Sender.ToNonAD(), *card) // Without it, nobody can answer.
	}
	out := connector.MessageReceived{
		Conversation: conv, Sender: from, ExternalID: i.ID, Body: body, Mentions: mentions, At: i.Timestamp, ReplyTo: info.GetStanzaID(), Quote: w.quoteOf(ctx, info), Seen: seen, Timer: timerOf(info.GetExpiration()), Place: place, Card: card,
		Mentioned: i.IsGroup && from != nil && info.GetNonJIDMentions() > 0,
	}
	if file != nil {
		out.Files = []connector.File{*file}
	}
	me, hidden := w.phone.own()
	for _, id := range append(info.GetMentionedJID(), info.GetParticipant()) {
		if jid, err := types.ParseJID(id); err == nil && !jid.IsEmpty() && (jid.ToNonAD() == me || jid.ToNonAD() == hidden) {
			out.Mentioned = i.IsGroup && from != nil
		}
	}
	return []connector.Event{out}
}

// quoteOf returns the question that WhatsApp sends together with an answer.
func (w *whatsApp) quoteOf(ctx context.Context, info *waE2E.ContextInfo) *connector.Quote {
	if info.GetQuotedMessage() == nil {
		return nil
	}
	body, _, file := content(info.GetQuotedMessage())
	if body == "" && file != nil {
		body = file.Name
	}
	if card, _ := cardOf(info.GetQuotedMessage()); card != nil {
		body = card.Title()
	}
	author, _ := types.ParseJID(info.GetParticipant()) // Without an author, the quote has no name.
	author = author.ToNonAD()
	me, hidden := w.phone.own()
	return &connector.Quote{Body: body, Author: w.phone.nameOf(ctx, author), Mine: author == me || author == hidden}
}

func (w *whatsApp) reaction(chat types.JID, from *connector.Contact, r *waE2E.ReactionMessage, at time.Time) []connector.Event {
	return []connector.Event{connector.ReactionChanged{
		ConversationID: chat.String(), ExternalID: r.GetKey().GetID(), From: from, Emoji: r.GetText(), Removed: r.GetText() == "", At: at,
	}}
}

// content returns the text, the details, and the file of a message.
func content(m *waE2E.Message) (body string, info *waE2E.ContextInfo, file *connector.File) {
	name := func(kind, mediaType string) string {
		_, sub, _ := strings.Cut(mediaType, "/")
		sub, _, _ = strings.Cut(sub, ";")
		return kind + "." + cmp.Or(sub, "bin")
	}
	keep := func(part *waE2E.Message, f connector.File) *connector.File {
		data, err := proto.Marshal(part)
		if err != nil {
			return nil
		}
		f.Remote = base64.RawURLEncoding.EncodeToString(data)
		return &f
	}
	switch {
	case m.GetConversation() != "":
		return m.GetConversation(), nil, nil
	case m.GetExtendedTextMessage() != nil:
		x := m.GetExtendedTextMessage()
		return x.GetText(), x.GetContextInfo(), nil
	case m.GetImageMessage() != nil:
		x := m.GetImageMessage()
		return x.GetCaption(), x.GetContextInfo(), keep(&waE2E.Message{ImageMessage: x}, connector.File{
			Name: name("picture", x.GetMimetype()), MediaType: x.GetMimetype(), Size: int64(x.GetFileLength()), //nolint:gosec // The size of a file.
		})
	case m.GetVideoMessage() != nil:
		x := m.GetVideoMessage()
		return x.GetCaption(), x.GetContextInfo(), keep(&waE2E.Message{VideoMessage: x}, connector.File{
			GIF: x.GetGifPlayback(), Name: name("video", x.GetMimetype()), MediaType: x.GetMimetype(), Size: int64(x.GetFileLength()), //nolint:gosec // The size of a file.
		})
	case m.GetAudioMessage() != nil:
		x := m.GetAudioMessage()
		return "", x.GetContextInfo(), keep(&waE2E.Message{AudioMessage: x}, connector.File{
			Name: name("sound", x.GetMimetype()), MediaType: x.GetMimetype(), Size: int64(x.GetFileLength()), //nolint:gosec // The size of a file.
			Voice: x.GetPTT(), Duration: time.Duration(x.GetSeconds()) * time.Second,
		})
	case m.GetDocumentMessage() != nil:
		x := m.GetDocumentMessage()
		return x.GetCaption(), x.GetContextInfo(), keep(&waE2E.Message{DocumentMessage: x}, connector.File{
			Name: cmp.Or(x.GetFileName(), x.GetTitle(), "file"), MediaType: x.GetMimetype(), Size: int64(x.GetFileLength()), //nolint:gosec // The size of a file.
		})
	case m.GetStickerMessage() != nil:
		x := m.GetStickerMessage()
		return "", x.GetContextInfo(), keep(&waE2E.Message{StickerMessage: x}, connector.File{
			Name: "sticker.webp", MediaType: cmp.Or(x.GetMimetype(), "image/webp"), Size: int64(x.GetFileLength()), //nolint:gosec // The size of a file.
		})
	case m.GetLocationMessage() != nil:
		return lostPlace(m), m.GetLocationMessage().GetContextInfo(), nil
	case m.GetLiveLocationMessage() != nil:
		return cmp.Or(m.GetLiveLocationMessage().GetCaption(), lostPlace(m)), m.GetLiveLocationMessage().GetContextInfo(), nil
	}
	return "", nil, nil
}
