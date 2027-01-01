package slack

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/slack-go/slack/socketmode"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/webpage"
)

const (
	// At each start, Tutti reads the last messages again. The hub ignores what
	// it has already. Slack permits about 50 requests in one minute, and
	// patient waits when Slack says so.
	maxHistory = 50
	maxPhoto   = 2 << 20
	// maxNamed is the most members of a named group that have a name.
	maxNamed = 50
	// The people of a channel that Tutti asks for at the same time.
	together = 8
)

// Connector is one Slack account.
type Connector struct {
	connector.Period

	api *slack.Client
	// host is where the files of Slack are.
	host string
	// photos loads from the public host of the photos, without the token.
	photos    *webpage.Reader
	photoHost string

	mu    sync.Mutex
	self  string
	team  string
	users map[string]connector.Contact
	chats map[string]connector.Conversation
}

var (
	_ connector.Connector = (*Connector)(nil)
	_ connector.Historian = (*Connector)(nil)
	_ connector.Watcher   = (*Connector)(nil)
	_ connector.Worker    = (*Connector)(nil)
)

func newConnector(api *slack.Client, address string) *Connector {
	c := &Connector{api: api, host: ".slack.com", photoHost: ".slack-edge.com", photos: webpage.New(address != ""), users: map[string]connector.Contact{}, chats: map[string]connector.Conversation{}}
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		c.host, c.photoHost = u.Host, u.Host
	}
	return c
}

// Network implements connector.Connector.
func (*Connector) Network() string { return "slack" }

// Capabilities implements connector.Connector. An app cannot tell Slack that
// the person types, and Slack does not tell who read a message. The method
// chat.delete names no time limit, but a workspace can refuse:
// https://docs.slack.dev/reference/methods/chat.delete.
func (*Connector) Capabilities() connector.Capabilities {
	return connector.Capabilities{NamedGroups: true, Photos: true, RenameGroups: true, AddMembers: true, RemoveMembers: true, LeaveGroups: true, History: true, Groups: true, Files: true, OneFile: true, Reactions: true, Replies: true, Threads: true, Mentions: true, Everyone: true, EditFor: connector.Always, DeleteFor: connector.Always, Presence: true}
}

// PlaceCall implements connector.Connector.
func (*Connector) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }

// AnswerCall implements connector.Connector.
func (*Connector) AnswerCall(context.Context, string) error { return connector.ErrUnsupported }

// EndCall implements connector.Connector.
func (*Connector) EndCall(context.Context, string) error { return connector.ErrUnsupported }

// MarkRead implements connector.Connector.
func (*Connector) MarkRead(context.Context, string, string) error { return connector.ErrUnsupported }

// Typing implements connector.Connector.
func (*Connector) Typing(context.Context, string) error { return connector.ErrUnsupported }

// Presence implements connector.Watcher. Slack tells only if a person is active
// now.
func (c *Connector) Presence(ctx context.Context, address string) (connector.Presence, error) {
	p, err := c.api.GetUserPresenceContext(ctx, address)
	if err != nil {
		return connector.Presence{}, explain(err)
	}
	return connector.Presence{Known: true, Online: p.Presence == "active"}, nil
}

// patient repeats a request that only reads, when Slack asks to wait.
func patient[T any](ctx context.Context, request func() (T, error)) (T, error) {
	for {
		out, err := request()
		var limit *slack.RateLimitedError
		if !errors.As(err, &limit) {
			return out, err
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(limit.RetryAfter):
		}
	}
}

// OpenDirect implements connector.Connector.
func (c *Connector) OpenDirect(ctx context.Context, address string) (string, error) {
	return c.open(ctx, []string{address})
}

// CreateGroup implements connector.Connector. A group message of Slack has no
// title.
func (c *Connector) CreateGroup(ctx context.Context, _ string, addresses []string) (string, error) {
	return c.open(ctx, addresses)
}

