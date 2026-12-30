package main

import (
	"context"
	"net/http"

	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/instameow"
	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/graphql"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"

	"github.com/tomMoulard/tutti/bridges/internal/meta"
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
	SetUserBlocked(ctx context.Context, user string, blocked bool) error
}

type handler = func(context.Context, slidetypes.ClientEvent) error

// client adds the files to the client of the library.
type client struct {
	*instameow.Client
	meta.Files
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

func newClient(jar *cookies.Cookies, h handler, transport http.RoundTripper) client {
	c := instameow.NewClient(instameow.ClientParams{Cookies: jar, Log: zerolog.Nop(), EventHandler: h})
	return client{c, meta.Use(c.GetHTTP(), transport, func(ctx context.Context) error {
		_, err := c.ReloadIndex(ctx)
		return err
	})}
}
