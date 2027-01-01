package teams

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	maxHistory = 40 // Chats that Tutti reads at the start.
	longChats  = 50 // The same, when the user wants older messages.
	// An edit or a reaction does not move a chat to the top of the list, so
	// Tutti also reads one of the last chats at each look.
	lively = 10
)

// poll is the time between two looks. Microsoft gives news only to a server
// with a public address.
var poll = 5 * time.Second

type person struct {
	ID        string `json:"id"`
	Name      string `json:"displayName"`
	Principal string `json:"userPrincipalName,omitempty"`
	Kind      string `json:"userIdentityType,omitempty"`
}

type member struct {
	ID    string `json:"id"` // Of the person in this chat.
	User  string `json:"userId"`
	Name  string `json:"displayName"`
	Email string `json:"email"`
}

type chatInfo struct {
	ID     string `json:"id"`
	Kind   string `json:"chatType"`
	Topic  string `json:"topic"`
	Tenant string `json:"tenantId"`
	Last   *struct {
		At time.Time `json:"createdDateTime"`
	} `json:"lastMessagePreview"`
	View struct {
		Read time.Time `json:"lastMessageReadDateTime"`
	} `json:"viewpoint"`
}

type identity struct {
	User *person `json:"user"`
}

// mention is a person, or a conversation for all its members. The text of the
// message has the same number.
type mention struct {
	ID        int    `json:"id"`
	Text      string `json:"mentionText"`
	Mentioned struct {
		User         *person       `json:"user,omitempty"`
		Conversation *conversation `json:"conversation,omitempty"`
	} `json:"mentioned"`
}

type conversation struct {
	ID   string `json:"id"`
	Name string `json:"displayName,omitempty"`
	Kind string `json:"conversationIdentityType"`
}

type attachment struct {
	ID          string `json:"id"`
	ContentType string `json:"contentType"`
	ContentURL  string `json:"contentUrl,omitempty"`
	Content     string `json:"content,omitempty"`
	Name        string `json:"name,omitempty"`
}

type body struct {
	ContentType string `json:"contentType"`
	Content     string `json:"content"`
}

type reaction struct {
	Kind string    `json:"reactionType"`
	At   time.Time `json:"createdDateTime"`
	User identity  `json:"user"`
}

type message struct {
	ID          string       `json:"id"`
	Kind        string       `json:"messageType"`
	Created     time.Time    `json:"createdDateTime"`
	Modified    time.Time    `json:"lastModifiedDateTime"`
	Edited      *time.Time   `json:"lastEditedDateTime"`
	Deleted     *time.Time   `json:"deletedDateTime"`
	From        *identity    `json:"from"`
	Body        body         `json:"body"`
	Attachments []attachment `json:"attachments"`
	Mentions    []mention    `json:"mentions"`
	Reactions   []reaction   `json:"reactions"`
}

type page[T any] struct {
	Value []T    `json:"value"`
	Next  string `json:"@odata.nextLink"`
}

// known is what Tutti told the hub about a message.
type known struct {
	edited    time.Time
	deleted   bool
	reactions map[string]reaction
}

type chat struct {
	info     chatInfo
	conv     connector.Conversation
	people   map[string]connector.Contact
	last     time.Time // The time of the last message in the list of the chats.
	since    time.Time // The last change that Tutti read.
	messages map[string]*known
	old      bool // The people or the name changed. Connector.mu protects it.
}

// Connector is one Teams account.
type Connector struct {
	connector.Period

	graph   *graph
	mu      sync.Mutex
	me      person
	company string
	chats   map[string]*chat
}

var (
	_ connector.Connector = (*Connector)(nil)
	_ connector.Historian = (*Connector)(nil)
	_ connector.Worker    = (*Connector)(nil)
)

// Network implements connector.Connector.
func (*Connector) Network() string { return "teams" }

