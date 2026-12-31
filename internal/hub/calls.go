package hub

import (
	"context"
	"errors"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// callOptions lists the ways to call a person.
func (h *Hub) callOptions(ctx context.Context, p *tuttiv1.Person) ([]*tuttiv1.CallOption, error) {
	closed, err := h.closed(ctx)
	if err != nil {
		return nil, err
	}
	last, err := h.q.LastCall(ctx, db.LastCallParams{OwnerID: h.ownerID, PersonID: p.Id, Closed: closed.accounts})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	var out []*tuttiv1.CallOption
	known := answerable(p)
	for _, network := range h.personNetworks(known) {
		c, err := h.connector(network)
		if err != nil {
			continue // It disconnected just now.
		}
		address := ""
		if network == last.Network {
			address = last.Address
		}
		identity, err := h.pickIdentity(ctx, p.Id, network, address)
		if err != nil {
			return nil, err
		}
		if !core.CanReply(network, identity.Address) {
			// The latest message came from a sender without a number.
			i := slices.IndexFunc(known.Identities, func(i *tuttiv1.Identity) bool { return i.Network == network })
			identity.Address = known.Identities[i].Address
		}
		o := callOption(c, network, identity.Address)
		// SMS and Apple Messages open the same phone app with the same number.
		if o == nil || (!o.InApp && slices.ContainsFunc(out, func(x *tuttiv1.CallOption) bool { return x.HandoffUrl == o.HandoffUrl })) {
			continue
		}
		o.LastUsed = network == last.Network
		out = append(out, o)
	}
	return out, nil
}

// callOption returns the way to call an address. A network without in-app calls
// opens its native app. It is nil when there is no way.
func callOption(c connector.Connector, network, address string) *tuttiv1.CallOption {
	info, _ := core.FindNetwork(network)
	caps := c.Capabilities()
	o := &tuttiv1.CallOption{Network: network, Label: info.CallLabel, Address: address, InApp: caps.Calls, CanVideo: caps.Calls && caps.Video}
	if !o.InApp {
		o.HandoffUrl = info.HandoffURL(address)
	}
	if !o.InApp && o.HandoffUrl == "" {
		return nil
	}
	return o
}

// StartCall implements the API.
func (h *Hub) StartCall(ctx context.Context, r *tuttiv1.StartCallRequest) (*tuttiv1.StartCallResponse, error) {
	if err := h.guard(ctx, r.PersonId); err != nil {
		return nil, err
	}
	x, err := h.pickLink(ctx, r.PersonId, r.Network, r.AccountId)
	if err != nil {
		return nil, err
	}
	if !x.connector.Capabilities().Calls {
		return nil, precondition("%s has no calls inside Tutti: open the native app", core.Label(r.Network))
	}
	if r.Video && !x.connector.Capabilities().Video {
		return nil, precondition("%s has no video in Tutti", core.Label(r.Network))
	}
	active, err := h.listActiveCalls(ctx)
	if err != nil {
		return nil, err
	}
	if len(active.Calls) > 0 {
		return nil, precondition("end the current call first")
	}
	identity, err := h.pickIdentity(ctx, r.PersonId, r.Network, r.Address)
	if err != nil {
		return nil, found(err, core.Label(r.Network)+" address")
	}
	if err := checkBlocked(identity); err != nil {
		return nil, err
	}
	id := newID()
	// The row comes first, because events can arrive before PlaceCall returns.
	err = h.q.CreateCall(ctx, db.CreateCallParams{ID: id, OwnerID: h.ownerID, IdentityID: identity.ID, Network: r.Network, StartedAt: time.Now(), AccountID: &x.accountID})
	if err != nil {
		return nil, err
	}
	if err := x.connector.PlaceCall(ctx, id, identity.Address); err != nil {
		if err := h.setCallState(ctx, id, core.Failed, err.Error(), time.Now()); err != nil {
			return nil, err
		}
	} else {
		h.callChanged(id)
		if r.Video {
			if err := h.setCallMedia(ctx, x, id, false, true); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.GetCall(ctx, &tuttiv1.GetCallRequest{CallId: id})
	return &tuttiv1.StartCallResponse{Call: res.GetCall()}, err
}

func (h *Hub) callChanged(id string) {
	h.bus.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_CALL, CallId: id})
}

func (h *Hub) setCallState(ctx context.Context, id string, state core.CallState, message string, at time.Time) error {
	n, err := h.q.SetCallState(ctx, db.SetCallStateParams{
		State: string(state), Error: message, At: orNow(at), OwnerID: h.ownerID, ID: id, FromStates: core.StatesBefore(state),
	})
	if err != nil || n == 0 {
		return err
	}
	h.callChanged(id)
	return h.noteMissedCall(ctx, id)
}

// AnswerCall implements the API. The state changes when the network confirms.
func (h *Hub) AnswerCall(ctx context.Context, r *tuttiv1.AnswerCallRequest) (*tuttiv1.AnswerCallResponse, error) {
	call, err := h.q.GetCall(ctx, db.GetCallParams{OwnerID: h.ownerID, ID: r.CallId})
	if err != nil {
		return nil, found(err, "call")
	}
	if !call.Incoming || core.CallState(call.State) != core.Ringing {
		return nil, precondition("this call does not wait for an answer")
	}
	x, err := h.linkOf(value(call.AccountID), call.Network)
	if err != nil {
		return nil, err
	}
	if err := x.connector.AnswerCall(ctx, call.ID); err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return &tuttiv1.AnswerCallResponse{}, nil
}

// EndCall implements the API. It also declines an incoming call. The call ends
// in Tutti even when the network gives an error, so the user is never stuck.
func (h *Hub) EndCall(ctx context.Context, r *tuttiv1.EndCallRequest) (*tuttiv1.EndCallResponse, error) {
	call, err := h.q.GetCall(ctx, db.GetCallParams{OwnerID: h.ownerID, ID: r.CallId})
	if err != nil {
		return nil, found(err, "call")
	}
	x, err := h.linkOf(value(call.AccountID), call.Network)
	if err != nil {
		return nil, err
	}
	// The user saw the call, so it is not a missed call. The network can tell
	// its end at any time from here.
	if err := h.q.MarkCallEndedByMe(ctx, db.MarkCallEndedByMeParams{OwnerID: h.ownerID, ID: call.ID}); err != nil {
		return nil, err
	}
	endErr := x.connector.EndCall(ctx, call.ID)
	if err := h.setCallState(ctx, call.ID, core.Ended, "", time.Now()); err != nil {
		return nil, errors.Join(endErr, err)
	}
	return &tuttiv1.EndCallResponse{}, nil
}

// UpdateCall implements the API.
func (h *Hub) UpdateCall(ctx context.Context, r *tuttiv1.UpdateCallRequest) (*tuttiv1.UpdateCallResponse, error) {
	call, err := h.q.GetCall(ctx, db.GetCallParams{OwnerID: h.ownerID, ID: r.CallId})
	if err != nil {
		return nil, found(err, "call")
	}
	if core.CallState(call.State) != core.Connected {
		return nil, precondition("this call is not connected")
	}
	x, err := h.linkOf(value(call.AccountID), call.Network)
	if err != nil {
		return nil, err
	}
	muted, video := call.Muted, call.Video
	if r.Muted != nil {
		muted = *r.Muted
	}
	if r.Video != nil {
		video = *r.Video
	}
	return &tuttiv1.UpdateCallResponse{}, h.setCallMedia(ctx, x, call.ID, muted, video)
}

func (h *Hub) setCallMedia(ctx context.Context, x *link, id string, muted, video bool) error {
	caps := x.connector.Capabilities()
	c, ok := x.connector.(connector.CallController)
	if !ok || (muted && !caps.Mute) || (video && !caps.Video) {
		return precondition("a call by %s cannot do this in Tutti", core.Label(x.network))
	}
	if err := c.SetCallMedia(ctx, id, muted, video); err != nil {
		return connect.NewError(connect.CodeUnavailable, err)
	}
	n, err := h.q.SetCallMedia(ctx, db.SetCallMediaParams{OwnerID: h.ownerID, ID: id, Muted: muted, Video: video})
	if n > 0 {
		h.callChanged(id)
	}
	return err
}

// ListCalls implements the API.
func (h *Hub) ListCalls(ctx context.Context, r *tuttiv1.ListCallsRequest) (*tuttiv1.ListCallsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListCallsResponse, error) { return h.listCalls(ctx, r) })
}

