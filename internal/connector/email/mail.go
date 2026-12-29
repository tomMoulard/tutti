package email

import (
	"bufio"
	"bytes"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset" // Reads old character sets.
	"github.com/emersion/go-message/mail"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	direct = "direct:"
	group  = "group:"
	// A mail to more people than this is an announcement, not a chat.
	maxPeople = 25
	maxChain  = 20
	refPrefix = "tutti."
)

func normalize(address string) string { return strings.ToLower(strings.TrimSpace(address)) }

// base removes the part after "+", because name+shop@ and name@ are one mailbox.
func base(address string) string {
	local, domain, _ := strings.Cut(address, "@")
	local, _, _ = strings.Cut(local, "+")
	return local + "@" + domain
}

// envelope is a mail without its text.
type envelope struct {
	id         string
	subject    string
	at         time.Time
	isReply    bool
	references []string
	from       connector.Contact
	others     []connector.Contact // The receivers.
	copies     int                 // How many receivers at the end only get a copy.
	headers    message.Header
	fromMe     bool // True for a mail in the folder of sent mail.
}

func contacts(lists ...[]imap.Address) []connector.Contact {
	var out []connector.Contact
	for _, list := range lists {
		for _, a := range list {
			if a.Mailbox == "" || a.Host == "" { // The marks of an address group.
				continue
			}
			address := normalize(clean(a.Addr()))
			out = append(out, connector.Contact{Address: address, Name: clean(a.Name), Email: address})
		}
	}
	return out
}

var (
	messageID = regexp.MustCompile(`<([^<>\s]+)>`)
	robot     = regexp.MustCompile(`^(no|do-?not|ne-?pas)[-_.]?(reply|repondre)`)
)

func messageIDs(s string) []string {
	var out []string
	for _, m := range messageID.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}

// isAutomatic tells if a program sent the mail to many people. A failure
// report is not automatic in this sense, because the user must see it.
func isAutomatic(e envelope) bool {
	local, _, _ := strings.Cut(e.from.Address, "@")
	if local == "mailer-daemon" || local == "postmaster" {
		return false
	}
	if robot.MatchString(local) || e.headers.Has("List-Id") || e.headers.Has("List-Unsubscribe") {
		return true
	}
	auto := strings.ToLower(e.headers.Get("Auto-Submitted"))
	return (auto != "" && auto != "no") || slices.Contains([]string{"bulk", "list", "junk"}, strings.ToLower(e.headers.Get("Precedence")))
}

// conversation tells which chat a mail belongs to. ok is false for a mail that
// is not a chat message.
func (e envelope) conversation(owner string) (conv connector.Conversation, ok bool) {
	isOwner := func(c connector.Contact) bool { return base(c.Address) == base(owner) }
	people := slices.Clone(e.others)
	toMe := slices.ContainsFunc(people, isOwner)
	people = slices.DeleteFunc(people, isOwner)
	if !e.fromMe {
		if e.from.Address == "" || isOwner(e.from) || isAutomatic(e) {
			// A mail in the inbox can lie about its sender. The folder of sent
			// mail has the real mail of the owner.
			return conv, false
		}
		if !toMe && len(people) <= 1 {
			people = nil // A hidden copy, or another address of the owner.
		}
		people = append(people, e.from)
	}
	slices.SortStableFunc(people, func(a, b connector.Contact) int { return strings.Compare(a.Address, b.Address) })
	people = slices.CompactFunc(people, func(a, b connector.Contact) bool { return a.Address == b.Address })
	switch {
	case len(people) == 0 || len(people) > maxPeople:
		return conv, false
	case len(people) == 1:
		return connector.Conversation{ID: direct + people[0].Address, Peer: &people[0]}, true
	}
	addresses := make([]string, len(people))
	for i, p := range people {
		addresses[i] = p.Address
	}
	title := baseSubject(e.subject)
	if title == "" {
		title = "Email group"
	}
	return connector.Conversation{ID: group + strings.Join(addresses, ","), Title: title, Members: people}, true
}