// ChangeGroup implements connector.GroupEditor. Slack permits this for a
// channel, and refuses it for a group message.
func (c *Connector) ChangeGroup(ctx context.Context, g connector.GroupChange) error {
	var err error
	switch {
	case g.Rename != "":
		_, err = c.api.RenameConversationContext(ctx, g.ConversationID, strings.TrimPrefix(g.Rename, "#"))
	case g.Add != "":
		_, err = c.api.InviteUsersToConversationContext(ctx, g.ConversationID, g.Add)
	case g.Remove != "":
		err = c.api.KickUserFromConversationContext(ctx, g.ConversationID, g.Remove)
	default:
		_, err = c.api.LeaveConversationContext(ctx, g.ConversationID)
	}
	var known slack.SlackErrorResponse
	if errors.As(err, &known) && known.Err == "method_not_supported_for_channel_type" {
		return errors.New("Slack permits this only for a channel, not for a group message") //nolint:staticcheck // The name of the network has a capital.
	}
	if err != nil {
		return explain(err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.chats, g.ConversationID) // The next message reads the group again.
	return nil
}

func (c *Connector) open(ctx context.Context, users []string) (string, error) {
	ch, _, _, err := c.api.OpenConversationContext(ctx, &slack.OpenConversationParameters{Users: users})
	if err != nil {
		return "", explain(err)
	}
	return ch.ID, nil
}

// Send implements connector.Connector.
func (c *Connector) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	switch len(m.Files) {
	case 0:
		options := []slack.MsgOption{slack.MsgOptionText(writeText(m.Body, m.Mentions), false), slack.MsgOptionTS(m.ReplyTo)}
		_, id, err := c.api.PostMessageContext(ctx, m.ConversationID, options...)
		return id, explain(err)
	case 1:
	default:
		return "", errors.New("a Slack message can have one file only")
	}
	f := m.Files[0]
	sent, err := c.api.UploadFileContext(ctx, slack.UploadFileParameters{
		Reader: bytes.NewReader(f.Data), FileSize: len(f.Data), Filename: f.Name, Title: f.Name,
		InitialComment: writeText(m.Body, m.Mentions), Channel: m.ConversationID, ThreadTimestamp: m.ReplyTo,
	})
	if err != nil {
		return "", explain(err)
	}
	// Slack makes the message of a file some moments later.
	for range 40 {
		file, _, _, err := c.api.GetFileInfoContext(ctx, sent.ID, 0, 0)
		if err == nil {
			for _, place := range []map[string][]slack.ShareFileInfo{file.Shares.Private, file.Shares.Public} {
				if in := place[m.ConversationID]; len(in) > 0 {
					return in[0].Ts, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return "", errors.New("the file is on Slack, but Slack does not tell where the message is: look at Slack before you send it again")
}

// React implements connector.Connector.
func (c *Connector) React(ctx context.Context, r connector.Reaction) error {
	change, same := c.api.AddReactionContext, "already_reacted"
	if r.Remove {
		change, same = c.api.RemoveReactionContext, "no_reaction"
	}
	err := change(ctx, nameOf(r.Emoji), slack.NewRefToMessage(r.ConversationID, r.ExternalID))
	var known slack.SlackErrorResponse
	if errors.As(err, &known) && known.Err == same {
		return nil
	}
	return explain(err)
}

// Edit implements connector.Editor.
func (c *Connector) Edit(ctx context.Context, e connector.Edit) error {
	_, _, _, err := c.api.UpdateMessageContext(ctx, e.ConversationID, e.ExternalID, slack.MsgOptionText(writeText(e.Body, e.Mentions), false))
	return explain(err)
}

// Delete implements connector.Editor.
func (c *Connector) Delete(ctx context.Context, conversationID, externalID string) error {
	_, _, err := c.api.DeleteMessageContext(ctx, conversationID, externalID)
	var known slack.SlackErrorResponse
	if errors.As(err, &known) && known.Err == "message_not_found" {
		return nil
	}
	return explain(err)
}

// Download implements connector.Connector. The request has the token of the
// person, so it goes to Slack only.
func (c *Connector) Download(ctx context.Context, remote string) ([]byte, error) {
	u, err := url.Parse(remote)
	if err != nil || (u.Host != c.host && (u.Scheme != "https" || !strings.HasSuffix(u.Host, c.host))) {
		return nil, errors.New("the file is not at Slack")
	}
	var b bytes.Buffer
	err = c.api.GetFileContext(ctx, remote, &b)
	return b.Bytes(), explain(err)
}

// NamedGroup implements connector.Grouper. An app from before this right cannot
// read the members.
func (c *Connector) NamedGroup(ctx context.Context, id string) ([]connector.Contact, int, error) {
	ids, err := patient(ctx, func() ([]string, error) { return c.api.GetUserGroupMembersContext(ctx, id) })
	var refused slack.SlackErrorResponse
	if errors.As(err, &refused) && refused.Err == "missing_scope" {
		return nil, 0, connector.ErrUnsupported
	}
	if err != nil {
		return nil, 0, explain(err)
	}
	var members []connector.Contact
	for _, member := range ids {
		if member == c.self || len(members) == maxNamed {
			continue
		}
		who, err := c.user(ctx, member)
		if err != nil {
			return nil, 0, explain(err)
		}
		members = append(members, who)
	}
	return members, len(ids), nil
}

// Photo implements connector.Photographer. A group has no photo. Slack takes the
// photo of a person without one from a different company, so Tutti ignores it.
func (c *Connector) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	if r.Address == "" {
		return connector.Photo{}, nil
	}
	person, err := patient(ctx, func() (*slack.User, error) { return c.api.GetUserInfoContext(ctx, r.Address) })
	var refused slack.SlackErrorResponse
	if errors.As(err, &refused) {
		return connector.Photo{}, nil
	}
	if err != nil {
		return connector.Photo{}, err
	}
	address := person.Profile.Image192
	if u, err := url.Parse(address); err != nil || !strings.HasSuffix(u.Host, c.photoHost) {
		return connector.Photo{}, nil
	}
	p := connector.Photo{Version: address}
	if address != r.Version {
		p.Data, err = c.photos.File(ctx, address, maxPhoto)
	}
	return p, err
}

// Workspace implements connector.Worker.
func (c *Connector) Workspace() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.team
}

// Run implements connector.Connector.
func (c *Connector) Run(ctx context.Context, sink connector.Sink) error {
	me, err := patient(ctx, func() (*slack.AuthTestResponse, error) { return c.api.AuthTestContext(ctx) })
	if err != nil {
		return explain(err)
	}
	c.mu.Lock()
	c.self, c.team = me.UserID, me.Team
	c.mu.Unlock()
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	client := socketmode.New(c.api)
	ended := make(chan error, 2)
	go func() { ended <- client.RunContext(ctx) }()
	// Both sources can give a message, and the hub keeps one.
	first := true
	for {
		select {
		case err := <-ended:
			return explain(err)
		case e := <-client.Events:
			switch e.Type {
			case socketmode.EventTypeConnected:
				if !first {
					continue
				}
				first = false
				if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
					return err
				}
				go func() {
					if err := c.readHistory(ctx, sink); err != nil {
						ended <- fmt.Errorf("read the last messages: %w", err)
					}
				}()
			case socketmode.EventTypeConnectionError:
				// The hub shows the problem and tries again later.
				if x, ok := e.Data.(*slack.ConnectionErrorEvent); ok {
					return explain(x.ErrorObj)
				}
			case socketmode.EventTypeEventsAPI:
				// Slack waits three seconds only, so the answer goes first.
				if err := client.AckCtx(ctx, e.Request.EnvelopeID, nil); err != nil {
					return err
				}
				if x, ok := e.Data.(slackevents.EventsAPIEvent); ok {
					if err := c.receive(ctx, sink, x.InnerEvent.Data); err != nil {
						return err
					}
				}
			}
		}
	}
}

func timeOf(ts string) time.Time {
	seconds, part, _ := strings.Cut(ts, ".")
	s, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return time.Now()
	}
	us, _ := strconv.ParseInt(part, 10, 64)
	return time.Unix(s, us*1000)
}

