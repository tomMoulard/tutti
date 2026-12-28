package hub

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/email"
	"github.com/tomMoulard/tutti/internal/connector/telegram"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const maxRetryWait = 5 * time.Minute

// link is one connected network.
type link struct {
	connector connector.Connector
	accountID string
	address   string // Empty for a simulated network.

	// links.mu protects these.
	state tuttiv1.AccountState
	err   string
	stop  context.CancelFunc
	done  chan struct{}
}

// links holds the connected networks. The user can change them at any time.
type links struct {
	mu  sync.RWMutex
	all map[string]*link
	// start is set while the hub runs.
	start func(*link)
	// change allows one connect or disconnect at a time.
	change sync.Mutex
}

func (l *links) get(network string) *link {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.all[network]
}

func (l *links) account(network string) string {
	if x := l.get(network); x != nil {
		return x.accountID
	}
	return ""
}

// networks returns the connected networks in display order.
func (l *links) networks() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := []string{}
	for _, n := range core.Networks {
		if l.all[n.ID] != nil {
			out = append(out, n.ID)
		}
	}
	return out
}

// set replaces the link of a network, or removes it when x is nil. It waits
// until the old link stopped.
func (l *links) set(network string, x *link) {
	l.mu.Lock()
	old := l.all[network]
	delete(l.all, network)
	var done chan struct{}
	if old != nil && old.stop != nil {
		old.stop()
		done = old.done
	}
	l.mu.Unlock()
	if done != nil {
		<-done
	}
	if x == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.all == nil {
		l.all = map[string]*link{}
	}
	l.all[network] = x
	if l.start != nil {
		l.start(x)
	}
}

// run operates all the links until ctx ends.
func (l *links) run(ctx context.Context, h *Hub) {
	var active sync.WaitGroup
	l.mu.Lock()
	l.start = func(x *link) {
		linkCtx, stop := context.WithCancel(ctx)
		x.stop, x.done = stop, make(chan struct{})
		active.Go(func() {
			defer close(x.done)
			h.operate(linkCtx, x)
		})
	}
	for _, x := range l.all {
		l.start(x)
	}
	l.mu.Unlock()
	<-ctx.Done()
	l.mu.Lock()
	l.start = nil
	l.mu.Unlock()
	active.Wait()
}

func (h *Hub) setState(x *link, state tuttiv1.AccountState, err error) {
	h.links.mu.Lock()
	x.state, x.err = state, ""
	if err != nil {
		x.err = err.Error()
	}
	h.links.mu.Unlock()
	h.bus.account()
}

// operate keeps one network connected. A problem on one network never stops
// the others.
func (h *Hub) operate(ctx context.Context, x *link) {
	network := x.connector.Network()
	wait := time.Second
	for {
		err := x.connector.Run(ctx, func(ctx context.Context, e connector.Event) error {
			if _, ok := e.(connector.Connected); ok {
				wait = time.Second
				h.setState(x, tuttiv1.AccountState_ACCOUNT_STATE_CONNECTED, nil)
				return nil
			}
			err := h.ingest(ctx, network, e)
			if err != nil && ctx.Err() == nil {
				slog.Warn("event refused, the connector sends it again", "network", network, "error", err)
			}
			return err
		})
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			err = errors.New("the connection ended")
		}
		slog.Warn("network failed", "network", network, "error", err)
		h.setState(x, tuttiv1.AccountState_ACCOUNT_STATE_FAILED, err)
		if errors.Is(err, connector.ErrLogin) {
			return // The user must enter the login again.
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, maxRetryWait)
	}
}

// attach stores the login, when there is one, and starts the network.
func (h *Hub) attach(ctx context.Context, c connector.Connector, address string, sealed []byte) error {
	account, err := h.q.UpsertAccount(ctx, db.UpsertAccountParams{ID: newID(), OwnerID: h.ownerID, Network: c.Network()})
	if err != nil {
		return err
	}
	if sealed != nil {
		err := h.q.SetAccountLogin(ctx, db.SetAccountLoginParams{OwnerID: h.ownerID, Network: c.Network(), Login: sealed})
		if err != nil {
			return err
		}
	}
	h.links.set(c.Network(), &link{
		connector: c, accountID: account.ID, address: address, state: tuttiv1.AccountState_ACCOUNT_STATE_CONNECTING,
	})
	return nil
}

func (h *Hub) loginContext(network string) string { return h.ownerID + "/account/" + network }

// attachSaved connects the accounts of the last run.
func (h *Hub) attachSaved(ctx context.Context) error {
	rows, err := h.q.ListAccountLogins(ctx, h.ownerID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		c, address, err := h.openLogin(row)
		if err != nil {
			// The other networks must work, so the user connects this one again.
			slog.Error("cannot read a saved login, connect the account again", "network", row.Network, "error", err)
			continue
		}
		if err := h.attach(ctx, c, address, row.Login); err != nil {
			return err
		}
	}
	return nil
}

// openLogin makes the connector of a saved login.
func (h *Hub) openLogin(row db.Account) (connector.Connector, string, error) {
	text, err := h.secrets.Open(row.Login, h.loginContext(row.Network))
	if err != nil {
		return nil, "", err
	}
	switch row.Network {
	case "email":
		var login email.Login
		err := json.Unmarshal([]byte(text), &login)
		return email.New(login), login.Address, err
	case "telegram":
		var login telegram.Login
		err := json.Unmarshal([]byte(text), &login)
		return telegram.New(login), login.Phone, err
	}
	if d := h.drivers[row.Network]; d != nil {
		var saved formLogin
		if err := json.Unmarshal([]byte(text), &saved); err != nil {
			return nil, "", err
		}
		c, err := d.Open(saved.Login, h.keepLogin(row.Network, saved.Address))
		return c, saved.Address, err
	}
	return nil, "", errors.New("this version cannot connect the network")
}

