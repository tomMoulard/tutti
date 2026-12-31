package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/tomMoulard/tutti/internal/connector"
)

// The kinds of a packet.
const (
	opEvent     = 0
	opHeartbeat = 1
	opIdentify  = 2
	opResume    = 6
	opReconnect = 7
	opInvalid   = 9
	opHello     = 10
)

// capabilities tells Discord which form of the events Tutti reads. The number is
// the one of mautrix-discord v0.7.8.
const capabilities = 1767421

// dialTime is the longest time to open a live connection.
const dialTime = 45 * time.Second

// maxPackets is how many events wait while Tutti reads the older messages.
const maxPackets = 1000

// place is where the last connection ended. Discord then gives what is new.
type place struct {
	url, session string
	sequence     atomic.Int64
}

// line is one live connection.
type line struct {
	*websocket.Conn

	place *place
	every time.Duration // The time between two signs of life.
	heard atomic.Int64  // The time of the last packet.
	full  atomic.Bool   // Too many packets wait, so Tutti does not listen.
}

// dial opens a live connection, and continues the last one if it can.
func (c *client) dial(ctx context.Context, p *place) (*line, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTime)
	defer cancel()
	address := p.url
	if p.session == "" {
		var gateway struct {
			URL string `json:"url"`
		}
		if err := c.call(ctx, http.MethodGet, "/gateway", nil, &gateway); err != nil {
			return nil, err
		}
		address = gateway.URL
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "wss" || !strings.HasSuffix(u.Hostname(), ".discord.gg") {
		return nil, fmt.Errorf("%q is not a safe address of Discord", address)
	}
	now := c.session()
	conn, res, err := websocket.Dial(ctx, address+"/?v=9&encoding=json", &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: c.web.Transport}, HTTPHeader: http.Header{"User-Agent": {now.Browser}, "Origin": {site}},
	})
	if err != nil {
		return nil, err
	}
	if res.Body != nil {
		_ = res.Body.Close()
	}
	conn.SetReadLimit(-1) // The first event describes all the servers.
	l := &line{Conn: conn, place: p}
	if err := l.greet(ctx, now); err != nil {
		_ = conn.CloseNow()
		return nil, explainEnd(err)
	}
	return l, nil
}

// greet waits for the first packet, and tells who Tutti is.
func (l *line) greet(ctx context.Context, now session) error {
	var hello packet
	if err := wsjson.Read(ctx, l.Conn, &hello); err != nil {
		return err
	}
	var x struct {
		Interval int64 `json:"heartbeat_interval"`
	}
	if err := json.Unmarshal(hello.Data, &x); err != nil || hello.Op != opHello || x.Interval <= 0 {
		return errors.New("the server of Discord does not answer as Tutti expects")
	}
	l.every = time.Duration(x.Interval) * time.Millisecond
	if l.place.session != "" {
		return l.write(ctx, opResume, map[string]any{"token": now.Token, "session_id": l.place.session, "seq": l.place.sequence.Load()})
	}
	program, err := base64.StdEncoding.DecodeString(now.Program)
	if err != nil {
		return err
	}
	return l.write(ctx, opIdentify, map[string]any{
		"token": now.Token, "capabilities": capabilities, "properties": json.RawMessage(program), "compress": false,
		// The phone of the owner continues to get its notifications, and the
		// other people do not see the owner as online.
		"presence":     map[string]any{"status": "invisible", "since": 0, "activities": []string{}, "afk": true},
		"client_state": map[string]any{"guild_versions": map[string]string{}},
	})
}

func (l *line) write(ctx context.Context, op int, data any) error {
	return wsjson.Write(ctx, l.Conn, map[string]any{"op": op, "d": data})
}

// beat sends a sign of life.
func (l *line) beat(ctx context.Context) error {
	return l.write(ctx, opHeartbeat, l.place.sequence.Load())
}

// live sends the signs of life. It ends a connection that is silent, because the
// network of the computer can stop without an error.
func (l *line) live(ctx context.Context) {
	wait := rand.N(l.every) //nolint:gosec // This is not a secret.
	for sleep(ctx, wait) == nil {
		silent := !l.full.Load() && time.Since(time.UnixMilli(l.heard.Load())) > 2*l.every
		if silent || l.beat(ctx) != nil {
			_ = l.CloseNow()
			return
		}
		wait = l.every
	}
}

// packets returns the packets until the connection ends. The function then
// returns the reason.
func (l *line) packets(ctx context.Context) (<-chan packet, func() error) {
	out := make(chan packet, maxPackets)
	var end error
	go func() {
		defer close(out)
		for {
			var p packet
			if end = wsjson.Read(ctx, l.Conn, &p); end != nil {
				return
			}
			l.full.Store(len(out) == maxPackets)
			select {
			case out <- p:
			case <-ctx.Done():
				end = ctx.Err()
				return
			}
			l.heard.Store(time.Now().UnixMilli())
			l.full.Store(false)
		}
	}()
	return out, func() error { return explainEnd(end) }
}

// explainEnd tells the user what to do after the end of a connection.
func explainEnd(err error) error {
	const wrongToken = 4004
	if websocket.CloseStatus(err) == wrongToken {
		return fmt.Errorf("%w: Discord ended the session, so copy the request again", connector.ErrLogin)
	}
	return err
}

// forget makes the next connection a new one.
func (p *place) forget() {
	p.url, p.session = "", ""
	p.sequence.Store(0)
}
