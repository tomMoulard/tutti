// Package irc connects the user to an IRC server, as an IRC program does. The
// messages leave with the nickname of the user.
package irc

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

// Login is what the user enters to connect to a server.
type Login struct {
	// Server is "host:port".
	Server   string   `json:"server"`
	Nick     string   `json:"nick"`
	Account  string   `json:"account,omitempty"`
	Password string   `json:"password,omitempty"`
	Channels []string `json:"channels,omitempty"`
	// Parts holds the IDs of the lines after the first one of the long messages
	// of the user. The history of the server gives each line as a message.
	Parts []string `json:"parts,omitempty"`
	// Joined holds the channels that have their first message in Tutti.
	Joined []string `json:"joined,omitempty"`
}

// Driver logs in to an IRC server.
type Driver struct {
	// Dial limits the servers that the hub can reach. Nil permits all.
	Dial connector.Dial
}

var (
	_ connector.Limiter   = Driver{}
	_ connector.Exclusive = Driver{}
)

// Network implements connector.Driver.
func (Driver) Network() string { return "irc" }

// Limit implements connector.Limiter.
func (Driver) Limit(dial connector.Dial) connector.Driver { return Driver{Dial: dial} }

// Form implements connector.Driver.
func (Driver) Form() connector.Form {
	return connector.Form{
		Help: "Tutti connects to the server with TLS, and joins your channels each time. " +
			"The password is the one of your nickname, which you gave to NickServ. To change the channels, select \"Add another account\". Then enter the same server and nickname, and all your channels.",
		Warning: "IRC keeps no messages. If the server has no history, you do not get what people write while Tutti is not connected. " +
			"The other people can see the internet address of Tutti on some servers.",
		Links: []connector.Link{{Label: "About Libera.Chat", URL: "https://libera.chat/guides/"}},
		Fields: []connector.Field{
			{Key: "server", Label: "Server", Placeholder: "irc.libera.chat"},
			{Key: "nick", Label: "Nickname", Placeholder: "sam"},
			{Key: "password", Label: "Password of the nickname", Placeholder: "Only for a registered nickname", Secret: true, Optional: true},
			{Key: "account", Label: "Account", Placeholder: "Only if it is not the nickname", Optional: true},
			{Key: "channels", Label: "Channels", Placeholder: "#tutti, #help", Optional: true},
		},
		Action: "Connect IRC",
	}
}

const maxChannels = 50

var (
	goodNick    = regexp.MustCompile("^[^\\s:#&@!,*?0-9\x00-\x1f-][^\\s:@!,*?\x00-\x1f]{0,62}$")
	goodChannel = regexp.MustCompile("^[#&+!][^\\s,:\x00-\x1f]{1,99}$")
)

// newLogin reads the values of the form. Each one becomes a part of a command,
// so it cannot have a space or the end of a line.
func newLogin(values map[string]string) (Login, error) {
	l := Login{Nick: strings.TrimSpace(values["nick"]), Account: strings.TrimSpace(values["account"]), Password: values["password"]}
	server := strings.ToLower(strings.TrimSpace(values["server"]))
	if !strings.Contains(server, ":") {
		server += ":6697"
	}
	host, port, err := net.SplitHostPort(server)
	if n, e := strconv.ParseUint(port, 10, 16); err != nil || e != nil || n == 0 || host == "" || strings.ContainsAny(host, "/@ ") {
		return l, errors.New("the server is not valid: use a name such as irc.libera.chat, or host:port")
	}
	l.Server = server
	if !goodNick.MatchString(l.Nick) {
		return l, errors.New("the nickname is not valid: use letters and numbers, without a space")
	}
	if l.Account != "" && !goodNick.MatchString(l.Account) {
		return l, errors.New("the account is not valid")
	}
	if strings.ContainsAny(l.Password, " \r\n\x00") {
		return l, errors.New("a password of IRC cannot have a space")
	}
	for _, name := range strings.FieldsFunc(values["channels"], func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if !strings.ContainsAny(name[:1], "#&+!") {
			name = "#" + name
		}
		if !goodChannel.MatchString(name) {
			return l, fmt.Errorf("%q is not a channel", name)
		}
		if !slices.Contains(l.Channels, name) {
			l.Channels = append(l.Channels, name)
		}
	}
	if len(l.Channels) > maxChannels {
		return l, fmt.Errorf("Tutti joins %d channels at most", maxChannels) //nolint:staticcheck // Tutti is a name.
	}
	return l, nil
}

func (l Login) host() string {
	host, _, _ := net.SplitHostPort(l.Server)
	return host
}

func (l Login) address() string { return l.Nick + " on " + l.host() }

func (l Login) account() string { return cmp.Or(l.Account, l.Nick) }

// Start implements connector.Driver. It logs in one time, and joins no channel.
func (d Driver) Start(ctx context.Context, values map[string]string) (*connector.Pending, error) {
	l, err := newLogin(values)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", connector.ErrLogin, err)
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	s, err := l.dial(ctx, d.Dial)
	if err != nil {
		return nil, err
	}
	defer s.close()
	if err := s.register(l, true); err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("the IRC server does not answer")
		}
		return nil, err
	}
	return connector.Done(l, l.address())
}

// Address implements connector.Exclusive. A server gives a nickname to one
// connection only.
func (Driver) Address(values map[string]string) string {
	l, err := newLogin(values)
	if err != nil {
		return ""
	}
	return l.address()
}

// Continue implements connector.Exclusive.
func (Driver) Continue(login json.RawMessage, old connector.Connector) (json.RawMessage, error) {
	var l Login
	if err := json.Unmarshal(login, &l); err != nil {
		return nil, err
	}
	if c, ok := old.(*Connector); ok {
		c.mu.Lock()
		l.Parts, l.Joined = c.login.Parts, c.login.Joined
		c.mu.Unlock()
	}
	return json.Marshal(l) //nolint:gosec // The hub encrypts the login.
}

// Open implements connector.Driver.
func (d Driver) Open(login json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	var l Login
	if err := json.Unmarshal(login, &l); err != nil {
		return nil, err
	}
	return newConnector(l, d.Dial, save), nil
}
