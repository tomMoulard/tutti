package hub

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/email"
	"github.com/tomMoulard/tutti/internal/connector/phonesms"
	"github.com/tomMoulard/tutti/internal/connector/telegram"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const maxRetryWait = 5 * time.Minute

// link is one connected account.
type link struct {
	connector connector.Connector
	network   string
	accountID string
	address   string // Empty for a simulated network.

	// links.mu protects these.
	status

	stop context.CancelFunc
	done chan struct{}
	// history permits one request for older messages at a time.
	history sync.Mutex
}

// shownAddress is what the user sees as the address of the account.
func (x *link) shownAddress() string {
	if n, ok := x.connector.(connector.Named); ok {
		return cmp.Or(n.AccountName(), x.address)
	}
	return x.address
}

func (x *link) workspace() string {
	if w, ok := x.connector.(connector.Worker); ok {
		return w.Workspace()
	}
	return ""
}

// status is what the user sees of an account.
type status struct {
	state tuttiv1.AccountState
	err   string
	// failures counts the failed connections since the last good one.
	failures int
	// refused is the reason when the network refused the login. Only the user
	// can repair this.
	refused  error
	name     string
	newChats bool
	lastSync *time.Time
	// savedSync is the last sync in the database.
	savedSync time.Time
	// importedDays is the longest period of old messages that Tutti read.
	importedDays int32
	// chatTime is the usual time for the old messages of one chat. It is 0 until
	// the import completed a chat.
	chatTime time.Duration
}

// links holds the connected accounts. The user can change them at any time.
type links struct {
	mu  sync.RWMutex
	all map[string]*link // By the ID of the account.
	// start is set while the hub runs.
	start func(*link)
	// change allows one connect or disconnect at a time.
	change sync.Mutex
}

func (l *links) get(accountID string) *link {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.all[accountID]
}

// list returns all the accounts. The one for new chats is first, then the
// oldest.
func (l *links) list() []*link {
	l.mu.RLock()
	defer l.mu.RUnlock()
	var out []*link
	for _, id := range slices.Sorted(maps.Keys(l.all)) { // An ID starts with its time.
		out = append(out, l.all[id])
	}
	slices.SortStableFunc(out, func(a, b *link) int { return cmp.Compare(rank(a), rank(b)) })
	return out
}

func rank(x *link) int {
	if x.newChats {
		return 0
	}
	return 1
}

// of returns the accounts of a network, the one for new chats first.
func (l *links) of(network string) []*link {
	return slices.DeleteFunc(l.list(), func(x *link) bool { return x.network != network })
}

// first returns the account for new chats of a network, or nil.
func (l *links) first(network string) *link {
	if all := l.of(network); len(all) > 0 {
		return all[0]
	}
	return nil
}

// ids returns the IDs of the connected accounts.
func (l *links) ids() []string { return idsOf(l.list()) }

func idsOf(links []*link) []string {
	out := []string{}
	for _, x := range links {
		out = append(out, x.accountID)
	}
	return out
}

// networks returns the connected networks in display order.
func (l *links) networks() []string {
	out := []string{}
	for _, n := range core.Networks {
		if l.first(n.ID) != nil {
			out = append(out, n.ID)
		}
	}
	return out
}

// set replaces the link of an account, or removes it when x is nil. It waits
// until the old link stopped.
func (l *links) set(accountID string, x *link) {
	l.mu.Lock()
	old := l.all[accountID]
	delete(l.all, accountID)
	l.mu.Unlock()
	if old != nil {
		l.pause(old)
	}
	if x == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.all == nil {
		l.all = map[string]*link{}
	}
	l.all[accountID] = x
	if l.start != nil {
		l.start(x)
	}
}

// pause stops a link, and waits until it stopped.
func (l *links) pause(x *link) {
	l.mu.RLock()
	stop, done := x.stop, x.done
	l.mu.RUnlock()
	if stop != nil {
		stop()
		<-done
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
		x.failures++
	} else {
		x.failures = 0
	}
	h.links.mu.Unlock()
	h.bus.account()
}

func (l *links) status(x *link) status {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return x.status
}

func (l *links) setChatTime(x *link, d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	x.chatTime = d
}

// refusal returns an error when the user must connect the account again.
func (l *links) refusal(x *link) error {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return x.refused
}