// Capabilities implements connector.Connector. Graph does not tell who read a
// message, but it can tell Teams that the owner read a chat. It names no time
// limit for a deletion: https://learn.microsoft.com/graph/api/chatmessage-softdelete.
func (*Connector) Capabilities() connector.Capabilities {
	return connector.Capabilities{Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, Files: true, Reactions: true, Replies: true, Receipts: true, Mentions: true, Everyone: true, EditFor: connector.Always, DeleteFor: connector.Always}
}

// Typing implements connector.Connector.
func (*Connector) Typing(context.Context, string) error { return connector.ErrUnsupported }

// PlaceCall implements connector.Connector.
func (*Connector) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

// AnswerCall implements connector.Connector.
func (*Connector) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

// EndCall implements connector.Connector.
func (*Connector) EndCall(context.Context, string) error { return connector.ErrUnsupported }

func chatPath(id string) string { return "/chats/" + url.PathEscape(id) }
func messagePath(chat, id string) string {
	return chatPath(chat) + "/messages/" + url.PathEscape(id)
}

func (c *Connector) self(ctx context.Context) (person, error) {
	c.mu.Lock()
	me := c.me
	c.mu.Unlock()
	if me.ID != "" {
		return me, nil
	}
	if err := c.graph.read(ctx, "/me", &me); err != nil {
		return me, err
	}
	// Without an answer, Tutti only does not show the company.
	var companies page[struct {
		Name string `json:"displayName"`
	}]
	_ = c.graph.read(ctx, "/organization", &companies)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.me = me
	if len(companies.Value) > 0 {
		c.company = companies.Value[0].Name
	}
	return me, nil
}

// Workspace implements connector.Worker.
func (c *Connector) Workspace() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.company
}

func (c *Connector) newMember(user string) map[string]any {
	return map[string]any{
		"@odata.type": "#microsoft.graph.aadUserConversationMember", "roles": []string{"owner"},
		"user@odata.bind": c.graph.api + "/users('" + strings.ReplaceAll(user, "'", "''") + "')",
	}
}

func (c *Connector) newChat(ctx context.Context, kind, topic string, users []string) (string, error) {
	me, err := c.self(ctx)
	if err != nil {
		return "", err
	}
	members := []map[string]any{}
	for _, u := range append([]string{me.ID}, users...) {
		members = append(members, c.newMember(u))
	}
	in := map[string]any{"chatType": kind, "members": members}
	if topic != "" {
		in["topic"] = topic
	}
	var out chatInfo
	err = c.graph.call(ctx, http.MethodPost, "/chats", in, &out)
	return out.ID, err
}

// OpenDirect implements connector.Connector. For two people, Graph returns the
// chat that exists.
func (c *Connector) OpenDirect(ctx context.Context, address string) (string, error) {
	return c.newChat(ctx, "oneOnOne", "", []string{address})
}

// CreateGroup implements connector.Connector.
func (c *Connector) CreateGroup(ctx context.Context, title string, addresses []string) (string, error) {
	return c.newChat(ctx, "group", title, addresses)
}

// ChangeGroup implements connector.GroupEditor. The user leaves a chat as its
// own member.
func (c *Connector) ChangeGroup(ctx context.Context, g connector.GroupChange) error {
	place := chatPath(g.ConversationID)
	var err error
	switch {
	case g.Rename != "":
		err = c.graph.call(ctx, http.MethodPatch, place, map[string]any{"topic": g.Rename}, nil)
	case g.Add != "":
		err = c.graph.call(ctx, http.MethodPost, place+"/members", c.newMember(g.Add), nil)
	default:
		user := g.Remove
		if g.Leave {
			me, err := c.self(ctx)
			if err != nil {
				return err
			}
			user = me.ID
		}
		var members page[member]
		if err := c.graph.read(ctx, place+"/members", &members); err != nil {
			return err
		}
		i := slices.IndexFunc(members.Value, func(m member) bool { return m.User == user })
		if i < 0 {
			return nil // The person is not in the chat now.
		}
		err = c.graph.call(ctx, http.MethodDelete, place+"/members/"+url.PathEscape(members.Value[i].ID), nil, nil)
	}
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ch := c.chats[g.ConversationID]; ch != nil {
		ch.old = true
	}
	return nil
}

