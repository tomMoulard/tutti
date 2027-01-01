package hub

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	maxAccountName = 60
	maxSignature   = 250 // The same as in the client.
	// syncWait is how long the time of the last sync stays only in memory.
	syncWait = 10 * time.Minute
)

// importPeriods are the values of the option "Import older messages", in days.
// 0 is the usual period of a year.
var importPeriods = []int32{0, firstDays, 90, 365, maxFirstDays, everyDay}

const (
	// maxFirstDays is the most that a connector reads at its start.
	maxFirstDays = 5 * 365
	// everyDay is for all the messages. It is a time before the first message of
	// each network.
	everyDay = 100 * 365
)

// ListNetworks implements the API.
func (h *Hub) ListNetworks(ctx context.Context, r *tuttiv1.ListNetworksRequest) (*tuttiv1.ListNetworksResponse, error) {
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	links, err := h.openLinks(lookAt(ctx, r.SpaceId))
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.ListNetworksResponse{HasClosed: len(links) < len(h.links.list())}
	for _, id := range core.OrderNetworks(h.links.networks(), s.NetworkOrder) {
		info, _ := core.FindNetwork(id)
		caps, rule := h.capabilities(id), s.NetworkRules[id]
		var accounts []*tuttiv1.OwnAccount
		for _, x := range links {
			if x.network == id {
				now := h.links.status(x)
				accounts = append(accounts, &tuttiv1.OwnAccount{Id: x.accountID, Address: x.shownAddress(), Name: now.name, NoAnswer: now.noAnswer(), Workspace: x.workspace()})
			}
		}
		if len(accounts) == 0 {
			continue
		}
		res.Networks = append(res.Networks, &tuttiv1.Network{
			Id: id, Label: info.Label, CanCreateGroup: caps.Groups, CanCall: caps.Calls, Work: info.Work,
			CanSendFiles: caps.Files, FillsClear: caps.FillsClear, CanReact: caps.Reactions, HasThreads: caps.Threads,
			TellsReceived: caps.TellsReceived, TellsRead: caps.TellsRead,
			HasReceipts: caps.Receipts, OwnReceipts: caps.OwnReceipts, HasTyping: caps.Typing, Accounts: accounts, CanFindNumbers: caps.Numbers,
			CanMentionEveryone: caps.Groups && caps.Everyone,
			HasPlaces:          caps.Places, Live: h.liveWay(caps), PollAnswers: int32(caps.PollAnswers), EventWay: eventWay(caps), CardReplies: caps.CardReplies, FileLinkDays: h.linkDays(), //nolint:gosec // 12 answers at most.
			HideInComposer: rule.GetHideInComposer(), Signature: strings.TrimSpace(rule.GetSignature()),
			HasTimers: caps.Timed, CanBlock: caps.Block, CanUnblock: caps.Unblock, HasPresence: caps.Presence, HasProfile: caps.Profile,
		})
	}
	return res, nil
}

// offeredNetworks removes the networks that the composer does not show, but
// never all of them.
func offeredNetworks(s *tuttiv1.Settings, networks []string) []string {
	out := slices.DeleteFunc(slices.Clone(networks), func(id string) bool { return s.NetworkRules[id].GetHideInComposer() })
	if len(out) == 0 {
		return networks
	}
	return out
}

func checkNetworks(s *tuttiv1.Settings) error {
	for i, id := range s.NetworkOrder {
		if _, ok := core.FindNetwork(id); !ok || slices.Index(s.NetworkOrder, id) != i {
			return invalid("the order of the networks is not valid: %q", id)
		}
	}
	for id, rule := range s.NetworkRules {
		if utf8.RuneCountInString(rule.GetSignature()) > maxSignature {
			return invalid("the signature of %s is too long", core.Label(id))
		}
		if n := rule.GetSendTries(); n < 0 || n > maxSendTries {
			return invalid("Tutti cannot try %d times to send a message by %s", n, core.Label(id))
		}
		if !slices.Contains(importPeriods, rule.GetImportDays()) {
			return invalid("Tutti cannot import %d days", rule.GetImportDays())
		}
	}
	return nil
}

// networksChanged tells if the clients must load the networks again.
func networksChanged(a, b *tuttiv1.Settings) bool {
	same := func(x, y *tuttiv1.NetworkRules) bool {
		return x.GetHideInComposer() == y.GetHideInComposer() && x.GetSignature() == y.GetSignature() && x.GetImportDays() == y.GetImportDays()
	}
	for _, id := range core.NetworkIDs() {
		if !same(a.NetworkRules[id], b.NetworkRules[id]) {
			return true
		}
	}
	return !slices.Equal(a.NetworkOrder, b.NetworkOrder) || a.PauseImport != b.PauseImport
}