func (h *Hub) listCalls(ctx context.Context, r *tuttiv1.ListCallsRequest) (*tuttiv1.ListCallsResponse, error) {
	unseen, err := h.unseen(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListPastCalls(ctx, db.ListPastCallsParams{OwnerID: h.ownerID, OnlyMissed: r.OnlyMissed, Hidden: unseen.list(), Closed: unseen.closed})
	res := &tuttiv1.ListCallsResponse{}
	for _, row := range rows {
		c := row.Call
		past := &tuttiv1.PastCall{
			Call: h.protoCall(db.GetCallRow{
				ID: c.ID, PersonID: row.PersonID, PersonName: row.PersonName, Network: c.Network, Incoming: c.Incoming, State: c.State,
				Error: c.Error, StartedAt: c.StartedAt, ConnectedAt: c.ConnectedAt, EndedAt: c.EndedAt, AccountID: c.AccountID, HadVideo: c.HadVideo,
			}, false),
			Missed: row.Missed, ActivityId: row.ActivityID, AccountId: value(c.AccountID),
		}
		if x := h.links.get(value(c.AccountID)); x != nil {
			past.Back = callOption(x.connector, c.Network, row.Address)
		}
		res.Calls = append(res.Calls, past)
	}
	return res, err
}

func (h *Hub) protoCall(c db.GetCallRow, hidden bool) *tuttiv1.Call {
	states := map[core.CallState]tuttiv1.CallState{
		core.Ringing: tuttiv1.CallState_CALL_STATE_RINGING, core.Connected: tuttiv1.CallState_CALL_STATE_CONNECTED,
		core.Ended: tuttiv1.CallState_CALL_STATE_ENDED, core.Failed: tuttiv1.CallState_CALL_STATE_FAILED,
	}
	out := &tuttiv1.Call{
		Id: c.ID, PersonId: c.PersonID, PersonName: c.PersonName, Network: c.Network, Incoming: c.Incoming,
		State: states[core.CallState(c.State)], Error: c.Error, StartedAt: timestamppb.New(c.StartedAt),
		ConnectedAt: timestamp(c.ConnectedAt), EndedAt: timestamp(c.EndedAt), Muted: c.Muted,
		Video: c.Video || (c.EndedAt != nil && c.HadVideo),
	}
	if x := h.links.get(value(c.AccountID)); x != nil {
		caps := x.connector.Capabilities()
		out.CanMute, out.CanVideo = caps.Mute, caps.Video
	}
	if hidden { // The phone rings, but the screen does not show who calls.
		out.PersonId, out.PersonName = "", "Hidden contact"
	}
	return out
}

// GetCall implements the API.
func (h *Hub) GetCall(ctx context.Context, r *tuttiv1.GetCallRequest) (*tuttiv1.GetCallResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.GetCallResponse, error) { return h.getCall(ctx, r) })
}

