package main

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

// maxAbout is the limit of Signal for the text below the name.
const maxAbout = 140

var (
	_ connector.TimerSetter = (*signal)(nil)
	_ connector.Blocker     = (*signal)(nil)
	_ connector.Profiler    = (*signal)(nil)
)

// SetTimer implements connector.TimerSetter.
func (s *signal) SetTimer(ctx context.Context, conversationID string, timer time.Duration) error {
	seconds := int64(timer.Seconds())
	if group, ok := strings.CutPrefix(conversationID, groupPrefix); ok {
		return s.call(ctx, "updateGroup", map[string]any{"groupId": group, "expiration": seconds}, nil)
	}
	return s.call(ctx, "updateContact", map[string]any{"recipient": conversationID, "expiration": seconds}, nil)
}

// timer returns the timer that signal-cli gives to a message of this device. It
// returns false when signal-cli does not know it.
func (s *signal) timer(ctx context.Context, conversationID string) (time.Duration, bool) {
	var found []struct{ MessageExpirationTime int64 }
	method, params := "listContacts", map[string]any{"recipient": []string{conversationID}, "allRecipients": true}
	if group, ok := strings.CutPrefix(conversationID, groupPrefix); ok {
		method, params = "listGroups", map[string]any{"groupId": []string{group}}
	}
	if err := s.call(ctx, method, params, &found); err != nil || len(found) == 0 {
		return 0, false
	}
	return time.Duration(found[0].MessageExpirationTime) * time.Second, true
}

// SetBlocked implements connector.Blocker.
func (s *signal) SetBlocked(ctx context.Context, address string, blocked bool) error {
	id, err := s.OpenDirect(ctx, address)
	if err != nil {
		return err
	}
	method := "unblock"
	if blocked {
		method = "block"
	}
	return s.call(ctx, method, map[string]any{"recipient": []string{id}}, nil)
}

// Blocked implements connector.Blocker.
func (s *signal) Blocked(ctx context.Context) ([]connector.Contact, error) {
	var found []person
	if err := s.call(ctx, "listContacts", map[string]any{"allRecipients": true, "blocked": true}, &found); err != nil {
		return nil, err
	}
	var out []connector.Contact
	for _, p := range found {
		s.remember(cmp.Or(p.UUID, p.Number), p.Number, p.name())
		out = append(out, s.contact(ctx, cmp.Or(p.UUID, p.Number)))
	}
	return out, nil
}

// Profile implements connector.Profiler.
func (s *signal) Profile(ctx context.Context) (connector.Profile, error) {
	out := connector.Profile{CanName: true, CanStatus: true, CanPhoto: true, MaxStatus: maxAbout}
	var found []person
	if err := s.call(ctx, "listContacts", map[string]any{"recipient": []string{s.own}, "allRecipients": true}, &found); err != nil {
		return out, err
	}
	if len(found) > 0 {
		out.Name = strings.TrimSpace(found[0].Profile.GivenName + " " + found[0].Profile.FamilyName)
		out.Status = found[0].Profile.About
	}
	photo, err := s.Photo(ctx, connector.PhotoRequest{Address: s.own})
	out.Photo = photo.Data
	return out, err
}

// SetProfile implements connector.Profiler. signal-cli reads the photo from a
// file.
func (s *signal) SetProfile(ctx context.Context, c connector.ProfileChange) error {
	params := map[string]any{}
	if c.Name != nil {
		params["givenName"], params["familyName"], _ = strings.Cut(strings.TrimSpace(*c.Name), " ")
	}
	if c.Status != nil {
		params["about"] = *c.Status
	}
	switch {
	case c.Photo == nil:
	case len(*c.Photo) == 0:
		params["removeAvatar"] = true
	default:
		dir, err := os.MkdirTemp("", "tutti-signal-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir) //nolint:errcheck // The system removes it later.
		file := filepath.Join(dir, "photo.jpg")
		if err := os.WriteFile(file, *c.Photo, 0o600); err != nil {
			return err
		}
		params["avatar"] = file
	}
	return s.call(ctx, "updateProfile", params, nil)
}