func (c *Connector) receive(ctx context.Context, sink connector.Sink, data any) error {
	var event connector.Event
	switch e := data.(type) {
	case *slackevents.MessageEvent:
		switch e.SubType {
		case slack.MsgSubTypeMessageChanged:
			if e.Message == nil || e.Message.Edited == nil {
				return nil // For example a new preview of a link.
			}
			text, mentions, err := c.text(ctx, e.Message.Text)
			if err != nil {
				return err
			}
			event = connector.MessageEdited{ConversationID: e.Channel, ExternalID: e.Message.Timestamp, Body: text, Mentions: mentions, At: timeOf(e.EventTimeStamp)}
		case slack.MsgSubTypeMessageDeleted:
			event = connector.MessageDeleted{ConversationID: e.Channel, ExternalID: e.DeletedTimeStamp, At: timeOf(e.EventTimeStamp)}
		default:
			if e.Message == nil {
				return nil
			}
			return c.deliverMessage(ctx, sink, e.Channel, *e.Message, "")
		}
	case *slackevents.ReactionAddedEvent:
		return c.reaction(ctx, sink, e.Item, e.User, e.Reaction, e.EventTimestamp, false)
	case *slackevents.ReactionRemovedEvent:
		return c.reaction(ctx, sink, e.Item, e.User, e.Reaction, e.EventTimestamp, true)
	default:
		return nil
	}
	return connector.Deliver(ctx, sink, event)
}

