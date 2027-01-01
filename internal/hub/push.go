package hub

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/apple"
	"github.com/tomMoulard/tutti/internal/firebase"
	"github.com/tomMoulard/tutti/internal/store/db"
	"github.com/tomMoulard/tutti/internal/webpush"
)

// pushText is what the service worker of the page reads, see
// apps/client/public/notify.js. The apps of the phones read the same in
// Inbox.java and in Reader.swift.
type pushText struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Target string `json:"target"`
	Silent bool   `json:"silent"`
	// OwnSound means that an open page plays a sound of Tutti.
	OwnSound bool         `json:"ownSound"`
	Actions  []pushAction `json:"actions,omitempty"`
	// Local means not on the watch, and Public means that a locked phone shows
	// the text. Only the apps get them, because a browser has no such options.
	Local  bool `json:"local,omitempty"`
	Public bool `json:"public,omitempty"`
	// Test means that the device shows it also while the user looks at Tutti.
	Test bool `json:"test,omitempty"`
}

// What carries the notifications of a device that is not a browser.
const (
	byFirebase = "firebase"
	byApple    = "apple"
	byDirect   = "direct" // The app keeps a connection to this hub, see direct.go.
)

type pushAction struct {
	Action string `json:"action"`
	Title  string `json:"title"`
}

// pushActions has the names of src/notify.ts.
var pushActions = map[tuttiv1.BannerButton]pushAction{
	tuttiv1.BannerButton_BANNER_BUTTON_DRAFT:      {"draft", "Draft a reply"},
	tuttiv1.BannerButton_BANNER_BUTTON_ARCHIVE:    {"archive", "Archive"},
	tuttiv1.BannerButton_BANNER_BUTTON_READ:       {"read", "Mark as read"},
	tuttiv1.BannerButton_BANNER_BUTTON_REPLY:      {"reply", "Reply"},
	tuttiv1.BannerButton_BANNER_BUTTON_MUTE_HOUR:  {"mutehour", "Mute 1 hour"},
	tuttiv1.BannerButton_BANNER_BUTTON_ONLY_NAMED: {"onlynamed", "Only when named"},
}

// tell gives a notification to the open pages, and to the devices without one.
// The message ID is empty when the notification is not about one message.
func (h *Hub) tell(ctx context.Context, s *tuttiv1.Settings, e *tuttiv1.SubscribeResponse, messageID string) error {
	n := e.Notification
	n.Id = newID()
	h.bus.publish(e)
	if !n.Banner && !n.Phone {
		return nil // A sound only.
	}
	devices, err := h.q.ListPushDevices(ctx, db.ListPushDevicesParams{OwnerID: h.ownerID, After: time.Now().Add(-sessionTime)})
	if err != nil || len(devices) == 0 {
		return err
	}
	text := pushText{ID: n.Id, Title: cut(n.Title, 100), Body: cut(n.Body, 500), Silent: !n.Sound}
	x := s.Notifications
	text.OwnSound = x.GetSound() != tuttiv1.NotifySound_NOTIFY_SOUND_UNSPECIFIED || x.GetSoundByNetwork() || x.GetIgnoreDeviceQuiet()
	switch {
	case n.Summary:
		text.Target = "activity"
	case e.PersonId != "":
		text.Target = "personId/" + e.PersonId
	case e.TeamId != "":
		text.Target = "teamId/" + e.TeamId
	}
	if n.SpaceId != nil {
		text.Target += "/" + *n.SpaceId
	}
	for _, b := range bannerButtons(e, x) {
		text.Actions = append(text.Actions, pushActions[b])
	}
	data, err := json.Marshal(text)
	if err != nil {
		return err
	}
	text.Local, text.Public = !n.Watch, x.GetShowWhenLocked()
	for i, a := range text.Actions {
		// A press can be hours old, so it has the time that the notification
		// covers: see readTarget in src/notify.ts.
		if a != pushActions[tuttiv1.BannerButton_BANNER_BUTTON_DRAFT] && a != pushActions[tuttiv1.BannerButton_BANNER_BUTTON_REPLY] {
			text.Actions[i].Action = fmt.Sprintf("%s@%d", a.Action, n.At.AsTime().UnixMilli())
		}
	}
	short, err := json.Marshal(text)
	for err == nil && len(short) > min(firebase.MaxText, apple.MaxText) { // An app gets less text than a browser.
		text.Body = cut(text.Body, len([]rune(text.Body))*3/4)
		short, err = json.Marshal(text)
	}
	if err != nil {
		return err
	}
	for _, d := range devices {
		if d.Phone && n.Phone || !d.Phone && n.Banner {
			news := data
			if d.Service != "" {
				news = short
			}
			head := letterhead{text.Target, messageID}
			if d.Service == byDirect { // It does not wait for a network, and keeps the order.
				h.pushTo(ctx, d, head, news)
			} else {
				go h.pushTo(context.WithoutCancel(ctx), d, head, news) // Each sender has a time limit.
			}
		}
	}
	return nil
}