// receivers returns who got a mail, each person one time. The owner has no
// contact.
func (e envelope) receivers(owner string) []connector.Receiver {
	var out []connector.Receiver
	seen := map[string]bool{}
	for i, p := range e.others {
		r := connector.Receiver{Contact: &p, Copy: i >= len(e.others)-e.copies}
		if base(p.Address) == base(owner) {
			p.Address, r.Contact = "", nil
		}
		if !seen[p.Address] {
			seen[p.Address] = true
			out = append(out, r)
		}
	}
	return out
}

// envelopeOf returns the receivers of a new mail.
func envelopeOf(m connector.Outgoing) (to, copies []*mail.Address, all []string) {
	for _, r := range m.Receivers {
		a := &mail.Address{Name: r.Contact.Name, Address: r.Contact.Address}
		if a.Name == a.Address {
			a.Name = ""
		}
		all = append(all, a.Address)
		if r.Copy {
			copies = append(copies, a)
		} else {
			to = append(to, a)
		}
	}
	if len(all) == 0 {
		all = receivers(m.ConversationID)
		for _, a := range all {
			to = append(to, &mail.Address{Address: a})
		}
	}
	return to, copies, all
}

// receivers returns the addresses of a conversation.
func receivers(conversationID string) []string {
	if a, ok := strings.CutPrefix(conversationID, direct); ok {
		return []string{a}
	}
	if list, ok := strings.CutPrefix(conversationID, group); ok {
		return strings.Split(list, ",")
	}
	return nil
}

var replyMark = regexp.MustCompile(`(?i)^\s*((re|fw|fwd|tr|aw|sv|rif)\s*(\[\d+\])?\s*:\s*)+`)

func baseSubject(s string) string { return strings.TrimSpace(replyMark.ReplaceAllString(s, "")) }

// thread is the last mail of a conversation. A new mail answers it, so that
// the mail program of the other person shows one discussion.
type thread struct {
	at         time.Time
	subject    string
	references []string // The last one is the mail to answer.
}

func (e envelope) thread() thread {
	chain := append(slices.Clone(e.references), e.id)
	return thread{at: e.at, subject: baseSubject(e.subject), references: chain[max(0, len(chain)-maxChain):]}
}

// parts selects the text of a mail and the names of its files.
type parts struct {
	text, html         *imap.BodyStructureSinglePart
	textPath, htmlPath []int
	files              []filePart
}

type filePart struct {
	connector.File
	path     []int
	encoding string
}

func partsOf(structure imap.BodyStructure) parts {
	var p parts
	if structure == nil {
		return p
	}
	structure.Walk(func(path []int, part imap.BodyStructure) bool {
		single, ok := part.(*imap.BodyStructureSinglePart)
		if !ok {
			return true
		}
		attached := single.Disposition() != nil && strings.EqualFold(single.Disposition().Value, "attachment")
		media := strings.ToLower(single.MediaType())
		switch {
		case !attached && media == "text/plain" && p.text == nil:
			p.text, p.textPath = single, slices.Clone(path)
		case !attached && media == "text/html" && p.html == nil:
			p.html, p.htmlPath = single, slices.Clone(path)
		case attached || (single.Filename() != "" && (!strings.HasPrefix(media, "image/") || single.ID == "")):
			// An image with an ID is a part of the text, for example a logo.
			f := filePart{path: slices.Clone(path), encoding: single.Encoding}
			f.MediaType, f.Size = media, fileSize(single)
			if f.Name = clean(single.Filename()); f.Name == "" {
				f.Name = "no name"
			}
			p.files = append(p.files, f)
		}
		return false
	})
	return p
}

// fileSize estimates the size of a file. Base64 makes it larger by a third.
func fileSize(p *imap.BodyStructureSinglePart) int64 {
	if strings.EqualFold(p.Encoding, "base64") {
		return int64(p.Size) * 3 / 4
	}
	return int64(p.Size)
}

// decode reads one part of a mail as UTF-8 text.
func decode(part *imap.BodyStructureSinglePart, raw []byte) string {
	var h message.Header
	h.SetContentType(strings.ToLower(part.MediaType()), part.Params)
	h.Set("Content-Transfer-Encoding", part.Encoding)
	e, err := message.New(h, bytes.NewReader(raw))
	if e == nil || (err != nil && !message.IsUnknownCharset(err)) {
		return string(raw)
	}
	text, _ := io.ReadAll(e.Body) // A cut mail gives an error after the text.
	return string(text)
}

