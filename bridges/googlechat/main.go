// Command googlechat connects Tutti to Google Chat, with a session of the
// browser of the user.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow"
	pb "github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow/proto"
	"github.com/rs/zerolog"
	zerologger "github.com/rs/zerolog/log"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/bridge"
)

func main() {
	zerologger.Logger = zerolog.Nop() // The logs of the library can have parts of messages.
	web := &http.Transport{Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: 20 * time.Second, IdleConnTimeout: 90 * time.Second, ForceAttemptHTTP2: true}
	if err := bridge.Serve(context.Background(), driver{web, pageKey()}, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "googlechat:", err)
		os.Exit(1)
	}
}

type driver struct {
	web http.RoundTripper
	key string // The key of the page.
}

func (driver) Network() string      { return "googlechat" }
func (driver) Form() connector.Form { return connector.Form{} } // The hub has it.

type login struct {
	session

	Me string // The ID of the account.
}

func (d driver) Start(_ context.Context, fields map[string]string) (*connector.Pending, error) {
	now, err := readSession(fields["request"])
	if err != nil {
		return nil, err
	}
	if d.key == "" {
		return nil, errors.New("this build of Tutti has no key of the page of Google Chat: run \"make bridges\"")
	}
	now.Key = d.key
	return connector.Begin(func(ctx context.Context, _ func(connector.Step)) (connector.Step, error) {
		return connect(ctx, newClient(now, func(session) error { return nil }, d.web))
	}), nil
}

// connect finds whose session it is.
func connect(ctx context.Context, c *client) (connector.Step, error) {
	if err := c.signIn(ctx); err != nil {
		return connector.Step{}, err
	}
	var self pb.GetSelfUserStatusResponse
	err := c.call(ctx, "get_self_user_status", &pb.GetSelfUserStatusRequest{}, &self)
	if is(err, http.StatusForbidden) {
		err = fmt.Errorf("%w: Google refused the key of its page: get a new version of Tutti", connector.ErrLogin)
	}
	if err != nil {
		return connector.Step{}, err
	}
	me := self.GetUserStatus().GetUserId().GetId()
	if me == "" {
		return connector.Step{}, errors.New("the server of Google Chat does not tell who you are: log in again")
	}
	var members pb.GetMembersResponse
	if err := c.call(ctx, "get_members", &pb.GetMembersRequest{MemberIds: []*pb.MemberId{gchatmeow.UserMemberID(me)}}, &members); err != nil {
		return connector.Step{}, err
	}
	name := me
	for _, m := range members.GetMembers() {
		name = cmp.Or(m.GetUser().GetEmail(), m.GetUser().GetName(), name)
	}
	text, err := json.Marshal(login{c.session(), me})
	return connector.Step{Kind: connector.StepDone, Login: text, Address: name}, err
}

func (d driver) Open(data json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	var l login
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, err
	}
	if l.Me == "" || l.Cookies == nil {
		return nil, fmt.Errorf("%w: connect Google Chat again", connector.ErrLogin)
	}
	return newConnector(l.Me, newClient(l.session, func(now session) error {
		text, err := json.Marshal(login{now, l.Me})
		if err != nil {
			return err
		}
		return save(text)
	}, d.web)), nil
}