func (h *Hub) getCall(ctx context.Context, r *tuttiv1.GetCallRequest) (*tuttiv1.GetCallResponse, error) {
	unseen, err := h.unseen(ctx)
	if err != nil {
		return nil, err
	}
	call, err := h.q.GetCall(ctx, db.GetCallParams{OwnerID: h.ownerID, ID: r.CallId})
	if err != nil {
		return nil, found(err, "call")
	}
	return &tuttiv1.GetCallResponse{Call: h.protoCall(call, unseen.call(call))}, nil
}

// ListActiveCalls implements the API.
func (h *Hub) ListActiveCalls(ctx context.Context, _ *tuttiv1.ListActiveCallsRequest) (*tuttiv1.ListActiveCallsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListActiveCallsResponse, error) { return h.listActiveCalls(ctx) })
}

func (h *Hub) listActiveCalls(ctx context.Context) (*tuttiv1.ListActiveCallsResponse, error) {
	unseen, err := h.unseen(ctx)
	if err != nil {
		return nil, err
	}
	space, err := h.userSpace(ctx)
	if err != nil {
		return nil, err
	}
	silent, err := h.closedIn(ctx, space, true)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListActiveCalls(ctx, h.ownerID)
	res := &tuttiv1.ListActiveCallsResponse{}
	for _, r := range rows {
		rings := r.Incoming && core.CallState(r.State) == core.Ringing
		if rings && silent.has(value(r.AccountID), "") {
			continue // The phone does not ring for a closed space.
		}
		call := db.GetCallRow(r)
		res.Calls = append(res.Calls, h.protoCall(call, unseen.call(call)))
	}
	return res, err
}
