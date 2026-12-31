package hub

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/photo"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	askWait        = 15 * time.Second // For the answer of a network to a page.
	maxProfileName = 64
	maxStatus      = 500
)

// blocks has the blocked addresses. A person that Tutti does not know yet has no
// identity to mark.
type blocks struct {
	mu  sync.Mutex
	all map[[2]string]bool // By network and address.
}

func (b *blocks) replace(network string, addresses []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	maps.DeleteFunc(b.all, func(k [2]string, _ bool) bool { return k[0] == network })
	for _, a := range addresses {
		b.all[[2]string{network, a}] = true
	}
}

func (b *blocks) set(network, address string, blocked bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.all[[2]string{network, address}] = blocked
}

func (b *blocks) has(network, address string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.all[[2]string{network, address}]
}

// blockedOn asks the accounts of a network for the blocked people. The error is
// ErrUnsupported when the network does not tell them.
func blockedOn(ctx context.Context, accounts []*link) ([]connector.Contact, error) {
	ctx, cancel := context.WithTimeout(ctx, askWait)
	defer cancel()
	var out []connector.Contact
	for _, x := range accounts {
		b, ok := x.connector.(connector.Blocker)
		if !ok {
			return nil, connector.ErrUnsupported
		}
		people, err := b.Blocked(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, people...)
	}
	return out, nil
}

// syncBlocked stores who is blocked on the network of an account.
func (h *Hub) syncBlocked(ctx context.Context, x *link) {
	if !x.connector.Capabilities().Block {
		return
	}
	people, err := blockedOn(ctx, h.links.of(x.network))
	if errors.Is(err, connector.ErrUnsupported) {
		return // Tutti knows only the blocks that it made.
	}
	if err == nil {
		err = h.storeBlocked(ctx, x.network, people)
	}
	if err != nil && ctx.Err() == nil {
		slogWarn("read the blocked people", x, err)
	}
}

func (h *Hub) storeBlocked(ctx context.Context, network string, people []connector.Contact) error {
	h.blocks.replace(network, addressesOf(people))
	n, err := h.q.SyncBlocked(ctx, db.SyncBlockedParams{Addresses: addressesOf(people), OwnerID: h.ownerID, Network: network})
	if n > 0 {
		h.bus.directory()
	}
	return err
}

func addressesOf(people []connector.Contact) []string {
	out := make([]string, len(people))
	for i, c := range people {
		out[i] = c.Address
	}
	return out
}

// checkBlocked refuses to write to a person that the user blocked. Most networks
// accept such a message and never give it to the person.
func checkBlocked(i db.Identity) error {
	if i.Blocked {
		return precondition("you blocked this person on %s: unblock this person first", core.Label(i.Network))
	}
	return nil
}

// SetBlocked implements the API.
func (h *Hub) SetBlocked(ctx context.Context, r *tuttiv1.SetBlockedRequest) (*tuttiv1.SetBlockedResponse, error) {
	if r.Address == "" {
		return nil, invalid("the address is missing")
	}
	known, err := h.q.ListIdentitiesAt(ctx, db.ListIdentitiesAtParams{OwnerID: h.ownerID, Network: r.Network, Addresses: []string{r.Address}})
	if err != nil {
		return nil, err
	}
	for _, i := range known {
		if err := h.guard(ctx, i.PersonID); err != nil {
			return nil, err
		}
	}
	if _, err := h.connector(r.Network); err != nil {
		return nil, err
	}
	accounts, err := h.openLinksOf(ctx, r.Network)
	if err != nil {
		return nil, err
	}
	if len(accounts) == 0 {
		return nil, errOtherSpace
	}
	done, stranger, failed := false, error(nil), error(nil)
	for _, x := range accounts {
		err := connector.ErrUnsupported
		if b, ok := x.connector.(connector.Blocker); ok {
			err = b.SetBlocked(ctx, r.Address, r.Blocked)
		}
		switch {
		case err == nil:
			done = true
		case errors.Is(err, connector.ErrStranger):
			stranger = err
		default:
			failed = err
		}
	}
	if !done {
		return nil, refusedBy(r.Network, cmp.Or(failed, stranger))
	}
	// One account did it, so this is the state that the user sees and can change
	// back, also when a different account did not answer.
	h.blocks.set(r.Network, r.Address, r.Blocked)
	err = h.q.SetBlocked(ctx, db.SetBlockedParams{Blocked: r.Blocked, OwnerID: h.ownerID, Network: r.Network, Address: r.Address})
	h.bus.directory()
	if err == nil && failed != nil {
		err = connect.NewError(connect.CodeUnavailable, fmt.Errorf("one of your accounts on %s did not do this: %w", core.Label(r.Network), failed))
	}
	return &tuttiv1.SetBlockedResponse{}, err
}

