package email

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/mail"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message"
	"github.com/emersion/go-message/textproto"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	maxHistory  = 1000
	longHistory = 5000 // When the user wants older mail.
	batchSize   = 50
	maxPart     = 256 << 10
	// The server announces new mail in the inbox at once. Tutti looks at the
	// folder of sent mail at this interval.
	interval = time.Minute
	// A connection without an answer for this time is dead.
	deadAfter = 3 * time.Minute
)

// Connector is one mail account.
type Connector struct {
	connector.Period

	login    Login
	wake     chan struct{}
	interval time.Duration
	renew    time.Duration // The shortest life of a connection with a token.

	mu      sync.Mutex
	threads map[string]thread
	byID    map[string]thread // By the ID of a mail, for an answer to an older mail.
	ready   chan struct{}     // Closed after the first complete read.
	once    sync.Once
	// The read positions. Only Run uses them. They stay between two runs, so
	// a new connection reads the new mail only.
	folders map[string]*folder
}

var (
	_ connector.Connector = (*Connector)(nil)
	_ connector.Historian = (*Connector)(nil)
)

// New creates a connector for a login that Prepare completed.
func New(l Login) *Connector {
	return &Connector{
		login: l, interval: interval, renew: time.Minute, wake: make(chan struct{}, 1), threads: map[string]thread{}, byID: map[string]thread{}, ready: make(chan struct{}), folders: map[string]*folder{},
	}
}

// Network implements connector.Connector.
func (*Connector) Network() string { return "email" }

// Capabilities implements connector.Connector. A mail to many people is a
// group that exists, but a mail server cannot create an empty group.
func (*Connector) Capabilities() connector.Capabilities {
	return connector.Capabilities{History: true, Files: true, Replies: true, Threads: true}
}

// MarkRead implements connector.Connector. Email has no receipts that work.
func (*Connector) MarkRead(context.Context, string, string) error { return connector.ErrUnsupported }

// Typing implements connector.Connector.
func (*Connector) Typing(context.Context, string) error { return connector.ErrUnsupported }

// React implements connector.Connector.
func (*Connector) React(context.Context, connector.Reaction) error { return connector.ErrUnsupported }

// OpenDirect implements connector.Connector.
func (*Connector) OpenDirect(_ context.Context, address string) (string, error) {
	a, err := mail.ParseAddress(address)
	if err != nil {
		return "", fmt.Errorf("%q is not an email address", address)
	}
	return direct + normalize(a.Address), nil
}

// CreateGroup implements connector.Connector.
func (*Connector) CreateGroup(context.Context, string, []string) (string, error) {
	return "", connector.ErrUnsupported
}

// PlaceCall implements connector.Connector.
func (*Connector) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

// AnswerCall implements connector.Connector.
func (*Connector) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

// EndCall implements connector.Connector.
func (*Connector) EndCall(context.Context, string) error { return connector.ErrUnsupported }

func (c *Connector) signal() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *Connector) remember(conversationID string, t thread) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.threads[conversationID]; conversationID != "" && (!ok || !t.at.Before(old.at)) {
		c.threads[conversationID] = t
	}
	if n := len(t.references); n > 0 {
		c.byID[t.references[n-1]] = t
	}
}

// afterQuestion returns the time of a mail. An answer always comes after the
// mail that it answers, also when the clock of the server is late.
func (c *Connector) afterQuestion(e envelope) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n := len(e.references); n > 0 {
		if question := c.byID[e.references[n-1]]; e.at.Before(question.at) {
			return question.at.Add(time.Millisecond)
		}
	}
	return e.at
}