// operate keeps one account connected. A problem on one account never stops
// the others.
func (h *Hub) operate(ctx context.Context, x *link) {
	network := x.network
	var history sync.WaitGroup
	defer history.Wait()
	if days, _, err := h.readBack(ctx, x); err != nil { // Before Run, which reads the period.
		slogWarn("read the period of the old messages", x, err)
	} else if days > 0 {
		history.Go(func() { h.importOlder(ctx, x) })
	}
	wait := time.Second
	for {
		err := x.connector.Run(ctx, func(ctx context.Context, e connector.Event) error {
			_, connected := e.(connector.Connected)
			h.noteSync(ctx, x, connected)
			if connected {
				wait = time.Second
				h.setState(x, tuttiv1.AccountState_ACCOUNT_STATE_CONNECTED, nil)
				h.photosWanted()
				history.Go(func() { h.syncBlocked(ctx, x) })
				history.Go(func() {
					if err := h.releaseHeld(ctx, x.accountID, network); err != nil && ctx.Err() == nil {
						slogWarn("send what waited for a network", x, err)
					}
				})
				return nil
			}
			if _, ok := e.(connector.BlocksChanged); ok {
				// The answer can need the thread that delivers this event.
				history.Go(func() { h.syncBlocked(ctx, x) })
				return nil
			}
			err := h.ingest(ctx, x, e)
			if err != nil && ctx.Err() == nil {
				slog.Warn("event refused, the connector sends it again", "network", network, "error", err)
			}
			return err
		})
		h.saveSync(ctx, x)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			err = errors.New("the connection ended")
		}
		slog.Warn("network failed", "network", network, "error", err)
		if errors.Is(err, connector.ErrLogin) {
			h.links.mu.Lock()
			x.refused = precondition("%s is not connected: %s", core.Label(network), strings.TrimPrefix(err.Error(), connector.ErrLogin.Error()+": "))
			h.links.mu.Unlock()
		}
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

// attach stores the login, when there is one, and starts the account. The same
// address on the same network is the same account, so its chats continue.
func (h *Hub) attach(ctx context.Context, c connector.Connector, address, name string, sealed []byte) error {
	network := c.Network()
	if sealed != nil {
		if err := h.q.NameAccount(ctx, db.NameAccountParams{OwnerID: h.ownerID, Network: network, Address: address}); err != nil {
			return err
		}
	}
	p := db.UpsertAccountParams{ID: newID(), OwnerID: h.ownerID, Network: network, Address: address}
	if h.simulated {
		p.ImportedDays = firstDays // A simulated network gives nothing at its start.
	}
	account, err := h.q.UpsertAccount(ctx, p)
	if err != nil {
		return err
	}
	if sealed != nil {
		if err := h.q.SetAccountLogin(ctx, db.SetAccountLoginParams{OwnerID: h.ownerID, ID: account.ID, Login: sealed}); err != nil {
			return err
		}
	}
	if name != "" && name != account.Name {
		if err := h.q.RenameAccount(ctx, db.RenameAccountParams{OwnerID: h.ownerID, ID: account.ID, Name: name}); err != nil {
			return err
		}
		account.Name = name
	}
	old := h.links.get(account.ID)
	h.links.set(account.ID, &link{
		connector: c, network: network, accountID: account.ID, address: address, status: status{
			state: tuttiv1.AccountState_ACCOUNT_STATE_CONNECTING, name: account.Name, newChats: account.NewChats,
			lastSync: account.LastSync, importedDays: account.ImportedDays,
		},
	})
	if old == nil || sealed == nil {
		return nil
	}
	// The new login works, so a file of the old one that stays is not an error.
	if f, ok := old.connector.(connector.Forgetter); ok {
		if err := f.Forget(ctx); err != nil {
			slog.Warn("the files of the old login are still here", "network", network, "error", err)
		}
	}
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
		if err := h.attach(ctx, c, address, "", row.Login); err != nil {
			return err
		}
	}
	return nil
}

