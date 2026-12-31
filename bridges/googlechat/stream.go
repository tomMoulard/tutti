package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow"
	"github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow/pblite"
	pb "github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow/proto"
	"google.golang.org/protobuf/proto"
)

const sessionLife = 90 * time.Minute // Google stops to give events to an old session.

var (
	idle     = time.Minute // Google sends something at least each 20 seconds.
	pollWait = time.Second // Between two requests for events.
)

// errExpired tells that Google forgot the session of the events. A new one
// works.
var errExpired = errors.New("the session of the events ended")

// present tells that a page of Google Chat is open. Google gives no event
// before it.
var present = &pb.StreamEventsRequest{PingEvent: &pb.PingEvent{
	State: pb.PingEvent_ACTIVE.Enum(), ApplicationFocusState: pb.PingEvent_FOCUS_STATE_FOREGROUND.Enum(),
	ClientInteractiveState: pb.PingEvent_INTERACTIVE.Enum(), ClientNotificationsEnabled: proto.Bool(true),
}}

// channel is one session of events. It is the BrowserChannel of Google: a
// request stays open, and its answer grows with each event.
type channel struct {
	*client

	id     string
	last   int // The last array of events that arrived.
	number int // The number of the next request that is not a wait.
	event  func(*pb.Event)
}

// listen gives the events until the connection fails. It calls opened for each
// new session, because Google does not repeat the events from before it.
func (c *client) listen(ctx context.Context, opened func(), event func(*pb.Event)) error {
	for {
		start := time.Now()
		err := c.follow(ctx, start.Add(sessionLife), opened, event)
		if !errors.Is(err, errExpired) || time.Since(start) < idle {
			return err
		}
	}
}

// follow gives the events of one session, until its end.
func (c *client) follow(ctx context.Context, end time.Time, opened func(), event func(*pb.Event)) error {
	if err := c.signIn(ctx); err != nil {
		return err
	}
	if _, _, err := c.fetch(ctx, http.MethodGet, account+"webchannel/register?ignore_compass_cookie=1", nil, nil); err != nil {
		return err
	}
	ch := &channel{client: c, number: 10000 + rand.IntN(90000), event: event} //nolint:gosec // This is not a secret.
	for time.Now().Before(end) {
		if err := ch.wait(ctx, opened); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollWait):
		}
	}
	return errExpired
}

func (ch *channel) ask(ctx context.Context, method string, q url.Values, form url.Values) (*http.Response, error) {
	h := map[string]string{"Referer": site + "/"}
	if form != nil {
		h["Content-Type"] = "application/x-www-form-urlencoded"
	}
	q.Set("VER", "8")
	q.Set("t", "1")
	q.Set("zx", strconv.FormatUint(rand.Uint64(), 36)) //nolint:gosec // It stops a cache.
	return do(ctx, ch.stream, method, account+"webchannel/events?"+q.Encode(), h, []byte(form.Encode()))
}

// next is a request for the events after the last one.
func (ch *channel) next() url.Values {
	return url.Values{"RID": {"rpc"}, "SID": {ch.id}, "AID": {strconv.Itoa(ch.last)}, "CI": {"0"}, "TYPE": {"xmlhttp"}}
}

// news is what Tutti tells Google about the page. The first request has it as one
// value of its address, and a later one as its form.
func news(data string) url.Values {
	return url.Values{"count": {"1"}, "ofs": {"0"}, "req0_data": {data}}
}

// wait reads one answer, until Google closes it.
func (ch *channel) wait(ctx context.Context, opened func()) error {
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	silent := time.AfterFunc(idle, func() { stop(errors.New("the server of Google Chat sends nothing")) })
	defer silent.Stop()
	q := ch.next()
	if ch.id == "" {
		q = url.Values{"RID": {ch.take()}, "SID": {"null"}, "CVER": {"22"}, "$req": {news("[]").Encode()}}
	}
	res, err := ch.ask(ctx, http.MethodGet, q, nil)
	if ch.id != "" && is(err, http.StatusBadRequest) {
		return errExpired
	}
	if err != nil {
		return cause(ctx, err)
	}
	defer func() { _ = res.Body.Close() }()
	if ch.id == "" {
		if err := ch.open(ctx, res.Header.Get("X-Http-Initial-Response")); err != nil {
			return cause(ctx, err)
		}
		opened()
	}
	var chunks gchatmeow.ChunkParser
	for b := make([]byte, 1<<16); ; {
		n, err := res.Body.Read(b)
		silent.Reset(idle)
		for _, text := range chunks.Feed(b[:n]) {
			ch.read([]byte(text))
		}
		switch {
		case errors.Is(err, io.EOF):
			return nil
		case errors.Is(err, io.ErrUnexpectedEOF):
			return errExpired
		case err != nil:
			return cause(ctx, err)
		}
	}
}

// cause tells why a request ended, when Tutti stopped it.
func cause(ctx context.Context, err error) error {
	if why := context.Cause(ctx); why != nil {
		return why
	}
	return err
}

func (ch *channel) take() string {
	ch.number++
	return strconv.Itoa(ch.number)
}

// open starts the events. Google needs one more request and the news that a
// page is open before it sends something.
func (ch *channel) open(ctx context.Context, first string) error {
	var x [][]json.RawMessage // [[0,["c","the ID","",8,12]]]
	var start []any
	if json.Unmarshal([]byte(first), &x) != nil || len(x) == 0 || len(x[0]) < 2 || json.Unmarshal(x[0][1], &start) != nil || len(start) < 2 {
		return errors.New("the server of Google Chat gives no session for the events")
	}
	ch.id = fmt.Sprint(start[1])
	res, err := ch.ask(ctx, http.MethodGet, ch.next(), nil)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	ping, err := pblite.Marshal(present)
	if err != nil {
		return err
	}
	q := url.Values{"RID": {ch.take()}, "SID": {ch.id}, "AID": {"0"}}
	res, err = ch.ask(ctx, http.MethodPost, q, news(string(ping)))
	if err != nil {
		return err
	}
	return res.Body.Close()
}

// read gives the events of a part of the answer: [[1,["noop"]],[2,[event]]].
// Google changes its events often, so it ignores what it does not know.
func (ch *channel) read(text []byte) {
	var arrays [][]json.RawMessage
	if json.Unmarshal(text, &arrays) != nil {
		return
	}
	for _, a := range arrays {
		var data []json.RawMessage
		if len(a) != 2 || json.Unmarshal(a[0], &ch.last) != nil || json.Unmarshal(a[1], &data) != nil || len(data) == 0 {
			continue
		}
		var x pb.StreamEventsResponse
		if pblite.Unmarshal(data[0], &x) != nil || x.Event == nil {
			continue
		}
		for _, e := range gchatmeow.SplitEventBodies(x.Event) {
			ch.event(e)
		}
	}
}