// Send implements connector.Connector.
func (c *Connector) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	_, _, to := envelopeOf(m)
	if len(to) == 0 {
		return "", fmt.Errorf("unknown conversation %q", m.ConversationID)
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	// Before the first read, Tutti does not know which mail to answer.
	select {
	case <-c.ready:
	case <-time.After(15 * time.Second):
	case <-ctx.Done():
		return "", ctx.Err()
	}
	c.mu.Lock()
	last := c.threads[m.ConversationID]
	if m.ReplyTo != "" {
		question, ok := c.byID[m.ReplyTo]
		if !ok { // It is older than the last month.
			question = thread{subject: cmp.Or(m.Subject, last.subject), references: []string{m.ReplyTo}}
		}
		last = question
	} else if m.NewThread {
		last = thread{}
	}
	c.mu.Unlock()
	now := time.Now()
	id, raw, err := compose(c.login, m, last, now)
	if err != nil {
		return "", err
	}
	client, err := c.login.dialSMTP(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = client.Close() }()
	if err := client.SendMail(c.login.Address, to, bytes.NewReader(raw)); err != nil {
		return "", err
	}
	if len(last.references) == 0 {
		last.subject = firstWords(m.Body)
	}
	chain := append(slices.Clone(last.references), id)
	place := m.ConversationID
	if len(m.Receivers) > 0 {
		place = "" // The next mail can have other people, so the hub tells which mail it answers.
	}
	c.remember(place, thread{at: now, subject: last.subject, references: chain[max(0, len(chain)-maxChain):]})
	_ = client.Quit()
	// The mail left. A failure from here must not look like a failed message.
	if err := c.keepCopy(ctx, raw, now); err != nil {
		slog.Warn("the mail left, but its copy is not in the folder of sent mail", "error", err)
	}
	c.signal()
	return id, nil
}

// keepCopy adds a mail to the folder of sent mail. Gmail does that itself.
func (c *Connector) keepCopy(ctx context.Context, raw []byte, at time.Time) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	client, err := c.login.dialIMAP(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	if isGmail(client) {
		return nil
	}
	sent, err := sentFolder(client)
	if err != nil {
		return err
	}
	if sent == "" {
		return errors.New("the account has no folder of sent mail")
	}
	cmd := client.Append(sent, int64(len(raw)), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagSeen}, Time: at})
	if _, err := cmd.Write(raw); err != nil {
		return err
	}
	if err := cmd.Close(); err != nil {
		return err
	}
	_, err = cmd.Wait()
	return err
}

func isGmail(c *imapclient.Client) bool { return c.Caps().Has("X-GM-EXT-1") }

func sentFolder(c *imapclient.Client) (string, error) {
	var options *imap.ListOptions
	if caps := c.Caps(); caps.Has(imap.CapSpecialUse) && caps.Has(imap.CapListExtended) {
		options = &imap.ListOptions{ReturnSpecialUse: true}
	}
	folders, err := c.List("", "*", options).Collect()
	if err != nil {
		return "", err
	}
	byName := ""
	for _, f := range folders {
		if slices.Contains(f.Attrs, imap.MailboxAttrSent) {
			return f.Mailbox, nil
		}
		name := f.Mailbox
		if f.Delim != 0 {
			name = name[strings.LastIndex(name, string(f.Delim))+1:]
		}
		if slices.Contains([]string{"sent", "sent messages", "sent items", "sent mail", "envoyés", "messages envoyés"}, strings.ToLower(name)) {
			byName = f.Mailbox
		}
	}
	return byName, nil
}

// folder is the read position in one folder.
type folder struct {
	name     string
	sent     bool
	validity uint32
	next     imap.UID
	age      time.Duration // The period of the search by date.
}

// errRenew ends a connection before its token does.
var errRenew = errors.New("the connection needs a new token")

// Run implements connector.Connector. The first run of a connector reads the
// last month, because the hub ignores what it has already. A later run
// continues where the one before stopped, or reads again for a longer period.
func (c *Connector) Run(ctx context.Context, sink connector.Sink) error {
	for {
		if err := c.connection(ctx, sink); !errors.Is(err, errRenew) {
			return err
		}
	}
}

// connection reads until a problem. The next one continues with the same folders.
func (c *Connector) connection(ctx context.Context, sink connector.Sink) error {
	known := c.folders
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // Closes the connection.
	watchdog := time.AfterFunc(deadAfter, cancel)
	defer watchdog.Stop()
	client, err := c.login.dialIMAP(ctx, c.signal)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	if err := sink(ctx, connector.Connected{}); err != nil {
		return err
	}
	sent, err := sentFolder(client)
	if err != nil {
		return err
	}
	open := func(name string) *folder {
		if known[name] == nil {
			known[name] = &folder{name: name, sent: name == sent}
		}
		return known[name]
	}
	folders := []*folder{open("INBOX")}
	if sent != "" {
		// The inbox comes last, so that it is open during the wait.
		folders = []*folder{open(sent), folders[0]}
	}
	var end <-chan time.Time
	if c.login.google != nil {
		// Google closes the connection when its token ends.
		_, ends, err := c.login.google.get(ctx)
		if err != nil {
			return err
		}
		timer := time.NewTimer(max(time.Until(ends)-5*time.Minute, c.renew))
		defer timer.Stop()
		end = timer.C
	}
	for {
		for _, f := range folders {
			if err := c.read(ctx, client, f, sink, func() { watchdog.Reset(deadAfter) }); err != nil {
				return fmt.Errorf("read %s: %w", f.name, err)
			}
		}
		c.once.Do(func() { close(c.ready) })
		watchdog.Reset(deadAfter)
		if err := c.wait(ctx, client, end); err != nil {
			return err
		}
	}
}

