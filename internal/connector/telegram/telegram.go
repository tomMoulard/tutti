package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/photo"
)

const (
	// At each start, Tutti reads the last messages of the newest chats again.
	// The hub ignores what it has already.
	maxChats   = 40
	longChats  = 100 // When the user wants older messages.
	maxHistory = 50
	// Telegram sends its login codes from this account.
	serviceUser = 777000
)

// dial opens a connection and runs fn. A test replaces it.
type dial func(ctx context.Context, handler telegram.UpdateHandler, fn func(ctx context.Context, api *tg.Client, files downloader.Client) error) error

// Connector is one Telegram account.
type Connector struct {
	connector.Period

	dial dial
	// sleep waits, and ends early with the context. A test replaces it.
	sleep func(ctx context.Context, d time.Duration)

	mu    sync.Mutex
	api   *tg.Client // Nil when there is no connection.
	files downloader.Client
	self  int64
	users map[int64]*tg.User
	chats map[int64]*tg.Chat
	// channels holds the large groups. A channel where only one person writes
	// is not a chat.
	channels  map[int64]*tg.Channel
	members   map[int64][]connector.Contact
	places    map[int]string      // The conversation of a message, because a deletion does not tell it.
	numbers   map[string][]int    // The messages of a conversation, because a receipt can name a different one.
	reactions map[string][]string // The last known reactions of a message: "person emoji".
	polls     map[int64]pollPlace
	sink      connector.Sink // Nil before Run.
}

var (
	_ connector.Connector = (*Connector)(nil)
	_ connector.Historian = (*Connector)(nil)
	_ connector.Locator   = (*Connector)(nil)
	_ connector.Answerer  = (*Connector)(nil)
)

// New creates a connector for a complete login.
func New(l Login) *Connector {
	storage := &session.StorageMemory{}
	return newConnector(func(ctx context.Context, handler telegram.UpdateHandler, fn func(context.Context, *tg.Client, downloader.Client) error) error {
		if err := storage.StoreSession(ctx, l.Session); err != nil {
			return err
		}
		client := newClient(l, storage, handler)
		return client.Run(ctx, func(ctx context.Context) error {
			status, err := client.Auth().Status(ctx)
			if err != nil {
				return err
			}
			if !status.Authorized {
				return fmt.Errorf("%w: Telegram closed this session, connect the account again", connector.ErrLogin)
			}
			files, err := client.FileDC(ctx, client.Config().ThisDC)
			if err != nil {
				return err
			}
			return fn(ctx, client.API(), tg.NewClient(files))
		})
	})
}

