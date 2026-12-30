package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
)

// maxAbout is the limit of WhatsApp for the text below the name.
const maxAbout = 139

var (
	_ connector.TimerSetter = (*whatsApp)(nil)
	_ connector.Blocker     = (*whatsApp)(nil)
	_ connector.Profiler    = (*whatsApp)(nil)
)

func (c client) pushName() string { return c.Store.PushName }

func (c client) setPushName(ctx context.Context, name string) error {
	return c.SendAppState(ctx, appstate.BuildSettingPushName(name))
}

// parseAddress returns the ID of a person: a phone number, or a hidden ID.
func parseAddress(address string) (types.JID, error) {
	if strings.Contains(address, "@") {
		return types.ParseJID(address)
	}
	return types.NewJID(strings.TrimPrefix(address, "+"), types.DefaultUserServer), nil
}

// expire gives a message the timer of its conversation. The devices of the
// other people delete it at the end of this time.
func expire(info *waE2E.ContextInfo, timer time.Duration) *waE2E.ContextInfo {
	if timer <= 0 {
		return info
	}
	if info == nil {
		info = &waE2E.ContextInfo{}
	}
	info.Expiration = proto.Uint32(uint32(timer.Seconds()))
	return info
}

func timerOf(seconds uint32) time.Duration { return time.Duration(seconds) * time.Second }

// SetTimer implements connector.TimerSetter.
func (w *whatsApp) SetTimer(ctx context.Context, conversationID string, timer time.Duration) error {
	chat, err := types.ParseJID(conversationID)
	if err != nil {
		return err
	}
	if err := w.ready(ctx); err != nil {
		return err
	}
	return w.phone.SetDisappearingTimer(ctx, chat, timer, time.Now())
}

// groupTimer tells a change of the timer of a group.
func groupTimer(e *events.GroupInfo) []connector.Event {
	if e.Ephemeral == nil {
		return nil
	}
	out := connector.TimerChanged{ConversationID: e.JID.String(), At: e.Timestamp}
	if e.Ephemeral.IsEphemeral {
		out.Timer = timerOf(e.Ephemeral.DisappearingTimer)
	}
	return []connector.Event{out}
}

// SetBlocked implements connector.Blocker.
func (w *whatsApp) SetBlocked(ctx context.Context, address string, blocked bool) error {
	jid, err := parseAddress(address)
	if err != nil {
		return err
	}
	if err := w.ready(ctx); err != nil {
		return err
	}
	action := events.BlocklistChangeActionUnblock
	if blocked {
		action = events.BlocklistChangeActionBlock
	}
	_, err = w.phone.UpdateBlocklist(ctx, jid, action, "")
	return err
}

// Blocked implements connector.Blocker.
func (w *whatsApp) Blocked(ctx context.Context) ([]connector.Contact, error) {
	if err := w.ready(ctx); err != nil {
		return nil, err
	}
	list, err := w.phone.GetBlocklist(ctx, "")
	if err != nil {
		return nil, err
	}
	var out []connector.Contact
	for _, x := range list.Items {
		jid := x.PN
		if jid.IsEmpty() {
			jid = x.LID
		}
		out = append(out, w.contact(ctx, w.person(ctx, jid, x.PN), ""))
	}
	return out, nil
}

// Profile implements connector.Profiler.
func (w *whatsApp) Profile(ctx context.Context) (connector.Profile, error) {
	out := connector.Profile{CanName: true, CanStatus: true, CanPhoto: true, MaxStatus: maxAbout}
	if err := w.ready(ctx); err != nil {
		return out, err
	}
	me, _ := w.phone.own()
	found, err := w.phone.GetUserInfo(ctx, []types.JID{me})
	if err != nil {
		return out, err
	}
	out.Name, out.Status = w.phone.pushName(), found[me].Status
	photo, err := w.Photo(ctx, connector.PhotoRequest{Address: me.String()})
	out.Photo = photo.Data
	return out, err
}

// SetProfile implements connector.Profiler.
func (w *whatsApp) SetProfile(ctx context.Context, c connector.ProfileChange) error {
	if err := w.ready(ctx); err != nil {
		return err
	}
	if c.Name != nil {
		if err := w.phone.setPushName(ctx, *c.Name); err != nil {
			return err
		}
	}
	if c.Status != nil {
		if err := w.phone.SetStatusMessage(ctx, types.SetStatusInput{Text: c.Status}); err != nil {
			return err
		}
	}
	if c.Photo == nil {
		return nil
	}
	data := *c.Photo
	if len(data) == 0 {
		data = nil // This removes the photo.
	}
	// Without a group, the photo is the one of the owner.
	_, err := w.phone.SetGroupPhoto(ctx, types.EmptyJID, data)
	if errors.Is(err, whatsmeow.ErrInvalidImageFormat) {
		return errors.New("WhatsApp refuses this photo: use a different one")
	}
	return err
}
