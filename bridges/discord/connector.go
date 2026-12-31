package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"go.mau.fi/util/variationselector"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

type discord struct {
	connector.Period
	*client
	*directory

	save  func(session) error
	pause time.Duration // The time between two chats at the start.
	sent  sync.Map      // The Ref of each message, for the number that Tutti gave it.

	// Only Run uses these.
	place     place
	connected bool
	arrived   map[string]uint64 // The newest message of each chat that the hub has.
}

var (
	_ connector.Connector    = (*discord)(nil)
	_ connector.Editor       = (*discord)(nil)
	_ connector.GroupEditor  = (*discord)(nil)
	_ connector.Historian    = (*discord)(nil)
	_ connector.Photographer = (*discord)(nil)
	_ connector.Blocker      = (*discord)(nil)
)

func newConnector(me string, c *client, save func(session) error) *discord {
	return &discord{client: c, directory: newDirectory(me), save: save, pause: 2 * time.Second, arrived: map[string]uint64{}}
}

func (*discord) Network() string { return "discord" }

// Capabilities are the same as in bridge.Known.
func (*discord) Capabilities() connector.Capabilities { return bridge.Capabilities("discord") }

func (*discord) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

func (*discord) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

func (*discord) EndCall(context.Context, string) error { return connector.ErrUnsupported }

var isID = regexp.MustCompile(`^\d+$`)

// OpenDirect implements connector.Connector. The address is the ID of a person,
// or the user name of a person that Discord told about.
func (d *discord) OpenDirect(ctx context.Context, address string) (string, error) {
	id := address
	if !isID.MatchString(address) {
		if id = d.named(strings.TrimPrefix(address, "@")); id == "" {
			return "", errors.New("Tutti finds only the people of your friends, your chats, and your servers on Discord") //nolint:staticcheck // Tutti is a name.
		}
	}
	if chat := d.directWith(id); chat != "" {
		return chat, nil
	}
	c, err := d.open(ctx, id)
	return c.ID, err
}

// open makes a private chat. With one person, Discord gives the direct chat that
// exists.
func (d *discord) open(ctx context.Context, people ...string) (channel, error) {
	var c channel
	err := d.call(ctx, http.MethodPost, "/users/@me/channels", map[string]any{"recipients": append([]string{}, people...)}, &c)
	if err == nil {
		d.keep(c)
	}
	return c, err
}

// reference is the question of an answer.
type reference struct {
	ChannelID string `json:"channel_id"`
	MessageID string `json:"message_id"`
}

type outgoing struct {
	Content     string     `json:"content"`
	Nonce       string     `json:"nonce"`
	Reference   *reference `json:"message_reference,omitempty"`
	Attachments []uploaded `json:"attachments,omitempty"`
}

// Send implements connector.Connector.
func (d *discord) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	out := outgoing{Content: writeText(m.Body, m.Mentions), Nonce: d.nextNonce(m.Ref)}
	if m.ReplyTo != "" {
		out.Reference = &reference{m.ConversationID, m.ReplyTo}
	}
	var err error
	if out.Attachments, err = d.upload(ctx, m.ConversationID, m.Files); err != nil {
		return "", err
	}
	var sent message
	if err := d.call(ctx, http.MethodPost, "/channels/"+m.ConversationID+"/messages", out, &sent); err != nil {
		return "", refusal(err)
	}
	return sent.ID, nil
}

// nextNonce returns a new number for a message. The event of the message has it
// too, and can arrive before the answer.
func (d *discord) nextNonce(ref string) string {
	for at := time.Now(); ; at = at.Add(time.Millisecond) {
		nonce := idAt(at)
		if _, used := d.sent.LoadOrStore(nonce, ref); !used {
			return nonce
		}
	}
}

// refusal returns the reason of Discord. Without one, the message can be on its
// way.
func refusal(err error) error {
	var r *refused
	if errors.Is(err, connector.ErrLogin) || errors.As(err, &r) && r.Status < http.StatusInternalServerError {
		return err
	}
	return fmt.Errorf("no answer tells if the message left: look at Discord before you send it again (%w)", err)
}

// Edit implements connector.Editor.
func (d *discord) Edit(ctx context.Context, e connector.Edit) error {
	return d.call(ctx, http.MethodPatch, messagePath(e.ConversationID, e.ExternalID), map[string]string{"content": writeText(e.Body, e.Mentions)}, nil)
}

// Delete implements connector.Editor.
func (d *discord) Delete(ctx context.Context, chat, id string) error {
	err := d.call(ctx, http.MethodDelete, messagePath(chat, id), nil, nil)
	if is(err, http.StatusNotFound) {
		return nil
	}
	return err
}

func messagePath(chat, id string) string { return "/channels/" + chat + "/messages/" + id }

