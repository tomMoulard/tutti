package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"slices"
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

// login is a login in progress, or the last one that ended. A phone can lose an
// answer while it shows a different app, so it can ask for the end again.
type login struct {
	pending *connector.Pending
	step    connector.Step
	// paused is the account that the login replaces, or nil.
	paused *link
	save   sync.Once
	saved  error
}

// logins holds one login for each network.
type logins struct {
	mu  sync.Mutex
	all map[string]*login
}

// set replaces the login of a network, or removes it when x is nil.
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

// show remembers the step that the user sees.
func (l *logins) show(x *login, step connector.Step) {
	l.mu.Lock()
	defer l.mu.Unlock()
	x.step = step
}

func protoForm(f connector.Form) *tuttiv1.LoginForm {
	out := &tuttiv1.LoginForm{Help: f.Help, Warning: f.Warning, Action: f.Action, Renew: f.Renew, Copy: f.Copy}
	if w := f.Window; w != nil {
		out.Window = &tuttiv1.LoginWindow{
			Name: w.Name, Start: w.Start, Site: w.Site, Domains: w.Domains, Needed: w.Needed, Optional: w.Optional, Unfinished: w.Unfinished,
		}
	}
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
	isRequest := func(x connector.Field) bool { return x.Key == connector.RequestKey }
	if request := strings.TrimSpace(given[connector.RequestKey]); request != "" && slices.ContainsFunc(f.Fields, isRequest) {
		return map[string]string{connector.RequestKey: request}, nil
	}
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
	if !in.Wait && in.Code == "" {
		x, resume, err := h.startForm(ctx, d, in)
		defer resume()
		if err != nil {
			return nil, err
		}
		h.logins.set(in.Network, x)
	}
	x, last := h.logins.get(in.Network)
	if x == nil {
		return nil, precondition("the login ended: start again")
	}
	if in.Code != "" {
		if err := x.pending.Answer(strings.TrimSpace(in.Code)); err != nil {
			return nil, err
		}
		h.logins.show(x, connector.Step{})
		last = connector.Step{}
	}
	waitCtx, cancel := context.WithTimeout(ctx, stepWait)
	defer cancel()
	step, err := x.pending.Next(waitCtx, last)
	if err != nil {
		return nil, err
	}
	if step.Kind == connector.StepDone {
		return &tuttiv1.ConnectAccountResponse{}, h.finishForm(ctx, d, x, name, step)
	}
	h.logins.show(x, step)
	return protoStep(step)
}

// startForm starts a login with what the hub keeps of an account, or with the
// values of the form. resume ends the pause of the account that it replaces.
func (h *Hub) startForm(ctx context.Context, d connector.Driver, in *tuttiv1.FormLogin) (x *login, resume func(), err error) {
	x, resume = &login{}, func() {}
	if in.Renew != "" {
		x.pending, err = h.renew(ctx, d, in.Renew)
		return x, resume, err
	}
	values, err := valuesOf(d.Form(), in.Values)
	if err != nil {
		return nil, resume, err
	}
	if one, ok := d.(connector.Exclusive); ok {
		x.paused, resume = h.pause(in.Network, one.Address(values))
	}
	x.pending, err = d.Start(ctx, values)
	return x, resume, err
}

// finishForm saves a complete login one time, also when the device goes away. A
// device that asks again waits for the same save.
func (h *Hub) finishForm(ctx context.Context, d connector.Driver, x *login, name string, step connector.Step) error {
	x.save.Do(func() {
		if now, _ := h.logins.get(d.Network()); now != x {
			x.saved = precondition("a different login started")
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		x.saved = h.saveForm(ctx, d, x.paused, name, step)
	})
	return x.saved
}

// saveForm connects the account of a complete login.
func (h *Hub) saveForm(ctx context.Context, d connector.Driver, paused *link, name string, step connector.Step) (err error) {
	if paused != nil {
		step.Address = paused.address // "Sam" and "sam" are one account.
		if step.Login, err = d.(connector.Exclusive).Continue(step.Login, paused.connector); err != nil {
			return err
		}
	}
	c, err := d.Open(step.Login, h.keepLogin(d.Network(), step.Address))
	if err != nil {
		return err
	}
	return h.saveLogin(ctx, c, step.Address, name, formLogin{step.Address, step.Login})
}

func protoStep(step connector.Step) (*tuttiv1.ConnectAccountResponse, error) {
	res := &tuttiv1.ConnectAccountResponse{Text: step.Text, Url: step.URL, Help: step.Help, Next: map[connector.StepKind]tuttiv1.LoginStep{
		connector.StepScan: tuttiv1.LoginStep_LOGIN_STEP_SCAN, connector.StepOpen: tuttiv1.LoginStep_LOGIN_STEP_OPEN,
		connector.StepConfirm: tuttiv1.LoginStep_LOGIN_STEP_CONFIRM, connector.StepCode: tuttiv1.LoginStep_LOGIN_STEP_CODE,
	}[step.Kind]}
	if step.Kind == connector.StepScan {
		code, err := qr.Encode(step.Text, qr.L)
		if err != nil {
			return nil, err
		}
		if res.QrCode, err = picture(code); err != nil {
			return nil, err
		}
		res.Text = ""
	}
	return res, nil
}

// codeInk is the color of the text on the page.
var codeInk = color.NRGBA{0x18, 0x19, 0x1B, 0xFF}

// picture draws a QR code up to its edges. The page puts the white around it.
func picture(code *qr.Code) ([]byte, error) {
	const scale = 6
	side := code.Size * scale
	img := image.NewPaletted(image.Rect(0, 0, side, side), color.Palette{color.White, codeInk})
	for i := range img.Pix {
		if code.Black(i%side/scale, i/side/scale) {
			img.Pix[i] = 1
		}
	}
	var out bytes.Buffer
	err := png.Encode(&out, img)
	return out.Bytes(), err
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
