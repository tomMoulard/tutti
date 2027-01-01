package hub

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// The times of the import. A network blocks a client that asks too fast.
var (
	importPause = 2 * time.Second  // Between two pages.
	importWait  = time.Minute      // Between two looks at the chats of an account.
	importEnd   = 15 * time.Minute // New chats of the history can still come before this.
)

const (
	// firstDays is the period that each account reads by itself at its start.
	firstDays = 30
	// usualDays is the period of a user who selects nothing.
	usualDays      = 365
	maxImportTries = 3
	maxOlderPages  = 5
)

func slogWarn(what string, x *link, err error) {
	slog.Warn(what, "network", x.network, "error", err)
}

func canImport(x *link) bool {
	_, ok := x.connector.(connector.Historian)
	return ok && x.connector.Capabilities().History
}

// readBack tells the connector how far back it reads. It returns the days that
// are left to import, and the first day of them.
func (h *Hub) readBack(ctx context.Context, x *link) (days int32, first time.Time, err error) {
	if !canImport(x) {
		return 0, first, nil
	}
	s, err := h.options(ctx)
	if err != nil {
		return 0, first, err
	}
	if days = wantedDays(s, x.network); days <= h.links.status(x).importedDays {
		days = 0
	}
	// The rest of a longer period comes slowly, page after page.
	now := min(days, activeDays(s, x.network), maxFirstDays)
	x.connector.(connector.Historian).ReadBack(time.Duration(now) * 24 * time.Hour)
	return days, time.Now().AddDate(0, 0, -int(days)), nil
}

// wantedDays is the period that the user selected for a network.
func wantedDays(s *tuttiv1.Settings, network string) int32 {
	return cmp.Or(s.NetworkRules[network].GetImportDays(), usualDays)
}

// activeDays is the period that the connector reads now. It is 0 while the user
// pauses it, and the connector then reads its first days only.
func activeDays(s *tuttiv1.Settings, network string) int32 {
	if s.PauseImport {
		return 0
	}
	return wantedDays(s, network)
}

// importOlder reads the old messages of all the chats of an account, page after
// page, until ctx ends or nothing is left. A longer period starts it again.
func (h *Hub) importOlder(ctx context.Context, x *link) {
	start, tries := time.Now(), map[string]int{}
	for sleep(ctx, importWait) {
		if h.links.status(x).state != tuttiv1.AccountState_ACCOUNT_STATE_CONNECTED {
			continue
		}
		days, left, err := h.importRound(ctx, x, tries)
		if err != nil {
			slogWarn("import the old messages", x, err)
			continue
		}
		if days == 0 {
			return // The user does not want them now.
		}
		if left || !h.importEnded(x, days, start) {
			continue
		}
		if err := h.q.SetImportedDays(ctx, db.SetImportedDaysParams{OwnerID: h.ownerID, ID: x.accountID, Days: days}); err != nil {
			slogWarn("store the end of the import", x, err)
			continue
		}
		h.links.mu.Lock()
		x.importedDays = days
		h.links.mu.Unlock()
		h.bus.account()
		return
	}
}

// importEnded tells that no more chats of the period come. A network does not
// tell the end of the first messages, so it is the first quiet moment.
func (h *Hub) importEnded(x *link, days int32, start time.Time) bool {
	last := h.links.status(x).lastSync
	quiet := days == firstDays && last != nil && time.Since(*last) >= importWait
	return quiet || time.Since(start) >= importEnd
}

// period is what the user wants of the old messages of an account.
type period struct {
	days   int32
	first  time.Time
	keeps  oldTimes
	paused bool
}

func (h *Hub) periodOf(ctx context.Context, x *link) (w period, err error) {
	if w.days, w.first, err = h.readBack(ctx, x); err != nil {
		return w, err
	}
	s, err := h.options(ctx)
	if err != nil {
		return w, err
	}
	w.paused = s.PauseImport
	w.keeps, err = h.oldTimes(ctx, nil)
	return w, err
}

