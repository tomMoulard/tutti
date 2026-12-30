package zulip

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/webpage"
)

const (
	// At each start, Tutti reads the last messages again. The hub ignores what
	// it has already. The second number is for a longer period.
	directHistory, longDirect = 500, 3000
	streamHistory, longStream = 400, 2000
	olderPage                 = 100
	maxMembers                = 50 // A large stream has thousands of people.
	maxPhoto                  = 2 << 20
	maxPlaces                 = 50000
	// noTopic starts a message outside of the topics, on all the versions.
	noTopic = "(no topic)"
)

type user struct {
	ID        int64  `json:"user_id"`
	Name      string `json:"full_name"`
	Email     string `json:"delivery_email"`
	AvatarURL string `json:"avatar_url"`
}

type message struct {
	ID         int64  `json:"id"`
	Sender     int64  `json:"sender_id"`
	SenderName string `json:"sender_full_name"`
	Type       string `json:"type"`
	StreamID   int64  `json:"stream_id"`
	// Recipient is the name of the stream, or the list of the people.
	Recipient json.RawMessage `json:"display_recipient"`
	Topic     string          `json:"subject"`
	Content   string          `json:"content"`
	Timestamp int64           `json:"timestamp"`
	Flags     []string        `json:"flags"`
	Reactions []reaction      `json:"reactions"`
}

type reaction struct {
	Name string `json:"emoji_name"`
	Code string `json:"emoji_code"`
	Type string `json:"reaction_type"`
	User int64  `json:"user_id"`
}

type event struct {
	ID        int64    `json:"id"`
	Type      string   `json:"type"`
	Op        string   `json:"op"`
	Flag      string   `json:"flag"`
	Flags     []string `json:"flags"`
	Local     string   `json:"local_message_id"`
	MessageID int64    `json:"message_id"`
	IDs       []int64  `json:"message_ids"`
	Messages  []int64  `json:"messages"`
	// Content is nil when only the topic changed.
	Content   *string `json:"content"`
	Rendering bool    `json:"rendering_only"`
	Edited    int64   `json:"edit_timestamp"`
	Topic     *string `json:"topic"`
	Subject   *string `json:"subject"`
	OldTopic  string  `json:"orig_subject"`
	Stream    int64   `json:"stream_id"`
	NewStream int64   `json:"new_stream_id"`
	Kind      string  `json:"message_type"`
	Sender    struct {
		ID int64 `json:"user_id"`
	} `json:"sender"`
	Recipients []struct {
		ID int64 `json:"user_id"`
	} `json:"recipients"`
	reaction
	Message json.RawMessage `json:"message"`
}

// place is where a message is.
type place struct{ conversation, topic string }

// Connector is one Zulip account.
type Connector struct {
	connector.Period
	client

	photos *webpage.Reader

	mu    sync.Mutex
	self  int64
	users map[int64]user
	// members holds the people of each stream.
	members map[int64][]connector.Contact
	// places tells the conversation of a message, because the events of Zulip
	// do not. last is the last message of each topic.
	places map[int64]place
	last   map[place]int64
	queue  string
	// names and codes are the emojis of the server.
	names, codes map[string]string
	maxLength    int
	edit, remove time.Duration
}

var (
	_ connector.Connector    = (*Connector)(nil)
	_ connector.Historian    = (*Connector)(nil)
	_ connector.Editor       = (*Connector)(nil)
	_ connector.Photographer = (*Connector)(nil)
	_ connector.Watcher      = (*Connector)(nil)
)

func (d Driver) open(l Login) *Connector {
	return &Connector{
		client: newClient(l, d.Dial), photos: webpage.New(false),
		users: map[int64]user{}, members: map[int64][]connector.Contact{}, places: map[int64]place{}, last: map[place]int64{},
		names: map[string]string{}, codes: map[string]string{}, maxLength: 10000, edit: 10 * time.Minute, remove: 10 * time.Minute,
	}
}

// Network implements connector.Connector.
func (*Connector) Network() string { return "zulip" }

