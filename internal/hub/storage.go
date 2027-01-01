package hub

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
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

// keepRules are the choices of the user in days, where 0 is always. The chats
// have the IDs of the persons and of the teams.
type keepRules struct {
	all             int32
	networks, chats map[string]int32
	timed, deleted  copyRules
	flags           map[string]db.ChatFlag
}

// copyRules tell if Tutti keeps its copy of the messages that delete themselves,
// or of the ones that their author deletes.
type copyRules struct {
	all             bool
	networks, chats map[string]*bool
}

// keeps looks at the value of the chat, then of the network, then of the
// settings.
func (r copyRules) keeps(chatID, network string) bool {
	return core.KeepsCopy(r.chats[chatID], r.networks[network], r.all)
}

// times counts the days from now.
func (r keepRules) times() oldTimes {
	since := func(days int32) time.Time {
		if days == 0 {
			return time.Time{}
		}
		return time.Now().AddDate(0, 0, -int(days))
	}
	each := func(rules map[string]int32) map[string]time.Time {
		out := make(map[string]time.Time, len(rules))
		for id, days := range rules {
			out[id] = since(days)
		}
		return out
	}
	return oldTimes{all: since(r.all), networks: each(r.networks), chats: each(r.chats)}
}

func (h *Hub) oldTimes(ctx context.Context, check *tuttiv1.KeepRule) (oldTimes, error) {
	r, err := h.keepRules(ctx, check)
	return r.times(), err
}

// keepRules reads the rules of the user. check replaces one of them.
func (h *Hub) keepRules(ctx context.Context, check *tuttiv1.KeepRule) (keepRules, error) {
	s, err := h.options(ctx)
	if err != nil {
		return keepRules{}, err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return keepRules{}, err
	}
	r := keepRules{
		all: s.KeepDays, networks: map[string]int32{}, chats: map[string]int32{}, flags: flags,
		timed:   copyRules{all: s.KeepTimed, networks: map[string]*bool{}, chats: map[string]*bool{}},
		deleted: copyRules{all: s.KeepDeleted, chats: map[string]*bool{}},
	}
	set := func(rules map[string]int32, id string, days *int32) {
		if delete(rules, id); days != nil {
			rules[id] = *days
		}
	}
	for id, rule := range s.NetworkRules {
		set(r.networks, id, rule.KeepDays)
		r.timed.networks[id] = rule.KeepTimed
	}
	for id, f := range flags {
		options, err := readChatOptions(f)
		if err != nil {
			return r, err
		}
		set(r.chats, id, options.KeepDays)
		if options.KeepTimed != nil {
			r.timed.chats[id] = options.KeepTimed
		}
		if options.KeepDeleted != nil {
			r.deleted.chats[id] = options.KeepDeleted
		}
	}
	switch chat := check.GetPersonId() + check.GetTeamId(); {
	case check.GetResetNetworks():
		clear(r.networks)
	case chat != "":
		ids, err := h.chatIDs(ctx, check.PersonId, check.TeamId)
		if err != nil {
			return r, err
		}
		for _, id := range ids {
			set(r.chats, id, check.Days)
		}
	case check.GetNetwork() != "":
		set(r.networks, check.Network, check.Days)
	case check != nil:
		r.all = check.GetDays()
	}
	if len(r.chats) == 0 && len(r.timed.chats) == 0 {
		return r, nil
	}
	// A new group with the same people is the same chat, so it has its rule.
	dir, err := h.loadTeams(ctx)
	for _, chat := range dir.chats {
		if days, ok := r.chats[chat[0]]; ok {
			for _, id := range chat {
				r.chats[id] = days
			}
		}
		if keeps, ok := r.timed.chats[chat[0]]; ok {
			for _, id := range chat {
				r.timed.chats[id] = keeps
			}
		}
	}
	return r, err
}