func (c *Connector) reaction(ctx context.Context, sink connector.Sink, item slackevents.Item, user, name, at string, removed bool) error {
	if item.Type != "message" {
		return nil
	}
	e := connector.ReactionChanged{ConversationID: item.Channel, ExternalID: item.Timestamp, Emoji: emojiOf(name), Removed: removed, At: timeOf(at)}
	if user != c.self {
		from, err := c.user(ctx, user)
		if err != nil {
			return err
		}
		e.From = &from
	}
	return connector.Deliver(ctx, sink, e)
}

// normal holds the kinds of messages that a person writes.
var normal = []string{"", slack.MsgSubTypeFileShare, slack.MsgSubTypeThreadBroadcast, slack.MsgSubTypeMeMessage}

func (c *Connector) deliverMessage(ctx context.Context, sink connector.Sink, channel string, m slack.Msg, lastRead string) error {
	if !slices.Contains(normal, m.SubType) || m.User == "" || m.BotID != "" && m.User != c.self {
		return nil
	}
	conv, err := c.conversation(ctx, channel)
	if err != nil {
		return err
	}
	body, mentions, err := c.text(ctx, m.Text)
	if err != nil {
		return err
	}
	e := connector.MessageReceived{
		Conversation: conv, ExternalID: m.Timestamp, Body: body, At: timeOf(m.Timestamp),
		InChat: m.SubType == slack.MsgSubTypeThreadBroadcast, Mentioned: connector.ForOwner(mentions), Mentions: mentions,
		Seen: lastRead != "" && m.Timestamp <= lastRead,
	}
	if m.ThreadTimestamp != m.Timestamp {
		e.ReplyTo = m.ThreadTimestamp
	}
	if m.User != c.self {
		sender, err := c.user(ctx, m.User)
		if err != nil {
			return err
		}
		e.Sender = &sender
	}
	for _, f := range m.Files {
		if f.URLPrivateDownload == "" {
			continue // Another program holds the file, or somebody deleted it.
		}
		e.Files = append(e.Files, connector.File{
			Name: f.Name, MediaType: f.Mimetype, Size: int64(f.Size),
			Duration: time.Duration(f.DurationMs) * time.Millisecond, Remote: f.URLPrivateDownload,
		})
	}
	if e.Body == "" && len(e.Files) == 0 {
		e.Body = "[This message is only in Slack]"
	}
	if err := connector.Deliver(ctx, sink, e); err != nil || len(m.Reactions) == 0 {
		return err
	}
	return c.oldReactions(ctx, sink, channel, m)
}