// Send implements connector.Connector.
func (c *Connector) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	content := writeText(m.Body, m.Mentions)
	var files []attachment
	for _, f := range m.Files {
		a, err := c.upload(ctx, m.ConversationID, f)
		if err != nil {
			return "", err
		}
		files = append(files, a)
		content += `<attachment id="` + a.ID + `"></attachment>`
	}
	in := map[string]any{"body": body{"html", content}}
	if len(files) > 0 {
		in["attachments"] = files
	}
	if len(m.Mentions) > 0 {
		in["mentions"] = writeMentions(m.ConversationID, m.Body, m.Mentions)
	}
	target := chatPath(m.ConversationID) + "/messages"
	if m.ReplyTo != "" {
		target += "/replyWithQuote"
		in = map[string]any{"messageIds": []string{m.ReplyTo}, "replyMessage": in}
	}
	var out message
	if err := c.graph.call(ctx, http.MethodPost, target, in, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("no answer tells if the message left: look at Teams before you send it again")
	}
	return out.ID, nil
}

var tag = regexp.MustCompile(`[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}`)

// upload puts a file in the OneDrive of the user, as Teams does, and lets the
// people of the chat read it.
func (c *Connector) upload(ctx context.Context, chatID string, f connector.File) (attachment, error) {
	ch, err := c.chat(ctx, chatID)
	if err != nil {
		return attachment{}, err
	}
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`"*:<>?/\|#%`, r) {
			return '_'
		}
		return r
	}, f.Name)
	data, err := c.graph.do(ctx, http.MethodPut, "/me/drive/root:/Tutti/"+url.PathEscape(name)+":/content?@microsoft.graph.conflictBehavior=rename",
		cmp.Or(f.MediaType, "application/octet-stream"), f.Data)
	if err != nil {
		return attachment{}, err
	}
	var item struct{ ID, ETag, Name, WebURL string }
	if err := json.Unmarshal(data, &item); err != nil {
		return attachment{}, err
	}
	id := tag.FindString(item.ETag)
	if id == "" {
		return attachment{}, errors.New("OneDrive gave no ID for the file")
	}
	recipients := []map[string]string{}
	for _, p := range ch.people {
		if p.Email != "" && p.Address != c.me.ID {
			recipients = append(recipients, map[string]string{"email": p.Email})
		}
	}
	if len(recipients) > 0 {
		err = c.graph.call(ctx, http.MethodPost, "/me/drive/items/"+url.PathEscape(item.ID)+"/invite", map[string]any{
			"recipients": recipients, "roles": []string{"read"}, "requireSignIn": true, "sendInvitation": false,
		}, nil)
	}
	return attachment{ID: id, ContentType: "reference", ContentURL: item.WebURL, Name: item.Name}, err
}

// Edit implements connector.Editor.
func (c *Connector) Edit(ctx context.Context, e connector.Edit) error {
	in := map[string]any{"body": body{"html", writeText(e.Body, e.Mentions)}}
	if len(e.Mentions) > 0 {
		in["mentions"] = writeMentions(e.ConversationID, e.Body, e.Mentions)
	}
	return c.graph.call(ctx, http.MethodPatch, messagePath(e.ConversationID, e.ExternalID), in, nil)
}

// Delete implements connector.Editor.
func (c *Connector) Delete(ctx context.Context, conversationID, externalID string) error {
	me, err := c.self(ctx)
	if err != nil {
		return err
	}
	return c.graph.call(ctx, http.MethodPost, "/users/"+url.PathEscape(me.ID)+messagePath(conversationID, externalID)+"/softDelete", nil, nil)
}

// React implements connector.Connector.
func (c *Connector) React(ctx context.Context, r connector.Reaction) error {
	action := "/setReaction"
	if r.Remove {
		action = "/unsetReaction"
	}
	return c.graph.call(ctx, http.MethodPost, messagePath(r.ConversationID, r.ExternalID)+action, map[string]string{"reactionType": r.Emoji}, nil)
}