func newConnector(d dial) *Connector {
	return &Connector{
		dial: d, sleep: sleep, users: map[int64]*tg.User{}, chats: map[int64]*tg.Chat{}, channels: map[int64]*tg.Channel{},
		members: map[int64][]connector.Contact{}, places: map[int]string{}, numbers: map[string][]int{}, reactions: map[string][]string{}, polls: map[int64]pollPlace{},
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// Network implements connector.Connector.
func (*Connector) Network() string { return "telegram" }

// Capabilities implements connector.Connector. The calls of Telegram need a
// separate audio library, so Tutti does not have them. A message of a private
// chat goes for the two people at any time:
// https://telegram.org/blog/unsend-privacy-emoji.
func (*Connector) Capabilities() connector.Capabilities {
	return connector.Capabilities{
		Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, VoiceType: "audio/ogg", Files: true, OneFile: true, FillsClear: true, Reactions: true, OneReaction: true, Replies: true, TellsRead: true, Receipts: true, Typing: true, Numbers: true, Mentions: true, EditFor: 48 * time.Hour, DeleteFor: connector.Always,
		Timed: true, Timers: []time.Duration{day, 7 * day, 30 * day}, Block: true, Unblock: true, Presence: true, Profile: true, Places: true, Live: true, PollAnswers: 10, CardReplies: true,
	}
}

// PlaceCall implements connector.Connector.
func (*Connector) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

// AnswerCall implements connector.Connector.
func (*Connector) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

// EndCall implements connector.Connector.
func (*Connector) EndCall(context.Context, string) error { return connector.ErrUnsupported }

const (
	userPrefix    = "user:"
	chatPrefix    = "chat:"
	channelPrefix = "channel:"
)

func conversationID(p tg.PeerClass) string {
	switch p := p.(type) {
	case *tg.PeerUser:
		return userPrefix + strconv.FormatInt(p.UserID, 10)
	case *tg.PeerChat:
		return chatPrefix + strconv.FormatInt(p.ChatID, 10)
	case *tg.PeerChannel:
		return channelPrefix + strconv.FormatInt(p.ChannelID, 10)
	}
	return ""
}

// client waits a short time for the connection, for example after a sleep of
// the computer.
func (c *Connector) client(ctx context.Context) (*tg.Client, error) {
	for range 100 {
		c.mu.Lock()
		api := c.api
		c.mu.Unlock()
		if api != nil {
			return api, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil, connector.NotSent(errors.New("Telegram is not connected now")) //nolint:staticcheck // The name of the network has a capital.
}

// peer returns the address of a conversation for a request.
func (c *Connector) peer(id string) (tg.InputPeerClass, error) {
	kind, number, _ := strings.Cut(id, ":")
	n, err := strconv.ParseInt(number, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("unknown conversation %q", id)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch kind + ":" {
	case userPrefix:
		if u := c.users[n]; u != nil {
			return u.AsInputPeer(), nil
		}
	case chatPrefix:
		return &tg.InputPeerChat{ChatID: n}, nil
	case channelPrefix:
		if ch := c.channels[n]; ch != nil {
			return ch.AsInputPeer(), nil
		}
	}
	return nil, errors.New("this chat is not in the last chats of Telegram: open it in Telegram first")
}

// OpenDirect implements connector.Connector.
func (*Connector) OpenDirect(_ context.Context, address string) (string, error) {
	if _, err := strconv.ParseInt(address, 10, 64); err != nil {
		return "", fmt.Errorf("%q is not a Telegram account", address)
	}
	return userPrefix + address, nil
}

// FindNumber implements connector.Finder.
func (c *Connector) FindNumber(ctx context.Context, phone string) (connector.Contact, error) {
	api, err := c.client(ctx)
	if err != nil {
		return connector.Contact{}, err
	}
	found, err := api.ContactsResolvePhone(ctx, strings.TrimPrefix(phone, "+"))
	if tgerr.Is(err, "PHONE_NOT_OCCUPIED") {
		return connector.Contact{}, fmt.Errorf("%s does not use Telegram, or hides the number", phone)
	}
	if err != nil {
		return connector.Contact{}, err
	}
	c.remember(found.Users, found.Chats) // OpenDirect needs the key of the person.
	person := c.user(found.Peer)
	if person == nil {
		return connector.Contact{}, fmt.Errorf("%s is not a person on Telegram", phone)
	}
	person.Phone = phone
	return *person, nil
}

// randomID makes the same number for the same ref, so that Telegram refuses a
// second copy of a message.
func randomID(ref string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(ref))
	return int64(h.Sum64()) //nolint:gosec // Each value is good.
}

// Send implements connector.Connector.
func (c *Connector) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	if len(m.Files) > 1 {
		return "", errors.New("Telegram sends one file with each message") //nolint:staticcheck // See client.
	}
	api, err := c.client(ctx)
	if err != nil {
		return "", err
	}
	peer, err := c.peer(m.ConversationID)
	if err != nil {
		return "", err
	}
	var reply tg.InputReplyToClass
	if m.ReplyTo != "" {
		id, err := strconv.Atoi(m.ReplyTo)
		if err != nil {
			return "", fmt.Errorf("unknown message %q", m.ReplyTo)
		}
		reply = &tg.InputReplyToMessage{ReplyToMsgID: id}
	}
	mentions := c.writeMentions(m.Mentions)
	var sent tg.UpdatesClass
	if len(m.Files) == 0 && m.Place == nil && m.Card == nil {
		r := &tg.MessagesSendMessageRequest{Peer: peer, Message: m.Body, RandomID: randomID(m.Ref)}
		if reply != nil {
			r.SetReplyTo(reply)
		}
		if len(mentions) > 0 {
			r.SetEntities(mentions)
		}
		sent, err = api.MessagesSendMessage(ctx, r)
	} else {
		var media tg.InputMediaClass
		switch {
		case m.Place != nil:
			media = placeMedia(*m.Place, m.LiveFor)
		case m.Card != nil:
			media = pollMedia(*m.Card.Poll)
		default:
			if media, err = upload(ctx, api, m.Files[0]); err != nil {
				return "", err
			}
		}
		r := &tg.MessagesSendMediaRequest{Peer: peer, Media: media, Message: m.Body, RandomID: randomID(m.Ref)}
		if reply != nil {
			r.SetReplyTo(reply)
		}
		if len(mentions) > 0 {
			r.SetEntities(mentions)
		}
		sent, err = api.MessagesSendMedia(ctx, r)
	}
	if err != nil {
		return "", err
	}
	id := sentID(sent)
	if id == 0 {
		return "", nil // Telegram accepted the message, but its number is unknown.
	}
	c.place(id, m.ConversationID)
	return strconv.Itoa(id), nil
}

func upload(ctx context.Context, api *tg.Client, f connector.File) (tg.InputMediaClass, error) {
	const maxPhoto = 10 << 20
	isPhoto := (f.MediaType == "image/jpeg" || f.MediaType == "image/png") && len(f.Data) < maxPhoto
	if isPhoto {
		// Telegram keeps a photo as a JPEG, which has no clear pixels. Tutti tells the user that they become white.
		f.Data = photo.OnWhite(f.Data)
	}
	file, err := uploader.NewUploader(api).FromBytes(ctx, f.Name, f.Data)
	if err != nil {
		return nil, err
	}
	if isPhoto {
		return &tg.InputMediaUploadedPhoto{File: file}, nil
	}
	attributes := []tg.DocumentAttributeClass{&tg.DocumentAttributeFilename{FileName: f.Name}}
	if f.MediaType == "image/gif" {
		attributes = append(attributes, &tg.DocumentAttributeAnimated{})
	}
	if f.Voice {
		attributes = append(attributes, &tg.DocumentAttributeAudio{Voice: true, Duration: int(f.Duration / time.Second)})
	}
	return &tg.InputMediaUploadedDocument{File: file, MimeType: f.MediaType, Attributes: attributes}, nil
}

// sentID finds the number of a new message in the answer of Telegram.
func sentID(u tg.UpdatesClass) int {
	switch u := u.(type) {
	case *tg.UpdateShortSentMessage:
		return u.ID
	case interface{ GetUpdates() []tg.UpdateClass }:
		for _, x := range u.GetUpdates() {
			if x, ok := x.(*tg.UpdateMessageID); ok {
				return x.ID
			}
		}
	}
	return 0
}

// message returns the address of a message for a request.
func (c *Connector) message(conversationID, externalID string) (tg.InputPeerClass, int, error) {
	peer, err := c.peer(conversationID)
	if err != nil {
		return nil, 0, err
	}
	id, err := strconv.Atoi(externalID)
	if err != nil {
		return nil, 0, fmt.Errorf("unknown message %q", externalID)
	}
	return peer, id, nil
}

// Edit implements connector.Editor.
func (c *Connector) Edit(ctx context.Context, e connector.Edit) error {
	api, err := c.client(ctx)
	if err != nil {
		return err
	}
	peer, id, err := c.message(e.ConversationID, e.ExternalID)
	if err != nil {
		return err
	}
	r := &tg.MessagesEditMessageRequest{Peer: peer, ID: id}
	r.SetMessage(e.Body)
	if mentions := c.writeMentions(e.Mentions); len(mentions) > 0 {
		r.SetEntities(mentions)
	}
	_, err = api.MessagesEditMessage(ctx, r)
	if tgerr.Is(err, "MESSAGE_NOT_MODIFIED") {
		return nil
	}
	return err
}

// Delete implements connector.Editor.
func (c *Connector) Delete(ctx context.Context, conversationID, externalID string) error {
	api, err := c.client(ctx)
	if err != nil {
		return err
	}
	peer, id, err := c.message(conversationID, externalID)
	if err != nil {
		return err
	}
	if ch, ok := peer.(*tg.InputPeerChannel); ok {
		_, err = api.ChannelsDeleteMessages(ctx, &tg.ChannelsDeleteMessagesRequest{
			Channel: &tg.InputChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}, ID: []int{id},
		})
		return err
	}
	_, err = api.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{Revoke: true, ID: []int{id}})
	return err
}

// React implements connector.Connector.
func (c *Connector) React(ctx context.Context, r connector.Reaction) error {
	api, err := c.client(ctx)
	if err != nil {
		return err
	}
	peer, id, err := c.message(r.ConversationID, r.ExternalID)
	if err != nil {
		return err
	}
	request := &tg.MessagesSendReactionRequest{Peer: peer, MsgID: id}
	emoji := []tg.ReactionClass{}
	if !r.Remove {
		// Telegram writes the heart without the mark for a color.
		emoji = append(emoji, &tg.ReactionEmoji{Emoticon: strings.TrimSuffix(r.Emoji, "\ufe0f")})
	}
	request.SetReaction(emoji)
	_, err = api.MessagesSendReaction(ctx, request)
	if tgerr.Is(err, "REACTION_INVALID") {
		return errors.New("Telegram does not have this reaction") //nolint:staticcheck // See client.
	}
	return err
}

// CreateGroup implements connector.Connector.
func (c *Connector) CreateGroup(ctx context.Context, title string, addresses []string) (string, error) {
	api, err := c.client(ctx)
	if err != nil {
		return "", err
	}
	request := &tg.MessagesCreateChatRequest{Title: title}
	for _, a := range addresses {
		u, err := c.inputUser(a)
		if err != nil {
			return "", err
		}
		request.Users = append(request.Users, u)
	}
	created, err := api.MessagesCreateChat(ctx, request)
	if err != nil {
		return "", err
	}
	if len(created.MissingInvitees) > 0 {
		return "", errors.New("a person does not permit that you add them to a group")
	}
	if u, ok := created.Updates.(interface{ GetChats() []tg.ChatClass }); ok {
		c.remember(nil, u.GetChats())
		for _, chat := range u.GetChats() {
			return chatPrefix + strconv.FormatInt(chat.GetID(), 10), nil
		}
	}
	return "", errors.New("Telegram did not give the new group") //nolint:staticcheck // See client.
}

// inputUser returns a person for a request about a group.
func (c *Connector) inputUser(address string) (*tg.InputUser, error) {
	p, err := c.peer(userPrefix + address)
	if err != nil {
		return nil, err
	}
	u, ok := p.(*tg.InputPeerUser)
	if !ok {
		return nil, errors.New("this is your own account")
	}
	return &tg.InputUser{UserID: u.UserID, AccessHash: u.AccessHash}, nil
}

// ChangeGroup implements connector.GroupEditor. A small group and a large one
// have different requests.
func (c *Connector) ChangeGroup(ctx context.Context, g connector.GroupChange) error {
	api, err := c.client(ctx)
	if err != nil {
		return err
	}
	where, err := c.peer(g.ConversationID)
	if err != nil {
		return err
	}
	var user *tg.InputUser
	if address := g.Add + g.Remove; address != "" {
		if user, err = c.inputUser(address); err != nil {
			return err
		}
	}
	added := &tg.MessagesInvitedUsers{}
	switch p := where.(type) {
	case *tg.InputPeerChat:
		switch {
		case g.Rename != "":
			_, err = api.MessagesEditChatTitle(ctx, &tg.MessagesEditChatTitleRequest{ChatID: p.ChatID, Title: g.Rename})
		case g.Add != "":
			added, err = api.MessagesAddChatUser(ctx, &tg.MessagesAddChatUserRequest{ChatID: p.ChatID, UserID: user})
		case g.Remove != "":
			_, err = api.MessagesDeleteChatUser(ctx, &tg.MessagesDeleteChatUserRequest{ChatID: p.ChatID, UserID: user})
		default:
			_, err = api.MessagesDeleteChatUser(ctx, &tg.MessagesDeleteChatUserRequest{ChatID: p.ChatID, UserID: &tg.InputUserSelf{}})
		}
		c.mu.Lock()
		delete(c.members, p.ChatID)
		c.mu.Unlock()
	case *tg.InputPeerChannel:
		channel := &tg.InputChannel{ChannelID: p.ChannelID, AccessHash: p.AccessHash}
		switch {
		case g.Rename != "":
			_, err = api.ChannelsEditTitle(ctx, &tg.ChannelsEditTitleRequest{Channel: channel, Title: g.Rename})
		case g.Add != "":
			added, err = api.ChannelsInviteToChannel(ctx, &tg.ChannelsInviteToChannelRequest{Channel: channel, Users: []tg.InputUserClass{user}})
		case g.Remove != "":
			// Telegram removes a member of a large group only with a ban.
			who := &tg.InputPeerUser{UserID: user.UserID, AccessHash: user.AccessHash}
			_, err = api.ChannelsEditBanned(ctx, &tg.ChannelsEditBannedRequest{Channel: channel, Participant: who, BannedRights: tg.ChatBannedRights{ViewMessages: true}})
			if err == nil {
				// The person can come back later. The member is out, also when this fails.
				_, _ = api.ChannelsEditBanned(ctx, &tg.ChannelsEditBannedRequest{Channel: channel, Participant: who})
			}
		default:
			_, err = api.ChannelsLeaveChannel(ctx, channel)
		}
	default:
		return errors.New("this is not a group")
	}
	switch {
	case tgerr.Is(err, "CHAT_ADMIN_REQUIRED"):
		return errors.New("only an administrator of the group can do this")
	case err == nil && len(added.MissingInvitees) > 0:
		return errors.New("a person does not permit that you add them to a group")
	}
	return err
}

func (c *Connector) remember(users []tg.UserClass, chats []tg.ChatClass) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, u := range users {
		// A "min" user has no key that works in a request.
		if u, ok := u.(*tg.User); ok && (!u.Min || c.users[u.ID] == nil) {
			c.users[u.ID] = u
		}
	}
	for _, x := range chats {
		switch x := x.(type) {
		case *tg.Chat:
			c.chats[x.ID] = x
		case *tg.Channel:
			if !x.Min || c.channels[x.ID] == nil {
				c.channels[x.ID] = x
			}
		}
	}
}

