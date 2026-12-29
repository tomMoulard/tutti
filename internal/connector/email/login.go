// Package email connects Tutti to a mail account, with IMAP to receive and
// SMTP to send.
package email

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
	"golang.org/x/sync/errgroup"

	"github.com/tomMoulard/tutti/internal/connector"
)

// ErrUnknownServer is the error when Tutti cannot find the servers of an address.
var ErrUnknownServer = errors.New("Tutti does not know the servers of this address: enter them") //nolint:revive,staticcheck // Tutti is a name.

// Login is what the user enters to connect an account.
type Login struct {
	Address  string `json:"address"`
	Password string `json:"password"`
	// Name is the sender name that other people see.
	Name string `json:"name"`
	// IMAP and SMTP are "host:port".
	IMAP string `json:"imap"`
	SMTP string `json:"smtp"`
	// Refresh is the permission of Google. It takes the place of the password.
	Refresh string `json:"refresh,omitempty"`
	google  *access
	// Dial limits the servers that the hub can reach. Nil permits all.
	Dial Dial `json:"-"`
}

// Dial opens a connection.
type Dial func(ctx context.Context, network, address string) (net.Conn, error)

type servers struct{ imap, smtp string }

var gmail = servers{"imap.gmail.com:993", "smtp.gmail.com:465"}

var providers = map[string]servers{
	"gmail.com":      gmail,
	"googlemail.com": gmail,
	"icloud.com":     {"imap.mail.me.com:993", "smtp.mail.me.com:587"},
	"me.com":         {"imap.mail.me.com:993", "smtp.mail.me.com:587"},
	"mac.com":        {"imap.mail.me.com:993", "smtp.mail.me.com:587"},
	"yahoo.com":      {"imap.mail.yahoo.com:993", "smtp.mail.yahoo.com:465"},
	"yahoo.fr":       {"imap.mail.yahoo.com:993", "smtp.mail.yahoo.com:465"},
	"fastmail.com":   {"imap.fastmail.com:993", "smtp.fastmail.com:465"},
	"gmx.com":        {"imap.gmx.com:993", "mail.gmx.com:587"},
	"gmx.fr":         {"imap.gmx.com:993", "mail.gmx.com:587"},
	"free.fr":        {"imap.free.fr:993", "smtp.free.fr:465"},
	"orange.fr":      {"imap.orange.fr:993", "smtp.orange.fr:465"},
	"laposte.net":    {"imap.laposte.net:993", "smtp.laposte.net:465"},
}

var microsoft = map[string]bool{
	"outlook.com": true, "hotmail.com": true, "hotmail.fr": true, "live.com": true, "live.fr": true, "msn.com": true, "outlook.fr": true,
}

var errMicrosoft = errors.New("Microsoft accepts no password from mail programs, so Tutti cannot connect this account yet") //nolint:revive,staticcheck // Microsoft is a name.

// Prepare makes the login complete: it cleans the address and finds the
// servers that the user did not enter.
func Prepare(ctx context.Context, l Login) (Login, error) {
	a, err := mail.ParseAddress(strings.TrimSpace(l.Address))
	if err != nil {
		return l, errors.New("this is not an email address")
	}
	l.Address = normalize(a.Address)
	l.IMAP, l.SMTP = strings.TrimSpace(l.IMAP), strings.TrimSpace(l.SMTP)
	if l.IMAP == "" && l.SMTP == "" {
		s, err := discover(ctx, l.Address[strings.LastIndex(l.Address, "@")+1:])
		if err != nil {
			return l, err
		}
		l.IMAP, l.SMTP = s.imap, s.smtp
	}
	if l.IMAP, err = withPort(l.IMAP, "993"); err != nil {
		return l, fmt.Errorf("the IMAP server is not valid: %w", err)
	}
	if l.SMTP, err = withPort(l.SMTP, "465"); err != nil {
		return l, fmt.Errorf("the SMTP server is not valid: %w", err)
	}
	if strings.HasSuffix(l.IMAP, ".gmail.com:993") {
		l.Password = strings.ReplaceAll(l.Password, " ", "") // Google shows app passwords with spaces.
	}
	return l, nil
}

func withPort(server, port string) (string, error) {
	if server == "" {
		return "", errors.New("it is missing")
	}
	if !strings.Contains(server, ":") {
		server += ":" + port
	}
	host, p, err := net.SplitHostPort(server)
	if err != nil {
		return "", err
	}
	if _, err := strconv.ParseUint(p, 10, 16); err != nil || host == "" || strings.ContainsAny(host, "/@ ") {
		return "", errors.New("use host:port")
	}
	return server, nil
}

