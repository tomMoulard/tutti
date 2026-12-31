package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.mau.fi/mautrix-gvoice/pkg/libgv"
	"go.mau.fi/mautrix-gvoice/pkg/libgv/gvproto"
	"golang.org/x/time/rate"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

const (
	maxChats  = 20  // Chats that Tutti reads at the start.
	longChats = 200 // The same, when the user wants older messages.
	pageSize  = 100
	maxText   = 2500
	maxUpload = 2 << 20
	maxPhoto  = 5 << 20
	maxGroup  = 7
)

const (
	rotateEvery = 10 * time.Minute // The website does the same.
	readEvery   = 15 * time.Minute // For a signal that did not arrive.
)

// pageWait is the time between two pages of the list of the chats.
var pageWait = 2 * time.Second

// thread is a part of a conversation. Google keeps the texts with a person in
// one thread, and each call in a thread of its own.
type thread struct {
	conversation string
	last         time.Time // The newest message that the hub has.
	unread       bool
}

type gvoice struct {
	connector.Period

	client *libgv.Client
	save   func(json.RawMessage) error
	reads  *rate.Limiter

	news, changed chan struct{} // New messages, and new cookies.

	mu      sync.Mutex
	threads map[string]thread
	texts   map[string]string // The thread of the texts of each conversation.
	sent    map[int64]string  // The Ref of each message, for the ID that Tutti gave it.
}

var (
	_ connector.Connector    = (*gvoice)(nil)
	_ connector.Historian    = (*gvoice)(nil)
	_ connector.Finder       = (*gvoice)(nil)
	_ connector.Photographer = (*gvoice)(nil)
)

func newConnector(client *libgv.Client, save func(json.RawMessage) error) *gvoice {
	g := &gvoice{
		client: client, save: save, reads: rate.NewLimiter(rate.Every(10*time.Second), 5), news: make(chan struct{}, 1), changed: make(chan struct{}, 1),
		threads: map[string]thread{}, texts: map[string]string{}, sent: map[int64]string{},
	}
	client.EventHandler = g.handle
	return g
}

func (*gvoice) Network() string { return "gvoice" }

// Capabilities are the same as in bridge.Known.
func (*gvoice) Capabilities() connector.Capabilities { return bridge.Capabilities("gvoice") }

func (*gvoice) React(context.Context, connector.Reaction) error { return connector.ErrUnsupported }
func (*gvoice) Typing(context.Context, string) error            { return connector.ErrUnsupported }
func (*gvoice) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }
func (*gvoice) AnswerCall(context.Context, string) error        { return connector.ErrUnsupported }
func (*gvoice) EndCall(context.Context, string) error           { return connector.ErrUnsupported }

// checkNumber refuses the numbers that Google Voice does not reach. A number
// without a country is the short number of a company.
func checkNumber(number string) error {
	if strings.HasPrefix(number, "+") && !strings.HasPrefix(number, "+1") {
		return errors.New("Google Voice sends messages only to the numbers of the United States and Canada, which start with +1") //nolint:staticcheck // Google is a name.
	}
	return nil
}

// FindNumber implements connector.Finder.
func (*gvoice) FindNumber(_ context.Context, phone string) (connector.Contact, error) {
	return connector.Contact{Address: phone, Phone: phone}, checkNumber(phone)
}

// conversationOf returns the ID of the conversation with these numbers. Tutti
// knows it before the first message, and it is the same for texts and calls.
func conversationOf(numbers []string) string {
	numbers = slices.Clone(numbers)
	slices.Sort(numbers)
	return strings.Join(slices.Compact(numbers), ",")
}

// OpenDirect creates nothing at Google. The first message creates the thread.
func (*gvoice) OpenDirect(_ context.Context, address string) (string, error) {
	return address, checkNumber(address)
}

// CreateGroup creates nothing at Google. The first message creates the group.
func (*gvoice) CreateGroup(_ context.Context, _ string, addresses []string) (string, error) {
	if len(addresses) > maxGroup {
		return "", fmt.Errorf("a group on Google Voice has %d other people at most", maxGroup)
	}
	for _, a := range addresses {
		if err := checkNumber(a); err != nil {
			return "", err
		}
	}
	return conversationOf(addresses), nil
}

