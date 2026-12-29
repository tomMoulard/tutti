package hub

import (
	"context"
	"errors"
	"slices"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// callOptions lists the ways to call a person. A network without in-app calls
// opens its native app.
func (h *Hub) callOptions(p *tuttiv1.Person) []*tuttiv1.CallOption {
	var out []*tuttiv1.CallOption
	p = answerable(p)
	for _, network := range h.personNetworks(p) {
		info, _ := core.FindNetwork(network)
		c, err := h.connector(network)
		if err != nil {
			continue // It disconnected just now.
		}
		o := &tuttiv1.CallOption{Network: network, Label: info.CallLabel, InApp: c.Capabilities().Calls}
		if !o.InApp {
			i := slices.IndexFunc(p.Identities, func(i *tuttiv1.Identity) bool { return i.Network == network })
			o.HandoffUrl = info.HandoffURL(p.Identities[i].Address)
		}
		if o.InApp || o.HandoffUrl != "" {
			out = append(out, o)
		}
	}
	return out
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
	active, err := h.q.ListActiveCalls(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	if len(active) > 0 {
		return nil, precondition("end the current call first")
	}
	identity, err := h.q.PickIdentity(ctx, db.PickIdentityParams{OwnerID: h.ownerID, PersonID: r.PersonId, Network: r.Network})
	if err != nil {
		return nil, found(err, core.Label(r.Network)+" address")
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
	h.declined.Store(call.ID, true) // The user saw the call, so it is not a missed call.
	defer h.declined.Delete(call.ID)
	endErr := x.connector.EndCall(ctx, call.ID)
	if err := h.setCallState(ctx, call.ID, core.Ended, "", time.Now()); err != nil {
		return nil, errors.Join(endErr, err)
	}
	return &tuttiv1.EndCallResponse{}, nil
}

func protoCall(c db.GetCallRow, hidden map[string]bool) *tuttiv1.Call {
	states := map[core.CallState]tuttiv1.CallState{
		core.Ringing: tuttiv1.CallState_CALL_STATE_RINGING, core.Connected: tuttiv1.CallState_CALL_STATE_CONNECTED,
		core.Ended: tuttiv1.CallState_CALL_STATE_ENDED, core.Failed: tuttiv1.CallState_CALL_STATE_FAILED,
	}
	out := &tuttiv1.Call{
		Id: c.ID, PersonId: c.PersonID, PersonName: c.PersonName, Network: c.Network, Incoming: c.Incoming,
		State: states[core.CallState(c.State)], Error: c.Error, StartedAt: timestamppb.New(c.StartedAt),
		ConnectedAt: timestamp(c.ConnectedAt), EndedAt: timestamp(c.EndedAt),
	}
	if hidden[c.PersonID] { // The phone rings, but the screen does not show who calls.
		out.PersonId, out.PersonName = "", "Hidden contact"
	}
	return out
}

// GetCall implements the API.
func (h *Hub) GetCall(ctx context.Context, r *tuttiv1.GetCallRequest) (*tuttiv1.GetCallResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.GetCallResponse, error) { return h.getCall(ctx, r) })
}

func (h *Hub) getCall(ctx context.Context, r *tuttiv1.GetCallRequest) (*tuttiv1.GetCallResponse, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	call, err := h.q.GetCall(ctx, db.GetCallParams{OwnerID: h.ownerID, ID: r.CallId})
	if err != nil {
		return nil, found(err, "call")
	}
	return &tuttiv1.GetCallResponse{Call: protoCall(call, hidden)}, nil
}

// ListActiveCalls implements the API.
func (h *Hub) ListActiveCalls(ctx context.Context, _ *tuttiv1.ListActiveCallsRequest) (*tuttiv1.ListActiveCallsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListActiveCallsResponse, error) { return h.listActiveCalls(ctx) })
}

func (h *Hub) listActiveCalls(ctx context.Context) (*tuttiv1.ListActiveCallsResponse, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListActiveCalls(ctx, h.ownerID)
	res := &tuttiv1.ListActiveCallsResponse{}
	for _, r := range rows {
		res.Calls = append(res.Calls, protoCall(db.GetCallRow(r), hidden))
	}
	return res, err
}