// ListBlocked implements the API.
func (h *Hub) ListBlocked(ctx context.Context, _ *tuttiv1.ListBlockedRequest) (*tuttiv1.ListBlockedResponse, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	closed, err := h.closedIdentities(ctx, "")
	if err != nil {
		return nil, err
	}
	networks, err := h.openNetworks(ctx)
	if err != nil {
		return nil, err
	}
	networks = slices.DeleteFunc(networks, func(n string) bool { return !h.capabilities(n).Block })
	people, problems := make([][]connector.Contact, len(networks)), make([]error, len(networks))
	var asks sync.WaitGroup
	for i, n := range networks {
		accounts, err := h.openLinksOf(ctx, n)
		if err != nil {
			return nil, err
		}
		asks.Go(func() { people[i], problems[i] = blockedOn(ctx, accounts) })
	}
	asks.Wait()
	res := &tuttiv1.ListBlockedResponse{}
	for i, n := range networks {
		list := people[i]
		if problems[i] != nil {
			// Tutti shows what it knows itself.
			rows, err := h.q.ListBlockedIdentities(ctx, h.ownerID)
			if err != nil {
				return nil, err
			}
			for _, x := range rows {
				if x.Network == n && !slices.Contains(closed, x.ID) {
					list = append(list, connector.Contact{Address: x.Address, Name: x.DisplayName})
				}
			}
			if !errors.Is(problems[i], connector.ErrUnsupported) {
				res.FailedNetworks = append(res.FailedNetworks, n)
			}
		}
		known, err := h.q.ListIdentitiesAt(ctx, db.ListIdentitiesAtParams{OwnerID: h.ownerID, Network: n, Addresses: addressesOf(list)})
		if err != nil {
			return nil, err
		}
		shown := map[string]bool{}
		for _, c := range list {
			p := &tuttiv1.BlockedPerson{Name: cmp.Or(c.Name, c.Address), Network: n, Address: c.Address}
			if k := slices.IndexFunc(known, func(i db.ListIdentitiesAtRow) bool { return i.Address == c.Address }); k >= 0 {
				p.PersonId, p.Name = known[k].PersonID, known[k].PersonName
			}
			if !hidden[p.PersonId] && !shown[c.Address] {
				shown[c.Address] = true
				res.People = append(res.People, p)
			}
		}
	}
	slices.SortStableFunc(res.People, func(a, b *tuttiv1.BlockedPerson) int {
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return res, nil
}

func protoPresence(network string, p connector.Presence) *tuttiv1.Presence {
	out := &tuttiv1.Presence{Network: network, Online: p.Online}
	if !p.LastSeen.IsZero() {
		out.LastSeen = timestamppb.New(p.LastSeen)
	}
	return out
}

// ingestPresence shows a person who comes online or leaves. The news is not
// important, so an error never makes the network repeat it.
func (h *Hub) ingestPresence(ctx context.Context, x *link, e connector.PresenceChanged) error {
	i, err := h.q.FindIdentity(ctx, db.FindIdentityParams{OwnerID: h.ownerID, Network: x.network, Address: e.Address})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err == nil {
		// All the clients get this event, also a client that is locked.
		var unseen unseen
		if unseen, err = h.unseen(ctx); err == nil && !unseen.chats[i.PersonID] && !slices.Contains(unseen.closed, x.accountID) {
			h.bus.publish(&tuttiv1.SubscribeResponse{
				Kind: tuttiv1.ChangeKind_CHANGE_KIND_PRESENCE, PersonId: i.PersonID, Presence: protoPresence(x.network, e.Presence),
			})
		}
	}
	if err != nil {
		slogWarn("presence", x, err)
	}
	return nil
}

// GetPresence implements the API. A network that does not answer is not in the
// result.
func (h *Hub) GetPresence(ctx context.Context, r *tuttiv1.GetPresenceRequest) (*tuttiv1.GetPresenceResponse, error) {
	if err := h.guard(ctx, r.PersonId); err != nil {
		return nil, err
	}
	persons, err := h.persons(ctx, []string{r.PersonId})
	if err != nil {
		return nil, err
	}
	if err := h.withoutClosed(ctx, persons, r.PersonId); err != nil {
		return nil, err
	}
	accounts, err := h.openLinks(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, askWait)
	defer cancel()
	identities := persons[r.PersonId].Identities
	found := make([]*tuttiv1.Presence, len(identities))
	var asks sync.WaitGroup
	for n, i := range identities {
		at := slices.IndexFunc(accounts, func(x *link) bool { return x.network == i.Network })
		if at < 0 {
			continue
		}
		x := accounts[at]
		if !x.connector.Capabilities().Presence {
			continue
		}
		w, ok := x.connector.(connector.Watcher)
		if !ok {
			continue
		}
		asks.Go(func() {
			p, err := w.Presence(ctx, i.Address)
			if err != nil {
				slogWarn("presence", x, err)
			} else if p.Known {
				found[n] = protoPresence(i.Network, p)
			}
		})
	}
	asks.Wait()
	return &tuttiv1.GetPresenceResponse{Presences: slices.DeleteFunc(found, func(p *tuttiv1.Presence) bool { return p == nil })}, nil
}

func (h *Hub) profiler(ctx context.Context, accountID string) (*link, connector.Profiler, error) {
	x, err := h.account(accountID)
	if err != nil {
		return nil, nil, err
	}
	if err := h.guardSpace(ctx, accountID); err != nil {
		return nil, nil, err
	}
	p, ok := x.connector.(connector.Profiler)
	if !ok || !x.connector.Capabilities().Profile {
		return nil, nil, refusedBy(x.network, connector.ErrUnsupported)
	}
	return x, p, nil
}

// GetProfile implements the API.
func (h *Hub) GetProfile(ctx context.Context, r *tuttiv1.GetProfileRequest) (*tuttiv1.GetProfileResponse, error) {
	x, c, err := h.profiler(ctx, r.AccountId)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, askWait)
	defer cancel()
	p, err := c.Profile(ctx)
	if err != nil {
		return nil, refusedBy(x.network, err)
	}
	res := &tuttiv1.GetProfileResponse{
		Profile:    &tuttiv1.OwnProfile{Name: p.Name, Status: p.Status},
		CanSetName: p.CanName, CanSetStatus: p.CanStatus, CanSetPhoto: p.CanPhoto, MaxStatus: int32(p.MaxStatus), //nolint:gosec // Some hundred at most.
	}
	if len(p.Photo) > 0 {
		// A picture that Tutti cannot read is the same as no photo.
		res.Profile.Photo, _ = photo.Small(p.Photo)
	}
	return res, nil
}

// SetProfile implements the API.
func (h *Hub) SetProfile(ctx context.Context, r *tuttiv1.SetProfileRequest) (*tuttiv1.SetProfileResponse, error) {
	x, c, err := h.profiler(ctx, r.AccountId)
	if err != nil {
		return nil, err
	}
	var change connector.ProfileChange
	if r.Name != nil {
		name := strings.TrimSpace(*r.Name)
		if name == "" || utf8.RuneCountInString(name) > maxProfileName {
			return nil, invalid("the name needs 1 to %d characters", maxProfileName)
		}
		change.Name = &name
	}
	if r.Status != nil {
		status := strings.TrimSpace(*r.Status)
		if utf8.RuneCountInString(status) > maxStatus {
			return nil, invalid("the text has %d characters at most", maxStatus)
		}
		change.Status = &status
	}
	if r.Photo != nil {
		data := []byte{}
		if len(r.Photo) > 0 {
			if data, err = photo.Profile(r.Photo); err != nil {
				return nil, invalid("%w", err)
			}
		}
		change.Photo = &data
	}
	if err := c.SetProfile(ctx, change); err != nil {
		return nil, refusedBy(x.network, err)
	}
	return &tuttiv1.SetProfileResponse{}, nil
}