// textThread returns the thread that has the texts of a conversation, or an
// empty string when there is none.
func (g *gvoice) textThread(ctx context.Context, conversation string) (string, error) {
	g.mu.Lock()
	id := g.texts[conversation]
	g.mu.Unlock()
	if id != "" {
		return id, nil
	}
	if !strings.Contains(conversation, ",") {
		id = "t." + conversation
		_, err := g.client.GetThread(ctx, id, 1, "")
		if libgv.IsNotFoundError(err) {
			return "", nil
		}
		return id, err
	}
	// The ID of a group does not tell its members.
	token := ""
	for range longChats / maxChats {
		page, err := g.client.ListThreads(ctx, gvproto.ThreadFolder_TEXT_THREADS, token, "")
		if err != nil {
			return "", err
		}
		for _, t := range page.GetThreads() {
			if conversationOf(numbersOf(t)) == conversation {
				return t.GetID(), nil
			}
		}
		if token = page.GetPaginationToken(); token == "" {
			break
		}
	}
	return "", nil
}

var pictures = map[string]gvproto.ReqSendSMS_Media_Type{
	"image/jpeg": gvproto.ReqSendSMS_Media_JPEG, "image/png": gvproto.ReqSendSMS_Media_PNG, "image/gif": gvproto.ReqSendSMS_Media_GIF,
	"image/bmp": gvproto.ReqSendSMS_Media_BMP, "image/tiff": gvproto.ReqSendSMS_Media_TIFF,
}

func (g *gvoice) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	if len([]rune(m.Body)) > maxText {
		return "", fmt.Errorf("a message on Google Voice has %d characters at most", maxText)
	}
	r := &gvproto.ReqSendSMS{Text: m.Body, TransactionID: &gvproto.ReqSendSMS_WrappedTxnID{ID: libgv.GenerateTransactionID()}}
	if len(m.Files) > 0 {
		f := m.Files[0]
		kind, ok := pictures[f.MediaType]
		switch {
		case len(m.Files) > 1:
			return "", errors.New("a message on Google Voice has one picture at most")
		case !ok:
			return "", fmt.Errorf("Google Voice sends only JPEG, PNG, GIF, BMP, and TIFF pictures, and no %s", f.MediaType) //nolint:staticcheck // Google is a name.
		case len(f.Data) > maxUpload:
			return "", errors.New("a picture on Google Voice has 2 MB at most: send a smaller one")
		}
		r.Media = &gvproto.ReqSendSMS_Media{Type: kind, Data: f.Data}
	}
	var err error
	if r.ThreadID, err = g.textThread(ctx, m.ConversationID); err != nil {
		return "", explain(err)
	}
	if r.ThreadID == "" {
		r.Recipients = strings.Split(m.ConversationID, ",")
	}
	g.mu.Lock()
	g.sent[r.GetTransactionID().GetID()] = m.Ref // The echo can arrive before the answer.
	g.mu.Unlock()
	res, err := g.client.SendMessage(ctx, r)
	var refused *libgv.ResponseError
	switch {
	case errors.As(err, &refused):
		return "", explain(err)
	case err != nil || res.GetThreadItemID() == "":
		return "", errLost
	}
	g.mu.Lock()
	g.texts[m.ConversationID] = res.GetThreadID()
	g.mu.Unlock()
	return res.GetThreadItemID(), nil
}

// MarkRead changes only the website and the apps of the owner. Google Voice
// tells nothing to the other person.
func (g *gvoice) MarkRead(ctx context.Context, conversationID, _ string) error {
	var unread []string
	g.mu.Lock()
	for id, t := range g.threads {
		if t.conversation == conversationID && t.unread {
			unread = append(unread, id)
			t.unread = false
			g.threads[id] = t
		}
	}
	g.mu.Unlock()
	for _, id := range unread {
		_, err := g.client.UpdateThreadAttributes(ctx, &gvproto.ReqUpdateAttributes{
			Attributes: &gvproto.ThreadAttributes{ThreadID: id, Read: true}, OtherAttributes: &gvproto.ThreadAttributes{Read: true}, UnknownInt: 1,
		})
		if err != nil {
			return explain(err)
		}
	}
	return nil
}

