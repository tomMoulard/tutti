// Package telegramtest is a Telegram server for the tests. It uses the real
// protocol, with its own keys.
package telegramtest

import (
	"context"
	"encoding/hex"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"github.com/gotd/td/tgtest"
	"github.com/gotd/td/tgtest/cluster"

	tutti "github.com/tomMoulard/tutti/internal/connector/telegram"
)

// The code and the password that the server accepts.
const (
	Code  = "12345"
	Phone = "+33600000001"
)

// The parameters of a password, from the documentation of Telegram.
const (
	prime = "c71caeb9c6b1c9048e6c522f70f13f73980d40238e3e21c14934d037563d930f48198a0aa7c14058229493d22530f4dbfa336f6e0ac925139543aed44cce7c3720fd51f69458705ac68cd4fe6b6b13abdc9746512969328454f18faf8c595f642477fe96bb2a941d5bcd1d4ac8cc49880708fa9b378e3c4f3a9060bee67cf9a4a4a695811051907e162753b56b0f6b410dba74d8a84b2a14b3144e0ef1284754fd17ed950d5965b4b9dd46582db1178d169c6bc465b0d6ff9ca3928fef5b9ae4e418fc15e83ebea0f87fa9ff5eed70050ded2849f47bf959d956850ce929851f0d8115f635b105ee2e4e15d04b2454bf6f4fadf034b10403119cd8e3b92fcc5b"
	srpB  = "9c52401a6a8084ec82f01c3725d3fb448bd2f0c909f9d97726eac4b7a74172d952f02466be6734fa274d2b7429e27397f10372d66b400b80a5c5ae3f28b17bf3105d7a2d2a885998cdc2defc208aec217ab58859a9abc2374ad93dc285f4b3fbcaff4143d7888f2425bd2fb711b25609ceb21757d935b1ef2f042173ad0ce2fe0e474dac53914bd25a8a9aed4aea8953d55cb88621db37b871ea0d04393ac0987f68094ccc9de8239251375d8fffd263316cd528c097b7bc9fb919fbedb76c525df3413c374ee076d97a1e6d352bb7cc80fd13651b04b32e2e48c5268150842cfd07cf855958b1b5ea9c36fdad697fe3aec8dcc6b1efec36874af226204676cf"
)

// Server is one account.
type Server struct {
	mu sync.Mutex
	// open tells if the person logged in.
	open bool
	// passwords holds the answers to the next passwords.
	passwords []error
	needs     bool
	answer    func(bin.Encoder) (bin.Encoder, error)
}

// NeedPassword makes the account ask for a password. The server refuses the
// first ones, because it does not know the text of a password.
func (s *Server) NeedPassword(refused int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.needs, s.passwords = true, nil
	for range refused {
		s.passwords = append(s.passwords, tgerr.New(400, "PASSWORD_HASH_INVALID"))
	}
}

// Close ends the session of each device.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open = false
}

// Start starts a server, and makes each new connection of the package telegram
// go there. answer gets the requests after the login. Nil is an account
// without chats.
func Start(t *testing.T, answer func(bin.Encoder) (bin.Encoder, error)) *Server {
	t.Helper()
	if answer == nil {
		answer = empty
	}
	s := &Server{answer: answer}
	c := cluster.NewCluster(cluster.Options{})
	known := tg.TypesConstructorMap()
	c.Dispatch(2, "server").Fallback(tgtest.HandlerFunc(func(server *tgtest.Server, req *tgtest.Request) error {
		id, err := req.Buf.PeekID()
		if err != nil {
			return err
		}
		if id == tg.HelpGetConfigRequestTypeID || known[id] == nil {
			return c.Common().OnMessage(server, req)
		}
		request := known[id]()
		if err := request.Decode(req.Buf); err != nil {
			return err
		}
		result, err := s.handle(request)
		if refused, ok := errors.AsType[*tgerr.Error](err); ok {
			return server.SendErr(req, refused)
		}
		if err != nil {
			return server.SendErr(req, tgerr.New(400, "TEST_UNKNOWN"))
		}
		return server.SendResult(req, result)
	}))
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = c.Up(ctx) }()
	select {
	case <-c.Ready():
	case <-time.After(10 * time.Second):
		t.Fatal("the Telegram server does not start")
	}
	before := tutti.Options
	tutti.Options = telegram.Options{PublicKeys: c.Keys(), Resolver: c.Resolver(), DCList: c.List(), DC: 2}
	t.Cleanup(func() { tutti.Options = before; stop(); <-done })
	return s
}

func empty(in bin.Encoder) (bin.Encoder, error) {
	switch in.(type) {
	case *tg.ContactsGetContactsRequest:
		return &tg.ContactsContacts{}, nil
	case *tg.MessagesGetDialogsRequest:
		return &tg.MessagesDialogs{}, nil
	case *tg.UpdatesGetStateRequest:
		return &tg.UpdatesState{Pts: 1, Date: int(time.Now().Unix())}, nil
	case *tg.UpdatesGetDifferenceRequest:
		return &tg.UpdatesDifferenceEmpty{Date: int(time.Now().Unix())}, nil
	}
	return nil, errors.New("unknown request")
}

func (s *Server) handle(in bin.Encoder) (bin.Encoder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	me := &tg.User{ID: 1, FirstName: "Tom", Self: true}
	enter := func() (bin.Encoder, error) {
		s.open = true
		return &tg.AuthAuthorization{User: me}, nil
	}
	switch r := in.(type) {
	case *tg.AuthSendCodeRequest:
		if r.PhoneNumber != Phone {
			return nil, tgerr.New(400, "PHONE_NUMBER_INVALID")
		}
		return &tg.AuthSentCode{Type: &tg.AuthSentCodeTypeApp{Length: len(Code)}, PhoneCodeHash: "hash"}, nil
	case *tg.AuthSignInRequest:
		if r.PhoneCode != Code || r.PhoneCodeHash != "hash" {
			return nil, tgerr.New(400, "PHONE_CODE_INVALID")
		}
		if s.needs {
			return nil, tgerr.New(401, "SESSION_PASSWORD_NEEDED")
		}
		return enter()
	case *tg.AccountGetPasswordRequest:
		p, b := number(prime), number(srpB)
		algo := &tg.PasswordKdfAlgoSHA256SHA256PBKDF2HMACSHA512iter100000SHA256ModPow{Salt1: []byte("salt one"), Salt2: []byte("salt two"), G: 3, P: p}
		out := &tg.AccountPassword{HasPassword: true, NewAlgo: algo, NewSecureAlgo: &tg.SecurePasswordKdfAlgoUnknown{}, SecureRandom: make([]byte, 256)}
		out.SetCurrentAlgo(algo)
		out.SetSRPB(b)
		out.SetSRPID(1)
		return out, nil
	case *tg.AuthCheckPasswordRequest:
		if len(s.passwords) > 0 {
			err := s.passwords[0]
			s.passwords = s.passwords[1:]
			return nil, err
		}
		return enter()
	case *tg.UsersGetUsersRequest:
		if !s.open {
			return nil, tgerr.New(401, "AUTH_KEY_UNREGISTERED")
		}
		return &tg.UserClassVector{Elems: []tg.UserClass{me}}, nil
	}
	return s.answer(in)
}

func number(text string) []byte {
	b, err := hex.DecodeString(text)
	if err != nil {
		panic(err)
	}
	return b
}
