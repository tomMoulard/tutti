package hub

import (
	"context"
	"slices"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// imports tells that an account does not have all the messages of its period.
func (h *Hub) imports(s *tuttiv1.Settings, x *link) bool {
	return canImport(x) && h.links.status(x).importedDays < wantedDays(s, x.network)
}

// importState is the state of the accounts of one network together.
func (h *Hub) importState(s *tuttiv1.Settings, accounts ...*link) tuttiv1.ImportState {
	state := tuttiv1.ImportState_IMPORT_STATE_DONE
	for _, x := range accounts {
		switch {
		case !h.imports(s, x):
		case s.PauseImport && wantedDays(s, x.network) > firstDays: // Nothing stops the first messages.
			return tuttiv1.ImportState_IMPORT_STATE_PAUSED
		case h.links.status(x).state == tuttiv1.AccountState_ACCOUNT_STATE_CONNECTED:
			return tuttiv1.ImportState_IMPORT_STATE_RUNNING
		default:
			state = tuttiv1.ImportState_IMPORT_STATE_WAITING
		}
	}
	return state
}

// ListImports implements the API.
func (h *Hub) ListImports(ctx context.Context, _ *tuttiv1.ListImportsRequest) (*tuttiv1.ListImportsResponse, error) {
	return snapshot(ctx, h, h.listImports)
}

func (h *Hub) listImports(ctx context.Context) (*tuttiv1.ListImportsResponse, error) {
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	unseen, err := h.unseen(ctx)
	if err != nil {
		return nil, err
	}
	links, err := h.openLinks(ctx)
	if err != nil {
		return nil, err
	}
	accounts := map[string][]*link{}
	for _, x := range links {
		if canImport(x) {
			accounts[x.network] = append(accounts[x.network], x)
		}
	}
	left, err := h.chatsLeft(ctx, s, links, unseen)
	if err != nil {
		return nil, err
	}
	leftIDs := make([]string, len(left))
	for i, p := range left {
		leftIDs[i] = p.ID
	}
	has, err := h.q.CountImported(ctx, db.CountImportedParams{OwnerID: h.ownerID, Accounts: idsOf(links), Hidden: unseen.list(), LeftIds: leftIDs})
	if err != nil {
		return nil, err
	}
	var done, coming []*tuttiv1.NetworkImport
	for _, id := range core.OrderNetworks(h.links.networks(), s.NetworkOrder) {
		if len(accounts[id]) == 0 {
			continue
		}
		n := &tuttiv1.NetworkImport{Network: id, Label: core.Label(id), State: h.importState(s, accounts[id]...)}
		if i := slices.IndexFunc(has, func(r db.CountImportedRow) bool { return r.Network == id }); i >= 0 {
			addNumbers(n, has[i], wantedDays(s, id))
		}
		if n.State == tuttiv1.ImportState_IMPORT_STATE_RUNNING {
			n.MinutesLeft = h.minutesLeft(accounts[id], left)
		}
		if n.State == tuttiv1.ImportState_IMPORT_STATE_DONE {
			done = append(done, n)
		} else {
			coming = append(coming, n)
		}
	}
	imports := slices.Concat(done, coming)
	return &tuttiv1.ListImportsResponse{Imports: imports, BytesAbout: aboutBytes(imports, has)}, nil
}

func addNumbers(n *tuttiv1.NetworkImport, has db.CountImportedRow, days int32) {
	if n.Messages = has.Messages; n.Messages > 0 {
		n.Oldest = timestamppb.New(has.Oldest)
	}
	if n.State == tuttiv1.ImportState_IMPORT_STATE_DONE || days > firstDays {
		n.Chats, n.ChatsDone = has.Chats, has.ChatsDone
		n.MessagesAbout = core.ImportSoFar{
			Messages: has.Messages, Chats: has.Chats, ChatsDone: has.ChatsDone, MessagesDone: has.MessagesDone,
		}.AboutMessages()
	}
}

// aboutBytes tells the space of all the networks at the end of their imports. It
// is 0 when one of them does not tell how many messages come.
func aboutBytes(imports []*tuttiv1.NetworkImport, has []db.CountImportedRow) int64 {
	var all float64
	for _, n := range imports {
		if n.MessagesAbout == 0 && n.State != tuttiv1.ImportState_IMPORT_STATE_DONE {
			return 0
		}
		for _, r := range has {
			if r.Network == n.Network && r.Messages > 0 {
				all += float64(r.Bytes) / float64(r.Messages) * float64(n.MessagesAbout)
			}
		}
	}
	return int64(all)
}

// minutesLeft is the time of the slowest account of a network, or 0 when nobody
// knows it.
func (h *Hub) minutesLeft(accounts []*link, left []db.ListOlderPlacesRow) int32 {
	var most int32
	for _, x := range accounts {
		chats := 0
		for _, p := range left {
			if p.AccountID == x.accountID {
				chats++
			}
		}
		minutes := core.MinutesLeft(chats, h.links.status(x).chatTime)
		if chats > 0 && minutes == 0 {
			return 0
		}
		most = max(most, minutes)
	}
	return most
}

// chatsLeft lists the chats that miss a part of their period.
func (h *Hub) chatsLeft(ctx context.Context, s *tuttiv1.Settings, links []*link, unseen unseen) ([]db.ListOlderPlacesRow, error) {
	links = slices.DeleteFunc(slices.Clone(links), func(x *link) bool { return !h.imports(s, x) })
	if len(links) == 0 {
		return nil, nil
	}
	old, err := h.oldTimes(ctx, nil)
	if err != nil {
		return nil, err
	}
	places, err := h.q.ListOlderPlaces(ctx, db.ListOlderPlacesParams{OwnerID: h.ownerID, Accounts: idsOf(links), Networks: []string{}, TeamIds: []string{}})
	return slices.DeleteFunc(places, func(p db.ListOlderPlacesRow) bool {
		first := time.Now().AddDate(0, 0, -int(wantedDays(s, p.Network)))
		isHidden := slices.ContainsFunc(p.Chats, func(id string) bool { return unseen.chats[id] })
		return isHidden || !p.OlderAt.After(first) || !wanted(old, p)
	}), err
}
