package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/instameow"
	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/graphql"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"

	"github.com/tomMoulard/tutti/internal/connector"
)

// site is the part of the library that the connector uses. A test replaces it.
type site interface {
	LoadIndex(ctx context.Context) (*types.PolarisViewer, *slidetypes.Mailbox, error)
	GetOwnFBID() int64
	Connect(ctx context.Context)
	Disconnect()
	PaginateMailbox(ctx context.Context, r *slidetypes.PaginateMailboxRequest) (*slidetypes.PaginateMailboxResponse, error)
	PaginateMessages(ctx context.Context, r *slidetypes.PaginateMessagesRequest) (*slidetypes.PaginateMessagesResponse, error)
	GetThread(ctx context.Context, r *slidetypes.GetThreadInfoRequest) (*slidetypes.ThreadInfoResponse, error)
	FetchThreadID(ctx context.Context, key int64) (*instameow.ThreadIGIDs, error)
	GetUserForNewDM(ctx context.Context, id int64) (*slidetypes.UserInfoResponse, error)
	SendMessage(ctx context.Context, r *slidetypes.SendTextRequest) (*slidetypes.SendTextResponse, error)
	SendMedia(ctx context.Context, r *slidetypes.SendMediaRequest) (*slidetypes.SendMediaResponse, error)
	EditMessage(ctx context.Context, r *slidetypes.EditMessageRequest) (*slidetypes.EditMessageResponse, error)
	UnsendMessage(ctx context.Context, r *slidetypes.UnsendMessageRequest) (*slidetypes.UnsendMessageResponse, error)
	SendReaction(ctx context.Context, r *slidetypes.CreateReactionRequest) (*slidetypes.SendReactionResponse, error)
	MarkRead(ctx context.Context, r *slidetypes.MarkReadRequest) (*slidetypes.MarkReadResponse, error)
	SetTyping(ctx context.Context, thread string, typing bool) error
	AcceptMessageRequest(ctx context.Context, r *slidetypes.AcceptMessageRequestRequest) (*slidetypes.AcceptMessageRequestResponse, error)
	CreateGroup(ctx context.Context, r *slidetypes.CreateGroupRequest) (*slidetypes.CreateGroupResponse, error)
	EditGroupTitle(ctx context.Context, thread, title string) error
	AddMembers(ctx context.Context, r *slidetypes.AddMembersRequest) (*slidetypes.AddMembersResponse, error)
	RemoveMember(ctx context.Context, r *slidetypes.RemoveMemberRequest) (*slidetypes.RemoveMemberResponse, error)
	LeaveGroup(ctx context.Context, r *slidetypes.LeaveThreadRequest) (*slidetypes.LeaveThreadResponse, error)
	Upload(ctx context.Context, thread int64, f connector.File) (int64, error)
	Download(ctx context.Context, address string) ([]byte, error)
}

type handler = func(context.Context, slidetypes.ClientEvent) error

// client adds the files to the client of the library.
type client struct {
	*instameow.Client

	files *http.Client
}

var _ site = client{}

// The library repeats a request that fails. After a lost answer, the message
// can be on Instagram already, so Tutti sends these requests one time only.
func init() { //nolint:gochecknoinits // The library has no option for this.
	for _, name := range []string{"IGDirectTextSendMutation", "IGDirectMediaSendMutation", "useCreateOpenGroupThreadOffMsysMutation"} {
		doc := graphql.GraphQLDocs[name]
		doc.NoRetry = true
		graphql.GraphQLDocs[name] = doc
	}
}

func plainTransport() http.RoundTripper {
	return &http.Transport{Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: 20 * time.Second, IdleConnTimeout: 90 * time.Second, ForceAttemptHTTP2: true}
}

// newClient opens the library with a normal connection. The library imitates
// the encrypted connection of Chrome, to hide that it is not a browser. Tutti
// does not hide, so it replaces that part.
func newClient(jar *cookies.Cookies, h handler, transport http.RoundTripper) client {
	c := instameow.NewClient(instameow.ClientParams{Cookies: jar, Log: zerolog.Nop(), EventHandler: h})
	web := c.GetHTTP()
	web.SetTransportOverride(transport)
	web.HTTP.Timeout = 5 * time.Minute // A file can be large.
	web.GetWebsocketDialer().HTTPClient.Transport = transport
	return client{c, &http.Client{Transport: transport, Timeout: 5 * time.Minute}}
}

// Upload stores a file on Instagram. No person sees it before SendMedia.
func (c client) Upload(ctx context.Context, thread int64, f connector.File) (int64, error) {
	media := &httpclient.MercuryUploadMedia{Filename: url.PathEscape(f.Name), MimeType: f.MediaType, MediaData: f.Data, IsVoiceClip: f.Voice && f.MediaType == "audio/mp4"}
	res, err := c.GetHTTP().SendMercuryUploadRequest(ctx, thread, media)
	if errors.Is(err, types.ErrPleaseReloadPage) { // The keys of the page are too old.
		if _, err := c.ReloadIndex(ctx); err != nil {
			return 0, err
		}
		res, err = c.GetHTTP().SendMercuryUploadRequest(ctx, thread, media)
	}
	if err != nil {
		return 0, err
	}
	if data := res.Payload.RealMetadata; data != nil && data.GetFbId() != 0 {
		return data.GetFbId(), nil
	}
	return 0, errors.New("the file did not arrive on Instagram")
}

// Download gets a file without the cookies, because its address has the key.
func (c client) Download(ctx context.Context, address string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.files.Do(r)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxFile+1))
	if err == nil && len(data) > maxFile {
		err = errors.New("the file is too large")
	}
	return data, err
}