// oldReactions gives the reactions that a message has already. Slack does not
// tell their time. It counts all the people, and can name only some of them.
func (c *Connector) oldReactions(ctx context.Context, sink connector.Sink, channel string, m slack.Msg) error {
	item := slackevents.Item{Type: "message", Channel: channel, Timestamp: m.Timestamp}
	counts := map[string]int{}
	for _, r := range m.Reactions {
		counts[emojiOf(r.Name)] += r.Count
		for _, user := range r.Users {
			if err := c.reaction(ctx, sink, item, user, r.Name, m.Timestamp, false); err != nil {
				return err
			}
		}
	}
	return connector.Deliver(ctx, sink, connector.ReactionsCounted{ConversationID: channel, ExternalID: m.Timestamp, Counts: counts})
}

func (c *Connector) text(ctx context.Context, s string) (string, []connector.Mention, error) {
	var first error
	out, mentions := readText(s, func(id string) string {
		u, err := c.user(ctx, id)
		if err != nil && first == nil {
			first = err
		}
		return u.Name
	})
	for i, m := range mentions {
		mentions[i].Owner = m.Address == c.self && !m.Everyone
	}
	return out, mentions, first
}

func (c *Connector) user(ctx context.Context, id string) (connector.Contact, error) {
	c.mu.Lock()
	known, ok := c.users[id]
	c.mu.Unlock()
	if ok {
		return known, nil
	}
	u, err := patient(ctx, func() (*slack.User, error) { return c.api.GetUserInfoContext(ctx, id) })
	contact := connector.Contact{Address: id, Name: id}
	var refused slack.SlackErrorResponse
	switch {
	case errors.As(err, &refused): // For example a person of a different company.
	case err != nil:
		return contact, err
	default:
		contact.Email, contact.Phone = u.Profile.Email, u.Profile.Phone
		for _, name := range []string{u.Profile.DisplayName, u.Profile.RealName, u.RealName, u.Name} {
			if name != "" {
				contact.Name = name
				break
			}
		}
	}
	c.mu.Lock()
	c.users[id] = contact
	c.mu.Unlock()
	return contact, nil
}

func (c *Connector) conversation(ctx context.Context, id string) (connector.Conversation, error) {
	c.mu.Lock()
	known, ok := c.chats[id]
	c.mu.Unlock()
	if ok {
		return known, nil
	}
	ch, err := patient(ctx, func() (*slack.Channel, error) {
		return c.api.GetConversationInfoContext(ctx, &slack.GetConversationInfoInput{ChannelID: id})
	})
	if err != nil {
		return known, explain(err)
	}
	conv := connector.Conversation{ID: id}
	if ch.IsIM {
		peer, err := c.user(ctx, ch.User)
		if err != nil {
			return conv, err
		}
		conv.Peer = &peer
	} else {
		if !ch.IsMpIM {
			conv.Title = "#" + ch.Name
		}
		// A large channel has thousands of people, and the first ones are enough.
		people, err := patient(ctx, func() ([]string, error) {
			list, next, err := c.api.GetUsersInConversationContext(ctx, &slack.GetUsersInConversationParameters{ChannelID: id, Limit: 50})
			conv.Partial = next != ""
			return list, err
		})
		if err != nil {
			return conv, explain(err)
		}
		people = slices.DeleteFunc(people, func(p string) bool { return p == c.self })
		if conv.Members, err = c.people(ctx, people); err != nil {
			return conv, err
		}
	}
	c.mu.Lock()
	c.chats[id] = conv
	c.mu.Unlock()
	return conv, nil
}

// people returns the contacts in the same order. It asks for some people at
// the same time, because the caller reads no other event during this.
func (c *Connector) people(ctx context.Context, ids []string) ([]connector.Contact, error) {
	out, problems := make([]connector.Contact, len(ids)), make([]error, len(ids))
	free := make(chan struct{}, together)
	var all sync.WaitGroup
	for i, id := range ids {
		free <- struct{}{}
		all.Go(func() {
			defer func() { <-free }()
			out[i], problems[i] = c.user(ctx, id)
		})
	}
	all.Wait()
	return out, errors.Join(problems...)
}

