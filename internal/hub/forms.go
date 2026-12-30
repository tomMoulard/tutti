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
}

// set replaces the login in progress, or removes it when x is nil.
func (l *logins) set(network string, x *login) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if old := l.all[network]; old != nil {
		old.pending.Close()
	}
	if l.all == nil {
		l.all = map[string]*login{}
	}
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

func protoForm(f connector.Form) *tuttiv1.LoginForm {
	out := &tuttiv1.LoginForm{Help: f.Help, Warning: f.Warning, Action: f.Action}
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

// connectForm starts a login, or waits for its next step.
func (h *Hub) connectForm(ctx context.Context, name string, in *tuttiv1.FormLogin) (*tuttiv1.ConnectAccountResponse, error) {
	d := h.drivers[in.Network]
	if d == nil {
		return nil, invalid("Tutti cannot connect the network %q", in.Network)
	}
	var account *link
	if !in.Wait {
		values := map[string]string{}
		for _, f := range d.Form().Fields {
			values[f.Key] = strings.TrimSpace(in.Values[f.Key])
			if values[f.Key] == "" && !f.Optional {
				return nil, invalid("enter the value %q", f.Label)
			}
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
		return &tuttiv1.ConnectAccountResponse{}, h.saveLogin(ctx, c, step.Address, name, formLogin{step.Address, step.Login})
	}
	h.logins.mu.Lock()
	x.step = step
	h.logins.mu.Unlock()
	res := &tuttiv1.ConnectAccountResponse{Text: step.Text, Url: step.URL, Next: map[connector.StepKind]tuttiv1.LoginStep{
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