// misses tells that the network can have messages of the period before a place.
func (w period) misses(p db.ListOlderPlacesRow) bool {
	return w.days > 0 && p.OlderAt.After(w.first) && wanted(w.keeps, p)
}

// importRound reads each chat until the first day of the period. It returns the
// period, and true when a chat must get a new try.
func (h *Hub) importRound(ctx context.Context, x *link, tries map[string]int) (days int32, left bool, err error) {
	w, err := h.periodOf(ctx, x)
	if err != nil || w.days == 0 {
		return 0, false, err
	}
	if w.days == firstDays {
		return w.days, false, nil // The connector gives them by itself.
	}
	if w.paused {
		return w.days, true, nil
	}
	places, err := h.q.ListOlderPlaces(ctx, db.ListOlderPlacesParams{OwnerID: h.ownerID, Accounts: []string{x.accountID}, Networks: []string{}, TeamIds: []string{}})
	if err != nil {
		return 0, false, err
	}
	places = slices.DeleteFunc(places, func(p db.ListOlderPlacesRow) bool {
		return !w.misses(p) || tries[p.ID] >= maxImportTries
	})
	start, chats := time.Now(), 0
	defer h.links.setChatTime(x, 0) // A pause between two rounds is not work.
	for _, p := range places {
		complete, err := h.importChat(ctx, x, p, &w)
		switch {
		case err != nil:
			return 0, false, err
		case complete:
			chats++
			h.links.setChatTime(x, time.Since(start)/time.Duration(chats))
		case w.paused:
			return w.days, true, nil
		default:
			tries[p.ID]++
			left = left || tries[p.ID] < maxImportTries
		}
	}
	return w.days, left, nil
}

// importChat reads one chat until the first day of the period. It returns false
// when the user pauses the import, or when the network fails. The user can
// change the period at any time, so it reads w again before each page.
func (h *Hub) importChat(ctx context.Context, x *link, p db.ListOlderPlacesRow, w *period) (complete bool, err error) {
	for {
		if *w, err = h.periodOf(ctx, x); err != nil || w.paused {
			return false, err
		}
		if !w.misses(p) {
			return true, nil
		}
		next, _, err := h.readOlder(ctx, x, p)
		if err != nil {
			slogWarn("import the old messages of a chat", x, err)
			return false, nil
		}
		if !sleep(ctx, importPause) {
			return false, ctx.Err()
		}
		if next == nil {
			return true, nil
		}
		p.OlderID, p.OlderAt = next.ID, next.At
	}
}

// sleep returns false when ctx ends first.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// readOlder asks a network for one page of old messages. It returns the next
// place, or nil at the end, and the number of the messages.
func (h *Hub) readOlder(ctx context.Context, x *link, p db.ListOlderPlacesRow) (next *connector.Place, messages int, err error) {
	x.history.Lock()
	defer x.history.Unlock()
	from := connector.Place{ID: p.OlderID, At: p.OlderAt}
	page, err := x.connector.(connector.Historian).Older(ctx, p.ExternalID, from)
	if err != nil {
		return nil, 0, err
	}
	for _, e := range page.Events {
		switch e := e.(type) {
		case connector.MessageReceived:
			messages++
			err = h.ingestMessage(ctx, x, e, true)
		case connector.ReactionChanged:
			err = h.ingestReaction(ctx, x, e, true)
		case connector.ReactionsCounted:
			err = h.ingestReactionCounts(ctx, x, e)
		}
		if err != nil {
			return nil, 0, err
		}
	}
	next = page.Next
	if next != nil && next.ID == from.ID && !next.At.Before(from.At) {
		next = nil // The network gives the same page again.
	}
	place := db.SetOlderPlaceParams{OwnerID: h.ownerID, ID: p.ID, OlderID: &from.ID, OlderAt: &from.At, OlderDone: next == nil}
	if next != nil {
		place.OlderID, place.OlderAt = &next.ID, &next.At
	}
	if err := h.q.SetOlderPlace(ctx, place); err != nil {
		return nil, 0, err
	}
	if messages > 0 {
		h.photosWanted() // A message can have a new person.
	}
	h.bus.chat("", "") // A direct chat and its team can both have new messages.
	return next, messages, nil
}