// directChats returns all the direct conversations and the groups. Slack gives
// them in pages, and not by the time of the last message.
func (c *Connector) directChats(ctx context.Context) ([]slack.Channel, error) {
	var all []slack.Channel
	for cursor := ""; ; {
		type page struct {
			list []slack.Channel
			next string
		}
		p, err := patient(ctx, func() (page, error) {
			list, next, err := c.api.GetConversationsForUserContext(ctx, &slack.GetConversationsForUserParameters{
				Types: []string{"im", "mpim"}, Limit: 200, ExcludeArchived: true, Cursor: cursor,
			})
			return page{list, next}, err
		})
		if err != nil {
			return nil, err
		}
		if all, cursor = append(all, p.list...), p.next; cursor == "" {
			return all, nil
		}
	}
}

// readHistory gives the last messages of the direct conversations and of the
// groups. The channels start with their next message, because they can be very
// large. It reads each chat: a chat that it skips never gets the messages that
// came while Tutti was off.
func (c *Connector) readHistory(ctx context.Context, sink connector.Sink) error {
	chats, err := c.directChats(ctx)
	if err != nil {
		return explain(err)
	}
	oldest := fmt.Sprintf("%d.000000", time.Now().Add(-c.Age()).Unix())
	for _, ch := range chats {
		page, err := patient(ctx, func() (*slack.GetConversationHistoryResponse, error) {
			return c.api.GetConversationHistoryContext(ctx, &slack.GetConversationHistoryParameters{ChannelID: ch.ID, Limit: maxHistory, Oldest: oldest})
		})
		if err != nil {
			return explain(err)
		}
		if len(page.Messages) == 0 {
			continue
		}
		info, err := patient(ctx, func() (*slack.Channel, error) {
			return c.api.GetConversationInfoContext(ctx, &slack.GetConversationInfoInput{ChannelID: ch.ID})
		})
		if err != nil {
			return explain(err)
		}
		if err := c.deliverPage(ctx, sink, ch.ID, page.Messages, info.LastRead); err != nil {
			return err
		}
	}
	return nil
}

// deliverPage gives messages with their threads.
func (c *Connector) deliverPage(ctx context.Context, sink connector.Sink, channel string, page []slack.Message, lastRead string) error {
	for _, m := range slices.Backward(page) { // The oldest first.
		all := []slack.Message{m}
		if m.ReplyCount > 0 {
			var err error
			all, err = patient(ctx, func() ([]slack.Message, error) {
				list, _, _, err := c.api.GetConversationRepliesContext(ctx, &slack.GetConversationRepliesParameters{
					ChannelID: channel, Timestamp: m.Timestamp, Limit: maxHistory,
				})
				return list, err
			})
			if err != nil {
				return explain(err)
			}
		}
		for _, x := range all {
			if err := c.deliverMessage(ctx, sink, channel, x.Msg, lastRead); err != nil {
				return err
			}
		}
	}
	return nil
}

// Older implements connector.Historian.
func (c *Connector) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	page, err := patient(ctx, func() (*slack.GetConversationHistoryResponse, error) {
		return c.api.GetConversationHistoryContext(ctx, &slack.GetConversationHistoryParameters{
			ChannelID: conversationID, Limit: maxHistory, Latest: fmt.Sprintf("%d.%06d", before.At.Unix(), before.At.Nanosecond()/1000),
		})
	})
	if err != nil {
		return connector.Page{}, explain(err)
	}
	var out connector.Page
	out.Events, err = connector.Collect(func(sink connector.Sink) error {
		return c.deliverPage(ctx, sink, conversationID, page.Messages, "")
	})
	if n := len(page.Messages); n > 0 && page.HasMore {
		first := page.Messages[n-1].Timestamp
		out.Next = &connector.Place{ID: first, At: timeOf(first)}
	}
	return out, err
}