func contact(u *tg.User) connector.Contact {
	out := connector.Contact{Address: strconv.FormatInt(u.ID, 10), Name: strings.TrimSpace(u.FirstName + " " + u.LastName)}
	if out.Name == "" {
		out.Name = u.Username
	}
	if u.Phone != "" {
		out.Phone = "+" + strings.TrimPrefix(u.Phone, "+")
	}
	return out
}

// conversation describes the place of a message. ok is false for a place that
// is not a chat between people.
func (c *Connector) conversation(ctx context.Context, p tg.PeerClass) (conv connector.Conversation, ok bool) {
	conv.ID = conversationID(p)
	c.mu.Lock()
	defer c.mu.Unlock()
	switch p := p.(type) {
	case *tg.PeerUser:
		u := c.users[p.UserID]
		if u == nil || u.Bot || u.Self || u.ID == c.self || u.ID == serviceUser {
			return conv, false
		}
		peer := contact(u)
		conv.Peer = &peer
		return conv, true
	case *tg.PeerChat:
		chat := c.chats[p.ChatID]
		if chat == nil {
			return conv, false
		}
		conv.Title = chat.Title
		if _, known := c.members[p.ChatID]; !known && c.api != nil {
			api := c.api
			c.mu.Unlock()
			members := c.readMembers(ctx, api, p.ChatID)
			c.mu.Lock()
			c.members[p.ChatID] = members
		}
		conv.Members = c.members[p.ChatID]
		return conv, true
	case *tg.PeerChannel:
		ch := c.channels[p.ChannelID]
		if ch == nil || ch.Broadcast {
			return conv, false
		}
		conv.Title = ch.Title
		return conv, true
	}
	return conv, false
}