// body builds the text of the chat message.
func body(e envelope, plain, htmlText string, hasFiles bool) string {
	text := clean(plain)
	if text == "" {
		text = clean(textOf(htmlText))
	}
	if e.isReply {
		text = withoutQuote(text)
	} else if subject := clean(e.subject); subject != "" {
		text = strings.TrimSpace(subject + "\n\n" + text)
	}
	if text = strings.TrimSpace(text); text == "" && !hasFiles {
		return "[Empty mail]"
	}
	return text
}

// compose writes a mail. The ID comes from the ref, so Tutti knows its own
// mail again in the folder of sent mail.
func compose(l Login, m connector.Outgoing, last thread, now time.Time) (id string, raw []byte, err error) {
	id = refPrefix + m.Ref + "@" + l.Address[strings.LastIndex(l.Address, "@")+1:]
	var h mail.Header
	h.SetDate(now)
	h.SetMessageID(id)
	h.SetAddressList("From", []*mail.Address{{Name: l.Name, Address: l.Address}})
	to, copies, _ := envelopeOf(m)
	h.SetAddressList("To", to)
	h.SetAddressList("Cc", copies)
	subject := firstWords(m.Body)
	if subject == "" && len(m.Files) > 0 {
		subject = m.Files[0].Name
	}
	if n := len(last.references); n > 0 {
		h.SetMsgIDList("In-Reply-To", last.references[n-1:])
		h.SetMsgIDList("References", last.references)
		h.SetSubject(strings.TrimSpace("Re: " + last.subject))
	} else {
		h.SetSubject(subject)
	}
	if len(m.Files) > 0 {
		raw, err = composeFiles(h, m)
		return id, raw, err
	}
	h.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
	h.Set("Content-Transfer-Encoding", "quoted-printable")
	var b bytes.Buffer
	w, err := mail.CreateSingleInlineWriter(&b, h)
	if err != nil {
		return "", nil, err
	}
	if _, err := io.WriteString(w, strings.ReplaceAll(m.Body, "\n", "\r\n")); err != nil {
		return "", nil, err
	}
	// The end of the text is in the buffer only after Close.
	if err := w.Close(); err != nil {
		return "", nil, err
	}
	return id, b.Bytes(), nil
}

// composeFiles writes a mail with a text and files.
func composeFiles(h mail.Header, m connector.Outgoing) ([]byte, error) {
	var b bytes.Buffer
	w, err := mail.CreateWriter(&b, h)
	if err != nil {
		return nil, err
	}
	if m.Body != "" {
		var text mail.InlineHeader
		text.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
		text.Set("Content-Transfer-Encoding", "quoted-printable")
		part, err := w.CreateSingleInline(text)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(part, strings.ReplaceAll(m.Body, "\n", "\r\n")); err != nil {
			return nil, err
		}
		if err := part.Close(); err != nil {
			return nil, err
		}
	}
	for _, f := range m.Files {
		var file mail.AttachmentHeader
		file.SetContentType(f.MediaType, nil)
		file.SetFilename(f.Name)
		file.Set("Content-Transfer-Encoding", "base64")
		part, err := w.CreateAttachment(file)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write(f.Data); err != nil {
			return nil, err
		}
		if err := part.Close(); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// firstWords is the subject of a new discussion.
func firstWords(s string) string {
	const limit = 60
	line := strings.Join(strings.Fields(strings.SplitN(strings.TrimSpace(s), "\n", 2)[0]), " ")
	r := []rune(line)
	if len(r) <= limit {
		return line
	}
	cut := string(r[:limit])
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	}
	return cut + "..."
}

// refOf returns the ref of a mail that Tutti sent.
func refOf(id string) string {
	rest, ok := strings.CutPrefix(id, refPrefix)
	i := strings.LastIndex(rest, "@")
	if !ok || i < 0 {
		return ""
	}
	return rest[:i]
}

func fallbackID(folder string, validity uint32, uid imap.UID) string {
	return "uid:" + folder + ":" + strconv.FormatUint(uint64(validity), 10) + ":" + strconv.FormatUint(uint64(uid), 10)
}

func newReader(b []byte) *bufio.Reader { return bufio.NewReader(bytes.NewReader(b)) }