// wait returns when there is possibly new mail.
func (c *Connector) wait(ctx context.Context, client *imapclient.Client, end <-chan time.Time) error {
	timer := time.NewTimer(c.interval)
	defer timer.Stop()
	var idle *imapclient.IdleCommand
	if client.Caps().Has(imap.CapIdle) {
		// Some servers do not announce the mail that came just before IDLE.
		err := client.Noop().Wait()
		if err != nil {
			return err
		}
		if idle, err = client.Idle(); err != nil {
			return err
		}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-client.Closed():
		return errors.New("the mail server closed the connection")
	case <-end:
		return errRenew
	case <-c.wake:
	case <-timer.C:
	}
	if idle == nil {
		return nil
	}
	if err := idle.Close(); err != nil {
		return err
	}
	return idle.Wait()
}

func (c *Connector) read(ctx context.Context, client *imapclient.Client, f *folder, sink connector.Sink, alive func()) error {
	state, err := client.Select(f.name, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return err
	}
	age := c.Age()
	criteria := &imap.SearchCriteria{Since: time.Now().Add(-age)}
	// The user can want older mail now. The folder then starts again.
	if f.next != 0 && state.UIDValidity == f.validity && age <= f.age {
		if state.UIDNext != 0 && state.UIDNext <= f.next {
			return nil
		}
		// 0 is the last mail. The server always returns that one.
		criteria = &imap.SearchCriteria{UID: []imap.UIDSet{{{Start: f.next, Stop: 0}}}}
	} else {
		// 0 means that the search by date did not end yet.
		f.validity, f.next, f.age = state.UIDValidity, 0, age
	}
	var uids []imap.UID
	if state.NumMessages > 0 {
		found, err := client.UIDSearch(criteria, nil).Wait()
		if err != nil {
			return err
		}
		uids = slices.DeleteFunc(found.AllUIDs(), func(u imap.UID) bool { return u < f.next })
	}
	slices.Sort(uids)
	uids = uids[max(0, len(uids)-c.Limit(maxHistory, longHistory)):]
	for batch := range slices.Chunk(uids, batchSize) {
		alive()
		if err := c.readBatch(ctx, client, f, batch, sink); err != nil {
			return err
		}
		f.next = batch[len(batch)-1] + 1
	}
	// The search by date is done, also when it found nothing. Without this,
	// the next read takes the complete folder, with the mail of all the years.
	// A mail that arrives after the SELECT has this number or a higher one.
	if state.UIDNext > f.next {
		f.next = state.UIDNext
	}
	return nil
}

var headerSection = &imap.FetchItemBodySection{
	Specifier: imap.PartSpecifierHeader, Peek: true,
	HeaderFields: []string{"References", "List-Id", "List-Unsubscribe", "Precedence", "Auto-Submitted"},
}