// Capabilities implements connector.Connector. The administrator of the server
// sets the time to edit and to delete. Zulip tells who read a message only on
// demand, so Tutti does not show it, but MarkRead works.
func (c *Connector) Capabilities() connector.Capabilities {
	c.mu.Lock()
	defer c.mu.Unlock()
	return connector.Capabilities{
		Photos: true, History: true, Groups: true, Files: true, Reactions: true, Replies: true, Threads: true, Receipts: true,
		Typing: true, Mentions: true, Everyone: true, EditFor: c.edit, DeleteFor: c.remove, Presence: true,
	}
}

// PlaceCall implements connector.Connector.
func (*Connector) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

// AnswerCall implements connector.Connector.
func (*Connector) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

// EndCall implements connector.Connector.
func (*Connector) EndCall(context.Context, string) error { return connector.ErrUnsupported }

// address identifies a person. Two servers can use the same number, so the
// server is a part of it.
func (c *Connector) address(id int64) string { return fmt.Sprintf("%d@%s", id, c.host) }

func (c *Connector) idAt(address string) (int64, error) {
	text, ok := strings.CutSuffix(address, "@"+c.host)
	id, err := strconv.ParseInt(text, 10, 64)
	if !ok || err != nil || id <= 0 {
		return 0, fmt.Errorf("%q is not a person of this Zulip server", address)
	}
	return id, nil
}

// Presence implements connector.Watcher.
func (c *Connector) Presence(ctx context.Context, address string) (connector.Presence, error) {
	var none connector.Presence
	id, err := c.idAt(address)
	if err != nil {
		return none, err
	}
	var out struct {
		Presence struct {
			Aggregated struct {
				Status    string  `json:"status"`
				Timestamp float64 `json:"timestamp"`
			} `json:"aggregated"`
		} `json:"presence"`
	}
	err = c.read(ctx, fmt.Sprintf("users/%d/presence", id), nil, &out)
	var no *refused
	if errors.As(err, &no) && no.status == http.StatusBadRequest {
		return none, nil // A program, or a person who was never online.
	}
	last := out.Presence.Aggregated
	if err != nil || last.Timestamp == 0 {
		return none, err
	}
	// "idle" is a person who has Zulip open, but does not use it now.
	return connector.Presence{Known: true, Online: last.Status == "active", LastSeen: time.Unix(int64(last.Timestamp), 0)}, nil
}

func (c *Connector) me() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.self
}

func (c *Connector) nameOf(id int64) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cmp.Or(c.users[id].Name, strconv.FormatInt(id, 10))
}

// idOf finds a person by the name. Two people can have the same name, and
// Zulip then adds the ID to the mention.
func (c *Connector) idOf(name string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, u := range c.users {
		if u.Name == name {
			return id
		}
	}
	return 0
}

// contact describes a person. name is for a person that the list does not have,
// for example of a different company.
func (c *Connector) contact(id int64, name string) connector.Contact {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := c.users[id]
	return connector.Contact{Address: c.address(id), Name: cmp.Or(u.Name, name, strconv.FormatInt(id, 10)), Email: u.Email}
}

