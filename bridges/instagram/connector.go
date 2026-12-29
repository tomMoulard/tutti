package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.mau.fi/mautrix-meta/pkg/instameow"
	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/methods"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/util/variationselector"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

const (
	maxChats  = 50  // Chats that Tutti reads at the start.
	longChats = 200 // The same, when the user wants older messages.
	pageSize  = 20
	maxText   = 1000
	maxFile   = 100 << 20
	maxUpload = 25_000_000
	maxMarks  = 200
)

// readWait is the shortest time between two reads of old messages. A person
// does not open twenty chats in one second.
var readWait = 2 * time.Second

// chat is one conversation. Its key never changes: it is the ID of the other
// person for a direct chat, and the ID of the thread for a group. Thus Tutti
// knows the key of a direct chat before the chat exists.
type chat struct {
	key         int64
	short, long string // The two IDs of the thread. Empty for a new chat.
	folder      string
	accepted    bool // The owner answered. An older answer of Instagram can still say PENDING.
	group       bool
	title       string
	photo       string  // The address of the picture of a group.
	members     []int64 // Without the owner.
	marks       []mark  // The last messages, to translate a time to a message.
}

type mark struct {
	id string
	at time.Time
}

type person struct {
	contact connector.Contact
	web     string // The ID of the profile.
	photo   string // The address of the photo.
}

// reaction is what Instagram does not repeat when a person removes it.
type reaction struct {
	message, emoji string
	from           int64
}

type instagram struct {
	connector.Period

	me    int64
	site  site
	save  func() error
	queue chan slidetypes.ClientEvent

	mu        sync.Mutex
	stop      context.CancelCauseFunc // The end of the current Run.
	connected chan struct{}
	chats     map[int64]*chat
	threads   map[string]int64 // The key of each thread, for its two IDs.
	people    map[int64]person
	reactions map[string]reaction
	sent      map[string]string // The Ref of each message, for the ID that Tutti gave it.
	ready     chan struct{}     // Closed when the first chats are here.
	once      sync.Once
}

var (
	_ connector.Connector = (*instagram)(nil)
	_ connector.Historian = (*instagram)(nil)
)

func newConnector(me int64, open func(handler) site) *instagram {
	g := &instagram{
		me: me, save: func() error { return nil }, queue: make(chan slidetypes.ClientEvent, 4096), stop: func(error) {}, connected: make(chan struct{}),
		chats: map[int64]*chat{}, threads: map[string]int64{}, people: map[int64]person{}, reactions: map[string]reaction{}, sent: map[string]string{}, ready: make(chan struct{}),
	}
	g.site = open(g.handle)
	return g
}

func (*instagram) Network() string { return "instagram" }

// Capabilities are the same as in bridge.Known.
func (*instagram) Capabilities() connector.Capabilities { return bridge.Capabilities("instagram") }

func (*instagram) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

func (*instagram) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

func (*instagram) EndCall(context.Context, string) error { return connector.ErrUnsupported }

// explain translates the problems that only the user can solve. It leaves out
// the first error, because its address can contain a key.
func explain(err error) error {
	is := func(targets ...error) bool {
		return slices.ContainsFunc(targets, func(t error) bool { return errors.Is(err, t) })
	}
	switch {
	case is(httpclient.ErrTokenInvalidated):
		return fmt.Errorf("%w: Instagram closed the session, so give the cookies again", connector.ErrLogin)
	case is(httpclient.ErrChallengeRequired, httpclient.ErrCheckpointRequired, httpclient.ErrConsentRequired):
		return fmt.Errorf("%w: Instagram has a question for you. Open Instagram in the browser and answer it, then connect again", connector.ErrLogin)
	case is(httpclient.ErrAccountSuspended):
		return fmt.Errorf("%w: Instagram suspended this account. Open Instagram in the browser to see the reason", connector.ErrLogin)
	case is(httpclient.ErrRateLimited):
		return errors.New("too many requests for Instagram: wait before you try again")
	}
	return err
}