// openLogin makes the connector of a saved login.
func (h *Hub) openLogin(row db.Account) (connector.Connector, string, error) {
	if c, address, err := h.openPhone(row); c != nil || err != nil {
		return c, address, err
	}
	if d := h.drivers[row.Network]; d != nil {
		saved, err := h.savedForm(row)
		if err != nil {
			return nil, "", err
		}
		c, err := d.Open(saved.Login, h.keepLogin(row.Network, saved.Address))
		return c, saved.Address, err
	}
	text, err := h.secrets.Open(row.Login, h.loginContext(row.Network))
	if err != nil {
		return nil, "", err
	}
	switch row.Network {
	case "email":
		var login email.Login
		err := json.Unmarshal([]byte(text), &login)
		login.Dial = h.dial
		return email.New(h.google.Use(login)), login.Address, err
	case "telegram":
		var login telegram.Login
		err := json.Unmarshal([]byte(text), &login)
		return telegram.New(login), login.Phone, err
	}
	return nil, "", errors.New("this version cannot connect the network")
}

// saveLogin encrypts a login and starts its account.
func (h *Hub) saveLogin(ctx context.Context, c connector.Connector, address, name string, login any) error {
	text, err := json.Marshal(login)
	if err != nil {
		return err
	}
	h.links.change.Lock()
	defer h.links.change.Unlock()
	err = h.attach(ctx, c, address, name, h.secrets.Seal(string(text), h.loginContext(c.Network())))
	h.bus.account()
	return err
}

// ListAccounts implements the API.
func (h *Hub) ListAccounts(ctx context.Context, _ *tuttiv1.ListAccountsRequest) (*tuttiv1.ListAccountsResponse, error) {
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.ListAccountsResponse{Google: h.google != nil && !h.simulated, TelegramApp: h.telegramApp != telegram.App{}}
	for _, id := range core.OrderNetworks(core.NetworkIDs(), s.NetworkOrder) {
		n, _ := core.FindNetwork(id)
		none := &tuttiv1.Account{Network: n.ID, Label: n.Label, State: tuttiv1.AccountState_ACCOUNT_STATE_UNAVAILABLE}
		if d := h.drivers[n.ID]; d != nil {
			form := d.Form()
			none.State, none.LoginForm, none.Single = tuttiv1.AccountState_ACCOUNT_STATE_DISCONNECTED, protoForm(form), form.Single
		} else if n.ID == "email" || n.ID == "telegram" {
			none.State = tuttiv1.AccountState_ACCOUNT_STATE_DISCONNECTED
		}
		all := h.links.of(n.ID)
		if len(all) == 0 {
			res.Accounts = append(res.Accounts, none)
		}
		for i, x := range all {
			now := h.links.status(x)
			_, onPhone := x.connector.(*phonesms.Connector)
			res.Accounts = append(res.Accounts, &tuttiv1.Account{
				Id: x.accountID, Network: n.ID, Label: n.Label, LoginForm: none.LoginForm, Single: none.Single,
				State: now.state, Address: x.shownAddress(), Error: now.err, Simulated: h.simulated, Name: now.name, NewChats: i == 0,
				LastSync: timestamp(now.lastSync), SignedOut: now.refused != nil, CanImport: x.connector.Capabilities().History, OnPhone: onPhone,
			})
		}
	}
	return res, nil
}