// olderChat is the chat that needs older messages.
type olderChat struct {
	personID string
	teamIDs  []string
	networks []string
}

// olderPlaces returns the places of a chat where a network can have more.
func (h *Hub) olderPlaces(ctx context.Context, c olderChat) ([]db.ListOlderPlacesRow, error) {
	var accounts []string
	open, err := h.openLinks(ctx)
	if err != nil {
		return nil, err
	}
	for _, x := range open {
		if canImport(x) {
			accounts = append(accounts, x.accountID)
		}
	}
	old, err := h.oldTimes(ctx, nil)
	if err != nil {
		return nil, err
	}
	places, err := h.q.ListOlderPlaces(ctx, db.ListOlderPlacesParams{
		OwnerID: h.ownerID, Accounts: list(accounts), Networks: list(c.networks), PersonID: c.personID, TeamIds: list(c.teamIDs),
	})
	return slices.DeleteFunc(places, func(p db.ListOlderPlacesRow) bool { return !wanted(old, p) }), err
}

// wanted is true when the user keeps messages from before the place.
func wanted(old oldTimes, p db.ListOlderPlacesRow) bool {
	return p.OlderAt.After(old.before(p.Network, p.Chats...))
}

func (h *Hub) hasOlder(ctx context.Context, c olderChat) (bool, error) {
	places, err := h.olderPlaces(ctx, c)
	return len(places) > 0, err
}

// LoadOlderMessages implements the API.
func (h *Hub) LoadOlderMessages(ctx context.Context, r *tuttiv1.LoadOlderMessagesRequest) (*tuttiv1.LoadOlderMessagesResponse, error) {
	if (r.PersonId == "") == (r.TeamId == "") {
		return nil, invalid("select one chat")
	}
	if err := h.guard(ctx, r.PersonId, r.TeamId); err != nil {
		return nil, err
	}
	c := olderChat{personID: r.PersonId, networks: r.Networks}
	if r.TeamId != "" {
		dir, err := h.openTeams(ctx)
		if err != nil {
			return nil, err
		}
		if c.teamIDs = dir.chatOf(r.TeamId); c.teamIDs == nil {
			return nil, found(pgx.ErrNoRows, "team")
		}
	}
	places, err := h.olderPlaces(ctx, c)
	if err != nil {
		return nil, err
	}
	// One network that has a problem does not hide the messages of the others.
	problems := make([]error, len(places))
	var all errgroup.Group
	for i, p := range places {
		all.Go(func() error {
			problems[i] = h.loadOlder(ctx, p)
			return nil
		})
	}
	_ = all.Wait()
	if slices.Contains(problems, nil) || len(places) == 0 {
		return &tuttiv1.LoadOlderMessagesResponse{}, nil
	}
	return nil, errors.Join(problems...)
}

// loadOlder reads pages until one of them has a message.
func (h *Hub) loadOlder(ctx context.Context, p db.ListOlderPlacesRow) error {
	x := h.links.get(p.AccountID)
	if x == nil {
		return precondition("the account is not connected now")
	}
	for range maxOlderPages {
		next, messages, err := h.readOlder(ctx, x, p)
		if err != nil {
			slogWarn("read older messages", x, err)
			var known *connect.Error
			if errors.As(err, &known) {
				return err
			}
			return connect.NewError(connect.CodeUnavailable, errors.New(core.Label(x.network)+": "+err.Error()))
		}
		if next == nil || messages > 0 {
			return nil
		}
		p.OlderID, p.OlderAt = next.ID, next.At
	}
	return nil
}