// find returns a copy of a chat. It asks Instagram for a chat that is not in
// the first list.
func (g *instagram) find(ctx context.Context, conversationID string) (chat, error) {
	key, err := strconv.ParseInt(conversationID, 10, 64)
	if err != nil {
		return chat{}, errors.New("this chat is not from Instagram")
	}
	select {
	case <-g.ready:
	case <-ctx.Done():
		return chat{}, ctx.Err()
	}
	g.mu.Lock()
	c, ok := g.chats[key]
	if ok && c.long != "" {
		defer g.mu.Unlock()
		return *c, nil
	}
	g.mu.Unlock()
	ids, err := g.site.FetchThreadID(ctx, key)
	if errors.Is(err, instameow.ErrThreadNotFound) {
		return chat{key: key}, nil
	}
	if err != nil {
		return chat{}, explain(err)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if c = g.chats[key]; c == nil {
		c = &chat{key: key}
		g.chats[key] = c
	}
	c.short, c.long = ids.ShortID, ids.LongID
	g.threads[c.short], g.threads[c.long] = key, key
	return *c, nil
}

// profile returns the ID that Instagram needs for the first message to a person.
func (g *instagram) profile(ctx context.Context, id int64) (string, error) {
	g.mu.Lock()
	p := g.people[id]
	g.mu.Unlock()
	if p.web != "" {
		return p.web, nil
	}
	res, err := g.site.GetUserForNewDM(ctx, id)
	if err != nil {
		return "", explain(err)
	}
	if res.Data == nil || res.Data.ID == "" {
		return "", errors.New("this person is not on Instagram")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	res.Data.InteropMessagingUserFBID = id
	g.meet(res.Data)
	return res.Data.ID, nil
}

// OpenDirect creates nothing on Instagram. The first message creates the chat.
func (g *instagram) OpenDirect(ctx context.Context, address string) (string, error) {
	c, err := g.find(ctx, address)
	if err != nil {
		return "", err
	}
	if c.short == "" {
		if _, err := g.profile(ctx, c.key); err != nil {
			return "", err
		}
	}
	return strconv.FormatInt(c.key, 10), nil
}

// accepted are the files that the website of Instagram takes.
var accepted = []string{
	"image/jpeg", "image/png", "image/gif", "image/webp", "video/mp4", "video/quicktime", "video/webm", "video/ogg", "audio/mpeg", "audio/mp4", "audio/wav",
}

func (g *instagram) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	for i := range m.Files {
		m.Files[i].MediaType, _, _ = strings.Cut(m.Files[i].MediaType, ";") // For example "audio/mp4;codecs=opus".
	}
	switch {
	case len(m.Files) > 1 || len(m.Files) > 0 && m.Body != "":
		return "", errors.New("a message on Instagram has one file or one text")
	case len(m.Files) > 0 && !slices.Contains(accepted, m.Files[0].MediaType):
		return "", fmt.Errorf("a message on Instagram cannot have this type of file (%s): send a JPEG, PNG, GIF, or WebP picture, an MP4 video, or an MP3, M4A, or WAV sound", m.Files[0].MediaType)
	case len(m.Files) > 0 && len(m.Files[0].Data) > maxUpload:
		return "", errors.New("a file on Instagram has 25 MB at most")
	case len([]rune(m.Body)) > maxText:
		return "", fmt.Errorf("a message on Instagram has %d characters at most", maxText)
	}
	c, err := g.find(ctx, m.ConversationID)
	if err != nil {
		return "", err
	}
	if c.folder == "PENDING" { // An answer accepts the request.
		if _, err := g.site.AcceptMessageRequest(ctx, &slidetypes.AcceptMessageRequestRequest{ThreadID: c.short, OfflineThreadingID: newID()}); err != nil {
			return "", explain(err)
		}
		g.mu.Lock()
		g.chats[c.key].folder, g.chats[c.key].accepted = "", true
		g.mu.Unlock()
	}
	clientID := newID()
	g.mu.Lock()
	g.sent[clientID] = m.Ref // The echo can arrive when the answer is lost.
	g.mu.Unlock()
	var question *string
	if m.ReplyTo != "" {
		question = &m.ReplyTo
	}
	var sent slidetypes.SentMessage
	if len(m.Files) > 0 {
		if c.short == "" {
			return "", errors.New("a new chat on Instagram starts with a text: send a text first")
		}
		id, err := g.site.Upload(ctx, c.key, m.Files[0])
		if err != nil {
			return "", explain(err)
		}
		res, err := g.site.SendMedia(ctx, &slidetypes.SendMediaRequest{
			AttachmentFBID: strconv.FormatInt(id, 10), ThreadID: c.short, OfflineThreadingID: clientID, ReplyToMessageID: question,
		})
		if err != nil {
			return "", unknown(err)
		}
		sent = res.GetMessage()
	} else {
		r := &slidetypes.SendTextRequest{OfflineThreadingID: clientID, ReplyToMessageID: question, Text: slidetypes.SensitiveString{Value: m.Body}}
		if c.short != "" {
			r.IGThreadIGID = &c.short
		} else {
			profile, err := g.profile(ctx, c.key)
			if err != nil {
				return "", err
			}
			r.RecipientIGIDs = []string{profile}
		}
		addMentions(r, c.key, m.Mentions)
		res, err := g.site.SendMessage(ctx, r)
		if err != nil {
			return "", unknown(err)
		}
		sent = res.GetMessage()
	}
	id := cmp.Or(sent.ID, sent.MessageID)
	if id == "" {
		return "", errLost
	}
	return id, nil
}

var errLost = errors.New("no answer tells if the message left: look at Instagram before you send it again")

// unknown separates a message that Instagram refused from a lost answer.
func unknown(err error) error {
	var refused *types.ErrorResponse
	if known := explain(err); errors.As(err, &refused) || !errors.Is(known, err) {
		return known
	}
	return fmt.Errorf("%w (%w)", errLost, err)
}

func newID() string { return strconv.FormatInt(methods.GenerateEpochID(), 10) }

// existing returns a chat that is on Instagram.
func (g *instagram) existing(ctx context.Context, conversationID string) (chat, error) {
	c, err := g.find(ctx, conversationID)
	if err == nil && c.short == "" {
		err = errors.New("this chat is not on Instagram")
	}
	return c, err
}

func (g *instagram) React(ctx context.Context, r connector.Reaction) error {
	c, err := g.existing(ctx, r.ConversationID)
	if err != nil {
		return err
	}
	status := slidetypes.ReactionStatusCreated
	if r.Remove {
		status = slidetypes.ReactionStatusDeleted
	}
	_, err = g.site.SendReaction(ctx, &slidetypes.CreateReactionRequest{Input: slidetypes.ReactionInput{
		Emoji: variationselector.Remove(r.Emoji), MessageID: r.ExternalID, ReactionStatus: status, ThreadID: c.short,
	}})
	return explain(err)
}

// Edit implements connector.Editor. The names in the new text are plain text,
// because Instagram takes no mention there.
func (g *instagram) Edit(ctx context.Context, e connector.Edit) error {
	if len([]rune(e.Body)) > maxText {
		return fmt.Errorf("a message on Instagram has %d characters at most", maxText)
	}
	c, err := g.existing(ctx, e.ConversationID)
	if err != nil {
		return err
	}
	_, err = g.site.EditMessage(ctx, &slidetypes.EditMessageRequest{
		ThreadID: c.short, TargetMessageID: e.ExternalID, Body: slidetypes.SensitiveString{Value: e.Body}, OfflineThreadingID: newID(),
	})
	return explain(err)
}

// Delete implements connector.Editor.
func (g *instagram) Delete(ctx context.Context, conversationID, externalID string) error {
	c, err := g.existing(ctx, conversationID)
	if err != nil {
		return err
	}
	_, err = g.site.UnsendMessage(ctx, &slidetypes.UnsendMessageRequest{MessageID: externalID, SendData: slidetypes.SendData{ThreadID: c.long}})
	return explain(err)
}

func (g *instagram) MarkRead(ctx context.Context, conversationID, externalID string) error {
	c, err := g.existing(ctx, conversationID)
	if err != nil {
		return err
	}
	_, err = g.site.MarkRead(ctx, &slidetypes.MarkReadRequest{
		Metadata: slidetypes.MarkReadMetadata{IGThreadIGID: c.long}, Data: slidetypes.MarkReadData{MessageID: externalID, ItemID: new(string)},
	})
	return explain(err)
}

func (g *instagram) Typing(ctx context.Context, conversationID string) error {
	c, err := g.find(ctx, conversationID)
	if err != nil || c.short == "" { // Nobody sees it in a chat that does not exist.
		return err
	}
	return g.site.SetTyping(ctx, c.short, true)
}

func (g *instagram) Download(ctx context.Context, remote string) ([]byte, error) {
	if u, err := url.Parse(remote); err != nil || u.Scheme != "https" {
		return nil, errors.New("this file has no safe address")
	}
	data, err := g.site.Download(ctx, remote)
	if err != nil {
		return nil, fmt.Errorf("the file does not arrive, maybe because its link is too old: %w", err)
	}
	return data, nil
}

// Photo implements connector.Photographer. The end of the address changes with
// the time, so the start of it is the version. A group has a picture only when
// a member gave it one.
func (g *instagram) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	id, err := strconv.ParseInt(cmp.Or(r.Address, r.ConversationID), 10, 64)
	if err != nil {
		return connector.Photo{}, err
	}
	g.mu.Lock()
	who, known := g.people[id]
	address := who.photo
	if r.Address == "" {
		var c *chat
		if c, known = g.chats[id]; known {
			address = c.photo
		}
	}
	g.mu.Unlock()
	if !known {
		return connector.Photo{}, errors.New("Instagram did not show this person or this group since the start") //nolint:staticcheck // Instagram is a name.
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" {
		return connector.Photo{}, nil
	}
	p := connector.Photo{Version: u.Path}
	if p.Version != r.Version {
		p.Data, err = g.Download(ctx, address)
	}
	return p, err
}

