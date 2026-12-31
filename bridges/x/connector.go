package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-twitter/pkg/twittermeow"
	"go.mau.fi/mautrix-twitter/pkg/twittermeow/data/payload"
	"go.mau.fi/mautrix-twitter/pkg/twittermeow/data/response"
	"go.mau.fi/mautrix-twitter/pkg/twittermeow/methods"
	"go.mau.fi/util/variationselector"

	"github.com/tomMoulard/tutti/bridges/internal/web"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

const (
	maxText   = 10000
	maxUpload = 5 << 20
	maxFile   = 100 << 20
)

// wait is the time between two reads. The website waits as long.
func wait() time.Duration { return time.Minute + rand.N(time.Minute) } //nolint:gosec // This is not a secret.

type person struct{ name, photo string }

type xcom struct {
	connector.Period

	client *twittermeow.Client
	me     string
	save   func(json.RawMessage) error
	wait   func() time.Duration
	saved  string // The cookies that the hub has.

	cursor string           // The place in the list of the changes.
	asked  time.Time        // The last request for the changes.
	last   map[string]int64 // The newest event of each chat in the encrypted service.

	mu        sync.Mutex
	people    map[string]person
	chats     map[string]connector.Conversation
	encrypted map[string]bool
	sent      map[string]string // The Ref of each message, for the ID that Tutti gave it.
}

var (
	_ connector.Connector    = (*xcom)(nil)
	_ connector.Historian    = (*xcom)(nil)
	_ connector.Photographer = (*xcom)(nil)
)

func newConnector(client *twittermeow.Client, save func(json.RawMessage) error) *xcom {
	return &xcom{
		client: client, me: client.GetCurrentUserID(), save: save, wait: wait,
		people: map[string]person{}, chats: map[string]connector.Conversation{}, encrypted: map[string]bool{}, sent: map[string]string{},
	}
}

func (*xcom) Network() string { return "x" }

// Capabilities are the same as in bridge.Known.
func (*xcom) Capabilities() connector.Capabilities { return bridge.Capabilities("x") }

func (*xcom) PlaceCall(context.Context, string, string) error { return connector.ErrUnsupported }
func (*xcom) AnswerCall(context.Context, string) error        { return connector.ErrUnsupported }
func (*xcom) EndCall(context.Context, string) error           { return connector.ErrUnsupported }

// CreateGroup is not possible, because X encrypts each new group.
func (*xcom) CreateGroup(context.Context, string, []string) (string, error) {
	return "", connector.ErrUnsupported
}

// OpenDirect creates nothing on X. The address is the ID of a person, or a
// name with an "@".
func (x *xcom) OpenDirect(ctx context.Context, address string) (string, error) {
	id := address
	if _, err := strconv.ParseUint(address, 10, 64); err != nil {
		if id, err = x.find(ctx, strings.TrimPrefix(address, "@")); err != nil {
			return "", err
		}
	}
	res, err := x.client.GetDMPermissions(ctx, payload.GetDMPermissionsQuery{RecipientIDs: id, DMUsers: true})
	if err != nil {
		return "", explain(err)
	}
	if p := res.Permissions.GetPermissionsForUser(id); p == nil || !p.CanDM {
		return "", errors.New("this person does not accept your messages on X")
	}
	return chatID(methods.CreateConversationID([]string{id, x.me})), nil
}

func (x *xcom) find(ctx context.Context, name string) (string, error) {
	res, err := x.client.Search(ctx, payload.SearchQuery{Query: name, ResultType: payload.SEARCH_RESULT_TYPE_USERS})
	if err != nil {
		return "", explain(err)
	}
	for _, u := range res.Users {
		if strings.EqualFold(u.ScreenName, name) {
			x.meet(u.IDStr, u.Name, u.ProfileImageURLHTTPS)
			return u.IDStr, nil
		}
	}
	return "", fmt.Errorf("X has no person with the name @%s", name) //nolint:staticcheck // X is a name.
}

// refuseEncrypted stops a change of a chat that Tutti knows as encrypted.
func (x *xcom) refuseEncrypted(conversation string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.encrypted[conversation] {
		return errEncrypted
	}
	return nil
}

// writable refuses an encrypted chat, because the other person does not expect
// a message without encryption there. It asks X each time, because Tutti reads
// only the newest chats, and a chat can become encrypted at any moment.
func (x *xcom) writable(ctx context.Context, conversation string) error {
	if err := x.refuseEncrypted(conversation); err != nil {
		return err
	}
	res, err := x.client.GetConversationData(ctx, payload.NewInboxPageConversationDataQueryVariables(serviceID(conversation), false))
	if err != nil {
		return explain(err)
	}
	items := res.Data.GetInboxPageConversationData.Items
	if items == nil { // An empty list tells that the encrypted service does not have this chat.
		return errUnknown
	}
	for _, item := range items {
		if item.ConversationUnavailable {
			return errUnknown
		}
		x.learn(conversation, item)
	}
	return x.refuseEncrypted(conversation)
}