// changePeriod connects each account with a longer period of old messages again.
// With a shorter one, the account reads less from now on.
func (h *Hub) changePeriod(ctx context.Context, before, now *tuttiv1.Settings) {
	h.links.change.Lock()
	defer h.links.change.Unlock()
	for _, x := range h.links.list() {
		if !canImport(x) {
			continue
		}
		switch was, days := activeDays(before, x.network), activeDays(now, x.network); {
		case days > max(was, h.links.status(x).importedDays):
			h.restart(x)
		case days < was:
			if _, _, err := h.readBack(ctx, x); err != nil {
				slogWarn("read the period of the old messages", x, err)
			}
		}
	}
}

// restart connects an account again now. The caller holds links.change.
func (h *Hub) restart(x *link) {
	now := h.links.status(x)
	now.state, now.err, now.refused = tuttiv1.AccountState_ACCOUNT_STATE_CONNECTING, "", nil
	h.links.set(x.accountID, &link{connector: x.connector, network: x.network, accountID: x.accountID, address: x.address, status: now})
}

func accountName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxAccountName {
		return "", invalid("the name of an account has %d characters at most", maxAccountName)
	}
	return name, nil
}

func (h *Hub) account(id string) (*link, error) {
	if x := h.links.get(id); x != nil {
		return x, nil
	}
	return nil, found(pgx.ErrNoRows, "account")
}

// UpdateAccount implements the API.
func (h *Hub) UpdateAccount(ctx context.Context, r *tuttiv1.UpdateAccountRequest) (*tuttiv1.UpdateAccountResponse, error) {
	name, err := accountName(r.GetName())
	if err != nil {
		return nil, err
	}
	h.links.change.Lock()
	defer h.links.change.Unlock()
	x, err := h.account(r.AccountId)
	if err != nil {
		return nil, err
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if r.Name != nil {
			if err := q.RenameAccount(ctx, db.RenameAccountParams{OwnerID: h.ownerID, ID: x.accountID, Name: name}); err != nil {
				return err
			}
		}
		if !r.NewChats {
			return nil
		}
		if err := q.ClearNewChats(ctx, db.ClearNewChatsParams{OwnerID: h.ownerID, Network: x.network}); err != nil {
			return err
		}
		return q.SetNewChats(ctx, db.SetNewChatsParams{OwnerID: h.ownerID, ID: x.accountID})
	})
	if err != nil {
		return nil, err
	}
	h.links.mu.Lock()
	if r.Name != nil {
		x.name = name
	}
	if r.NewChats {
		for y := range maps.Values(h.links.all) {
			if y.network == x.network {
				y.newChats = y == x
			}
		}
	}
	h.links.mu.Unlock()
	h.bus.account()
	return &tuttiv1.UpdateAccountResponse{}, nil
}

// RetryAccount implements the API.
func (h *Hub) RetryAccount(_ context.Context, r *tuttiv1.RetryAccountRequest) (*tuttiv1.RetryAccountResponse, error) {
	h.links.change.Lock()
	defer h.links.change.Unlock()
	x, err := h.account(r.AccountId)
	if err != nil {
		return nil, err
	}
	if h.links.status(x).state == tuttiv1.AccountState_ACCOUNT_STATE_FAILED {
		h.restart(x)
		h.bus.account()
	}
	return &tuttiv1.RetryAccountResponse{}, nil
}

// noteSync stores that the network gave something now.
func (h *Hub) noteSync(ctx context.Context, x *link, connected bool) {
	now := time.Now()
	h.links.mu.Lock()
	x.lastSync = &now
	save := connected || now.Sub(x.savedSync) > syncWait
	h.links.mu.Unlock()
	if save {
		h.saveSync(ctx, x)
	}
}

// saveSync stores the last sync. The page shows it also after a new start.
func (h *Hub) saveSync(ctx context.Context, x *link) {
	h.links.mu.Lock()
	at := x.lastSync
	same := at == nil || at.Equal(x.savedSync)
	if !same {
		x.savedSync = *at
	}
	h.links.mu.Unlock()
	if same {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := h.q.SetLastSync(ctx, db.SetLastSyncParams{OwnerID: h.ownerID, ID: x.accountID, At: at}); err != nil {
		slogWarn("store the last sync", x, err)
	}
}
