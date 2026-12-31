package hub

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// stepWait is the longest time of one request for the next step.
const stepWait = 20 * time.Second

// formLogin is the stored login of a network that has a form.
type formLogin struct {
	Address string
	Login   json.RawMessage
}

// login is one login in progress.
type login struct {
	pending *connector.Pending
	step    connector.Step
}

// logins holds one login for each network.
type logins struct {
	mu  sync.Mutex
	all map[string]*login
	// connected has each network with a last login that is complete. A phone can
	// lose this answer while it shows a different app, so it asks again.
	connected map[string]bool
}

// set replaces the login in progress, or removes it when x is nil.
func (l *logins) set(network string, x *login) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if old := l.all[network]; old != nil {
		old.pending.Close()
	}
	if l.all == nil {
		l.all, l.connected = map[string]*login{}, map[string]bool{}
	}
	delete(l.connected, network)
	if delete(l.all, network); x != nil {
		l.all[network] = x
	}
}

func (l *logins) get(network string) (*login, connector.Step) {
	l.mu.Lock()
	defer l.mu.Unlock()
	x := l.all[network]
	if x == nil {
		return nil, connector.Step{}
	}
	return x, x.step
}

// complete tells if x is still the login in progress, and removes it.
func (l *logins) complete(network string, x *login) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.all[network] != x {
		return false
	}
	delete(l.all, network)
	return true
}

func (l *logins) setConnected(network string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.connected[network] = true
}

func (l *logins) isConnected(network string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.connected[network]
}

func protoForm(f connector.Form) *tuttiv1.LoginForm {
	out := &tuttiv1.LoginForm{Help: f.Help, Warning: f.Warning, Action: f.Action, Renew: f.Renew}
	for _, l := range f.Links {
		out.Links = append(out.Links, &tuttiv1.LoginForm_Link{Label: l.Label, Url: l.URL})
	}
	for _, x := range f.Fields {
		out.Fields = append(out.Fields, &tuttiv1.LoginForm_Field{
			Key: x.Key, Label: x.Label, Placeholder: x.Placeholder, Secret: x.Secret, Optional: x.Optional,
		})
	}
	return out
}

func valuesOf(f connector.Form, given map[string]string) (map[string]string, error) {
	values := map[string]string{}
	for _, x := range f.Fields {
		values[x.Key] = strings.TrimSpace(given[x.Key])
		if values[x.Key] == "" && !x.Optional {
			return nil, invalid("enter the value %q", x.Label)
		}
	}
	return values, nil
}

// renew starts a login with what the hub keeps of an account.
func (h *Hub) renew(ctx context.Context, d connector.Driver, accountID string) (*connector.Pending, error) {
	r, ok := d.(connector.Renewer)
	if !ok || d.Form().Renew == "" {
		return nil, invalid("%s needs a complete login", core.Label(d.Network()))
	}
	rows, err := h.q.ListAccountLogins(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ID == accountID && row.Network == d.Network() {
			saved, err := h.savedForm(row)
			if err != nil {
				return nil, err
			}
			return r.Renew(ctx, saved.Login)
		}
	}
	return nil, precondition("Tutti has no login of this account: connect it again")
}

// savedForm reads the saved login of a network that has a form.
func (h *Hub) savedForm(row db.Account) (saved formLogin, err error) {
	text, err := h.secrets.Open(row.Login, h.loginContext(row.Network))
	if err != nil {
		return saved, err
	}
	err = json.Unmarshal([]byte(text), &saved)
	return saved, err
}