// ChangeGroup implements connector.GroupEditor.
func (g *instagram) ChangeGroup(ctx context.Context, x connector.GroupChange) error {
	c, err := g.existing(ctx, x.ConversationID)
	if err != nil {
		return err
	}
	who := ""
	if address := x.Add + x.Remove; address != "" {
		id, err := strconv.ParseInt(address, 10, 64)
		if err != nil {
			return errors.New("this person is not on Instagram")
		}
		if who, err = g.profile(ctx, id); err != nil {
			return err
		}
	}
	switch {
	case x.Rename != "":
		err = g.site.EditGroupTitle(ctx, c.short, x.Rename)
	case x.Add != "":
		_, err = g.site.AddMembers(ctx, slidetypes.MakeAddMembersRequest(c.short, who))
	case x.Remove != "":
		_, err = g.site.RemoveMember(ctx, &slidetypes.RemoveMemberRequest{ThreadID: c.short, UserIGID: who})
	default:
		_, err = g.site.LeaveGroup(ctx, &slidetypes.LeaveThreadRequest{ThreadID: c.short})
	}
	return explain(err)
}

func (g *instagram) CreateGroup(ctx context.Context, title string, addresses []string) (string, error) {
	res, err := g.site.CreateGroup(ctx, &slidetypes.CreateGroupRequest{RecipientFBIDs: addresses, OfflineThreadingID: newID()})
	if err != nil {
		return "", explain(err)
	}
	if res.Data.ID == "" {
		return "", errors.New("no answer tells if the group exists: look at Instagram before you try again")
	}
	if title != "" {
		// The group exists, so an error here must not make the user create a second one.
		if err := g.site.EditGroupTitle(ctx, res.Data.ID, title); err != nil {
			fmt.Fprintln(os.Stderr, "instagram: the new group has no name:", explain(err))
		}
	}
	return res.Data.ID, nil
}