// bannerButtons returns the buttons that the notification can have. A hidden
// chat has none. In another space only "Reply" works, because it opens the chat.
// Nobody is named in the chat of one person.
func bannerButtons(e *tuttiv1.SubscribeResponse, x *tuttiv1.NotificationSettings) []tuttiv1.BannerButton {
	wanted := slices.Clone(x.GetButtons())
	if len(wanted) == 0 && !x.GetNoButtons() {
		wanted = []tuttiv1.BannerButton{tuttiv1.BannerButton_BANNER_BUTTON_DRAFT, tuttiv1.BannerButton_BANNER_BUTTON_ARCHIVE}
	}
	switch {
	case e.PersonId+e.TeamId == "":
		return nil
	case e.Notification.SpaceId != nil:
		return slices.DeleteFunc(wanted, func(b tuttiv1.BannerButton) bool { return b != tuttiv1.BannerButton_BANNER_BUTTON_REPLY })
	case e.TeamId == "":
		return slices.DeleteFunc(wanted, func(b tuttiv1.BannerButton) bool { return b == tuttiv1.BannerButton_BANNER_BUTTON_ONLY_NAMED })
	default:
		return wanted
	}
}

// letterhead is what a sender knows about a notification that it cannot read.
type letterhead struct{ target, messageID string }

// pushTo sends one time only, because a late notification is worse than none.
func (h *Hub) pushTo(ctx context.Context, d db.PushDevice, head letterhead, data []byte) {
	if err := h.deliver(ctx, d, head, data); err != nil {
		slog.Warn("a device did not get a notification", "error", err)
	}
}

// errGoneDevice means that the device wants no notification any more.
var errGoneDevice = errors.New("the device is gone")

// deliver gives a notification to the service of a device. A device that is
// gone leaves the list.
func (h *Hub) deliver(ctx context.Context, d db.PushDevice, head letterhead, data []byte) error {
	device := webpush.Device{Endpoint: d.Endpoint, Key: d.PublicKey, Auth: d.Auth}
	var err error
	switch {
	case d.Service == "":
		err = h.push.Send(ctx, device, data)
	case d.Service == byFirebase && h.firebase != nil:
		err = h.firebase.Send(ctx, device, data)
	case d.Service == byApple && h.apple != nil:
		err = h.apple.Send(ctx, device, head.target, data)
	case d.Service == byDirect:
		err = h.lines.send(d.SessionHash, device, head.messageID, data)
	default: // The server lost its account at Firebase, or its key of Apple.
		err = fmt.Errorf("the server cannot send with %s any more", d.Service)
	}
	if errors.Is(err, webpush.ErrGone) || errors.Is(err, firebase.ErrGone) || errors.Is(err, apple.ErrGone) {
		gone := db.DeleteGonePushDeviceParams{OwnerID: h.ownerID, Endpoint: d.Endpoint}
		return cmp.Or(h.q.DeleteGonePushDevice(ctx, gone), errGoneDevice)
	}
	var u *url.Error // Its text has the secret address of the browser.
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

// cut shortens a text to a number of characters.
func cut(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return string(r[:most-1]) + "…"
	}
	return s
}

// GetPushKey implements the API.
func (h *Hub) GetPushKey(context.Context, *tuttiv1.GetPushKeyRequest) (*tuttiv1.GetPushKeyResponse, error) {
	return &tuttiv1.GetPushKeyResponse{Key: h.push.PublicKey(), Firebase: h.firebase != nil, FirebaseProject: h.firebase.Project(), Apple: h.apple != nil}, nil
}

