package bluesky

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/rivo/uniseg"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/webpage"
)

const maxPhoto = 2 << 20

// limit is the longest length of a text. Bluesky counts what a person sees as
// one character, and also the bytes.
type limit struct {
	what              string
	characters, bytes int
}

var (
	textLimit  = limit{"a Bluesky message", 1000, 10000}
	titleLimit = limit{"the name of a Bluesky group", 50, 500}
)

func (l limit) check(text string) error {
	if uniseg.GraphemeClusterCount(text) > l.characters || len(text) > l.bytes {
		return fmt.Errorf("%s has %d characters at most, and less with many emojis: make the text shorter", l.what, l.characters)
	}
	return nil
}

// errGone tells that a person closed the account, or that Bluesky did.
var errGone = errors.New("this person has no active Bluesky account")

type object = map[string]any

// profile is a person.
type profile struct {
	DID    string `json:"did"`
	Handle string `json:"handle"`
	Name   string `json:"displayName"`
	Avatar string `json:"avatar"`
}

func (p profile) contact() connector.Contact {
	return connector.Contact{Address: p.DID, Name: cmp.Or(strings.TrimSpace(p.Name), p.Handle)}
}

// Connector is one Bluesky account.
type Connector struct {
	connector.Period
	client

	photos *webpage.Reader

	mu     sync.Mutex
	people map[string]profile
	// direct holds the conversation with each person, and places describes the
	// conversations.
	direct map[string]string
	places map[string]connector.Conversation
}

var (
	_ connector.Connector    = (*Connector)(nil)
	_ connector.Historian    = (*Connector)(nil)
	_ connector.Photographer = (*Connector)(nil)
	_ connector.GroupEditor  = (*Connector)(nil)
	_ connector.Named        = (*Connector)(nil)
)

func (d Driver) open(l Login, save func(json.RawMessage) error) *Connector {
	return &Connector{
		client: client{http: connector.NewClient(d.Dial), save: save, login: l}, photos: webpage.New(false),
		people: map[string]profile{}, direct: map[string]string{}, places: map[string]connector.Conversation{},
	}
}

// Network implements connector.Connector.
func (*Connector) Network() string { return "bluesky" }

// Capabilities implements connector.Connector. Bluesky has no edit, no typing
// signal, and no file in a message, and it deletes a message for the owner
// only.
func (*Connector) Capabilities() connector.Capabilities {
	return connector.Capabilities{
		Photos: true, History: true, Groups: true, Reactions: true, Replies: true, Receipts: true, OwnReceipts: true, Mentions: true,
		RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true,
	}
}

// Typing implements connector.Connector.
func (*Connector) Typing(context.Context, string) error { return connector.ErrUnsupported }

// Download implements connector.Connector.
func (*Connector) Download(context.Context, string) ([]byte, error) {
	return nil, connector.ErrUnsupported
}

// PlaceCall implements connector.Connector.
func (*Connector) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

// AnswerCall implements connector.Connector.
func (*Connector) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

// EndCall implements connector.Connector.
func (*Connector) EndCall(context.Context, string) error { return connector.ErrUnsupported }

func (c *Connector) meet(people []profile) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range people {
		c.people[p.DID] = p
	}
}

// person returns the profile of a person, and asks for it when Tutti does not
// know it.
func (c *Connector) person(ctx context.Context, did string) (profile, error) {
	c.mu.Lock()
	p, ok := c.people[did]
	c.mu.Unlock()
	if ok {
		return p, nil
	}
	err := c.read(ctx, "app.bsky.actor.getProfile", url.Values{"actor": {did}}, &p)
	if err != nil {
		if isGone(err) {
			err = errGone
		}
		return profile{}, err
	}
	c.meet([]profile{p})
	return p, nil
}

// goneCodes are the reasons for a profile that is not there.
var goneCodes = []string{"InvalidRequest", "AccountTakedown", "AccountDeactivated"}

// isGone tells if the profile of a person is not there. The same codes with a
// different status are about the account of the owner.
func isGone(err error) bool {
	var r *refused
	return errors.As(err, &r) && r.status == http.StatusBadRequest && slices.Contains(goneCodes, r.code)
}