// readMembers returns the people of a small group, or nil after an error. The
// chat works without the list.
func (c *Connector) readMembers(ctx context.Context, api *tg.Client, id int64) []connector.Contact {
	full, err := api.MessagesGetFullChat(ctx, id)
	if err != nil {
		return nil
	}
	c.remember(full.Users, full.Chats)
	info, ok := full.FullChat.(*tg.ChatFull)
	if !ok {
		return nil
	}
	list, ok := info.Participants.(*tg.ChatParticipants)
	if !ok {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []connector.Contact
	for _, p := range list.Participants {
		if u := c.users[p.GetUserID()]; u != nil && u.ID != c.self && !u.Self {
			out = append(out, contact(u))
		}
	}
	return out
}

func (c *Connector) user(p tg.PeerClass) *connector.Contact {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch p := p.(type) {
	case *tg.PeerUser:
		if u := c.users[p.UserID]; u != nil {
			out := contact(u)
			return &out
		}
		return &connector.Contact{Address: strconv.FormatInt(p.UserID, 10), Name: "Telegram user"}
	case *tg.PeerChannel: // An administrator without a name.
		if ch := c.channels[p.ChannelID]; ch != nil {
			return &connector.Contact{Address: conversationID(p), Name: ch.Title}
		}
	}
	return nil
}

// received changes a message of Telegram. ok is false for a message that is
// not for a chat.
func (c *Connector) received(ctx context.Context, m *tg.Message) (e connector.MessageReceived, ok bool) {
	conv, ok := c.conversation(ctx, m.PeerID)
	if !ok {
		return e, false
	}
	e = connector.MessageReceived{
		Conversation: conv, ExternalID: strconv.Itoa(m.ID), Body: m.Message, At: time.Unix(int64(m.Date), 0),
		Mentioned: m.Mentioned && !m.Out, Mentions: c.readMentions(m),
	}
	if n, ok := m.GetTTLPeriod(); ok {
		e.Timer = ttl(n)
	}
	if !m.Out {
		if e.Sender = conv.Peer; e.Sender == nil {
			from := m.FromID
			if from == nil {
				from = m.PeerID
			}
			if e.Sender = c.user(from); e.Sender == nil {
				return e, false
			}
		}
	}
	if r, ok := m.ReplyTo.(*tg.MessageReplyHeader); ok && r.ReplyToMsgID != 0 && r.ReplyToPeerID == nil {
		e.ReplyTo = strconv.Itoa(r.ReplyToMsgID)
	}
	if f, ok := m.GetFwdFrom(); ok {
		if e.ForwardedFrom = f.FromName; e.ForwardedFrom == "" && f.FromID != nil {
			if u := c.user(f.FromID); u != nil {
				e.ForwardedFrom = u.Name
			}
		}
		if e.ForwardedFrom == "" {
			e.ForwardedFrom = "Telegram user"
		}
	}
	if f, ok := fileOf(m); ok {
		place, err := json.Marshal(remote{conv.ID, m.ID})
		if err != nil {
			return e, false
		}
		f.Remote = string(place)
		e.Files = []connector.File{f}
	} else if e.Card = c.cardOfMessage(m); e.Card != nil {
		e.Body, e.Mentions = "", nil
	} else if e.Place, e.LiveUntil = placeOfMessage(m); e.Place == nil && e.Body == "" {
		e.Body = "[This message is only in Telegram]"
	}
	c.place(m.ID, conv.ID)
	return e, true
}

func (c *Connector) place(id int, conv string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A channel counts its messages apart, so its numbers are also numbers of
	// other chats. A deletion in a channel tells the channel.
	if !strings.HasPrefix(conv, channelPrefix) {
		c.places[id] = conv
	}
	if list := c.numbers[conv]; !slices.Contains(list, id) {
		c.numbers[conv] = append(list, id)
	}
}

// read reports that a person read a conversation. Telegram gives the number of
// the last message, which can be a message that Tutti does not have.
func (c *Connector) read(ctx context.Context, sink connector.Sink, conv string, last int, byOwner bool) error {
	c.mu.Lock()
	id := 0
	for _, n := range c.numbers[conv] {
		if n <= last {
			id = max(id, n)
		}
	}
	c.mu.Unlock()
	if id == 0 {
		return nil
	}
	return connector.Deliver(ctx, sink, connector.MessagesRead{ConversationID: conv, ExternalID: strconv.Itoa(id), ByOwner: byOwner, At: time.Now()})
}

// MarkRead implements connector.Connector. Telegram also marks the messages as
// read in the other apps of the owner.
func (c *Connector) MarkRead(ctx context.Context, conversationID, externalID string) error {
	api, err := c.client(ctx)
	if err != nil {
		return err
	}
	peer, err := c.peer(conversationID)
	if err != nil {
		return err
	}
	last, err := strconv.Atoi(externalID)
	if err != nil {
		return fmt.Errorf("unknown message %q", externalID)
	}
	if ch, ok := peer.(*tg.InputPeerChannel); ok {
		_, err = api.ChannelsReadHistory(ctx, &tg.ChannelsReadHistoryRequest{
			Channel: &tg.InputChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}, MaxID: last,
		})
		return err
	}
	_, err = api.MessagesReadHistory(ctx, &tg.MessagesReadHistoryRequest{Peer: peer, MaxID: last})
	return err
}

