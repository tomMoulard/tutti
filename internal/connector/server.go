package connector

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CleanServer returns the address of a server that a user enters, without a
// path at its end. Only a server on this computer can work without encryption,
// because each request has the login.
func CleanServer(text, example string) (string, error) {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(u.Host, " @") {
		return "", fmt.Errorf("the address of the server is not valid: use an address such as %s", example)
	}
	local := false
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		local = ip.IsLoopback()
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", errors.New("the address of the server must start with https://")
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

// NewClient sends requests to the server of a user. Without dial, it reaches
// all the servers.
func NewClient(dial Dial) *http.Client {
	if dial == nil {
		dial = (&net.Dialer{Timeout: 15 * time.Second}).DialContext
	}
	return &http.Client{
		// No proxy, because dial must see the address of the server.
		Transport: &http.Transport{DialContext: dial, TLSHandshakeTimeout: 15 * time.Second, IdleConnTimeout: time.Minute, ForceAttemptHTTP2: true},
		// A request has the login, so it goes to the server of the user only.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Unreachable removes the address of a request, which can be long, from an
// error of the client.
func Unreachable(server string, err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return fmt.Errorf("cannot reach the %s server: %w", server, u.Err)
	}
	return err
}