// connectForm starts a login, or waits for its next step.
func (h *Hub) connectForm(ctx context.Context, name string, in *tuttiv1.FormLogin) (*tuttiv1.ConnectAccountResponse, error) {
	d := h.drivers[in.Network]
	if d == nil {
		return nil, invalid("Tutti cannot connect the network %q", in.Network)
	}
	var account *link
	switch {
	case in.Wait:
	case in.Renew != "":
		p, err := h.renew(ctx, d, in.Renew)
		if err != nil {
			return nil, err
		}
		h.logins.set(in.Network, &login{pending: p})
	default:
		values, err := valuesOf(d.Form(), in.Values)
		if err != nil {
			return nil, err
		}
		if one, ok := d.(connector.Exclusive); ok {
			var resume func()
			account, resume = h.pause(in.Network, one.Address(values))
			defer resume()
		}
		p, err := d.Start(ctx, values)
		if err != nil {
			return nil, err
		}
		h.logins.set(in.Network, &login{pending: p})
	}
	x, last := h.logins.get(in.Network)
	if x == nil && h.logins.isConnected(in.Network) {
		return &tuttiv1.ConnectAccountResponse{}, nil
	}
	if x == nil {
		return nil, precondition("the login ended: start again")
	}
	waitCtx, cancel := context.WithTimeout(ctx, stepWait)
	defer cancel()
	step, err := x.pending.Next(waitCtx, last)
	if err != nil {
		h.logins.complete(in.Network, x)
		return nil, err
	}
	if step.Kind == connector.StepDone {
		if !h.logins.complete(in.Network, x) {
			return nil, precondition("a different login started")
		}
		if account != nil {
			step.Address = account.address // "Sam" and "sam" are one account.
			if step.Login, err = d.(connector.Exclusive).Continue(step.Login, account.connector); err != nil {
				return nil, err
			}
		}
		c, err := d.Open(step.Login, h.keepLogin(in.Network, step.Address))
		if err != nil {
			return nil, err
		}
		if err := h.saveLogin(ctx, c, step.Address, name, formLogin{step.Address, step.Login}); err != nil {
			return nil, err
		}
		h.logins.setConnected(in.Network)
		return &tuttiv1.ConnectAccountResponse{}, nil
	}
	h.logins.mu.Lock()
	x.step = step
	h.logins.mu.Unlock()
	res := &tuttiv1.ConnectAccountResponse{Text: step.Text, Url: step.URL, Help: step.Help, Next: map[connector.StepKind]tuttiv1.LoginStep{
		connector.StepScan: tuttiv1.LoginStep_LOGIN_STEP_SCAN, connector.StepOpen: tuttiv1.LoginStep_LOGIN_STEP_OPEN,
		connector.StepConfirm: tuttiv1.LoginStep_LOGIN_STEP_CONFIRM,
	}[step.Kind]}
	if step.Kind == connector.StepScan {
		code, err := qr.Encode(step.Text, qr.L)
		if err != nil {
			return nil, err
		}
		code.Scale = 6
		res.QrCode, res.Text = code.PNG(), ""
	}
	return res, nil
}

// pause stops the account with an address, so a new login can take its place on
// the network. After a login that failed, resume starts the account again.
func (h *Hub) pause(network, address string) (x *link, resume func()) {
	h.links.change.Lock()
	defer h.links.change.Unlock()
	for _, x := range h.links.of(network) {
		if !strings.EqualFold(x.address, address) {
			continue
		}
		running := h.links.refusal(x) == nil
		h.links.pause(x)
		return x, func() {
			h.links.change.Lock()
			defer h.links.change.Unlock()
			if running && h.links.get(x.accountID) == x { // No new login replaced it.
				h.restart(x)
				h.bus.account()
			}
		}
	}
	return nil, func() {}
}

// keepLogin stores a login that the network changed. The network runs then, so
// nothing starts again.
func (h *Hub) keepLogin(network, address string) func(json.RawMessage) error {
	return func(changed json.RawMessage) error {
		text, err := json.Marshal(formLogin{address, changed})
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return h.q.ReplaceAccountLogin(ctx, db.ReplaceAccountLoginParams{
			OwnerID: h.ownerID, Network: network, Address: address, Login: h.secrets.Seal(string(text), h.loginContext(network)),
		})
	}
}