// Typing implements connector.Connector.
func (c *Connector) Typing(ctx context.Context, conversationID string) error {
	api, err := c.client(ctx)
	if err != nil {
		return err
	}
	peer, err := c.peer(conversationID)
	if err != nil {
		return err
	}
	_, err = api.MessagesSetTyping(ctx, &tg.MessagesSetTypingRequest{Peer: peer, Action: &tg.SendMessageTypingAction{}})
	return err
}

// remote is the place of a file. The key of a file changes after some hours,
// so Tutti reads the message again before a download.
type remote struct {
	Conversation string
	Message      int
}

func fileOf(m *tg.Message) (connector.File, bool) {
	switch media := m.Media.(type) {
	case *tg.MessageMediaPhoto:
		if p, ok := media.Photo.(*tg.Photo); ok {
			_, size := largest(p)
			return connector.File{Name: fmt.Sprintf("photo-%d.jpg", m.ID), MediaType: "image/jpeg", Size: int64(size)}, true
		}
	case *tg.MessageMediaDocument:
		d, ok := media.Document.(*tg.Document)
		if !ok {
			return connector.File{}, false
		}
		f := connector.File{Name: fmt.Sprintf("file-%d", m.ID), MediaType: d.MimeType, Size: d.Size}
		for _, a := range d.Attributes {
			switch a := a.(type) {
			case *tg.DocumentAttributeFilename:
				f.Name = a.FileName
			case *tg.DocumentAttributeAnimated:
				f.GIF = true
			case *tg.DocumentAttributeAudio:
				if f.Voice, f.Duration = a.Voice, time.Duration(a.Duration)*time.Second; a.Voice {
					f.Name = fmt.Sprintf("voice-%d.ogg", m.ID)
				}
			}
		}
		return f, true
	}
	return connector.File{}, false
}

// largest returns the name and the size in bytes of the best copy of a photo.
func largest(p *tg.Photo) (name string, size int) {
	for _, s := range p.Sizes {
		switch s := s.(type) {
		case *tg.PhotoSize:
			if s.Size >= size {
				name, size = s.Type, s.Size
			}
		case *tg.PhotoSizeProgressive:
			if n := slices.Max(append(s.Sizes, 0)); n >= size {
				name, size = s.Type, n
			}
		}
	}
	return name, size
}

// Download implements connector.Connector.
func (c *Connector) Download(ctx context.Context, place string) ([]byte, error) {
	var r remote
	if err := json.Unmarshal([]byte(place), &r); err != nil {
		return nil, err
	}
	api, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	found, err := c.again(ctx, api, r.Conversation, r.Message)
	if err != nil {
		return nil, err
	}
	for _, m := range found {
		if location := locationOf(m); location != nil {
			var b bytes.Buffer
			c.mu.Lock()
			files := c.files
			c.mu.Unlock()
			_, err := downloader.NewDownloader().Download(files, location).Stream(ctx, &b)
			return b.Bytes(), err
		}
	}
	return nil, errors.New("the file is not on Telegram anymore")
}

// again reads a message one more time.
func (c *Connector) again(ctx context.Context, api *tg.Client, conversation string, id int) ([]*tg.Message, error) {
	ids := []tg.InputMessageClass{&tg.InputMessageID{ID: id}}
	if !strings.HasPrefix(conversation, channelPrefix) {
		found, err := api.MessagesGetMessages(ctx, ids)
		c.meet(found)
		return messagesOf(found), err
	}
	p, err := c.peer(conversation)
	if err != nil {
		return nil, err
	}
	ch, ok := p.(*tg.InputPeerChannel)
	if !ok {
		return nil, fmt.Errorf("unknown conversation %q", conversation)
	}
	found, err := api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
		Channel: &tg.InputChannel{ChannelID: ch.ChannelID, AccessHash: ch.AccessHash}, ID: ids,
	})
	c.meet(found)
	return messagesOf(found), err
}

// Photo implements connector.Photographer.
func (c *Connector) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	id := r.ConversationID
	if r.Address != "" {
		id = userPrefix + r.Address
	}
	peer, err := c.peer(id)
	if err != nil {
		return connector.Photo{}, err
	}
	number, err := c.photoID(peer)
	if err != nil || number == 0 {
		return connector.Photo{}, err
	}
	p := connector.Photo{Version: strconv.FormatInt(number, 10)}
	if p.Version == r.Version {
		return p, nil
	}
	if _, err := c.client(ctx); err != nil {
		return p, err
	}
	c.mu.Lock()
	files := c.files
	c.mu.Unlock()
	var b bytes.Buffer
	_, err = downloader.NewDownloader().Download(files, &tg.InputPeerPhotoFileLocation{Big: true, Peer: peer, PhotoID: number}).Stream(ctx, &b)
	p.Data = b.Bytes()
	return p, err
}