// saveLogin encrypts a login and starts its network.
func (h *Hub) saveLogin(ctx context.Context, c connector.Connector, address string, login any) error {
	text, err := json.Marshal(login)
	if err != nil {
		return err
	}
	h.links.change.Lock()
	defer h.links.change.Unlock()
	err = h.attach(ctx, c, address, h.secrets.Seal(string(text), h.loginContext(c.Network())))
	h.bus.account()
	return err
}

// ListAccounts implements the API.
func (h *Hub) ListAccounts(context.Context, *tuttiv1.ListAccountsRequest) (*tuttiv1.ListAccountsResponse, error) {
	h.links.mu.RLock()
	defer h.links.mu.RUnlock()
	res := &tuttiv1.ListAccountsResponse{}
	for _, n := range core.Networks {
		a := &tuttiv1.Account{Network: n.ID, Label: n.Label, State: tuttiv1.AccountState_ACCOUNT_STATE_UNAVAILABLE}
		if d := h.drivers[n.ID]; d != nil {
			a.State, a.LoginForm = tuttiv1.AccountState_ACCOUNT_STATE_DISCONNECTED, protoForm(d.Form())
		} else if n.ID == "email" || n.ID == "telegram" {
			a.State = tuttiv1.AccountState_ACCOUNT_STATE_DISCONNECTED
		}
		if x := h.links.all[n.ID]; x != nil {
			a.State, a.Address, a.Error, a.Simulated = x.state, x.address, x.err, h.simulated
		}
		res.Accounts = append(res.Accounts, a)
	}
	return res, nil
}

// ConnectAccount implements the API.
func (h *Hub) ConnectAccount(ctx context.Context, r *tuttiv1.ConnectAccountRequest) (*tuttiv1.ConnectAccountResponse, error) {
	if h.simulated {
		return nil, precondition("this hub uses simulated networks: start Tutti with \"make run\" to connect a real account")
	}
	res := &tuttiv1.ConnectAccountResponse{}
	var err error
	switch {
	case r.GetEmail() != nil:
		err = h.connectEmail(ctx, r.GetEmail())
	case r.GetTelegram() != nil:
		res.Next, err = h.connectTelegram(ctx, r.GetTelegram())
	case r.GetForm() != nil:
		res, err = h.connectForm(ctx, r.GetForm())
	default:
		return nil, invalid("the login is missing")
	}
	var known *connect.Error
	if err != nil && !errors.As(err, &known) {
		code := connect.CodeUnavailable
		if errors.Is(err, connector.ErrLogin) {
			code = connect.CodeInvalidArgument
		}
		err = connect.NewError(code, err)
	}
	return res, err
}

func (h *Hub) connectEmail(ctx context.Context, in *tuttiv1.EmailLogin) error {
	if in.Password == "" {
		return invalid("the password is missing")
	}
	login, err := email.Prepare(ctx, email.Login{
		Address: in.Address, Password: in.Password, IMAP: in.ImapServer, SMTP: in.SmtpServer, Name: strings.TrimSpace(in.Name),
	})
	if err != nil {
		return invalid("%w", err)
	}
	if err := email.Check(ctx, login); err != nil {
		return err
	}
	return h.saveLogin(ctx, email.New(login), login.Address, login)
}

// connectTelegram needs two or three requests: the phone number, the code that
// Telegram sends, and the password when the account has one.
func (h *Hub) connectTelegram(ctx context.Context, in *tuttiv1.TelegramLogin) (tuttiv1.LoginStep, error) {
	const complete, code, password = tuttiv1.LoginStep_LOGIN_STEP_UNSPECIFIED, tuttiv1.LoginStep_LOGIN_STEP_CODE, tuttiv1.LoginStep_LOGIN_STEP_PASSWORD
	h.telegramMu.Lock()
	defer h.telegramMu.Unlock()
	if in.Code == "" && in.Password == "" {
		p, err := telegram.Start(ctx, telegram.Login{APIID: int(in.ApiId), APIHash: in.ApiHash, Phone: in.Phone})
		if err != nil {
			return complete, err
		}
		h.telegram = p
		return code, nil
	}
	if h.telegram == nil {
		return complete, precondition("ask for a code first")
	}
	if in.Code != "" {
		if err := h.telegram.Code(ctx, in.Code); err != nil {
			if !errors.Is(err, telegram.ErrPassword) {
				return complete, err
			}
			if in.Password == "" {
				return password, nil
			}
		} else {
			in.Password = ""
		}
	}
	if in.Password != "" {
		if err := h.telegram.Password(ctx, in.Password); err != nil {
			return complete, err
		}
	}
	login, err := h.telegram.Login()
	if err != nil {
		return complete, err
	}
	h.telegram = nil
	return complete, h.saveLogin(ctx, telegram.New(login), login.Phone, login)
}

// DisconnectAccount implements the API.
func (h *Hub) DisconnectAccount(ctx context.Context, r *tuttiv1.DisconnectAccountRequest) (*tuttiv1.DisconnectAccountResponse, error) {
	if h.simulated {
		return nil, precondition("a simulated network is always connected")
	}
	if _, ok := core.FindNetwork(r.Network); !ok {
		return nil, invalid("unknown network %q", r.Network)
	}
	h.logins.set(r.Network, nil)
	h.links.change.Lock()
	defer h.links.change.Unlock()
	if err := h.q.SetAccountLogin(ctx, db.SetAccountLoginParams{OwnerID: h.ownerID, Network: r.Network}); err != nil {
		return nil, err
	}
	h.links.set(r.Network, nil)
	h.bus.account()
	return &tuttiv1.DisconnectAccountResponse{}, nil
}
