package irc

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

// The times of a connection. A test changes them.
var (
	pingEvery = 90 * time.Second
	silence   = 4 * time.Minute // The server is gone after this time.
	nickWait  = 10 * time.Second
	quitWait  = 2 * time.Second // For the answer of the server to QUIT.
)

// session is one connection to a server.
type session struct {
	conn net.Conn
	in   *bufio.Reader
	stop func() bool
	// reading closes when listen ends. It is nil when nothing listens.
	reading chan struct{}

	writing sync.Mutex
	// These do not change after the login, except nick, which the lock of the
	// connector protects.
	nick    string
	caps    map[string]string
	support map[string]string
}

// dial opens a connection, which closes when ctx ends. Only a server on this
// computer can work without encryption.
func (l Login) dial(ctx context.Context, open connector.Dial) (*session, error) {
	if open == nil {
		open = (&net.Dialer{}).DialContext
	}
	wait, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, err := open(wait, "tcp", l.Server)
	if ip := net.ParseIP(l.host()); err == nil && (ip == nil || !ip.IsLoopback()) {
		safe := tls.Client(conn, &tls.Config{ServerName: l.host(), MinVersion: tls.VersionTLS12})
		if err = safe.HandshakeContext(wait); err != nil {
			_ = conn.Close()
		}
		conn = safe
	}
	if err != nil {
		return nil, fmt.Errorf("cannot connect to %s: %w", l.Server, err)
	}
	return &session{
		conn: conn, in: bufio.NewReaderSize(conn, 16<<10), stop: context.AfterFunc(ctx, func() { _ = conn.Close() }),
		caps: map[string]string{}, support: map[string]string{},
	}, nil
}

// close leaves the server, and waits until the server ends the connection. The
// nickname is free then, and the next connection can use it at once.
func (s *session) close() {
	defer s.conn.Close() //nolint:errcheck // The connection is over.
	s.stop()
	_ = s.conn.SetWriteDeadline(time.Now().Add(quitWait)) // It also ends a write that blocks.
	if s.write("QUIT") != nil {
		return
	}
	if s.reading != nil {
		select {
		case <-s.reading:
		case <-time.After(quitWait):
		}
		return
	}
	timeout := time.AfterFunc(quitWait, func() { _ = s.conn.Close() })
	defer timeout.Stop()
	for {
		if _, err := s.read(); err != nil {
			return
		}
	}
}

// write sends commands. The last parameter of each one can have spaces.
func (s *session) write(lines ...string) error {
	s.writing.Lock()
	defer s.writing.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
	_, err := s.conn.Write([]byte(strings.Join(lines, "\r\n") + "\r\n"))
	return err
}

// read returns the next line, and answers the questions of the server that only
// ask if Tutti is there.
func (s *session) read() (line, error) {
	for {
		_ = s.conn.SetReadDeadline(time.Now().Add(silence))
		text, err := s.in.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			return line{}, errors.New("the server sends a line that is too long")
		}
		if err != nil {
			return line{}, fmt.Errorf("the connection to the IRC server ended: %w", err)
		}
		switch l := parse(string(text)); l.command {
		case "":
		case "PING":
			if err := s.write("PONG :" + l.arg(-1)); err != nil {
				return line{}, err
			}
		case "ERROR":
			return line{}, fmt.Errorf("the IRC server closed the connection: %s", l.arg(-1))
		default:
			return l, nil
		}
	}
}

// wanted are the functions of the server that Tutti uses.
var wanted = []string{"message-tags", "server-time", "echo-message", "batch", historyCap, "sasl"}

const historyCap = "draft/chathistory"