// React implements connector.Connector.
func (d *discord) React(ctx context.Context, r connector.Reaction) error {
	method := http.MethodPut
	if r.Remove {
		method = http.MethodDelete
	}
	emoji := url.PathEscape(variationselector.FullyQualify(r.Emoji))
	return d.call(ctx, method, messagePath(r.ConversationID, r.ExternalID)+"/reactions/"+emoji+"/@me", nil, nil)
}

// MarkRead implements connector.Connector. Only the other apps of the owner see
// it.
func (d *discord) MarkRead(ctx context.Context, chat, id string) error {
	return d.call(ctx, http.MethodPost, messagePath(chat, id)+"/ack", map[string]any{"token": nil}, nil)
}

// Typing implements connector.Connector.
func (d *discord) Typing(ctx context.Context, chat string) error {
	return d.call(ctx, http.MethodPost, "/channels/"+chat+"/typing", nil, nil)
}

// Download implements connector.Connector.
func (d *discord) Download(ctx context.Context, remote string) ([]byte, error) {
	return d.download(ctx, remote)
}

// Photo implements connector.Photographer. A channel of a server has the
// picture of the server.
func (d *discord) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	folder, id, version, err := d.photo(ctx, r)
	if err != nil || version == "" {
		return connector.Photo{}, err
	}
	p := connector.Photo{Version: version}
	if version != r.Version {
		p.Data, err = d.download(ctx, files+"/"+folder+"/"+id+"/"+version+".png?size=256")
	}
	return p, err
}

// photo returns where a picture is on the server for the files. The version is
// empty when there is no picture.
func (d *discord) photo(ctx context.Context, r connector.PhotoRequest) (folder, id, version string, err error) {
	if r.Address != "" {
		u, ok := d.person(r.Address)
		if !ok {
			if err := d.call(ctx, http.MethodGet, "/users/"+r.Address, nil, &u); err != nil {
				return "", "", "", err
			}
			d.meet(u)
		}
		return "avatars", u.ID, u.Avatar, nil
	}
	c, err := d.find(ctx, r.ConversationID)
	if c.GuildID != "" {
		return "icons", c.GuildID, d.guild(c.GuildID).Icon, err
	}
	return "channel-icons", c.ID, c.Icon, err
}

// CreateGroup implements connector.Connector. Discord opens the direct chat when
// a new group has one person, so Tutti adds this person after the start.
func (d *discord) CreateGroup(ctx context.Context, title string, addresses []string) (string, error) {
	var later []string
	if len(addresses) == 1 {
		addresses, later = nil, addresses
	}
	c, err := d.open(ctx, addresses...)
	if err != nil {
		return "", err
	}
	for _, person := range later {
		if err := d.call(ctx, http.MethodPut, memberPath(c.ID, person), nil, nil); err != nil {
			return "", fmt.Errorf("the group is on Discord, but without the person: %w", err)
		}
	}
	if err := d.rename(ctx, c.ID, title); err != nil {
		return "", fmt.Errorf("the group is on Discord, but without its name: %w", err)
	}
	return c.ID, nil
}

func memberPath(chat, person string) string { return "/channels/" + chat + "/recipients/" + person }

func (d *discord) rename(ctx context.Context, chat, title string) error {
	return d.call(ctx, http.MethodPatch, "/channels/"+chat, map[string]string{"name": title}, nil)
}

// ChangeGroup implements connector.GroupEditor.
func (d *discord) ChangeGroup(ctx context.Context, x connector.GroupChange) error {
	c, err := d.find(ctx, x.ConversationID)
	if err != nil {
		return err
	}
	if c.Type != groupChat {
		return errors.New("Tutti changes only a group on Discord, and not a channel of a server") //nolint:staticcheck // Tutti is a name.
	}
	switch {
	case x.Rename != "":
		return d.rename(ctx, c.ID, x.Rename)
	case x.Add != "":
		return d.call(ctx, http.MethodPut, memberPath(c.ID, x.Add), nil, nil)
	case x.Remove != "":
		return d.call(ctx, http.MethodDelete, memberPath(c.ID, x.Remove), nil, nil)
	}
	return d.call(ctx, http.MethodDelete, "/channels/"+c.ID, nil, nil)
}

// SetBlocked implements connector.Blocker. The end of a block uses the same
// request as the end of a friendship, so it is only for a blocked person.
func (d *discord) SetBlocked(ctx context.Context, address string, blocked bool) error {
	if (d.relation(address) == blockedPerson) == blocked {
		return nil
	}
	path, kind := "/users/@me/relationships/"+address, 0
	var err error
	if blocked {
		kind = blockedPerson
		err = d.call(ctx, http.MethodPut, path, map[string]int{"type": kind}, nil)
	} else {
		err = d.call(ctx, http.MethodDelete, path, nil, nil)
	}
	if err == nil {
		d.relate(address, kind)
	}
	return err
}

// Blocked implements connector.Blocker.
func (d *discord) Blocked(context.Context) ([]connector.Contact, error) { return d.blocked(), nil }