// SavePush implements the API.
func (h *Hub) SavePush(ctx context.Context, r *tuttiv1.SavePushRequest) (*tuttiv1.SavePushResponse, error) {
	d := webpush.Device{Endpoint: r.Endpoint, Key: r.Key, Auth: r.Auth}
	service, check := "", webpush.Device.Check
	switch {
	case r.FirebaseId != "" && h.firebase == nil:
		return nil, invalid("this server has no Firebase, so it cannot send to the Android app")
	case r.AppleToken != "" && h.apple == nil:
		return nil, invalid("this server has no key of Apple, so it cannot send to the iPhone app")
	case r.FirebaseId != "":
		service, check, d.Endpoint = byFirebase, firebase.Check, r.FirebaseId
	case r.AppleToken != "":
		service, check, d.Endpoint = byApple, apple.Check, r.AppleToken
	case r.DirectAddress != "":
		service, check, d.Endpoint = byDirect, checkDirect, r.DirectAddress
	}
	if err := check(d); err != nil {
		return nil, invalid("%v", err)
	}
	if service == byDirect {
		d.Endpoint = hashAddress(d.Endpoint)
	}
	session := hashToken(visitorOf(ctx).token)
	removed := false
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		allowed, err := q.AllowPush(ctx, db.AllowPushParams{TokenHash: session, OwnerID: h.ownerID, Asked: r.Asked})
		if removed = allowed == 0; err != nil || removed {
			return err
		}
		if err := q.ForgetPushAddress(ctx, d.Endpoint); err != nil {
			return err
		}
		return q.SavePushDevice(ctx, db.SavePushDeviceParams{
			Endpoint: d.Endpoint, PublicKey: d.Key, Auth: d.Auth, Phone: r.Phone || service != "", Service: service, SessionHash: session, OwnerID: h.ownerID,
		})
	})
	if err == nil && !removed {
		h.lines.keepOnly(session, d.Endpoint)
	}
	return &tuttiv1.SavePushResponse{Removed: removed}, err
}

// RemovePush implements the API.
func (h *Hub) RemovePush(ctx context.Context, r *tuttiv1.RemovePushRequest) (*tuttiv1.RemovePushResponse, error) {
	var session []byte
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) (err error) {
		session, err = q.RemovePushSession(ctx, db.RemovePushSessionParams{OwnerID: h.ownerID, SessionID: r.DeviceId, Current: hashToken(visitorOf(ctx).token)})
		if errors.Is(err, pgx.ErrNoRows) && r.DeviceId == "" {
			return nil // A program without a session gets no notifications.
		}
		if err != nil {
			return found(err, "device")
		}
		return q.DeletePushDevice(ctx, db.DeletePushDeviceParams{OwnerID: h.ownerID, SessionHash: session})
	})
	if err == nil {
		h.lines.keepOnly(session, "")
	}
	return &tuttiv1.RemovePushResponse{}, err
}

// ListPushDevices implements the API.
func (h *Hub) ListPushDevices(ctx context.Context, _ *tuttiv1.ListPushDevicesRequest) (*tuttiv1.ListPushDevicesResponse, error) {
	now := hashToken(visitorOf(ctx).token)
	rows, err := h.q.ListPushSessions(ctx, db.ListPushSessionsParams{OwnerID: h.ownerID, After: time.Now().Add(-sessionTime), Current: now})
	res := &tuttiv1.ListPushDevicesResponse{}
	for _, x := range rows {
		res.Devices = append(res.Devices, &tuttiv1.PushDevice{Id: x.ID, Name: x.Device, Current: bytes.Equal(x.TokenHash, now), LastSeen: timestamppb.New(x.SeenAt)})
	}
	return res, err
}

// TestPush implements the API.
func (h *Hub) TestPush(ctx context.Context, r *tuttiv1.TestPushRequest) (*tuttiv1.TestPushResponse, error) {
	d, err := h.q.GetPushDevice(ctx, db.GetPushDeviceParams{OwnerID: h.ownerID, SessionID: r.DeviceId, After: time.Now().Add(-sessionTime)})
	if err != nil {
		return nil, found(err, "device")
	}
	data, err := json.Marshal(pushText{ID: newID(), Title: "Tutti", Body: "This is a test. Your notifications arrive.", Test: true})
	if err != nil {
		return nil, err
	}
	switch err := h.deliver(ctx, d, letterhead{}, data); {
	case errors.Is(err, errGoneDevice):
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("this device takes no notifications any more, so it left the list"))
	case err != nil:
		slog.Warn("a device did not get a test", "error", err)
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("the service of this device did not take the test"))
	}
	return &tuttiv1.TestPushResponse{}, nil
}