// photoID returns the present photo of a person or a group, or 0.
func (c *Connector) photoID(peer tg.InputPeerClass) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var group tg.ChatPhotoClass
	switch p := peer.(type) {
	case *tg.InputPeerUser:
		if photo, ok := c.users[p.UserID].Photo.(*tg.UserProfilePhoto); ok {
			return photo.PhotoID, nil
		}
	case *tg.InputPeerChat:
		chat := c.chats[p.ChatID]
		if chat == nil { // The list of the chats is not here yet, or the chat is old.
			return 0, errors.New("Telegram did not show this group since the start") //nolint:staticcheck // See client.
		}
		group = chat.Photo
	case *tg.InputPeerChannel:
		group = c.channels[p.ChannelID].Photo
	}
	if photo, ok := group.(*tg.ChatPhoto); ok {
		return photo.PhotoID, nil
	}
	return 0, nil
}

func locationOf(m *tg.Message) tg.InputFileLocationClass {
	switch media := m.Media.(type) {
	case *tg.MessageMediaPhoto:
		if p, ok := media.Photo.(*tg.Photo); ok {
			name, _ := largest(p)
			return &tg.InputPhotoFileLocation{ID: p.ID, AccessHash: p.AccessHash, FileReference: p.FileReference, ThumbSize: name}
		}
	case *tg.MessageMediaDocument:
		if d, ok := media.Document.(*tg.Document); ok {
			return &tg.InputDocumentFileLocation{ID: d.ID, AccessHash: d.AccessHash, FileReference: d.FileReference}
		}
	}
	return nil
}