func (x *xcom) Send(ctx context.Context, m connector.Outgoing) (string, error) {
	if err := x.writable(ctx, m.ConversationID); err != nil {
		return "", err
	}
	if len([]rune(m.Body)) > maxText {
		return "", fmt.Errorf("a message on X has %d characters at most", maxText)
	}
	r := &payload.SendDirectMessagePayload{
		ConversationID: m.ConversationID, RequestID: uuid.NewString(), Text: m.Body, ReplyToDMID: m.ReplyTo, CardsPlatform: "Web-12", IncludeCards: 1,
	}
	if len(m.Files) > 0 {
		var err error
		if r.MediaID, err = x.upload(ctx, m.Files); err != nil {
			return "", err
		}
	}
	x.mu.Lock()
	x.sent[r.RequestID] = m.Ref // The echo can arrive before the answer.
	x.mu.Unlock()
	res, err := x.client.SendDirectMessage(ctx, r)
	if err != nil {
		return "", refusal(err)
	}
	for _, e := range events(res) {
		if m := e.message(); m != nil && m.RequestID == r.RequestID {
			return idOf(m), nil
		}
	}
	return "", errLost
}

// refusal returns the reason of X. Without a reason, the message can be on its way.
func refusal(err error) error {
	var refused *twittermeow.TwitterErrors
	if errors.As(err, &refused) && refused.StatusCode < http.StatusInternalServerError || errors.Is(err, twittermeow.ErrRatelimitExceeded) {
		return explain(err)
	}
	return errLost
}

// upload does not accept a GIF or a video. The library waits without an end
// when X cannot read one of them.
func (x *xcom) upload(ctx context.Context, files []connector.File) (string, error) {
	f := files[0]
	switch {
	case len(files) > 1:
		return "", errors.New("a message on X has one picture at most")
	case !slices.Contains([]string{"image/jpeg", "image/png", "image/webp"}, f.MediaType):
		return "", fmt.Errorf("Tutti sends only JPEG, PNG, and WebP pictures to X, and no %s", f.MediaType) //nolint:staticcheck // Tutti is a name.
	case len(f.Data) > maxUpload:
		return "", errors.New("a picture on X has 5 MB at most: send a smaller one")
	}
	res, err := x.client.UploadMedia(ctx, &payload.UploadMediaQuery{MediaType: f.MediaType, MediaCategory: payload.MEDIA_CATEGORY_DM_IMAGE}, f.Data)
	if err != nil {
		return "", explain(err)
	}
	return res.MediaIDString, nil
}

func (x *xcom) React(ctx context.Context, r connector.Reaction) error {
	if err := x.writable(ctx, r.ConversationID); err != nil {
		return err
	}
	res, err := x.client.React(ctx, &payload.ReactionActionPayload{
		ConversationID: r.ConversationID, MessageID: r.ExternalID, ReactionTypes: []string{"Emoji"}, EmojiReactions: []string{variationselector.FullyQualify(r.Emoji)},
	}, r.Remove)
	if err != nil {
		return explain(err)
	}
	if strings.HasSuffix(res.Data.CreateDmReaction.Typename, "Failure") {
		return errors.New("X refused this reaction") //nolint:staticcheck // X is a name.
	}
	return nil
}

func (x *xcom) MarkRead(ctx context.Context, conversationID, externalID string) error {
	if err := x.refuseEncrypted(conversationID); err != nil {
		return err
	}
	return explain(x.client.MarkConversationRead(ctx, &payload.MarkConversationReadQuery{ConversationID: conversationID, LastReadEventID: externalID}))
}

func (x *xcom) Typing(ctx context.Context, conversationID string) error {
	if err := x.refuseEncrypted(conversationID); err != nil {
		return err
	}
	return explain(x.client.SendTypingNotification(ctx, conversationID))
}

// Download gets a file from X, and from no other server.
func (x *xcom) Download(ctx context.Context, remote string) ([]byte, error) {
	private := twittermeow.IsXURL(remote)
	if !private && !twittermeow.IsPublicCDNURL(remote) {
		return nil, errors.New("this file is not on a server of X")
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, remote, nil)
	if err != nil {
		return nil, err
	}
	if private {
		r.Header = x.client.GetBaseHeaders()
		r.Header.Set("Cookie", x.client.GetCookieString())
	}
	return web.Get(x.client.HTTP, r, maxFile)
}