// directID is the ID of a conversation. people excludes the owner, except in
// the conversation of the owner with nobody else.
func directID(people []int64) string {
	slices.Sort(people)
	parts := make([]string, 0, len(people))
	for _, id := range slices.Compact(people) {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	return "dm:" + strings.Join(parts, ",")
}

// target reads the ID of a conversation. stream is 0 for people.
func target(conversation string) (stream int64, people []int64, err error) {
	kind, rest, _ := strings.Cut(conversation, ":")
	for part := range strings.SplitSeq(rest, ",") {
		id, e := strconv.ParseInt(part, 10, 64)
		if e != nil || id <= 0 || (kind != "dm" && kind != "stream") {
			return 0, nil, errors.New("this is not a conversation of Zulip")
		}
		people = append(people, id)
	}
	if kind == "stream" {
		return people[0], nil, nil
	}
	return 0, people, nil
}

func jsonOf(v any) string {
	text, _ := json.Marshal(v) // The values are numbers and texts.
	return string(text)
}

type filter struct {
	Operator string `json:"operator"`
	Operand  any    `json:"operand"`
}

// narrow selects the messages of a conversation. The names are the old ones,
// which each version accepts.
func narrow(conversation string) ([]filter, error) {
	stream, people, err := target(conversation)
	if stream != 0 {
		return []filter{{"stream", stream}}, err
	}
	return []filter{{"pm-with", people}}, err
}

// OpenDirect implements connector.Connector.
func (c *Connector) OpenDirect(ctx context.Context, address string) (string, error) {
	return c.CreateGroup(ctx, "", []string{address})
}

// CreateGroup implements connector.Connector. A group of Zulip has no title, and
// it exists after its first message.
func (c *Connector) CreateGroup(_ context.Context, _ string, addresses []string) (string, error) {
	people := make([]int64, len(addresses))
	for i, a := range addresses {
		var err error
		if people[i], err = c.idAt(a); err != nil {
			return "", err
		}
	}
	return directID(people), nil
}

// one loads one message, with the text as its author wrote it.
func (c *Connector) one(ctx context.Context, id string) (message, error) {
	var out struct{ Message message }
	err := c.read(ctx, "messages/"+url.PathEscape(id), url.Values{"apply_markdown": {"false"}, "allow_empty_topic_name": {"true"}}, &out)
	return out.Message, err
}

func outside(topic string) bool { return topic == "" || topic == noTopic }

// Send implements connector.Connector. An answer in a stream goes to the topic
// of the question. A new message goes outside of the topics.
func (c *Connector) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	stream, people, err := target(m.ConversationID)
	if err != nil {
		return "", err
	}
	text, topic := content{body: c.writeText(m.Body, m.Mentions)}, noTopic
	if m.ReplyTo != "" {
		question, err := c.one(ctx, m.ReplyTo)
		if err != nil {
			return "", fmt.Errorf("find the message to answer: %w", err)
		}
		if id, _, _ := conversationOf(question, c.me()); id != m.ConversationID {
			return "", errors.New("the message to answer is not in this conversation now")
		}
		if !outside(question.Topic) {
			topic = question.Topic
		}
		if stream == 0 || topic == noTopic {
			text.quote = quoteOf(question, c.link(m.ConversationID, question))
		}
	}
	for _, f := range m.Files {
		path, err := c.upload(ctx, f)
		if err != nil {
			return "", fmt.Errorf("send the file %s: %w", f.Name, err)
		}
		text.links = append(text.links, "["+inName.Replace(f.Name)+"]("+path+")")
	}
	values := url.Values{"content": {text.String()}}
	c.mu.Lock()
	limit, queue := c.maxLength, c.queue
	c.mu.Unlock()
	if len([]rune(text.String())) > limit {
		return "", fmt.Errorf("a Zulip message has %d characters at most", limit) // Zulip cuts it without an error.
	}
	if queue != "" {
		values.Set("queue_id", queue)
		values.Set("local_id", m.Ref)
	}
	if stream != 0 {
		values.Set("type", "stream")
		values.Set("to", strconv.FormatInt(stream, 10))
		values.Set("topic", topic)
	} else {
		values.Set("type", "private")
		values.Set("to", jsonOf(people))
	}
	var sent struct{ ID int64 }
	if err := c.change(ctx, "POST", "messages", values, &sent); err != nil {
		return "", err
	}
	return strconv.FormatInt(sent.ID, 10), nil
}

// link is the address of a message in the app of Zulip.
func (c *Connector) link(conversation string, m message) string {
	where := "dm/" + strings.TrimPrefix(conversation, "dm:") + "-dm"
	if m.StreamID != 0 {
		where = fmt.Sprintf("channel/%d/topic/", m.StreamID)
	}
	return fmt.Sprintf("%s/#narrow/%s/near/%d", c.login.Server, where, m.ID)
}

// React implements connector.Connector.
func (c *Connector) React(ctx context.Context, r connector.Reaction) error {
	method, same := "POST", "REACTION_ALREADY_EXISTS"
	if r.Remove {
		method, same = "DELETE", "REACTION_DOES_NOT_EXIST"
	}
	err := c.change(ctx, method, "messages/"+url.PathEscape(r.ExternalID)+"/reactions", url.Values{"emoji_name": {c.emojiName(r.Emoji)}}, nil)
	if hasCode(err, same) {
		return nil
	}
	return err
}

