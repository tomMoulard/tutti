package hub

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const passkeyTime = 5 * time.Minute

var (
	errUnlockFirst = errors.New("unlock with your passphrase first")
	errWrongKey    = errors.New("this passkey does not open Tutti")
)

// passkeySessions holds the questions that wait for an answer of a device.
type passkeySessions struct {
	mu   sync.Mutex
	open map[string]passkeySession
}

type passkeySession struct {
	data  webauthn.SessionData
	phone bool
	end   time.Time
}

func (p *passkeySessions) add(data *webauthn.SessionData, phone bool) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open == nil {
		p.open = map[string]passkeySession{}
	}
	for id, s := range p.open {
		if time.Now().After(s.end) {
			delete(p.open, id)
		}
	}
	id := newID()
	p.open[id] = passkeySession{*data, phone, time.Now().Add(passkeyTime)}
	return id
}

// take returns a session one time only.
func (p *passkeySessions) take(id string) (passkeySession, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.open[id]
	delete(p.open, id)
	if !ok || time.Now().After(s.end) {
		return s, precondition("the question to the device is too old: try again")
	}
	return s, nil
}

// keyOwner is the owner for the passkey library.
type keyOwner struct {
	id   string
	name string
	keys []webauthn.Credential
}

func (o keyOwner) WebAuthnID() []byte                         { return []byte(o.id) }
func (o keyOwner) WebAuthnName() string                       { return o.name }
func (o keyOwner) WebAuthnDisplayName() string                { return o.name }
func (o keyOwner) WebAuthnCredentials() []webauthn.Credential { return o.keys }

// relyingParty prepares the library for the address that the browser uses. The
// server answers only on this computer, see localOnly.
func relyingParty(ctx context.Context) (*webauthn.WebAuthn, error) {
	info, ok := connect.CallInfoForHandlerContext(ctx)
	if !ok {
		return nil, precondition("a passkey needs a browser")
	}
	origin, err := url.Parse(info.RequestHeader().Get("Origin"))
	if err != nil || origin.Host == "" {
		return nil, precondition("a passkey needs a browser")
	}
	if net.ParseIP(origin.Hostname()) != nil {
		return nil, precondition("a passkey needs a name in the address: open Tutti at http://localhost:%s", origin.Port())
	}
	return webauthn.New(&webauthn.Config{
		RPID: origin.Hostname(), RPDisplayName: "Tutti", RPOrigins: []string{origin.Scheme + "://" + origin.Host},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			UserVerification: protocol.VerificationRequired, ResidentKey: protocol.ResidentKeyRequirementPreferred,
		},
	})
}

func (h *Hub) keyOwner(ctx context.Context) (keyOwner, []db.Passkey, error) {
	all, err := h.q.ListPasskeys(ctx, h.ownerID)
	o := keyOwner{id: h.ownerID, name: h.name()}
	var rows []db.Passkey
	for _, r := range all {
		if phoneOf(r).Phone != nil {
			continue
		}
		rows = append(rows, r)
		var c webauthn.Credential
		if err := json.Unmarshal(r.Credential, &c); err != nil {
			return o, nil, err
		}
		o.keys = append(o.keys, c)
	}
	return o, rows, err
}

func (h *Hub) needUnlock(ctx context.Context) error {
	ok, err := h.unlocked(ctx)
	if err == nil && !ok {
		err = connect.NewError(connect.CodePermissionDenied, errUnlockFirst)
	}
	return err
}

// ListPasskeys implements the API.
func (h *Hub) ListPasskeys(ctx context.Context, _ *tuttiv1.ListPasskeysRequest) (*tuttiv1.ListPasskeysResponse, error) {
	rows, err := h.q.ListPasskeys(ctx, h.ownerID)
	res := &tuttiv1.ListPasskeysResponse{}
	for _, r := range rows {
		k := &tuttiv1.Passkey{Id: r.ID, Name: r.Name, CreatedAt: timestamppb.New(r.CreatedAt), Phone: phoneOf(r).Phone != nil}
		if r.UsedAt != nil {
			k.UsedAt = timestamppb.New(*r.UsedAt)
		}
		res.Passkeys = append(res.Passkeys, k)
	}
	return res, err
}

// StartPasskey implements the API.
func (h *Hub) StartPasskey(ctx context.Context, r *tuttiv1.StartPasskeyRequest) (*tuttiv1.StartPasskeyResponse, error) {
	if err := h.needUnlock(ctx); err != nil {
		return nil, err
	}
	if r.Phone {
		id, options, err := h.askPhone("key", []string{"tutti-" + newID()})
		return &tuttiv1.StartPasskeyResponse{SessionId: id, OptionsJson: options}, err
	}
	rp, err := relyingParty(ctx)
	if err != nil {
		return nil, err
	}
	owner, _, err := h.keyOwner(ctx)
	if err != nil {
		return nil, err
	}
	var known []protocol.CredentialDescriptor
	for _, k := range owner.keys {
		known = append(known, k.Descriptor())
	}
	options, session, err := rp.BeginRegistration(owner, webauthn.WithExclusions(known))
	if err != nil {
		return nil, err
	}
	text, err := json.Marshal(options)
	return &tuttiv1.StartPasskeyResponse{SessionId: h.passkeys.add(session, false), OptionsJson: string(text)}, err
}