// ConnectAccount implements the API.
func (h *Hub) ConnectAccount(ctx context.Context, r *tuttiv1.ConnectAccountRequest) (*tuttiv1.ConnectAccountResponse, error) {
	if h.simulated {
		return nil, precondition("this hub uses simulated networks: start Tutti with \"make run\" to connect a real account")
	}
	name, err := accountName(r.AccountName)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.ConnectAccountResponse{}
	switch {
	case r.GetEmail() != nil:
		err = h.connectEmail(ctx, name, r.GetEmail())
	case r.GetGoogle() != nil:
		res, err = h.connectGoogle(ctx, name, r.GetGoogle())
	case r.GetTelegram() != nil:
		res.Next, err = h.connectTelegram(ctx, name, r.GetTelegram())
	case r.GetPhoneSms() != nil:
		err = h.connectPhone(ctx, name, r.GetPhoneSms())
	case r.GetForm() != nil:
		res, err = h.connectForm(ctx, name, r.GetForm())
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

func (h *Hub) connectEmail(ctx context.Context, name string, in *tuttiv1.EmailLogin) error {
	if in.Password == "" {
		return invalid("the password is missing")
	}
	login, err := email.Prepare(ctx, email.Login{
		Address: in.Address, Password: in.Password, IMAP: in.ImapServer, SMTP: in.SmtpServer, Name: strings.TrimSpace(in.Name), Dial: h.dial,
	})
	if err != nil {
		return invalid("%w", err)
	}
	if err := email.Check(ctx, login); err != nil {
		return err
	}
	return h.saveLogin(ctx, email.New(login), login.Address, name, login)
}

// connectTelegram needs two or three requests: the phone number, the code that
// Telegram sends, and the password when the account has one.
func (h *Hub) connectTelegram(ctx context.Context, name string, in *tuttiv1.TelegramLogin) (tuttiv1.LoginStep, error) {
	const complete, code, password = tuttiv1.LoginStep_LOGIN_STEP_UNSPECIFIED, tuttiv1.LoginStep_LOGIN_STEP_CODE, tuttiv1.LoginStep_LOGIN_STEP_PASSWORD
	h.telegramMu.Lock()
	defer h.telegramMu.Unlock()
	if in.Code == "" && in.Password == "" {
		p, err := telegram.Start(ctx, telegram.Login{App: cmp.Or(h.telegramApp, telegram.App{APIID: int(in.ApiId), APIHash: in.ApiHash}), Phone: in.Phone})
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
	return complete, h.saveLogin(ctx, telegram.New(login), login.Phone, name, login)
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
	if err := h.q.ForgetLogins(ctx, db.ForgetLoginsParams{OwnerID: h.ownerID, Network: r.Network, ID: r.AccountId}); err != nil {
		return nil, err
	}
	var problem error
	for _, x := range h.links.of(r.Network) {
		if r.AccountId == "" || r.AccountId == x.accountID {
			h.links.set(x.accountID, nil)
			if f, ok := x.connector.(connector.Forgetter); ok {
				problem = errors.Join(problem, f.Forget(ctx))
			}
		}
	}
	h.bus.account()
	if problem != nil {
		return nil, fmt.Errorf("the account is not connected now, but its keys are still on the computer of Tutti: %w", problem)
	}
	return &tuttiv1.DisconnectAccountResponse{}, nil
}

// linkOf returns the connected account of a conversation, a file, or a call. It
// never takes a different account of the same network, because the other person
// would then see a different sender.
func (h *Hub) linkOf(accountID, network string) (*link, error) {
	if x := h.links.get(accountID); x != nil {
		return x, nil
	}
	if _, err := h.connector(network); err != nil {
		return nil, err
	}
	return nil, precondition("your %s account of this conversation is not connected: connect it in the settings", core.Label(network))
}

// pickLink returns the account that a new message to a person leaves from:
// the one that the user selected, or the one that the latest message used.
func (h *Hub) pickLink(ctx context.Context, personID, network, accountID string) (*link, error) {
	if accountID != "" {
		x, err := h.linkOf(accountID, network)
		if err == nil && x.network != network {
			return nil, invalid("this account is not on %s", core.Label(network))
		}
		if err == nil {
			err = h.guardSpace(ctx, accountID)
		}
		return x, err
	}
	if _, err := h.connector(network); err != nil {
		return nil, err
	}
	last, err := h.lastAccounts(ctx, personID)
	if err != nil {
		return nil, err
	}
	if last[network] == "" {
		return nil, precondition("your %s account is in another space: open that space first", core.Label(network))
	}
	return h.linkOf(last[network], network)
}

// lastAccounts returns, for each network, the account that the latest message
// with a person used. Without a message, it is the account for new chats.
func (h *Hub) lastAccounts(ctx context.Context, personID string) (map[string]string, error) {
	open, err := h.openLinks(ctx)
	if err != nil {
		return nil, err
	}
	accounts := make([]string, len(open))
	for i, x := range open {
		accounts[i] = x.accountID
	}
	rows, err := h.q.ListPersonAccounts(ctx, db.ListPersonAccountsParams{OwnerID: h.ownerID, PersonID: personID, Accounts: accounts})
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, x := range open {
		if out[x.network] == "" {
			out[x.network] = x.accountID
		}
	}
	for _, r := range rows {
		out[r.Network] = r.AccountID
	}
	return out, nil
}
