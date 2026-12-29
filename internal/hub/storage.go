package hub

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	// oldCheck is the time between two searches for messages that are too old.
	oldCheck = time.Hour
	// minKeepDays protects the user from a mistake.
	minKeepDays = 30
	maxKeepDays = 3650
)

// GetStorage implements the API.
func (h *Hub) GetStorage(ctx context.Context, r *tuttiv1.GetStorageRequest) (*tuttiv1.GetStorageResponse, error) {
	messages, err := h.q.CountMessages(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	files, err := h.q.GetFileSpace(ctx, db.GetFileSpaceParams{OwnerID: h.ownerID, Accounts: h.links.ids()})
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.GetStorageResponse{Messages: messages, Files: files.Files, FileBytes: files.Bytes, FreeBytes: files.Free}
	if r.Check == nil {
		return res, nil
	}
	if err := checkKeepDays(r.Check.Days); err != nil {
		return nil, err
	}
	old, err := h.oldTimes(ctx, r.Check)
	if err != nil || old.latest().IsZero() {
		return res, err
	}
	ids, err := old.list(ctx, h.q, h.ownerID, nil)
	if err != nil {
		return nil, err
	}
	res.OldMessages = int64(len(ids))
	res.OldBytes, err = h.q.GetSpaceOfMessages(ctx, db.GetSpaceOfMessagesParams{OwnerID: h.ownerID, Messages: ids})
	return res, err
}

// CleanUpFiles implements the API. A file that only Tutti has always stays.
func (h *Hub) CleanUpFiles(ctx context.Context, _ *tuttiv1.CleanUpFilesRequest) (*tuttiv1.CleanUpFilesResponse, error) {
	accounts := h.links.ids()
	res := &tuttiv1.CleanUpFilesResponse{}
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		space, err := q.GetFileSpace(ctx, db.GetFileSpaceParams{OwnerID: h.ownerID, Accounts: accounts})
		if err != nil {
			return err
		}
		res.Bytes = space.Free
		blobs, err := q.ListFreeBlobs(ctx, db.ListFreeBlobsParams{OwnerID: h.ownerID, Accounts: accounts})
		if err != nil {
			return err
		}
		if err := q.ForgetBlobs(ctx, db.ForgetBlobsParams{OwnerID: h.ownerID, Blobs: blobs}); err != nil {
			return err
		}
		return q.DeleteBlobs(ctx, blobs)
	})
	return res, err
}

// oldTimes tells which messages are too old. A message from before the time of
// its rule goes away, and the zero time keeps all the messages.
type oldTimes struct {
	all             time.Time
	networks, chats map[string]time.Time
}

// before returns the time of one message. A chat wins over a network.
func (o oldTimes) before(network string, chats ...string) time.Time {
	for _, id := range chats {
		if at, ok := o.chats[id]; ok {
			return at
		}
	}
	if at, ok := o.networks[network]; ok {
		return at
	}
	return o.all
}

// latest is zero when the user keeps all the messages.
func (o oldTimes) latest() time.Time {
	at := o.all
	for _, times := range []map[string]time.Time{o.networks, o.chats} {
		for _, t := range times {
			if t.After(at) {
				at = t
			}
		}
	}
	return at
}

func (o oldTimes) list(ctx context.Context, q *db.Queries, ownerID string, most *int32) ([]string, error) {
	p := db.ListOldMessagesParams{OwnerID: ownerID, Before: o.all, Latest: o.latest(), Most: most}
	for id, at := range o.networks {
		p.Networks, p.NetworkTimes = append(p.Networks, id), append(p.NetworkTimes, at)
	}
	for id, at := range o.chats {
		p.Chats, p.ChatTimes = append(p.Chats, id), append(p.ChatTimes, at)
	}
	return q.ListOldMessages(ctx, p)
}

func keptSince(days int32) time.Time {
	if days == 0 {
		return time.Time{}
	}
	return time.Now().AddDate(0, 0, -int(days))
}