// FinishPasskey implements the API.
func (h *Hub) FinishPasskey(ctx context.Context, r *tuttiv1.FinishPasskeyRequest) (*tuttiv1.FinishPasskeyResponse, error) {
	if err := h.needUnlock(ctx); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(r.Name)
	if name == "" || len(name) > 100 {
		return nil, invalid("the passkey needs a name of 1 to 100 characters")
	}
	session, err := h.passkeys.take(r.SessionId)
	if err != nil {
		return nil, err
	}
	var text []byte
	if session.phone {
		text, err = newPhoneKey(string(session.data.UserID), session.data.Challenge, r.AnswerJson)
	} else {
		text, err = h.newPasskey(ctx, session.data, r.AnswerJson)
	}
	if err != nil {
		return nil, err
	}
	err = h.q.CreatePasskey(ctx, db.CreatePasskeyParams{ID: newID(), OwnerID: h.ownerID, Name: name, Credential: text})
	h.bus.directory()
	return &tuttiv1.FinishPasskeyResponse{}, err
}

// newPasskey returns what the hub stores of a new passkey of a browser.
func (h *Hub) newPasskey(ctx context.Context, session webauthn.SessionData, answerJSON string) ([]byte, error) {
	rp, err := relyingParty(ctx)
	if err != nil {
		return nil, err
	}
	answer, err := protocol.ParseCredentialCreationResponseBytes([]byte(answerJSON))
	if err != nil {
		return nil, invalid("the answer of the device is not valid: %w", err)
	}
	owner, _, err := h.keyOwner(ctx)
	if err != nil {
		return nil, err
	}
	key, err := rp.CreateCredential(owner, session, answer)
	if err != nil {
		return nil, invalid("the device refused the passkey: %w", err)
	}
	return json.Marshal(key)
}

// DeletePasskey implements the API.
func (h *Hub) DeletePasskey(ctx context.Context, r *tuttiv1.DeletePasskeyRequest) (*tuttiv1.DeletePasskeyResponse, error) {
	n, err := h.q.DeletePasskey(ctx, db.DeletePasskeyParams{OwnerID: h.ownerID, ID: r.PasskeyId})
	if err == nil && n == 0 {
		err = found(pgx.ErrNoRows, "passkey")
	}
	h.bus.directory()
	return &tuttiv1.DeletePasskeyResponse{}, err
}

// StartPasskeyUnlock implements the API.
func (h *Hub) StartPasskeyUnlock(ctx context.Context, r *tuttiv1.StartPasskeyUnlockRequest) (*tuttiv1.StartPasskeyUnlockResponse, error) {
	if r.Phone {
		rows, err := h.q.ListPasskeys(ctx, h.ownerID)
		if err != nil {
			return nil, err
		}
		keys := phoneKeys(rows)
		if len(keys) == 0 {
			return nil, precondition("add this phone in the settings first")
		}
		id, options, err := h.askPhone("unlock", keys)
		return &tuttiv1.StartPasskeyUnlockResponse{SessionId: id, OptionsJson: options}, err
	}
	owner, _, err := h.keyOwner(ctx)
	if err != nil {
		return nil, err
	}
	if len(owner.keys) == 0 {
		return nil, precondition("add a passkey in the settings first")
	}
	rp, err := relyingParty(ctx)
	if err != nil {
		return nil, err
	}
	options, session, err := rp.BeginLogin(owner)
	if err != nil {
		return nil, err
	}
	text, err := json.Marshal(options)
	return &tuttiv1.StartPasskeyUnlockResponse{SessionId: h.passkeys.add(session, false), OptionsJson: string(text)}, err
}

// FinishPasskeyUnlock implements the API.
func (h *Hub) FinishPasskeyUnlock(ctx context.Context, r *tuttiv1.FinishPasskeyUnlockRequest) (*tuttiv1.FinishPasskeyUnlockResponse, error) {
	session, err := h.passkeys.take(r.SessionId)
	if err != nil {
		return nil, err
	}
	if session.phone {
		rows, err := h.q.ListPasskeys(ctx, h.ownerID)
		if err != nil {
			return nil, err
		}
		key := signerOf(rows, session.data.Challenge, r.AnswerJson)
		if key == nil {
			return nil, connect.NewError(connect.CodePermissionDenied, errWrongKey)
		}
		if err := h.q.UpdatePasskey(ctx, db.UpdatePasskeyParams{OwnerID: h.ownerID, ID: key.ID, Credential: key.Credential}); err != nil {
			return nil, err
		}
	} else if err := h.checkPasskey(ctx, session.data, r.AnswerJson); err != nil {
		return nil, err
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	return &tuttiv1.FinishPasskeyUnlockResponse{Token: h.locks.open(autoLock(s))}, nil
}

// checkPasskey accepts the answer of a passkey of a browser.
func (h *Hub) checkPasskey(ctx context.Context, session webauthn.SessionData, answerJSON string) error {
	rp, err := relyingParty(ctx)
	if err != nil {
		return err
	}
	answer, err := protocol.ParseCredentialRequestResponseBytes([]byte(answerJSON))
	if err != nil {
		return invalid("the answer of the device is not valid: %w", err)
	}
	owner, rows, err := h.keyOwner(ctx)
	if err != nil {
		return err
	}
	key, err := rp.ValidateLogin(owner, session, answer)
	if err != nil || key.Authenticator.CloneWarning {
		return connect.NewError(connect.CodePermissionDenied, errWrongKey)
	}
	for i, k := range owner.keys {
		if string(k.ID) != string(key.ID) {
			continue
		}
		text, err := json.Marshal(key) // It has the new counter of the device.
		if err != nil {
			return err
		}
		if err := h.q.UpdatePasskey(ctx, db.UpdatePasskeyParams{OwnerID: h.ownerID, ID: rows[i].ID, Credential: text}); err != nil {
			return err
		}
	}
	return nil
}
