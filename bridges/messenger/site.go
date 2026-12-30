package main

import (
	"context"
	"net/http"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/messagix"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/whatsmeow"
	armadillo "go.mau.fi/whatsmeow/proto"
	"go.mau.fi/whatsmeow/proto/waMediaTransport"
	"go.mau.fi/whatsmeow/proto/waMsgApplication"
	waStore "go.mau.fi/whatsmeow/store"
	watypes "go.mau.fi/whatsmeow/types"

	"github.com/tomMoulard/tutti/bridges/internal/meta"
	"github.com/tomMoulard/tutti/internal/connector"
)

// site is the part of the library for the website: the list of the chats, and
// the chats without encryption. A test replaces it.
type site interface {
	LoadMessagesPage(ctx context.Context) (types.UserInfo, *table.LSTable, error)
	Connect(ctx context.Context) error
	Disconnect()
	WaitUntilCanSendMessages(ctx context.Context, timeout time.Duration) error
	ExecuteTasks(ctx context.Context, tasks ...socket.Task) (*table.LSTable, error)
	ExecuteStatelessTask(ctx context.Context, task socket.Task) error
	PostHandlePublishResponse(t *table.LSTable)
	FetchMoreThreads(ctx context.Context, group int64) (*socket.KeyStoreData, *table.LSTable, error)
	GetCursor(group int64) string
	SetDevice(d *waStore.Device)
	RegisterE2EE(ctx context.Context, me int64) error
	Secret() (secret, error)
	FetchReceiverFetchMedia(ctx context.Context, id string) (*messagix.ReceiverFetchMedia, error)
	Upload(ctx context.Context, thread int64, f connector.File) (int64, error)
	Download(ctx context.Context, address string) ([]byte, error)
}

// secret is the part of the library for the encrypted chats.
type secret interface {
	AddEventHandlerWithSuccessStatus(h whatsmeow.EventHandlerWithSuccessStatus) uint32
	Connect() error
	Disconnect()
	SendFBMessage(ctx context.Context, to watypes.JID, m armadillo.RealMessageApplicationSub, about *waMsgApplication.MessageApplication_Metadata, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error)
	Upload(ctx context.Context, data []byte, kind whatsmeow.MediaType) (whatsmeow.UploadResponse, error)
	DownloadFB(ctx context.Context, f *waMediaTransport.WAMediaTransport_Integral, kind whatsmeow.MediaType) ([]byte, error)
	MarkRead(ctx context.Context, ids []string, at time.Time, chat, sender watypes.JID, extra ...watypes.ReceiptType) error
	SendChatPresence(ctx context.Context, chat watypes.JID, state watypes.ChatPresence, media watypes.ChatPresenceMedia) error
	UpdateGroupParticipants(ctx context.Context, chat watypes.JID, who []watypes.JID, action whatsmeow.ParticipantChange) ([]watypes.GroupParticipant, error)
	LeaveGroup(ctx context.Context, chat watypes.JID) error
}

type handler = func(context.Context, any)

// client adds the files and the encrypted chats to the client of the library.
type client struct {
	*messagix.Client
	meta.Files
}

var (
	_ site   = client{}
	_ secret = (*whatsmeow.Client)(nil)
)

func newClient(jar *cookies.Cookies, h handler, transport http.RoundTripper) client {
	c := messagix.NewClient(jar, zerolog.Nop(), &messagix.Config{})
	if h != nil {
		c.SetEventHandler(h)
	}
	return client{c, meta.Use(c.GetHTTP(), transport, func(ctx context.Context) error {
		_, _, err := c.LoadMessagesPage(ctx)
		return err
	})}
}

func (c client) Secret() (secret, error) {
	s, err := c.PrepareE2EEClient()
	if err != nil {
		return nil, err
	}
	// Messenger repeats an event until the hub accepts it.
	s.SynchronousAck, s.EnableDecryptedEventBuffer = true, true
	return s, nil
}
