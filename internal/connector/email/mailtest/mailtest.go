// Package mailtest is a mail server in memory, for tests and for a try without
// a real account.
package mailtest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
)

// Sent is a mail that a client sent.
type Sent struct {
	To  []string
	Raw string
}

// Server has one account.
type Server struct {
	IMAP, SMTP        string // The addresses.
	address, password string
	user              *imapmemserver.User
	imap              *imapserver.Server
	smtp              *smtp.Server
	replies           atomic.Int64

	mu     sync.Mutex
	sent   []Sent
	refuse error
	// Reply makes each receiver answer each mail.
	Reply bool
	// RefuseTokens makes the server refuse each login with a token.
	RefuseTokens atomic.Bool
}

// Start starts a server on free ports of this computer.
func Start(address, password string) (*Server, error) {
	s := &Server{address: address, password: password, user: imapmemserver.NewUser(address, password)}
	for _, folder := range []string{"INBOX", "Sent"} {
		if err := s.user.Create(folder, nil); err != nil {
			return nil, err
		}
	}
	users := imapmemserver.New()
	users.AddUser(s.user)
	quiet := log.New(io.Discard, "", 0)
	s.imap = imapserver.New(&imapserver.Options{
		NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
			return &imapSession{users.NewSession(), s}, nil, nil
		},
		Caps: imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapIdle: {}}, InsecureAuth: true, Logger: quiet,
	})
	s.smtp = smtp.NewServer(backend{s})
	s.smtp.Domain, s.smtp.AllowInsecureAuth, s.smtp.ErrorLog = "localhost", true, quiet
	imapListener, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // It returns at once.
	if err != nil {
		return nil, err
	}
	smtpListener, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // It returns at once.
	if err != nil {
		return nil, err
	}
	s.IMAP, s.SMTP = imapListener.Addr().String(), smtpListener.Addr().String()
	go func() { _ = s.imap.Serve(imapListener) }()
	go func() { _ = s.smtp.Serve(smtpListener) }()
	return s, nil
}

// Close stops the server and its connections.
func (s *Server) Close() { _, _ = s.imap.Close(), s.smtp.Close() }

// Refuse makes the server refuse each new mail with this error, or accept it
// when err is nil.
func (s *Server) Refuse(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuse = err
}

// Sent returns the mails that clients sent.
func (s *Server) Sent() []Sent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Sent(nil), s.sent...)
}

// Deliver puts a mail in a folder. Lines can end with "\n".
func (s *Server) Deliver(folder, raw string) error { return s.DeliverAt(folder, raw, time.Now()) }

// DeliverAt is Deliver with the time of the mail.
func (s *Server) DeliverAt(folder, raw string, at time.Time) error {
	raw = strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\n", "\r\n")
	_, err := s.user.Append(folder, strings.NewReader(raw), &imap.AppendOptions{Time: at})
	return err
}

// Receive delivers a simple mail from another person.
func (s *Server) Receive(from, subject, body, inReplyTo string) error {
	id := fmt.Sprintf("simulated-%d@example.com", s.replies.Add(1))
	thread := ""
	if inReplyTo != "" {
		thread = "In-Reply-To: <" + inReplyTo + ">\nReferences: <" + inReplyTo + ">\n"
	}
	return s.Deliver("INBOX", fmt.Sprintf("From: %s\nTo: %s\nSubject: %s\nMessage-ID: <%s>\nDate: %s\n%sContent-Type: text/plain; charset=utf-8\n\n%s\n",
		from, s.address, subject, id, time.Now().Format(time.RFC1123Z), thread, body))
}

type backend struct{ s *Server }

func (b backend) NewSession(*smtp.Conn) (smtp.Session, error) { return &session{s: b.s}, nil }

type session struct {
	s      *Server
	logged bool
	to     []string
}

func (*session) AuthMechanisms() []string { return []string{sasl.Plain, xoauth2} }

func (x *session) Auth(mechanism string) (sasl.Server, error) {
	if mechanism == xoauth2 {
		return &tokenLogin{s: x.s, done: func() error { x.logged = true; return nil }}, nil
	}
	return sasl.NewPlainServer(func(_, username, password string) error {
		if username != x.s.address || password != x.s.password {
			return smtp.ErrAuthFailed
		}
		x.logged = true
		return nil
	}), nil
}

func (x *session) Reset()      { x.to = nil }
func (*session) Logout() error { return nil }

func (x *session) Mail(string, *smtp.MailOptions) error {
	if !x.logged {
		return smtp.ErrAuthRequired
	}
	return nil
}

func (x *session) Rcpt(to string, _ *smtp.RcptOptions) error {
	x.to = append(x.to, to)
	return nil
}

func (x *session) Data(r io.Reader) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	x.s.mu.Lock()
	refuse, reply := x.s.refuse, x.s.Reply
	if refuse == nil {
		x.s.sent = append(x.s.sent, Sent{To: x.to, Raw: string(raw)})
	}
	x.s.mu.Unlock()
	if refuse != nil {
		return &smtp.SMTPError{Code: 550, EnhancedCode: smtp.EnhancedCode{5, 1, 1}, Message: refuse.Error()}
	}
	if !reply {
		return nil
	}
	return x.answer(raw)
}

func (x *session) answer(raw []byte) error {
	m, err := mail.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	subject, errSubject := m.Header.Subject()
	id, errID := m.Header.MessageID()
	part, err := m.NextPart()
	if err := errors.Join(err, errSubject, errID); err != nil {
		return err
	}
	text, err := io.ReadAll(part.Body)
	if err != nil {
		return err
	}
	quote := "> " + strings.ReplaceAll(strings.TrimSpace(string(text)), "\n", "\n> ")
	for _, to := range x.to {
		body := "I got your mail.\n\nOn Monday, " + x.s.address + " wrote:\n" + quote
		if err := x.s.Receive(to, "Re: "+strings.TrimPrefix(subject, "Re: "), body, id); err != nil {
			return err
		}
	}
	return nil
}

// Idle implements imapserver.Session. The library does not announce a mail that
// came between the last command and this one, and a real server does.
func (x *imapSession) Idle(w *imapserver.UpdateWriter, stop <-chan struct{}) error {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := x.Poll(w, true); err != nil {
			return err
		}
		select {
		case <-stop:
			return nil
		case <-ticker.C:
		}
	}
}