// Download gets a file of a message, or the sound of a voicemail.
func (g *gvoice) Download(ctx context.Context, remote string) ([]byte, error) {
	if id, ok := strings.CutPrefix(remote, voicemail); ok {
		data, _, err := g.client.DownloadVoicemail(ctx, id)
		return data, explain(err)
	}
	var file gvproto.Attachment
	if err := json.Unmarshal([]byte(remote), &file); err != nil {
		return nil, err
	}
	data, _, err := g.client.DownloadAttachment(ctx, &file)
	if err != nil && file.DownloadURL != "" { // This address can be too old.
		file.DownloadURL = ""
		data, _, err = g.client.DownloadAttachment(ctx, &file)
	}
	return data, explain(err)
}

// Photo implements connector.Photographer. It is the photo of the address book
// of Google. Its address is the version.
func (g *gvoice) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	if r.Address == "" { // A group has no photo.
		return connector.Photo{}, nil
	}
	found, err := g.client.LookupContact(ctx, r.Address)
	if err != nil {
		return connector.Photo{}, explain(err)
	}
	p := connector.Photo{Version: photoOf(found[r.Address].GetAutocompletion().GetPerson())}
	if p.Version == "" || p.Version == r.Version {
		return p, nil
	}
	p.Data, err = g.picture(ctx, p.Version)
	return p, err
}

func photoOf(p *gvproto.Person) string {
	for _, method := range p.GetContactMethods() {
		photo := method.GetDisplayInfo().GetPhoto()
		u, err := url.Parse(photo.GetURL())
		if err == nil && u.Scheme == "https" && photo.GetType() != gvproto.ContactDisplayInfo_Photo_MONOGRAM {
			return photo.GetURL()
		}
	}
	return ""
}

// picture gets a photo without the cookies, because its address is public.
func (g *gvoice) picture(ctx context.Context, address string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	res, err := g.client.HTTP.Do(r)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("no photo from Google: status %d", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, maxPhoto))
}

// handle gets the events of the library. The library must not wait for the hub.
func (g *gvoice) handle(_ context.Context, e any) {
	signal := g.news
	switch e := e.(type) {
	case *libgv.CookieChanged:
		signal = g.changed
	case *libgv.RealtimeEvent:
		if !tellsNews(e) {
			return
		}
	}
	select {
	case signal <- struct{}{}:
	default:
	}
}

// tellsNews tells if a signal is about a change of the messages. The signal
// does not tell which one.
func tellsNews(e *libgv.RealtimeEvent) bool {
	for _, w := range e.GetDataWrapper() {
		for _, d := range w.GetData() {
			for _, x := range d.GetEvent().GetSub2().GetData() {
				if bytes.HasPrefix(x.GetUnknownBytes(), []byte("[")) {
					return true
				}
			}
		}
	}
	return false
}

// Run implements connector.Connector. The signal that the connection works also
// starts the first read.
func (g *gvoice) Run(ctx context.Context, sink connector.Sink) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	if _, err := g.client.GetAccount(ctx); err != nil {
		return explain(err)
	}
	if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
		return err
	}
	go func() { stop(explain(g.client.RunRealtimeChannel(ctx))) }()
	rotate, read := time.NewTicker(rotateEvery), time.NewTicker(readEvery)
	defer rotate.Stop()
	defer read.Stop()
	for {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-rotate.C:
			_ = g.client.RotateCookies(ctx) // The next request tells if the session ended.
			continue
		case <-g.changed:
			if err := g.keepCookies(); err != nil {
				return err
			}
			continue
		case <-read.C:
		case <-g.news:
		}
		if err := g.read(ctx, sink); err != nil {
			return explain(err)
		}
	}
}

func (g *gvoice) keepCookies() error {
	text, err := json.Marshal(g.client.GetCookies())
	if err != nil {
		return err
	}
	return g.save(text)
}