// handle gets the events of the library. The library must not wait for the
// hub, so the events wait in a queue.
func (g *instagram) handle(_ context.Context, e slidetypes.ClientEvent) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch e := e.(type) {
	case *slidetypes.Connected:
		select {
		case <-g.connected:
		default:
			close(g.connected)
		}
	case *slidetypes.Disconnected:
		select {
		case <-g.connected:
			if e.FailureCount < 5 && !dgw.IsUnauthorized(e.Error) && !errors.Is(e.Error, instameow.ErrMainStreamRejected) {
				return nil // The library connects again, and gets the missing events.
			}
		default:
		}
		err := fmt.Errorf("no connection to Instagram: %w", e.Error)
		g.stop(err)
		return err
	case *slidetypes.ResnapshotRequired:
		g.stop(errors.New("too many messages arrived without a connection: Tutti reads the chats again"))
	case *slidetypes.AuthError:
		g.stop(explain(e.Error))
	case *slidetypes.Delta, *slidetypes.TypingNotification:
		select {
		case g.queue <- e:
		default:
			g.stop(errors.New("too many events wait: connect again"))
		}
	}
	return nil
}

// Run implements connector.Connector.
func (g *instagram) Run(ctx context.Context, sink connector.Sink) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	connected := make(chan struct{})
	g.mu.Lock()
	g.stop, g.connected = stop, connected
	g.mu.Unlock()
	_, mailbox, err := g.site.LoadIndex(ctx)
	if err != nil {
		return explain(err)
	}
	g.keepAll(mailbox.ThreadsByFolder)
	g.once.Do(func() { close(g.ready) })
	go func() {
		g.site.Connect(ctx)
		stop(errors.New("the connection ended"))
	}()
	defer g.site.Disconnect()
	select {
	case <-connected:
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
		return err
	}
	old := make(chan []connector.Event)
	go g.history(ctx, mailbox.ThreadsByFolder, old, stop)
	for {
		var all []connector.Event
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case all = <-old:
		case e := <-g.queue:
			if all, err = g.translate(ctx, e); err != nil {
				return explain(err)
			}
		}
		for _, e := range all {
			_ = connector.Deliver(ctx, sink, e)
		}
		if err := g.save(); err != nil {
			return err
		}
	}
}

type threadPage = slidetypes.Edged[slidetypes.Node[slidetypes.WrappedThreadInfo]]