// Edit implements connector.Editor. The quote and the files stay.
func (c *Connector) Edit(ctx context.Context, e connector.Edit) error {
	if c.Capabilities().EditFor == 0 {
		return connector.ErrUnsupported
	}
	old, err := c.one(ctx, e.ExternalID)
	if err != nil {
		return err
	}
	text := split(old.Content)
	text.body = c.writeText(e.Body, e.Mentions)
	if text.quote != "" && old.StreamID != 0 && !outside(old.Topic) {
		// The user sees this quote in the text, see textOf, so it is in the new
		// text too, or the user removed it.
		shown := c.writeText(c.readText(strings.TrimSpace(text.quote)))
		rest, ok := strings.CutPrefix(text.body, shown)
		if text.body = strings.TrimSpace(rest); !ok {
			text.quote = ""
		}
	}
	return c.change(ctx, "PATCH", "messages/"+url.PathEscape(e.ExternalID), url.Values{"content": {text.String()}}, nil)
}

// Delete implements connector.Editor.
func (c *Connector) Delete(ctx context.Context, _, externalID string) error {
	if c.Capabilities().DeleteFor == 0 {
		return connector.ErrUnsupported
	}
	err := c.change(ctx, "DELETE", "messages/"+url.PathEscape(externalID), nil, nil)
	var r *refused
	if errors.As(err, &r) && strings.HasPrefix(r.text, "Invalid message") {
		return nil // The message is not there now.
	}
	return err
}

// MarkRead implements connector.Connector. In a stream, the user read the topic
// of the message, and not the other topics.
func (c *Connector) MarkRead(ctx context.Context, conversationID, externalID string) error {
	where, err := narrow(conversationID)
	if err != nil {
		return err
	}
	if strings.HasPrefix(conversationID, "stream:") {
		id, err := strconv.ParseInt(externalID, 10, 64)
		if err != nil {
			return errors.New("this is not a message of Zulip")
		}
		at, ok, err := c.placeOf(ctx, id)
		if err != nil || !ok || at.conversation != conversationID {
			return err // The message is not there now.
		}
		where = append(where, filter{"topic", at.topic})
	}
	return c.change(ctx, "POST", "messages/flags/narrow", url.Values{
		"anchor": {externalID}, "num_before": {"1000"}, "num_after": {"0"}, "narrow": {jsonOf(where)}, "op": {"add"}, "flag": {"read"},
	}, nil)
}

// Typing implements connector.Connector. In a stream, Zulip needs the topic,
// which Tutti does not know here.
func (c *Connector) Typing(ctx context.Context, conversationID string) error {
	stream, people, err := target(conversationID)
	if err != nil || stream != 0 {
		return err
	}
	return c.change(ctx, "POST", "typing", url.Values{"op": {"start"}, "to": {jsonOf(people)}}, nil)
}

// Download implements connector.Connector. Zulip gives an address that works
// for one minute, without the key.
func (c *Connector) Download(ctx context.Context, remote string) ([]byte, error) {
	name, ok := strings.CutPrefix(remote, uploads)
	if !ok || strings.Contains(name, "..") || strings.ContainsAny(name, "?#") {
		return nil, errors.New("the file is not at Zulip")
	}
	var out struct{ URL string }
	if err := c.read(ctx, "user_uploads/"+name, nil, &out); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(out.URL, uploads) {
		return nil, errors.New("the file is not at Zulip")
	}
	return c.get(ctx, out.URL, maxAnswer)
}

// Photo implements connector.Photographer. A group has no photo. Zulip takes
// the photo of a person without one from a different company, so Tutti ignores
// it.
func (c *Connector) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	id, err := c.idAt(r.Address)
	if err != nil {
		return connector.Photo{}, nil //nolint:nilerr // Such a person has no photo.
	}
	c.mu.Lock()
	address := c.users[id].AvatarURL
	c.mu.Unlock()
	address = strings.TrimPrefix(address, c.login.Server)
	u, err := url.Parse(address)
	if err != nil || address == "" || strings.HasSuffix(u.Hostname(), "gravatar.com") {
		return connector.Photo{}, nil //nolint:nilerr // The person has no photo then.
	}
	p := connector.Photo{Version: address}
	if address == r.Version {
		return p, nil
	}
	if strings.HasPrefix(address, "/") && !strings.HasPrefix(address, "//") {
		p.Data, err = c.get(ctx, address, maxPhoto)
	} else {
		p.Data, err = c.photos.File(ctx, address, maxPhoto)
	}
	var gone *refused
	if errors.As(err, &gone) {
		return connector.Photo{}, nil
	}
	return p, err
}