// read gives the new messages to the hub. The newest chats come first, so it
// stops after a page that has nothing new.
func (g *gvoice) read(ctx context.Context, sink connector.Sink) error {
	if err := g.reads.Wait(ctx); err != nil {
		return err
	}
	token := ""
	for range g.Limit(maxChats, longChats) / maxChats {
		page, err := g.client.ListThreads(ctx, gvproto.ThreadFolder_ALL_THREADS, token, "")
		if err != nil {
			return err
		}
		found := false
		for _, t := range page.GetThreads() {
			has, err := g.readThread(ctx, t, sink)
			if err != nil {
				return err
			}
			found = found || has
		}
		if token = page.GetPaginationToken(); token == "" || !found {
			return nil
		}
		select {
		case <-time.After(pageWait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// readThread tells if the thread has a new message.
func (g *gvoice) readThread(ctx context.Context, t *gvproto.Thread, sink connector.Sink) (bool, error) {
	if len(t.GetMessages()) == 0 {
		return false, nil
	}
	g.mu.Lock()
	old := g.threads[t.GetID()]
	g.mu.Unlock()
	isOld := func(m *gvproto.Message) bool { return !timeOf(m).After(old.last) || g.Before(timeOf(m)) }
	messages := t.GetMessages() // The newest first.
	if t.GetPaginationToken() != "" && !isOld(messages[len(messages)-1]) {
		complete, err := g.client.GetThread(ctx, t.GetID(), pageSize, "")
		if err != nil {
			return false, err
		}
		messages = complete.GetThread().GetMessages()
	}
	fresh := slices.DeleteFunc(slices.Clone(messages), isOld)
	for _, m := range slices.Backward(fresh) {
		if err := connector.Deliver(ctx, sink, g.message(t, m)); err != nil {
			return false, err
		}
	}
	now := thread{conversation: conversationOf(numbersOf(t)), last: timeOf(t.GetMessages()[0]), unread: !t.GetRead()}
	if old.unread && !now.unread {
		if err := connector.Deliver(ctx, sink, connector.MessagesRead{ConversationID: now.conversation, ExternalID: t.GetMessages()[0].GetID(), ByOwner: true, At: time.Now()}); err != nil {
			return false, err
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.threads[t.GetID()] = now
	if t.GetIsText() {
		g.texts[now.conversation] = t.GetID()
	}
	return len(fresh) > 0, nil
}

// Older implements connector.Historian. The time of a message is also the
// place in the thread.
func (g *gvoice) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	id, err := g.textThread(ctx, conversationID)
	if err != nil || id == "" {
		return out, explain(err)
	}
	res, err := g.client.GetThread(ctx, id, pageSize, strconv.FormatInt(before.At.UnixMilli(), 10))
	if err != nil {
		return out, explain(err)
	}
	t := res.GetThread()
	for _, m := range slices.Backward(t.GetMessages()) {
		if m.GetID() != before.ID && !timeOf(m).After(before.At) {
			e := g.message(t, m)
			e.Seen = true
			out.Events = append(out.Events, e)
		}
	}
	if len(out.Events) > 0 && t.GetPaginationToken() != "" {
		oldest := t.GetMessages()[len(t.GetMessages())-1]
		out.Next = &connector.Place{ID: oldest.GetID(), At: timeOf(oldest)}
	}
	return out, nil
}

func timeOf(m *gvproto.Message) time.Time { return time.UnixMilli(m.GetTimestamp()) }

// numbersOf returns the numbers of the other people of a thread.
func numbersOf(t *gvproto.Thread) []string {
	numbers := slices.DeleteFunc(slices.Clone(t.GetPhoneNumbers()), func(n string) bool {
		return n == "" || strings.HasPrefix(n, "Group Message.") // The group is not a person.
	})
	if len(numbers) == 0 {
		return []string{"Unknown"} // A hidden number.
	}
	return numbers
}

func contactOf(t *gvproto.Thread, number string) connector.Contact {
	c := connector.Contact{Address: number, Name: number}
	if strings.HasPrefix(number, "+") {
		c.Phone = number
	}
	for _, x := range t.GetContacts() {
		if x.GetPhoneNumber() == number {
			c.Name = cmp.Or(x.GetName(), number)
		}
	}
	return c
}

func chatOf(t *gvproto.Thread) connector.Conversation {
	numbers := numbersOf(t)
	c := connector.Conversation{ID: conversationOf(numbers)}
	for _, n := range numbers {
		c.Members = append(c.Members, contactOf(t, n))
	}
	if len(numbers) == 1 {
		c.Peer, c.Members = &c.Members[0], nil
		return c
	}
	names := make([]string, len(c.Members))
	for i, m := range c.Members {
		names[i] = m.Name
	}
	c.Title = strings.Join(names, ", ")
	return c
}

func (g *gvoice) message(t *gvproto.Thread, m *gvproto.Message) connector.MessageReceived {
	e := connector.MessageReceived{Conversation: chatOf(t), ExternalID: m.GetID(), At: timeOf(m), Seen: t.GetRead() || m.GetStatus() == gvproto.Message_READ}
	switch m.GetType() {
	case gvproto.Message_SMS_OUT, gvproto.Message_OUTGOING_CALL, gvproto.Message_OUTGOING_CALL_CANCELLED:
		g.mu.Lock()
		e.Ref = g.sent[m.GetTransactionID()]
		g.mu.Unlock()
	default:
		sender := contactOf(t, cmp.Or(m.GetMMS().GetSenderPhoneNumber(), m.GetContact().GetPhoneNumber(), numbersOf(t)[0]))
		e.Sender = &sender
	}
	e.Body, e.Files = content(m)
	return e
}

// voicemail is the start of the Remote of a voicemail.
const voicemail = "voicemail "

func content(m *gvproto.Message) (string, []connector.File) {
	if m.GetText() == "" && m.GetMMS() == nil {
		return call(m)
	}
	lines := []string{m.GetMMS().GetSubject(), cmp.Or(strings.TrimSpace(m.GetMMS().GetText()), m.GetText())}
	var files []connector.File
	for _, a := range m.GetMMS().GetAttachments() {
		if a.GetStatus() == gvproto.Attachment_NOT_SUPPORTED && a.GetMediaType() != gvproto.Attachment_VCARD {
			lines = append(lines, "[A file that Google Voice cannot show]")
			continue
		}
		files = append(files, fileOf(a))
	}
	return strings.Join(slices.DeleteFunc(lines, func(l string) bool { return l == "" }), "\n"), files
}

// call returns the text for a call, and the sound of a voicemail.
func call(m *gvproto.Message) (string, []connector.File) {
	switch m.GetType() {
	case gvproto.Message_VOICEMAIL:
		words := []string{"[Voicemail]"}
		for _, w := range m.GetTranscript().GetTokens() {
			words = append(words, string(w.GetText()))
		}
		return strings.ToValidUTF8(strings.Join(words, " "), ""), []connector.File{{
			Name: "voicemail.mp3", MediaType: "audio/mpeg", Voice: true, Duration: time.Duration(m.GetDurationSeconds()) * time.Second, Remote: voicemail + m.GetID(),
		}}
	case gvproto.Message_MISSED_CALL:
		return "[Missed call]", nil
	case gvproto.Message_OUTGOING_CALL_CANCELLED:
		return "[Call without an answer]", nil
	case gvproto.Message_INCOMING_CALL, gvproto.Message_OUTGOING_CALL, gvproto.Message_RECORDED_CALL:
		return "[Call]", nil
	}
	return "[This message is only in Google Voice]", nil
}

// fileOf returns a file with a name, because Google gives none. It gives each
// video as MP4 and each sound as MP3.
func fileOf(a *gvproto.Attachment) connector.File {
	f := connector.File{Name: "file", MediaType: cmp.Or(a.GetMimeType(), "application/octet-stream")}
	switch a.GetMediaType() {
	case gvproto.Attachment_PHOTO:
		_, kind, _ := strings.Cut(f.MediaType, "/")
		f.Name = "photo." + kind
	case gvproto.Attachment_VIDEO:
		f.Name, f.MediaType = "video.mp4", "video/mp4"
	case gvproto.Attachment_AUDIO:
		f.Name, f.MediaType = "sound.mp3", "audio/mpeg"
	case gvproto.Attachment_VCARD:
		f.Name = "contact.vcf"
	}
	remote, _ := json.Marshal(&gvproto.Attachment{ID: a.GetID(), MediaType: a.GetMediaType(), DownloadURL: a.GetDownloadURL()})
	f.Remote = string(remote)
	return f
}