func messagesOf(r tg.MessagesMessagesClass) []*tg.Message {
	var out []*tg.Message
	if r, ok := r.(interface{ GetMessages() []tg.MessageClass }); ok {
		for _, m := range r.GetMessages() {
			if m, ok := m.(*tg.Message); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

// Run implements connector.Connector.
func (c *Connector) Run(ctx context.Context, sink connector.Sink) error {
	dispatcher := tg.NewUpdateDispatcher()
	manager := updates.New(updates.Config{Handler: dispatcher})
	c.listen(dispatcher, sink)
	c.mu.Lock()
	c.sink = sink
	c.mu.Unlock()
	watch(dispatcher, sink)
	err := c.dial(ctx, manager, func(ctx context.Context, api *tg.Client, files downloader.Client) error {
		me, err := api.UsersGetUsers(ctx, []tg.InputUserClass{&tg.InputUserSelf{}})
		if err != nil {
			return err
		}
		if len(me) == 0 {
			return errors.New("Telegram did not tell who you are") //nolint:staticcheck // See client.
		}
		c.mu.Lock()
		c.api, c.files, c.self = api, files, me[0].GetID()
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			c.api, c.files = nil, nil
			c.mu.Unlock()
		}()
		if err := sink(ctx, connector.Connected{}); err != nil {
			return err
		}
		if err := c.readHistory(ctx, api, sink); err != nil {
			return err
		}
		return manager.Run(ctx, api, me[0].GetID(), updates.AuthOptions{Forget: true})
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// The session is good, so this is not a problem of the login: the hub
	// tries again later. The hub starts again after one second when the
	// account was connected, and Telegram makes the wait longer for a client
	// that does not obey it. So the wait is here, without a connection.
	if wait, ok := tgerr.AsFloodWait(err); ok {
		c.sleep(ctx, wait+time.Second)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("Telegram asks to wait %s", wait) //nolint:staticcheck // See client.
	}
	return explain(err)
}

// polite repeats a request when Telegram asks to wait.
func polite[T any](ctx context.Context, fn func() (T, error)) (T, error) {
	for {
		out, err := fn()
		wait, ok := tgerr.AsFloodWait(err)
		if !ok || wait > 5*time.Minute {
			return out, err
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(wait + time.Second):
		}
	}
}

func (c *Connector) readHistory(ctx context.Context, api *tg.Client, sink connector.Sink) error {
	contacts, err := polite(ctx, func() (tg.ContactsContactsClass, error) { return api.ContactsGetContacts(ctx, 0) })
	if err != nil {
		return err
	}
	if list, ok := contacts.(*tg.ContactsContacts); ok {
		c.remember(list.Users, nil)
	}
	result, err := polite(ctx, func() (tg.MessagesDialogsClass, error) {
		return api.MessagesGetDialogs(ctx, &tg.MessagesGetDialogsRequest{OffsetPeer: &tg.InputPeerEmpty{}, Limit: c.Limit(maxChats, longChats)})
	})
	if err != nil {
		return err
	}
	dialogs, ok := result.(interface {
		GetDialogs() []tg.DialogClass
		GetUsers() []tg.UserClass
		GetChats() []tg.ChatClass
	})
	if !ok {
		return nil
	}
	c.remember(dialogs.GetUsers(), dialogs.GetChats())
	for _, x := range dialogs.GetDialogs() {
		d, ok := x.(*tg.Dialog)
		if !ok {
			continue
		}
		if _, ok := c.conversation(ctx, d.Peer); !ok {
			continue
		}
		peer, err := c.peer(conversationID(d.Peer))
		if err != nil {
			continue
		}
		page, err := polite(ctx, func() (tg.MessagesMessagesClass, error) {
			return api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: peer, Limit: maxHistory})
		})
		if err != nil {
			return err
		}
		c.meet(page)
		for _, m := range slices.Backward(messagesOf(page)) { // Oldest first.
			if c.Before(time.Unix(int64(m.Date), 0)) {
				continue
			}
			if err := c.give(ctx, sink, conversationID(d.Peer), m, m.ID <= d.ReadInboxMaxID); err != nil {
				return err
			}
		}
		if err := c.read(ctx, sink, conversationID(d.Peer), d.ReadOutboxMaxID, false); err != nil {
			return err
		}
		// The user can change the timer in Telegram while Tutti is off.
		if err := connector.Deliver(ctx, sink, connector.TimerChanged{ConversationID: conversationID(d.Peer), Timer: ttl(d.TTLPeriod), At: time.Now()}); err != nil {
			return err
		}
	}
	return nil
}

// meet remembers the people of a page of messages.
func (c *Connector) meet(page tg.MessagesMessagesClass) {
	if p, ok := page.(interface {
		GetUsers() []tg.UserClass
		GetChats() []tg.ChatClass
	}); ok {
		c.remember(p.GetUsers(), p.GetChats())
	}
}

// give delivers an old message with its reactions.
func (c *Connector) give(ctx context.Context, sink connector.Sink, conv string, m *tg.Message, seen bool) error {
	e, ok := c.received(ctx, m)
	if !ok {
		return nil
	}
	e.Seen = seen
	if err := connector.Deliver(ctx, sink, e); err != nil {
		return err
	}
	if r, ok := m.GetReactions(); ok {
		if err := c.react(ctx, sink, conv, m.ID, r); err != nil {
			return err
		}
	}
	if poll, ok := m.Media.(*tg.MessageMediaPoll); ok {
		return c.count(ctx, sink, poll.Poll.ID, poll.Results)
	}
	return nil
}

// Older implements connector.Historian.
func (c *Connector) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	api, err := c.client(ctx)
	if err != nil {
		return out, err
	}
	peer, err := c.peer(conversationID)
	if err != nil {
		return out, err
	}
	request := &tg.MessagesGetHistoryRequest{Peer: peer, Limit: maxHistory}
	if request.OffsetID, err = strconv.Atoi(before.ID); err != nil {
		request.OffsetID, request.OffsetDate = 0, int(before.At.Unix())
	}
	page, err := polite(ctx, func() (tg.MessagesMessagesClass, error) { return api.MessagesGetHistory(ctx, request) })
	if err != nil {
		return out, err
	}
	c.meet(page)
	c.mu.Lock()
	for _, m := range messagesOf(page) { // The hub can lose a page and ask for it again.
		delete(c.reactions, conversationID+"/"+strconv.Itoa(m.GetID()))
	}
	c.mu.Unlock()
	out.Events, err = connector.Collect(func(sink connector.Sink) error {
		for _, m := range slices.Backward(messagesOf(page)) { // Oldest first.
			if err := c.give(ctx, sink, conversationID, m, true); err != nil {
				return err
			}
		}
		return nil
	})
	out.Next = placeOf(page, before)
	return out, err
}

// placeOf returns the place of the oldest message of a page. News such as
// "Alice joined the group" count too, because older messages can come after them.
func placeOf(page tg.MessagesMessagesClass, before connector.Place) *connector.Place {
	r, ok := page.(interface{ GetMessages() []tg.MessageClass })
	if !ok || len(r.GetMessages()) == 0 {
		return nil
	}
	all := r.GetMessages()
	last := all[len(all)-1]
	next := &connector.Place{ID: strconv.Itoa(last.GetID()), At: before.At}
	if m, ok := last.(interface{ GetDate() int }); ok {
		next.At = time.Unix(int64(m.GetDate()), 0)
	}
	return next
}

// listen changes the updates of Telegram to events.
func (c *Connector) listen(d tg.UpdateDispatcher, sink connector.Sink) {
	entities := func(e tg.Entities) {
		c.mu.Lock()
		defer c.mu.Unlock()
		for id, u := range e.Users {
			if !u.Min || c.users[id] == nil {
				c.users[id] = u
			}
		}
		for id, x := range e.Chats {
			c.chats[id] = x
		}
		for id, x := range e.Channels {
			if !x.Min || c.channels[id] == nil {
				c.channels[id] = x
			}
		}
	}
	receive := func(ctx context.Context, e tg.Entities, m tg.MessageClass) error {
		entities(e)
		if service, ok := m.(*tg.MessageService); ok {
			if chat, ok := service.PeerID.(*tg.PeerChat); ok { // Possibly a new member.
				c.mu.Lock()
				delete(c.members, chat.ChatID)
				c.mu.Unlock()
			}
			switch action := service.Action.(type) {
			case *tg.MessageActionSetMessagesTTL:
				return connector.Deliver(ctx, sink, connector.TimerChanged{
					ConversationID: conversationID(service.PeerID), Timer: ttl(action.Period), At: time.Unix(int64(service.Date), 0),
				})
			case *tg.MessageActionChatEditPhoto, *tg.MessageActionChatDeletePhoto:
				// The update has the group with its new photo already.
				return connector.Deliver(ctx, sink, connector.PhotoChanged{ConversationID: conversationID(service.PeerID)})
			}
			return nil
		}
		message, ok := m.(*tg.Message)
		if !ok {
			return nil
		}
		event, ok := c.received(ctx, message)
		if !ok {
			return nil
		}
		return connector.Deliver(ctx, sink, event)
	}
	edit := func(ctx context.Context, e tg.Entities, m tg.MessageClass) error {
		entities(e)
		message, ok := m.(*tg.Message)
		if !ok {
			return nil
		}
		if position, ok := moved(message); ok {
			return connector.Deliver(ctx, sink, position)
		}
		if message.EditHide {
			return nil // Only a reaction or a counter changed.
		}
		return connector.Deliver(ctx, sink, connector.MessageEdited{
			ConversationID: conversationID(message.PeerID), ExternalID: strconv.Itoa(message.ID),
			Body: message.Message, Mentions: c.readMentions(message), At: time.Unix(int64(message.EditDate), 0),
		})
	}
	remove := func(ctx context.Context, conv string, ids []int) error {
		for _, id := range ids {
			place := conv
			if place == "" {
				c.mu.Lock()
				place = c.places[id]
				c.mu.Unlock()
			}
			if place == "" {
				continue
			}
			err := connector.Deliver(ctx, sink, connector.MessageDeleted{ConversationID: place, ExternalID: strconv.Itoa(id), At: time.Now()})
			if err != nil {
				return err
			}
		}
		return nil
	}
	d.OnNewMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateNewMessage) error {
		return receive(ctx, e, u.Message)
	})
	d.OnNewChannelMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateNewChannelMessage) error {
		return receive(ctx, e, u.Message)
	})
	d.OnEditMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateEditMessage) error {
		return edit(ctx, e, u.Message)
	})
	d.OnEditChannelMessage(func(ctx context.Context, e tg.Entities, u *tg.UpdateEditChannelMessage) error {
		return edit(ctx, e, u.Message)
	})
	d.OnDeleteMessages(func(ctx context.Context, _ tg.Entities, u *tg.UpdateDeleteMessages) error {
		return remove(ctx, "", u.Messages)
	})
	d.OnDeleteChannelMessages(func(ctx context.Context, _ tg.Entities, u *tg.UpdateDeleteChannelMessages) error {
		return remove(ctx, channelPrefix+strconv.FormatInt(u.ChannelID, 10), u.Messages)
	})
	d.OnReadHistoryOutbox(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadHistoryOutbox) error {
		return c.read(ctx, sink, conversationID(u.Peer), u.MaxID, false)
	})
	d.OnReadChannelOutbox(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadChannelOutbox) error {
		return c.read(ctx, sink, channelPrefix+strconv.FormatInt(u.ChannelID, 10), u.MaxID, false)
	})
	d.OnReadHistoryInbox(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadHistoryInbox) error {
		return c.read(ctx, sink, conversationID(u.Peer), u.MaxID, true)
	})
	d.OnReadChannelInbox(func(ctx context.Context, _ tg.Entities, u *tg.UpdateReadChannelInbox) error {
		return c.read(ctx, sink, channelPrefix+strconv.FormatInt(u.ChannelID, 10), u.MaxID, true)
	})
	typing := func(ctx context.Context, e tg.Entities, conv string, from tg.PeerClass, action tg.SendMessageActionClass) error {
		entities(e)
		if _, ok := action.(*tg.SendMessageTypingAction); !ok {
			return nil
		}
		person := c.user(from)
		if person == nil {
			return nil
		}
		return sink(ctx, connector.Typing{ConversationID: conv, From: *person})
	}
	d.OnUserTyping(func(ctx context.Context, e tg.Entities, u *tg.UpdateUserTyping) error {
		from := &tg.PeerUser{UserID: u.UserID}
		return typing(ctx, e, conversationID(from), from, u.Action)
	})
	d.OnChatUserTyping(func(ctx context.Context, e tg.Entities, u *tg.UpdateChatUserTyping) error {
		return typing(ctx, e, chatPrefix+strconv.FormatInt(u.ChatID, 10), u.FromID, u.Action)
	})
	d.OnChannelUserTyping(func(ctx context.Context, e tg.Entities, u *tg.UpdateChannelUserTyping) error {
		return typing(ctx, e, channelPrefix+strconv.FormatInt(u.ChannelID, 10), u.FromID, u.Action)
	})
	d.OnMessageReactions(func(ctx context.Context, e tg.Entities, u *tg.UpdateMessageReactions) error {
		entities(e)
		return c.react(ctx, sink, conversationID(u.Peer), u.MsgID, u.Reactions)
	})
	d.OnMessagePoll(func(ctx context.Context, e tg.Entities, u *tg.UpdateMessagePoll) error {
		entities(e)
		return c.pollChanged(ctx, sink, u)
	})
}