// discover finds the servers of a domain. It never uses a server name that
// only DNS gives, because a false answer can then steal the password.
func discover(ctx context.Context, domain string) (servers, error) {
	if s, ok := providers[domain]; ok {
		return s, nil
	}
	if microsoft[domain] {
		return servers{}, errMicrosoft
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	records, err := net.DefaultResolver.LookupMX(ctx, domain)
	if err != nil {
		return servers{}, ErrUnknownServer
	}
	hosts := make([]string, len(records))
	for i, r := range records {
		hosts[i] = r.Host
	}
	return fromMX(hosts)
}

func fromMX(hosts []string) (servers, error) {
	for _, host := range hosts {
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		switch {
		case strings.HasSuffix(host, ".google.com"), strings.HasSuffix(host, ".googlemail.com"):
			return gmail, nil
		case strings.HasSuffix(host, ".outlook.com"):
			return servers{}, errMicrosoft
		case strings.HasSuffix(host, ".icloud.com"):
			return providers["icloud.com"], nil
		case strings.HasSuffix(host, ".messagingengine.com"):
			return providers["fastmail.com"], nil
		}
	}
	return servers{}, ErrUnknownServer
}

// Check logs in to both servers, and changes nothing there.
func Check(ctx context.Context, l Login) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		c, err := l.dialIMAP(ctx, nil)
		if err != nil {
			return err
		}
		_ = c.Logout().Wait()
		return c.Close()
	})
	g.Go(func() error {
		c, err := l.dialSMTP(ctx)
		if err != nil {
			return err
		}
		_ = c.Quit()
		return nil
	})
	return g.Wait()
}

// security selects the protection of a connection. Only a server on this
// computer can work without encryption.
type security int

const (
	implicitTLS security = iota
	startTLS
	plain
)

func securityOf(server string) (security, *tls.Config) {
	host, port, _ := net.SplitHostPort(server)
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return plain, nil
	}
	config := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if port == "143" || port == "587" || port == "25" {
		return startTLS, config
	}
	return implicitTLS, config
}

func (l Login) dial(ctx context.Context, server string) (net.Conn, security, *tls.Config, error) {
	mode, config := securityOf(server)
	open := l.Dial
	if open == nil {
		open = (&net.Dialer{}).DialContext
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := open(ctx, "tcp", server)
	if err == nil && mode == implicitTLS {
		safe := tls.Client(conn, config)
		if err = safe.HandshakeContext(ctx); err != nil {
			_ = conn.Close()
		}
		conn = safe
	}
	if err != nil {
		return nil, mode, nil, fmt.Errorf("cannot connect to %s: %w", server, err)
	}
	return conn, mode, config, nil
}

// dialIMAP logs in. The connection closes when ctx ends.
func (l Login) dialIMAP(ctx context.Context, onChange func()) (*imapclient.Client, error) {
	conn, mode, config, err := l.dial(ctx, l.IMAP)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	options := &imapclient.Options{
		TLSConfig: config, WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader},
		UnilateralDataHandler: &imapclient.UnilateralDataHandler{Mailbox: func(d *imapclient.UnilateralDataMailbox) {
			if d.NumMessages != nil && onChange != nil {
				onChange()
			}
		}},
	}
	var c *imapclient.Client
	if mode == startTLS {
		if c, err = imapclient.NewStartTLS(conn, options); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("%s: %w", l.IMAP, err)
		}
	} else {
		c = imapclient.New(conn, options)
	}
	if l.google != nil {
		token, _, err := l.google.get(ctx)
		if err == nil {
			err = c.Authenticate(xoauth2{l.Address, token})
		}
		if err != nil {
			_ = c.Close()
			return nil, fmt.Errorf("%s: %w", l.IMAP, err)
		}
		return c, nil
	}
	if err := c.Login(l.Address, l.Password).Wait(); err != nil {
		_ = c.Close()
		var refused *imap.Error
		if errors.As(err, &refused) && refused.Type == imap.StatusResponseTypeNo && !isTemporary(refused) {
			return nil, loginError(refused.Text)
		}
		return nil, fmt.Errorf("%s: %w", l.IMAP, err)
	}
	return c, nil
}

func isTemporary(e *imap.Error) bool {
	return e.Code == imap.ResponseCodeUnavailable || e.Code == imap.ResponseCodeLimit || e.Code == imap.ResponseCodeInUse ||
		strings.Contains(strings.ToLower(e.Text), "too many")
}

func (l Login) dialSMTP(ctx context.Context) (*smtp.Client, error) {
	conn, mode, config, err := l.dial(ctx, l.SMTP)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	var c *smtp.Client
	if mode == startTLS {
		if c, err = smtp.NewClientStartTLS(conn, config); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("%s: %w", l.SMTP, err)
		}
	} else {
		c = smtp.NewClient(conn)
	}
	auth := sasl.NewPlainClient("", l.Address, l.Password)
	if l.google != nil {
		token, _, err := l.google.get(ctx)
		if err == nil {
			err = c.Auth(xoauth2{l.Address, token})
		}
		if err != nil {
			_ = c.Close()
			return nil, fmt.Errorf("%s: %w", l.SMTP, err)
		}
		return c, nil
	}
	if !c.SupportsAuth("PLAIN") && c.SupportsAuth("LOGIN") {
		auth = sasl.NewLoginClient(l.Address, l.Password)
	}
	if err := c.Auth(auth); err != nil {
		_ = c.Close()
		var refused *smtp.SMTPError
		if errors.As(err, &refused) && !refused.Temporary() {
			return nil, loginError(refused.Message)
		}
		return nil, fmt.Errorf("%s: %w", l.SMTP, err)
	}
	return c, nil
}

func loginError(detail string) error {
	return fmt.Errorf("%w. Gmail, iCloud, and Yahoo need an app password, not your usual password. The server said: %s", connector.ErrLogin, detail)
}