// join gives the same values to chats that become one chat. networks has the
// networks of each chat.
func (r keepRules) join(ctx context.Context, q *db.Queries, ownerID string, networks map[string][]string) error {
	values := &tuttiv1.ChatOptions{KeepDays: r.joinDays(networks), KeepTimed: r.timed.join(networks), KeepDeleted: r.deleted.join(networks)}
	var limits []string
	for _, id := range slices.Sorted(maps.Keys(networks)) {
		options, err := readChatOptions(r.flags[id])
		if err != nil {
			return err
		}
		joinFiles(values, options)
		values.Vip = values.Vip || options.Vip
		if limit := options.AssistantLimit; limit != "" && !slices.Contains(limits, limit) {
			limits = append(limits, limit)
		}
	}
	values.AssistantLimit = strings.Join(limits, "; ") // Each one still applies.
	if proto.Size(values) == 0 {
		return nil
	}
	for id := range networks {
		if err := r.save(ctx, q, ownerID, id, values); err != nil {
			return err
		}
	}
	return nil
}

// joinDays returns the longest time, so a merge never deletes a message. Nil
// means that no chat has its own rule.
func (r keepRules) joinDays(networks map[string][]string) *int32 {
	var all []int32
	own := false
	for id, used := range networks {
		if days, ok := r.chats[id]; ok {
			own, all = true, append(all, days)
			continue
		}
		for _, network := range used {
			days, ok := r.networks[network]
			if !ok {
				days = r.all
			}
			all = append(all, days)
		}
	}
	if !own {
		return nil
	}
	days := core.LongestKeep(all...)
	return &days
}

// join keeps the messages when one of the chats keeps them, so a merge never
// deletes one. Nil means that no chat has its own value.
func (r copyRules) join(networks map[string][]string) *bool {
	own, keeps := false, false
	for id, used := range networks {
		if value := r.chats[id]; value != nil {
			own, keeps = true, keeps || *value
			continue
		}
		for _, network := range used {
			keeps = keeps || r.keeps(id, network)
		}
	}
	if !own {
		return nil
	}
	return &keeps
}

// joinTeams gives the same values to the teams that are one chat now. rules are the
// ones from before the change that made them one chat.
func (h *Hub) joinTeams(ctx context.Context, q *db.Queries, rules keepRules) error {
	if len(rules.flags) == 0 {
		return nil
	}
	now, err := h.loadTeams(ctx)
	if err != nil {
		return err
	}
	for _, chat := range now.chats {
		if len(chat) == 1 {
			continue
		}
		networks := map[string][]string{}
		for _, id := range chat {
			networks[id] = now.networks([]string{id})
		}
		if err := rules.join(ctx, q, h.ownerID, networks); err != nil {
			return err
		}
	}
	return nil
}

// save writes the joined values of one chat, and keeps its other options.
func (r keepRules) save(ctx context.Context, q *db.Queries, ownerID, id string, values *tuttiv1.ChatOptions) error {
	options, err := readChatOptions(r.flags[id])
	if err != nil {
		return err
	}
	options.KeepDays, options.KeepTimed, options.SaveFiles, options.CameraRoll = values.KeepDays, values.KeepTimed, values.SaveFiles, values.CameraRoll
	options.Vip, options.AssistantLimit, options.KeepDeleted = values.Vip, values.AssistantLimit, values.KeepDeleted
	return writeChatOptions(ctx, q, ownerID, id, options)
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
		err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) (err error) {
			if ids, err = old.list(ctx, q, h.ownerID, &most); err != nil || len(ids) == 0 {
				return err
			}
			return h.deleteMessages(onTx(ctx, tx), q, ids)
		})
		if err != nil || len(ids) == 0 {
			return err
		}
		h.bus.directory()
	}
}

// deleteMessages deletes messages with their files, and all that belongs to them.
func (h *Hub) deleteMessages(ctx context.Context, q *db.Queries, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if err := h.settleBatches(ctx, q, ids); err != nil {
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