// register logs in, until the server accepts the commands of a user. With
// check, a nickname of a different person is an error.
func (s *session) register(l Login, check bool) error {
	s.nick = l.Nick
	if err := s.write("CAP LS 302", "NICK "+l.Nick, "USER tutti 0 * :"+l.Nick); err != nil {
		return err
	}
	offered, loggedIn, welcome := map[string]string{}, false, false
	for {
		m, err := s.read()
		if err != nil {
			return err
		}
		switch m.command {
		case "CAP":
			err = s.negotiate(m, l, offered)
		case "AUTHENTICATE":
			err = s.authenticate(l)
		case "903", "907":
			loggedIn = true
			err = s.write("CAP END")
		case "902", "904", "905", "906", "464":
			return fmt.Errorf("%w: %s", connector.ErrLogin, m.arg(-1))
		case "432":
			return fmt.Errorf("%w: the server does not accept this nickname", connector.ErrLogin)
		case "433", "436", "437":
			if welcome {
				continue
			}
			if check && l.Password == "" {
				return fmt.Errorf("%w: a person uses this nickname now: choose a different one, or enter its password", connector.ErrLogin)
			}
			if len(s.nick) > len(l.Nick)+4 {
				return errors.New("the nickname is in use on the server")
			}
			// The last connection of the user can still be there.
			s.nick += "_"
			err = s.write("NICK " + s.nick)
		case "465":
			return fmt.Errorf("the IRC server does not accept this connection: %s", m.arg(-1))
		case "001":
			welcome, s.nick = true, m.arg(0)
		case "005":
			for _, p := range m.params[min(1, len(m.params)):] {
				key, value, _ := strings.Cut(p, "=")
				s.support[key] = value
			}
		case "376", "422":
			if l.Password != "" && !loggedIn {
				return s.nickServ(l)
			}
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (s *session) negotiate(m line, l Login, offered map[string]string) error {
	switch strings.ToUpper(m.arg(1)) {
	case "LS":
		for field := range strings.FieldsSeq(m.arg(-1)) {
			name, value, _ := strings.Cut(field, "=")
			offered[name] = value
		}
		if m.arg(2) == "*" && len(m.params) > 3 {
			return nil // More lines come.
		}
		var ask []string
		for _, name := range wanted {
			value, ok := offered[name]
			if name == "sasl" {
				ok = ok && l.Password != "" && (value == "" || slices.Contains(strings.Split(value, ","), "PLAIN"))
			}
			if ok {
				ask = append(ask, name)
			}
		}
		if len(ask) == 0 {
			return s.write("CAP END")
		}
		return s.write("CAP REQ :" + strings.Join(ask, " "))
	case "ACK":
		for name := range strings.FieldsSeq(m.arg(-1)) {
			s.caps[name] = offered[name]
		}
		if s.has("sasl") {
			return s.write("AUTHENTICATE PLAIN")
		}
		return s.write("CAP END")
	case "NAK":
		return s.write("CAP END")
	}
	return nil
}

func (s *session) has(name string) bool {
	_, ok := s.caps[name]
	return ok
}

// authenticate sends the password in parts of 400 letters.
func (s *session) authenticate(l Login) error {
	text := base64.StdEncoding.EncodeToString([]byte(l.account() + "\x00" + l.account() + "\x00" + l.Password))
	var lines []string
	for len(text) >= 400 {
		lines = append(lines, "AUTHENTICATE "+text[:400])
		text = text[400:]
	}
	if text == "" {
		text = "+"
	}
	return s.write(append(lines, "AUTHENTICATE "+text)...)
}

// nickServ gives the password to the service of the server. It uses the command
// NICKSERV and never a message, because a stranger can have the name NickServ
// on a server without this service.
func (s *session) nickServ(l Login) error {
	text := "NICKSERV IDENTIFY " + l.Password // Each service knows this form.
	if fold(l.account()) != fold(s.nick) {
		text = "NICKSERV IDENTIFY " + l.account() + " " + l.Password
	}
	if err := s.write(text); err != nil {
		return err
	}
	// The service writes free text, and some servers also send the number 900.
	timeout := time.AfterFunc(nickWait, func() { _ = s.write("PING :nickserv") })
	defer timeout.Stop()
	for {
		m, err := s.read()
		if err != nil {
			return err
		}
		switch {
		case m.command == "900":
			return nil
		case m.command == "421":
			return fmt.Errorf("%w: this server cannot check a password: connect without it", connector.ErrLogin)
		case m.command == "PONG" && m.arg(-1) == "nickserv":
			return errors.New("NickServ does not answer")
		case m.command == "NOTICE" && fold(m.nick) == "nickserv":
			text, _ := readText(m.arg(1))
			switch low := strings.ToLower(text); {
			case strings.Contains(low, "identified"), strings.Contains(low, "accepted"), strings.Contains(low, "logged in"), strings.Contains(low, "recognized"):
				if !strings.Contains(low, "not ") {
					return nil
				}
			case strings.Contains(low, "invalid"), strings.Contains(low, "incorrect"), strings.Contains(low, "wrong"):
				return fmt.Errorf("%w: %s", connector.ErrLogin, text)
			case strings.Contains(low, "isn't registered"), strings.Contains(low, "not registered"), strings.Contains(low, "not a registered"):
				if fold(s.nick) != fold(l.Nick) {
					// An old service only looks at the present nickname. The
					// password can be correct, so Tutti tries again.
					return fmt.Errorf("the nickname %s is in use on the server, so NickServ cannot check its password now", l.Nick)
				}
				return fmt.Errorf("%w: %s", connector.ErrLogin, text)
			}
		}
	}
}

// limit is the number of messages that the server gives for one request.
func (s *session) limit(want int) int {
	if n, err := strconv.Atoi(s.support["CHATHISTORY"]); err == nil && n > 0 {
		return min(n, want)
	}
	return want
}