// Photo implements connector.Photographer. The address of a photo is its version.
func (x *xcom) Photo(ctx context.Context, r connector.PhotoRequest) (connector.Photo, error) {
	if r.Address == "" { // X gives no photo of a group.
		return connector.Photo{}, nil
	}
	x.mu.Lock()
	version := x.people[r.Address].photo
	x.mu.Unlock()
	if version == "" {
		res, err := x.client.GetUsersByIdsForXChat(ctx, payload.NewGetUsersByIdsForXChatVariables([]string{r.Address}))
		if err != nil {
			return connector.Photo{}, explain(err)
		}
		for _, u := range res.Data.GetMemberResults.Results {
			if u.MemberResults != nil && u.MemberResults.Result != nil && u.MemberResults.Result.Avatar != nil {
				version = u.MemberResults.Result.Avatar.ImageURL
			}
		}
	}
	p := connector.Photo{Version: version}
	if version == "" || version == r.Version {
		return p, nil
	}
	var err error
	p.Data, err = x.Download(ctx, strings.Replace(version, "_normal.", "_400x400.", 1))
	return p, err
}

// Run implements connector.Connector. X has a live connection only for its
// encrypted service, so Tutti asks for the changes.
func (x *xcom) Run(ctx context.Context, sink connector.Sink) error {
	x.cursor, x.last = "", map[string]int64{}
	inbox, err := x.changes(ctx)
	if err != nil {
		return explain(err)
	}
	if err := connector.Deliver(ctx, sink, connector.Connected{}); err != nil {
		return err
	}
	for {
		if err := x.read(ctx, inbox, sink); err != nil {
			return explain(err)
		}
		if err := x.keepCookies(); err != nil {
			return err
		}
		select {
		case <-time.After(x.wait()):
		case <-ctx.Done():
			return ctx.Err()
		}
		if inbox, err = x.changes(ctx); err != nil {
			return explain(err)
		}
	}
}

// changes returns what is new in the chats without encryption. It is empty for
// an account that has only encrypted chats.
func (x *xcom) changes(ctx context.Context) (*response.TwitterInboxData, error) {
	query := payload.DMRequestQuery{}.Default()
	query.FilterLowQuality = false // The requests of new people are also messages.
	var inbox *response.TwitterInboxData
	var err error
	x.asked = time.Now()
	if query.Cursor = x.cursor; x.cursor == "" {
		var res *response.InboxInitialStateResponse
		if res, err = x.client.GetInitialInboxState(ctx, &query); err == nil {
			inbox = res.InboxInitialState
		}
	} else {
		var res *response.GetDMUserUpdatesResponse
		if res, err = x.client.GetDMUserUpdates(ctx, &query); err == nil {
			inbox = res.UserEvents
		}
	}
	if errors.Is(err, twittermeow.ErrNotActive) {
		return &response.TwitterInboxData{}, nil
	}
	if inbox == nil {
		inbox = &response.TwitterInboxData{}
	}
	x.cursor = cmp.Or(inbox.Cursor, x.cursor)
	return inbox, err
}

func (x *xcom) keepCookies() error {
	text, err := json.Marshal(x.client.GetCookies())
	if err != nil || string(text) == x.saved {
		return err
	}
	x.saved = string(text)
	return x.save(text)
}

// read gives the changes to the hub, and then the messages of the encrypted service.
func (x *xcom) read(ctx context.Context, inbox *response.TwitterInboxData, sink connector.Sink) error {
	for _, e := range x.convert(inbox) {
		if m, ok := e.(connector.MessageReceived); ok && x.Before(m.At) {
			continue
		}
		if err := connector.Deliver(ctx, sink, e); err != nil {
			return err
		}
	}
	page, err := x.client.GetInitialXChatPage(ctx, payload.NewInitialXChatPageQueryVariables(""))
	if err != nil {
		return err
	}
	for _, item := range page.Data.GetInboxPage.Items {
		for _, e := range x.service(item) {
			if x.Before(e.At) {
				continue
			}
			if err := connector.Deliver(ctx, sink, e); err != nil {
				return err
			}
		}
	}
	return nil
}

// noConversation is the error of X for a chat that is only in the encrypted service.
const noConversation = 279

// Older implements connector.Historian. An encrypted chat can have older
// messages without encryption.
func (x *xcom) Older(ctx context.Context, conversationID string, before connector.Place) (connector.Page, error) {
	var out connector.Page
	query := payload.DMRequestQuery{}.Default()
	query.MaxID = before.ID
	res, err := x.client.FetchConversationContext(ctx, conversationID, &query, payload.CONTEXT_FETCH_DM_CONVERSATION_HISTORY)
	if errors.Is(err, twittermeow.TwitterError{Code: noConversation}) {
		return out, nil
	}
	if err != nil || res.ConversationTimeline == nil {
		return out, explain(err)
	}
	for _, e := range x.convert(res.ConversationTimeline) {
		switch e := e.(type) {
		case connector.MessageReceived:
			if e.ExternalID != before.ID && !e.At.After(before.At) {
				e.Seen = true
				out.Events = append(out.Events, e)
				if out.Next == nil {
					out.Next = &connector.Place{ID: e.ExternalID, At: e.At}
				}
			}
		case connector.ReactionChanged:
			out.Events = append(out.Events, e)
		}
	}
	if res.ConversationTimeline.Status != "HAS_MORE" {
		out.Next = nil
	}
	return out, nil
}