// react compares the reactions with the last known ones. Telegram sends the
// counts of all the reactions, but only the last people. A person that is not
// in a shorter list did possibly not remove a reaction. A person that is in
// the list with a different reaction did change it, because only a person with
// Premium has more than one.
func (c *Connector) react(ctx context.Context, sink connector.Sink, conv string, id int, r tg.MessageReactions) error {
	now := map[string]connector.ReactionChanged{}
	add := func(from *connector.Contact, x tg.ReactionClass, date int) {
		emoji, ok := x.(*tg.ReactionEmoji)
		if !ok {
			return // A paid picture has no text.
		}
		key := emoji.Emoticon
		if from != nil {
			key = from.Address + " " + key
		}
		now[key] = connector.ReactionChanged{
			ConversationID: conv, ExternalID: strconv.Itoa(id), From: from, Emoji: emoji.Emoticon, At: time.Unix(int64(date), 0),
		}
	}
	for _, x := range r.RecentReactions {
		peer, isUser := x.PeerID.(*tg.PeerUser)
		c.mu.Lock()
		mine := x.My || (isUser && peer.UserID == c.self)
		c.mu.Unlock()
		if mine {
			add(nil, x.Reaction, x.Date)
		} else if from := c.user(x.PeerID); from != nil {
			add(from, x.Reaction, x.Date)
		}
	}
	total, counts := 0, map[string]int{}
	for _, x := range r.Results {
		total += x.Count
		if emoji, ok := x.Reaction.(*tg.ReactionEmoji); ok {
			counts[emoji.Emoticon] = x.Count
		}
	}
	complete := len(r.RecentReactions) >= total
	key := conv + "/" + strconv.Itoa(id)
	c.mu.Lock()
	before := c.reactions[key]
	// changed holds the people of the new list that have one reaction at most.
	// The address of the user is empty.
	changed := map[string]bool{}
	for _, e := range now {
		address, person := "", c.self
		if e.From != nil {
			address = e.From.Address
			person, _ = strconv.ParseInt(address, 10, 64)
		}
		if u := c.users[person]; u == nil || !u.Premium {
			changed[address] = true
		}
	}
	c.mu.Unlock()
	keys := make([]string, 0, len(now))
	for k, e := range now {
		keys = append(keys, k)
		if !slices.Contains(before, k) {
			if err := connector.Deliver(ctx, sink, e); err != nil {
				return err
			}
		}
	}
	for _, k := range before {
		if _, stays := now[k]; stays {
			continue
		}
		address, emoji, ok := strings.Cut(k, " ")
		if !ok {
			address, emoji = "", k // The reaction of the user.
		}
		if !complete && !changed[address] {
			keys = append(keys, k)
			continue
		}
		e := connector.ReactionChanged{ConversationID: conv, ExternalID: strconv.Itoa(id), Emoji: emoji, Removed: true, At: time.Now()}
		if ok {
			e.From = &connector.Contact{Address: address}
		}
		if err := connector.Deliver(ctx, sink, e); err != nil {
			return err
		}
	}
	if err := connector.Deliver(ctx, sink, connector.ReactionsCounted{ConversationID: conv, ExternalID: strconv.Itoa(id), Counts: counts}); err != nil {
		return err
	}
	c.mu.Lock()
	c.reactions[key] = keys
	c.mu.Unlock()
	return nil
}
