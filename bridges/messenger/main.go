// Command messenger connects Tutti to Facebook Messenger, with the session of
// the browser of the user. Most chats have end-to-end encryption, so Tutti is
// also a device of the account, as WhatsApp Web is.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"
	zerologger "github.com/rs/zerolog/log"
	signallogger "go.mau.fi/libsignal/logger"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"

	"github.com/tomMoulard/tutti/bridges/internal/files"
	"github.com/tomMoulard/tutti/bridges/internal/meta"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

func main() {
	silence()
	if err := bridge.Serve(context.Background(), driver{files.Folder()}, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "messenger:", err)
		os.Exit(1)
	}
}

// silence stops the logs of the libraries, because they can have parts of
// messages and keys. The one of libsignal also writes to the standard output,
// where only the hub reads.
func silence() {
	zerologger.Logger = zerolog.Nop()
	signallogger.Logger = quiet{}
}

type quiet struct{}

func (quiet) Debug(string, string)   {}
func (quiet) Info(string, string)    {}
func (quiet) Warning(string, string) {}
func (quiet) Error(string, string)   {}
func (quiet) Configure(string)       {}

type driver struct{ data string }

var _ bridge.Forgetter = driver{}

func (driver) Network() string      { return "messenger" }
func (driver) Form() connector.Form { return connector.Form{} } // The hub has it.

type login struct {
	Me int64
	// Session is new for each login. The keys of the device stay when the same
	// account logs in again.
	Session string
	// Platform is the website of the cookies. The cookies do not keep it.
	Platform types.Platform
	Cookies  *cookies.Cookies
}

// platforms are the two websites. Each one has its own cookies.
var platforms = []types.Platform{types.Facebook, types.Messenger}

func (d driver) Start(_ context.Context, fields map[string]string) (*connector.Pending, error) {
	jar, err := readCookies(fields)
	if err != nil {
		return nil, err
	}
	return connector.Begin(func(ctx context.Context, _ func(connector.Step)) (connector.Step, error) {
		return d.connect(ctx, jar, func(jar *cookies.Cookies) site { return newClient(jar, nil, meta.Transport()) })
	}), nil
}

func readCookies(fields map[string]string) (*cookies.Cookies, error) {
	return meta.ReadCookies(types.Facebook, fields["request"], nil, "www.facebook.com", "www.messenger.com")
}

// connect finds the website of the cookies. Each website gets its own copy,
// because an answer can change the cookies or remove them.
func (d driver) connect(ctx context.Context, given *cookies.Cookies, open func(*cookies.Cookies) site) (connector.Step, error) {
	var jar *cookies.Cookies
	var user types.UserInfo
	var err error
	for _, p := range platforms {
		jar = &cookies.Cookies{Platform: p}
		jar.UpdateValues(given.GetAll())
		if user, _, err = open(jar).LoadMessagesPage(ctx); !errors.Is(err, httpclient.ErrTokenInvalidated) {
			break
		}
	}
	if err != nil {
		return connector.Step{}, explain(err)
	}
	l := login{user.GetFBID(), uuid.NewString(), jar.Platform, jar}
	if l.Me == 0 {
		return connector.Step{}, errors.New("the page of Messenger does not tell who you are: copy the request again")
	}
	if err := os.WriteFile(d.path(l.Me, "login"), []byte(l.Session), 0o600); err != nil {
		return connector.Step{}, err
	}
	text, err := json.Marshal(l)
	return connector.Step{Kind: connector.StepDone, Login: text, Address: user.GetName()}, err
}

func (d driver) path(me int64, kind string) string {
	return filepath.Join(d.data, strconv.FormatInt(me, 10)+"."+kind)
}

func read(data json.RawMessage) (login, error) {
	l := login{Cookies: &cookies.Cookies{}}
	err := json.Unmarshal(data, &l)
	l.Cookies.Platform = l.Platform
	if err == nil && (l.Me == 0 || !l.Cookies.IsLoggedIn()) {
		err = fmt.Errorf("%w: copy a request again", connector.ErrLogin)
	}
	return l, err
}

func (d driver) Open(data json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	l, err := read(data)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := files.Database(ctx, d.data, filepath.Base(d.path(l.Me, "db")))
	if err != nil {
		return nil, err
	}
	k, err := newStore(ctx, db)
	if err != nil {
		return nil, err
	}
	c, err := newConnector(ctx, l.Me, k, func(h handler) site { return newClient(l.Cookies, h, meta.Transport()) })
	if err != nil {
		return nil, err
	}
	c.save = meta.Saver(l, string(data), save)
	return c, nil
}

// Forget removes the keys and the chats of an account from this computer. It
// keeps them when a new login of the same account uses them now.
func (d driver) Forget(data json.RawMessage) error {
	l, err := read(data)
	if err != nil {
		return err
	}
	last, err := os.ReadFile(d.path(l.Me, "login"))
	if err == nil && strings.TrimSpace(string(last)) != l.Session {
		return nil
	}
	for _, kind := range []string{"db", "db-wal", "db-shm", "login"} {
		if e := os.Remove(d.path(l.Me, kind)); e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
	}
	return nil
}
