package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	day = 24 * time.Hour
	// maxAbout is the limit of Telegram for the text below the name, without
	// Premium.
	maxAbout = 70
	// blockedPage is the largest page of the blocked people.
	blockedPage = 100
)

var (
	_ connector.TimerSetter = (*Connector)(nil)
	_ connector.Blocker     = (*Connector)(nil)
	_ connector.Watcher     = (*Connector)(nil)
	_ connector.Profiler    = (*Connector)(nil)
)

func ttl(seconds int) time.Duration { return time.Duration(seconds) * time.Second }

// request returns what a request about a person or a chat needs.
func (c *Connector) request(ctx context.Context, conversationID string) (*tg.Client, tg.InputPeerClass, error) {
	api, err := c.client(ctx)
	if err != nil {
		return nil, nil, err
	}
	peer, err := c.peer(conversationID)
	return api, peer, err
}

// SetTimer implements connector.TimerSetter.
func (c *Connector) SetTimer(ctx context.Context, conversationID string, timer time.Duration) error {
	api, peer, err := c.request(ctx, conversationID)
	if err != nil {
		return err
	}
	_, err = api.MessagesSetHistoryTTL(ctx, &tg.MessagesSetHistoryTTLRequest{Peer: peer, Period: int(timer.Seconds())})
	return err
}

// SetBlocked implements connector.Blocker.
func (c *Connector) SetBlocked(ctx context.Context, address string, blocked bool) error {
	api, err := c.client(ctx)
	if err != nil {
		return err
	}
	peer, err := c.peer(userPrefix + address)
	if err != nil {
		return fmt.Errorf("%w: %w", connector.ErrStranger, err)
	}
	if blocked {
		_, err = api.ContactsBlock(ctx, &tg.ContactsBlockRequest{ID: peer})
	} else {
		_, err = api.ContactsUnblock(ctx, &tg.ContactsUnblockRequest{ID: peer})
	}
	return err
}

// Blocked implements connector.Blocker.
func (c *Connector) Blocked(ctx context.Context) ([]connector.Contact, error) {
	api, err := c.client(ctx)
	if err != nil {
		return nil, err
	}
	var out []connector.Contact
	for offset := 0; ; offset += blockedPage {
		page, err := api.ContactsGetBlocked(ctx, &tg.ContactsGetBlockedRequest{Offset: offset, Limit: blockedPage})
		if err != nil {
			return nil, err
		}
		c.remember(page.GetUsers(), page.GetChats())
		for _, x := range page.GetBlocked() {
			if person, ok := x.PeerID.(*tg.PeerUser); ok {
				out = append(out, *c.user(person))
			}
		}
		if len(page.GetBlocked()) < blockedPage {
			return out, nil
		}
	}
}

// presenceOf returns what Telegram tells. For a person who hides the time, it
// tells only "recently" or "within a week".
func presenceOf(s tg.UserStatusClass, now time.Time) connector.Presence {
	switch s := s.(type) {
	case *tg.UserStatusOnline:
		until := time.Unix(int64(s.Expires), 0)
		if until.Before(now) {
			return connector.Presence{Known: true, LastSeen: until}
		}
		return connector.Presence{Known: true, Online: true}
	case *tg.UserStatusOffline:
		return connector.Presence{Known: true, LastSeen: time.Unix(int64(s.WasOnline), 0)}
	}
	return connector.Presence{}
}

// Presence implements connector.Watcher.
func (c *Connector) Presence(ctx context.Context, address string) (connector.Presence, error) {
	var none connector.Presence
	api, peer, err := c.request(ctx, userPrefix+address)
	if err != nil {
		return none, err
	}
	person, ok := peer.(*tg.InputPeerUser)
	if !ok {
		return none, nil
	}
	found, err := api.UsersGetUsers(ctx, []tg.InputUserClass{&tg.InputUser{UserID: person.UserID, AccessHash: person.AccessHash}})
	if err != nil || len(found) == 0 {
		return none, err
	}
	if u, ok := found[0].(*tg.User); ok {
		return presenceOf(u.Status, time.Now()), nil
	}
	return none, nil
}

// Profile implements connector.Profiler.
func (c *Connector) Profile(ctx context.Context) (connector.Profile, error) {
	out := connector.Profile{CanName: true, CanStatus: true, CanPhoto: true, MaxStatus: maxAbout}
	api, err := c.client(ctx)
	if err != nil {
		return out, err
	}
	full, err := api.UsersGetFullUser(ctx, &tg.InputUserSelf{})
	if err != nil {
		return out, err
	}
	c.remember(full.Users, full.Chats)
	out.Status = full.FullUser.About
	c.mu.Lock()
	self := c.self
	if u := c.users[self]; u != nil {
		out.Name = contact(u).Name
	}
	c.mu.Unlock()
	photo, err := c.Photo(ctx, connector.PhotoRequest{Address: strconv.FormatInt(self, 10)})
	out.Photo = photo.Data
	return out, err
}

// SetProfile implements connector.Profiler.
func (c *Connector) SetProfile(ctx context.Context, p connector.ProfileChange) error {
	api, err := c.client(ctx)
	if err != nil {
		return err
	}
	if p.Name != nil || p.Status != nil {
		r := &tg.AccountUpdateProfileRequest{}
		if p.Name != nil {
			first, last, _ := strings.Cut(strings.TrimSpace(*p.Name), " ")
			r.SetFirstName(first)
			r.SetLastName(last)
		}
		if p.Status != nil {
			r.SetAbout(*p.Status)
		}
		if _, err := api.AccountUpdateProfile(ctx, r); err != nil {
			return err
		}
	}
	switch {
	case p.Photo == nil:
		return nil
	case len(*p.Photo) == 0:
		_, err = api.PhotosUpdateProfilePhoto(ctx, &tg.PhotosUpdateProfilePhotoRequest{ID: &tg.InputPhotoEmpty{}})
		return err
	}
	file, err := uploader.NewUploader(api).FromBytes(ctx, "photo.jpg", *p.Photo)
	if err != nil {
		return err
	}
	r := &tg.PhotosUploadProfilePhotoRequest{}
	r.SetFile(file)
	_, err = api.PhotosUploadProfilePhoto(ctx, r)
	return err
}

// watch gives the news about the timers, the blocked people, and who is online.
func watch(d tg.UpdateDispatcher, sink connector.Sink) {
	d.OnPeerHistoryTTL(func(ctx context.Context, _ tg.Entities, u *tg.UpdatePeerHistoryTTL) error {
		return connector.Deliver(ctx, sink, connector.TimerChanged{ConversationID: conversationID(u.Peer), Timer: ttl(u.TTLPeriod), At: time.Now()})
	})
	d.OnPeerBlocked(func(ctx context.Context, _ tg.Entities, _ *tg.UpdatePeerBlocked) error {
		return connector.Deliver(ctx, sink, connector.BlocksChanged{})
	})
	d.OnUserStatus(func(ctx context.Context, _ tg.Entities, u *tg.UpdateUserStatus) error {
		return sink(ctx, connector.PresenceChanged{Address: strconv.FormatInt(u.UserID, 10), Presence: presenceOf(u.Status, time.Now())})
	})
}