func (c *Connector) readBatch(ctx context.Context, client *imapclient.Client, f *folder, uids []imap.UID, sink connector.Sink) error {
	mails, err := client.Fetch(imap.UIDSetNum(uids...), &imap.FetchOptions{
		UID: true, Flags: true, Envelope: true, InternalDate: true, BodySection: []*imap.FetchItemBodySection{headerSection},
		BodyStructure: &imap.FetchItemBodyStructure{Extended: true},
	}).Collect()
	if err != nil {
		return err
	}
	slices.SortFunc(mails, func(a, b *imapclient.FetchMessageBuffer) int { return int(a.UID) - int(b.UID) })
	for _, m := range mails {
		if m.Envelope == nil {
			continue // Another program deleted the mail.
		}
		e := readEnvelope(m, f)
		conv, ok := e.conversation(c.login.Address)
		if !ok {
			continue
		}
		e.at = c.afterQuestion(e)
		p := partsOf(m.BodyStructure)
		text, err := readBody(client, m, e, p)
		if err != nil {
			return err
		}
		event := connector.MessageReceived{
			Conversation: conv, ExternalID: e.id, Body: text, At: e.at, InChat: true, Seen: slices.Contains(m.Flags, imap.FlagSeen),
			Subject: e.subject,
		}
		if conv.Peer == nil {
			event.Receivers = e.receivers(c.login.Address)
		}
		if n := len(e.references); n > 0 {
			event.ReplyTo = e.references[n-1]
		}
		for _, x := range p.files {
			if x.Remote, err = (remote{f.name, f.validity, m.UID, x.path, x.encoding}).String(); err != nil {
				return err
			}
			event.Files = append(event.Files, x.File)
		}
		if e.fromMe {
			event.Ref = refOf(e.id)
		} else {
			event.Sender = &e.from
		}
		c.remember(conv.ID, e.thread())
		if err := connector.Deliver(ctx, sink, event); err != nil {
			return err
		}
	}
	return nil
}

func readEnvelope(m *imapclient.FetchMessageBuffer, f *folder) envelope {
	raw := m.Envelope
	e := envelope{
		id: clean(raw.MessageID), subject: clean(raw.Subject), at: m.InternalDate, fromMe: f.sent,
		others: contacts(raw.To, raw.Cc), copies: len(contacts(raw.Cc)),
	}
	if e.id == "" {
		e.id = fallbackID(f.name, f.validity, m.UID)
	}
	if e.at.IsZero() {
		e.at = raw.Date
	}
	if from := contacts(raw.From); len(from) > 0 {
		e.from = from[0]
	}
	if h, err := textproto.ReadHeader(newReader(m.FindBodySection(headerSection))); err == nil {
		e.headers = message.Header{Header: h}
	}
	e.references = messageIDs(e.headers.Get("References"))
	if len(e.references) == 0 {
		e.references = slices.Clone(raw.InReplyTo)
	}
	e.isReply = len(e.references) > 0
	return e
}

// remote is the place of a file on the server.
type remote struct {
	Folder   string
	Validity uint32
	UID      imap.UID
	Path     []int
	Encoding string
}

func (r remote) String() (string, error) {
	text, err := json.Marshal(r)
	return string(text), err
}

// Download implements connector.Connector.
func (c *Connector) Download(ctx context.Context, place string) ([]byte, error) {
	var r remote
	if err := json.Unmarshal([]byte(place), &r); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // Closes the connection.
	client, err := c.login.dialIMAP(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = client.Close() }()
	state, err := client.Select(r.Folder, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err != nil {
		return nil, err
	}
	gone := errors.New("the mail is not on the server anymore")
	if state.UIDValidity != r.Validity {
		return nil, gone
	}
	section := &imap.FetchItemBodySection{Part: r.Path, Peek: true}
	got, err := client.Fetch(imap.UIDSetNum(r.UID), &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
	if err != nil {
		return nil, err
	}
	if len(got) == 0 || len(got[0].BodySection) == 0 {
		return nil, gone
	}
	var h message.Header
	h.SetContentType("application/octet-stream", nil)
	h.Set("Content-Transfer-Encoding", r.Encoding)
	e, err := message.New(h, bytes.NewReader(got[0].BodySection[0].Bytes))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(e.Body)
}

func readBody(client *imapclient.Client, m *imapclient.FetchMessageBuffer, e envelope, p parts) (string, error) {
	fetch := func(part *imap.BodyStructureSinglePart, path []int) (string, error) {
		if part == nil {
			return "", nil
		}
		section := &imap.FetchItemBodySection{Part: path, Peek: true, Partial: &imap.SectionPartial{Size: maxPart}}
		got, err := client.Fetch(imap.UIDSetNum(m.UID), &imap.FetchOptions{UID: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
		if err != nil || len(got) == 0 || len(got[0].BodySection) == 0 {
			return "", err
		}
		return decode(part, got[0].BodySection[0].Bytes), nil
	}
	plain, err := fetch(p.text, p.textPath)
	if err != nil {
		return "", err
	}
	htmlText := ""
	if strings.TrimSpace(plain) == "" {
		if htmlText, err = fetch(p.html, p.htmlPath); err != nil {
			return "", err
		}
	}
	return body(e, plain, htmlText, len(p.files) > 0), nil
}