// MarkRead implements connector.Connector.
func (c *Connector) MarkRead(ctx context.Context, conversationID, _ string) error {
	ch, err := c.chat(ctx, conversationID)
	if err != nil {
		return err
	}
	return c.graph.call(ctx, http.MethodPost, chatPath(conversationID)+"/markChatReadForUser", map[string]any{
		"user": map[string]string{"id": c.me.ID, "tenantId": ch.info.Tenant},
	}, nil)
}

// Download implements connector.Connector. The token goes to Graph only: Graph
// itself finds a file of SharePoint.
func (c *Connector) Download(ctx context.Context, remote string) ([]byte, error) {
	if !strings.HasPrefix(remote, c.graph.api+"/") {
		remote = "/shares/u!" + base64.RawURLEncoding.EncodeToString([]byte(remote)) + "/driveItem/content"
	}
	return c.graph.do(ctx, http.MethodGet, remote, "", nil)
}

// Photo implements connector.Photographer. A login from before this method has no
// permission for the photos, so it gives none. A group has no photo.
func (c *Connector) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	if r.Address == "" {
		return connector.Photo{}, nil
	}
	data, err := c.graph.do(ctx, http.MethodGet, "/users/"+url.PathEscape(r.Address)+"/photos/240x240/$value", "", nil)
	var no *refused
	if errors.As(err, &no) && (no.status == http.StatusNotFound || no.status == http.StatusForbidden) {
		return connector.Photo{}, nil
	}
	return connector.NewPhoto(data, r), err
}

// chat returns a chat with its people.
func (c *Connector) chat(ctx context.Context, id string) (*chat, error) {
	c.mu.Lock()
	ch := c.chats[id]
	c.mu.Unlock()
	if ch != nil {
		return ch, nil
	}
	ch, err := c.load(ctx, id)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if other := c.chats[id]; other != nil {
		return other, nil
	}
	c.chats[id] = ch
	return ch, nil
}

// refresh reads the people of a chat again after a change. Only Run calls it,
// because it takes what Run knows about the messages.
func (c *Connector) refresh(ctx context.Context, before *chat) (*chat, error) {
	c.mu.Lock()
	old := before.old
	c.mu.Unlock()
	if !old {
		return before, nil
	}
	ch, err := c.load(ctx, before.conv.ID)
	if err != nil {
		return nil, err
	}
	ch.last, ch.since, ch.messages = before.last, before.since, before.messages
	c.mu.Lock()
	defer c.mu.Unlock()
	c.chats[ch.conv.ID] = ch
	return ch, nil
}

func (c *Connector) load(ctx context.Context, id string) (*chat, error) {
	me, err := c.self(ctx)
	if err != nil {
		return nil, err
	}
	ch := &chat{conv: connector.Conversation{ID: id}, people: map[string]connector.Contact{}, messages: map[string]*known{}, since: time.Now().Add(-c.Age())}
	if err := c.graph.read(ctx, chatPath(id), &ch.info); err != nil {
		return nil, err
	}
	var members page[member]
	if err := c.graph.read(ctx, chatPath(id)+"/members", &members); err != nil {
		return nil, err
	}
	for _, m := range members.Value {
		if m.User == "" {
			continue
		}
		p := connector.Contact{Address: m.User, Name: cmp.Or(m.Name, m.Email, "Teams user"), Email: m.Email}
		ch.people[m.User] = p
		if m.User == me.ID {
			continue
		}
		if ch.info.Kind == "oneOnOne" {
			ch.conv.Peer = &p
		} else {
			ch.conv.Members = append(ch.conv.Members, p)
		}
	}
	if ch.info.Kind != "oneOnOne" {
		ch.conv.Title, ch.conv.Partial = ch.info.Topic, members.Next != ""
	} else if ch.conv.Peer == nil {
		ch.conv.Peer = &connector.Contact{Address: me.ID, Name: me.Name} // The chat with yourself.
	}
	return ch, nil
}