// OpenDirect implements connector.Connector. The other person does not see it.
func (c *Connector) OpenDirect(ctx context.Context, address string) (string, error) {
	c.mu.Lock()
	id, ok := c.direct[address]
	c.mu.Unlock()
	if ok {
		return id, nil
	}
	var out struct{ Convo convo }
	if err := c.read(ctx, "chat.bsky.convo.getConvoForMembers", url.Values{"members": {address}}, &out); err != nil {
		return "", err
	}
	c.keep(out.Convo)
	return out.Convo.ID, nil
}

// CreateGroup implements connector.Connector.
func (c *Connector) CreateGroup(ctx context.Context, title string, addresses []string) (string, error) {
	if err := titleLimit.check(title); err != nil {
		return "", err
	}
	var out struct{ Convo convo }
	err := c.change(ctx, "chat.bsky.group.createGroup", object{"name": title, "members": addresses}, &out)
	return out.Convo.ID, err
}

// ChangeGroup implements connector.GroupEditor.
func (c *Connector) ChangeGroup(ctx context.Context, g connector.GroupChange) error {
	defer c.forget(g.ConversationID)
	in := object{"convoId": g.ConversationID}
	switch {
	case g.Rename != "":
		if err := titleLimit.check(g.Rename); err != nil {
			return err
		}
		in["name"] = g.Rename
		return c.change(ctx, "chat.bsky.group.editGroup", in, nil)
	case g.Add != "":
		in["members"] = []string{g.Add}
		return c.change(ctx, "chat.bsky.group.addMembers", in, nil)
	case g.Remove != "":
		in["members"] = []string{g.Remove}
		return c.change(ctx, "chat.bsky.group.removeMembers", in, nil)
	}
	return c.change(ctx, "chat.bsky.convo.leaveConvo", in, nil)
}

// Send implements connector.Connector.
func (c *Connector) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	if len(m.Files) > 0 {
		return "", connector.ErrUnsupported
	}
	handles := map[string]string{}
	for _, x := range m.Mentions {
		p, err := c.person(ctx, x.Address)
		if err != nil {
			return "", fmt.Errorf("find the person of a mention: %w", err)
		}
		handles[x.Address] = p.Handle
	}
	text, facets := writeText(m.Body, m.Mentions, handles)
	if err := textLimit.check(text); err != nil {
		return "", err
	}
	message := object{"text": text}
	if len(facets) > 0 {
		message["facets"] = facets
	}
	if m.ReplyTo != "" {
		message["replyTo"] = object{"messageId": m.ReplyTo}
	}
	var sent struct{ ID string }
	if err := c.change(ctx, "chat.bsky.convo.sendMessage", object{"convoId": m.ConversationID, "message": message}, &sent); err != nil {
		return "", err
	}
	if sent.ID == "" {
		return "", errors.New("no answer tells if the message left: look at Bluesky before you send it again")
	}
	return sent.ID, nil
}

// React implements connector.Connector.
func (c *Connector) React(ctx context.Context, r connector.Reaction) error {
	method := "chat.bsky.convo.addReaction"
	if r.Remove {
		method = "chat.bsky.convo.removeReaction"
	}
	return c.change(ctx, method, object{"convoId": r.ConversationID, "messageId": r.ExternalID, "value": r.Emoji}, nil)
}

// MarkRead implements connector.Connector. The other people do not see it.
func (c *Connector) MarkRead(ctx context.Context, conversationID, externalID string) error {
	return c.change(ctx, "chat.bsky.convo.updateRead", object{"convoId": conversationID, "messageId": externalID}, nil)
}

// Photo implements connector.Photographer. A group has no photo.
func (c *Connector) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	if r.Address == "" {
		return connector.Photo{}, nil
	}
	p, err := c.person(ctx, r.Address)
	if errors.Is(err, errGone) {
		return connector.Photo{}, nil
	}
	if err != nil || p.Avatar == "" {
		return connector.Photo{}, err
	}
	// A new photo has a new address.
	photo := connector.Photo{Version: p.Avatar}
	if photo.Version == r.Version {
		return photo, nil
	}
	photo.Data, err = c.photos.File(ctx, p.Avatar, maxPhoto)
	return photo, err
}