// oldTimes reads the rules of the user. check replaces one of them.
func (h *Hub) oldTimes(ctx context.Context, check *tuttiv1.KeepRule) (oldTimes, error) {
	s, err := h.options(ctx)
	if err != nil {
		return oldTimes{}, err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return oldTimes{}, err
	}
	o := oldTimes{all: keptSince(s.KeepDays), networks: map[string]time.Time{}, chats: map[string]time.Time{}}
	set := func(times map[string]time.Time, id string, days *int32) {
		if delete(times, id); days != nil {
			times[id] = keptSince(*days)
		}
	}
	for id, rule := range s.NetworkRules {
		set(o.networks, id, rule.KeepDays)
	}
	for id, f := range flags {
		options, err := readChatOptions(f)
		if err != nil {
			return o, err
		}
		set(o.chats, id, options.KeepDays)
	}
	switch chat := check.GetPersonId() + check.GetTeamId(); {
	case chat != "":
		ids, err := h.chatIDs(ctx, check.PersonId, check.TeamId)
		if err != nil {
			return o, err
		}
		for _, id := range ids {
			set(o.chats, id, check.Days)
		}
	case check.GetNetwork() != "":
		set(o.networks, check.Network, check.Days)
	case check != nil:
		o.all = keptSince(check.GetDays())
	}
	if len(o.chats) == 0 {
		return o, nil
	}
	// A new group with the same people is the same chat, so it has its rule.
	dir, err := h.loadTeams(ctx)
	for _, chat := range dir.chats {
		if at, ok := o.chats[chat[0]]; ok {
			for _, id := range chat {
				o.chats[id] = at
			}
		}
	}
	return o, err
}

// tooOld is true for a message that the hub must not store. A network can send
// its old messages again, for example after a new login.
func (h *Hub) tooOld(ctx context.Context, x *link, e connector.MessageReceived) (bool, error) {
	if time.Since(e.At) < (minKeepDays-1)*24*time.Hour {
		return false, nil
	}
	o, err := h.oldTimes(ctx, nil)
	if err != nil || !e.At.Before(o.latest()) {
		return false, err
	}
	var chats []string
	if peer := e.Conversation.Peer; peer != nil {
		identity, err := h.q.FindIdentity(ctx, db.FindIdentityParams{OwnerID: h.ownerID, Network: x.network, Address: peer.Address})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return false, err
		}
		chats = []string{identity.PersonID}
	} else {
		if chats, err = h.q.ListTeamIDsOfGroup(ctx, db.ListTeamIDsOfGroupParams{OwnerID: h.ownerID, AccountID: x.accountID, ExternalID: e.Conversation.ID}); err != nil {
			return false, err
		}
	}
	return e.At.Before(o.before(x.network, chats...)), nil
}

func checkKeepDays(days *int32) error {
	if days != nil && *days != 0 && (*days < minKeepDays || *days > maxKeepDays) {
		return invalid("the days before a message goes away must be %d to %d", minKeepDays, maxKeepDays)
	}
	return nil
}

// deleteOld deletes the messages that are older than the user wants.
func (h *Hub) deleteOld(ctx context.Context) error {
	old, err := h.oldTimes(ctx, nil)
	if err != nil || old.latest().IsZero() {
		return err
	}
	most := int32(1000)
	for {
		var ids []string
		err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) (err error) {
			if ids, err = old.list(ctx, q, h.ownerID, &most); err != nil || len(ids) == 0 {
				return err
			}
			blobs, err := q.ListBlobsOfMessages(ctx, db.ListBlobsOfMessagesParams{OwnerID: h.ownerID, Messages: ids})
			if err != nil {
				return err
			}
			if err := q.DeleteDeliveriesOfMessages(ctx, db.DeleteDeliveriesOfMessagesParams{OwnerID: h.ownerID, Messages: ids}); err != nil {
				return err
			}
			if err := q.DeleteMessages(ctx, db.DeleteMessagesParams{OwnerID: h.ownerID, Messages: ids}); err != nil {
				return err
			}
			return q.DeleteBlobs(ctx, blobs)
		})
		if err != nil || len(ids) == 0 {
			return err
		}
		h.bus.directory()
	}
}

// watchOld runs deleteOld until ctx ends.
func (h *Hub) watchOld(ctx context.Context) {
	for {
		if err := h.deleteOld(ctx); err != nil && ctx.Err() == nil {
			slog.Error("delete old messages", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(oldCheck):
		}
	}
}