// Run implements connector.Connector.
func (c *Connector) Run(ctx context.Context, sink connector.Sink) error {
	if _, err := c.self(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	for _, ch := range c.chats { // The user can want an older message now.
		if start := time.Now().Add(-c.Age()); c.Limit(0, 1) > 0 && start.Before(ch.since) {
			ch.since, ch.last = start, time.Time{}
		}
	}
	c.mu.Unlock()
	for turn := 0; ; turn++ {
		var list page[chatInfo]
		query := url.Values{"$expand": {"lastMessagePreview"}, "$orderby": {"lastMessagePreview/createdDateTime desc"}, "$top": {"50"}}
		if err := c.graph.read(ctx, "/me/chats?"+query.Encode(), &list); err != nil {
			return err
		}
		// Connected comes only after an answer of Graph in this run. The hub
		// waits longer after each failure, and starts at one second again
		// after Connected. A later run knows the user without a request, so
		// Connected before this answer kept the wait at one second while the
		// token or Graph failed.
		if turn == 0 {
			if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
				return err
			}
		}
		for i, info := range list.Value[:min(len(list.Value), c.Limit(maxHistory, longChats))] {
			if info.Last == nil || c.Before(info.Last.At) {
				continue
			}
			ch, err := c.chat(ctx, info.ID)
			if err != nil {
				return err
			}
			if ch, err = c.refresh(ctx, ch); err != nil {
				return err
			}
			if !info.Last.At.After(ch.last) && i != turn%lively {
				continue
			}
			ch.info.View = info.View
			if err := c.news(ctx, sink, ch); err != nil {
				return err
			}
			ch.last = info.Last.At
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}

// news gives the changes of one chat since the last look.
func (c *Connector) news(ctx context.Context, sink connector.Sink, ch *chat) error {
	query := url.Values{
		"$orderby": {"lastModifiedDateTime desc"}, "$top": {"50"},
		"$filter": {"lastModifiedDateTime gt " + ch.since.UTC().Format("2006-01-02T15:04:05.000Z")},
	}
	var all []message
	for next := chatPath(ch.conv.ID) + "/messages?" + query.Encode(); next != "" && len(all) < 500; {
		var p page[message]
		if err := c.graph.read(ctx, next, &p); err != nil {
			return err
		}
		all, next = append(all, p.Value...), p.Next
	}
	slices.SortFunc(all, func(a, b message) int { return cmp.Or(a.Created.Compare(b.Created), cmp.Compare(a.ID, b.ID)) })
	since := ch.since
	for _, m := range all {
		if m.Modified.After(since) {
			since = m.Modified
		}
		for _, e := range c.events(ch, m) {
			if err := connector.Deliver(ctx, sink, e); err != nil {
				return err
			}
		}
	}
	ch.since = since
	return nil
}

// Older implements connector.Historian.
func (c *Connector) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	ch, err := c.chat(ctx, conversationID)
	if err != nil {
		return out, err
	}
	// Run uses the state of the chat at the same time, so this is a copy
	// without the state.
	old := &chat{conv: ch.conv, people: ch.people, messages: map[string]*known{}}
	query := url.Values{
		"$orderby": {"createdDateTime desc"}, "$top": {"50"},
		"$filter": {"createdDateTime lt " + before.At.UTC().Format("2006-01-02T15:04:05.000Z")},
	}
	var p page[message]
	if err := c.graph.read(ctx, chatPath(conversationID)+"/messages?"+query.Encode(), &p); err != nil {
		return out, err
	}
	for _, m := range slices.Backward(p.Value) { // The oldest first.
		out.Events = append(out.Events, c.events(old, m)...)
	}
	if n := len(p.Value); n > 0 && p.Next != "" {
		out.Next = &connector.Place{ID: p.Value[n-1].ID, At: p.Value[n-1].Created}
	}
	return out, nil
}

func (ch *chat) contact(p *person) *connector.Contact {
	if known, ok := ch.people[p.ID]; ok {
		return &known
	}
	return &connector.Contact{Address: p.ID, Name: cmp.Or(p.Name, "Teams user")}
}

// events compares a message with what the hub knows.
func (c *Connector) events(ch *chat, m message) []connector.Event {
	if m.Kind != "message" || m.From == nil || m.From.User == nil {
		return nil // For example "Alice joined the chat", or a robot.
	}
	var out []connector.Event
	k := ch.messages[m.ID]
	if k == nil {
		if m.Deleted != nil {
			// Somebody deleted it while Tutti was off. The hub possibly has its
			// text from before, and ignores a message that it does not have.
			ch.messages[m.ID] = &known{deleted: true}
			return []connector.Event{connector.MessageDeleted{ConversationID: ch.conv.ID, ExternalID: m.ID, At: *m.Deleted}}
		}
		k = &known{reactions: map[string]reaction{}}
		ch.messages[m.ID] = k
		out = append(out, c.received(ch, m))
	}
	switch {
	case m.Deleted != nil && !k.deleted:
		k.deleted = true
		return append(out, connector.MessageDeleted{ConversationID: ch.conv.ID, ExternalID: m.ID, At: *m.Deleted})
	case m.Edited != nil && m.Edited.After(k.edited):
		k.edited = *m.Edited
		text, _, mentions := c.text(m)
		out = append(out, connector.MessageEdited{ConversationID: ch.conv.ID, ExternalID: m.ID, Body: text, Mentions: mentions, At: *m.Edited})
	}
	now := map[string]reaction{}
	change := func(r reaction, removed bool, at time.Time) {
		e := connector.ReactionChanged{ConversationID: ch.conv.ID, ExternalID: m.ID, Emoji: emojiOf(r.Kind), Removed: removed, At: at}
		if r.User.User.ID != c.me.ID {
			e.From = ch.contact(r.User.User)
		}
		out = append(out, e)
	}
	for _, r := range m.Reactions {
		if r.User.User == nil || r.Kind == "custom" {
			continue
		}
		key := r.User.User.ID + " " + r.Kind
		now[key] = r
		if _, ok := k.reactions[key]; !ok {
			change(r, false, r.At)
		}
	}
	for key, r := range k.reactions {
		if _, ok := now[key]; !ok {
			change(r, true, m.Modified)
		}
	}
	k.reactions = now
	return out
}

func (c *Connector) received(ch *chat, m message) connector.MessageReceived {
	text, pictures, mentions := c.text(m)
	e := connector.MessageReceived{
		Conversation: ch.conv, ExternalID: m.ID, Body: text, At: m.Created, Mentions: mentions,
		Seen: !m.Created.After(ch.info.View.Read),
	}
	if m.From.User.ID != c.me.ID {
		e.Sender = ch.contact(m.From.User)
	}
	for _, x := range m.Mentions {
		e.Mentioned = e.Mentioned || x.Mentioned.Conversation != nil || (x.Mentioned.User != nil && x.Mentioned.User.ID == c.me.ID)
	}
	for _, p := range pictures {
		e.Files = append(e.Files, connector.File{Name: "picture.png", MediaType: "image/png", Remote: p})
	}
	for _, a := range m.Attachments {
		switch a.ContentType {
		case "reference":
			e.Files = append(e.Files, connector.File{
				Name: cmp.Or(a.Name, path.Base(a.ContentURL)), Remote: a.ContentURL,
				MediaType: cmp.Or(mime.TypeByExtension(path.Ext(a.Name)), "application/octet-stream"),
			})
		case "messageReference":
			var quote struct {
				ID string `json:"messageId"`
			}
			if json.Unmarshal([]byte(a.Content), &quote) == nil && quote.ID != "" {
				e.ReplyTo = quote.ID
			}
		}
	}
	if e.Body == "" && len(e.Files) == 0 {
		e.Body = "[This message is only in Teams]"
	}
	return e
}