func (g *instagram) keepAll(page threadPage) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, n := range page.Edges {
		if t := n.Node.AsIGDirectThread; t != nil {
			g.keep(t)
		}
	}
}

// history reads the chats that changed, one after the other. The hub ignores a
// message that it has.
func (g *instagram) history(ctx context.Context, page threadPage, out chan<- []connector.Event, stop context.CancelCauseFunc) {
	pause := func() bool {
		select {
		case <-time.After(readWait + rand.N(readWait+1)): //nolint:gosec // This is not a secret.
			return true
		case <-ctx.Done():
			return false
		}
	}
	limit := g.Limit(maxChats, longChats)
	for read := 0; ; {
		recent := false
		for _, n := range page.Edges {
			t := n.Node.AsIGDirectThread
			if t == nil || g.Before(t.LastActivityTimestampMS.Time) || read == limit {
				continue
			}
			recent = true
			read++
			all, err := g.open(ctx, t.ID)
			if err != nil {
				stop(explain(err))
				return
			}
			select {
			case out <- all:
			case <-ctx.Done():
				return
			}
			if !pause() {
				return
			}
		}
		if !recent || read == limit || !page.PageInfo.HasNextPage {
			return
		}
		res, err := g.site.PaginateMailbox(ctx, slidetypes.MakePaginateMailboxRequest(g.me, page.PageInfo.EndCursor, "INBOX", nil))
		if err != nil {
			stop(explain(err))
			return
		}
		if res.Mailbox == nil {
			return
		}
		page = res.Mailbox.ThreadsByFolder
		g.keepAll(page)
	}
}

func oldestFirst(page *slidetypes.SlideMessages) []slidetypes.Node[*slidetypes.Message] {
	slices.SortStableFunc(page.Edges, func(a, b slidetypes.Node[*slidetypes.Message]) int {
		return a.Node.TimestampMS.Compare(b.Node.TimestampMS.Time)
	})
	return page.Edges
}

// cursorMark starts the ID of a place that Instagram gave.
const cursorMark = "cursor:"

// Older implements connector.Historian.
func (g *instagram) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	key, _ := strconv.ParseInt(conversationID, 10, 64)
	g.mu.Lock()
	c := g.chats[key]
	thread := ""
	if c != nil {
		thread = c.short
	}
	g.mu.Unlock()
	if thread == "" {
		return out, errors.New("this chat is not in the last chats of Instagram")
	}
	r := &slidetypes.PaginateMessagesRequest{ThreadID: thread, FirstN: pageSize, InitialMessagePageCount: pageSize}
	if cursor, ok := strings.CutPrefix(before.ID, cursorMark); ok {
		r.AfterCursor = &cursor
	} else if before.ID != "" {
		r.OlderThanMessageID = &before.ID
	}
	res, err := g.site.PaginateMessages(ctx, r)
	if err != nil {
		return out, explain(err)
	}
	t := res.ThreadInfo.AsIGDirectThread
	if t == nil || t.Messages == nil || len(t.Messages.Edges) == 0 {
		return out, nil
	}
	all := oldestFirst(t.Messages)
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, n := range all {
		out.Events = append(out.Events, g.message(c, n.Node, true)...)
	}
	if t.Messages.PageInfo.HasNextPage {
		out.Next = &connector.Place{ID: cursorMark + t.Messages.PageInfo.EndCursor, At: all[0].Node.TimestampMS.Time}
	}
	return out, nil
}

// open reads a thread with its last messages.
func (g *instagram) open(ctx context.Context, thread string) ([]connector.Event, error) {
	res, err := g.site.GetThread(ctx, slidetypes.MakeGetThreadInfoRequest(thread))
	if err != nil {
		return nil, err
	}
	t := res.ThreadInfo.AsIGDirectThread
	if t == nil {
		return nil, nil // The thread does not exist now.
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	c := g.keep(t)
	if c.folder == "SPAM" || t.SlideMessages == nil {
		return nil, nil
	}
	var seen time.Time
	for _, r := range t.SlideReadReceipts {
		if r.ParticipantFBID == g.me && !t.MarkedAsUnread {
			seen = r.WatermarkTimestampMS.Time
		}
	}
	all := oldestFirst(t.SlideMessages)
	var out []connector.Event
	for _, n := range all {
		if !g.Before(n.Node.TimestampMS.Time) {
			out = append(out, g.message(c, n.Node, !n.Node.TimestampMS.After(seen))...)
		}
	}
	for _, r := range t.SlideReadReceipts {
		if r.ParticipantFBID != g.me {
			out = append(out, c.read(r.WatermarkTimestampMS.Time, false)...)
		}
	}
	return out, nil
}
