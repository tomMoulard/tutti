package hub

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tomMoulard/tutti/internal/store/db"
	"github.com/tomMoulard/tutti/internal/webpush"
)

// Without Firebase, the Android app keeps a connection to the hub, and gets its
// notifications there while it is closed. The text is encrypted as for Firebase.
// The answer has the form of server-sent events, because the proxies know it.
// apps/android/src/app/tutti/Line.java reads it.

const (
	directPath = "/phone"
	// signOfLife is shorter than the 5 minutes after which many networks drop a
	// connection without traffic. Each sign wakes the phone, so it is not much
	// shorter.
	signOfLife = 4 * time.Minute
	// A notification waits for a phone without a connection as long as at
	// Firebase, but in memory only. The newest ones stay.
	letterTime = 24 * time.Hour
	maxLetters = 50
)

var directForm = regexp.MustCompile(`^[0-9a-f]{64}$`)

func checkDirect(d webpush.Device) error {
	if !directForm.MatchString(d.Endpoint) {
		return errors.New("the address of the app needs 64 small hex letters")
	}
	return d.CheckKeys()
}

// hashAddress is what the database keeps, so a person who reads the database
// cannot open the connection of a phone. The search for a hash also tells
// nothing about the address by its time.
func hashAddress(address string) string {
	sum := sha256.Sum256([]byte(address))
	return hex.EncodeToString(sum[:])
}

// serveDirect is the connection of one phone. The secret address of the phone is
// the proof, because the app has no session while its page is closed.
func (s *Server) serveDirect(w http.ResponseWriter, r *http.Request) {
	v := visitorOf(r.Context())
	d, err := s.findDirect(r.Context(), v.from, v.token)
	if err != nil {
		refuseDirect(w, err)
		return
	}
	ctx, done := s.devices.add(r.Context(), d.SessionHash, false)
	defer done()
	u, err := s.user(ctx, d.OwnerID)
	if err != nil {
		refuseDirect(w, err)
		return
	}
	c := u.hub.lines.open(ctx, d.SessionHash, hashAddress(v.token))
	defer c.end()
	// The session can end before devices knows this connection, and a different
	// user can take the address. So the hub looks again, now and at each sign.
	still := func() error {
		now, err := s.q.FindDirectDevice(c.ctx, directDevice(v.token))
		if err == nil && !bytes.Equal(now.SessionHash, d.SessionHash) {
			err = pgx.ErrNoRows
		}
		return err
	}
	if err := still(); err != nil {
		refuseDirect(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	c.write(w, r.Header.Get("Last-Event-Id"), cmp.Or(s.cfg.SignOfLife, signOfLife), still)
}

func directDevice(address string) db.FindDirectDeviceParams {
	return db.FindDirectDeviceParams{Endpoint: hashAddress(address), After: time.Now().Add(-sessionTime)}
}

// findDirect returns the phone with this address. A device that tries addresses
// must wait, as with passwords.
func (s *Server) findDirect(ctx context.Context, from, address string) (d db.FindDirectDeviceRow, err error) {
	refused := s.strangers.check(from, "", func() bool {
		if !directForm.MatchString(address) {
			return false
		}
		d, err = s.q.FindDirectDevice(ctx, directDevice(address))
		return !errors.Is(err, pgx.ErrNoRows)
	})
	return d, cmp.Or(refused, err)
}

// refuseDirect answers with "gone" only when the phone must not come back. After
// each other answer, it tries again later.
func refuseDirect(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errWrongLogin) || errors.Is(err, pgx.ErrNoRows):
		http.Error(w, "this server does not know the phone", http.StatusGone)
	case errors.Is(err, errManyGuesses):
		http.Error(w, "too many unknown phones, wait one minute", http.StatusTooManyRequests)
	default:
		slog.Warn("a phone has no connection", "error", err)
		http.Error(w, "the server has a problem", http.StatusServiceUnavailable)
	}
}

// lines has the phones of one user that keep a connection, by session.
type lines struct {
	mu sync.Mutex
	by map[string]*line
}

// line is one phone. Its letters stay also after they left, because a phone that
// changes its network loses what was on the way. The phone tells the last one
// that it has when it connects again.
type line struct {
	endpoint string
	letters  []letter
	now      *connection // Nil before the first one.
}

type letter struct {
	id   string // The IDs grow with the time, also after a restart of the hub.
	at   time.Time
	text string
}

type connection struct {
	ctx context.Context
	end context.CancelFunc
	// news tells that a letter arrived.
	news chan struct{}
	// after returns the letters that follow the last one that the phone has.
	after func(last string) []letter
}

func (x *line) stop() {
	if x.now != nil {
		x.now.end()
	}
}

// find returns the line of a phone. A new address starts a new one.
func (l *lines) find(session []byte, endpoint string) *line {
	x := l.by[string(session)]
	if x != nil && x.endpoint == endpoint {
		return x
	}
	if x != nil {
		x.stop()
	}
	if l.by == nil {
		l.by = map[string]*line{}
	}
	x = &line{endpoint: endpoint}
	l.by[string(session)] = x
	return x
}

// open starts a connection. The one before it ends, because a phone with a new
// network does not read the old one.
func (l *lines) open(ctx context.Context, session []byte, endpoint string) *connection {
	l.mu.Lock()
	defer l.mu.Unlock()
	x := l.find(session, endpoint)
	x.stop()
	ctx, end := context.WithCancel(ctx)
	x.now = &connection{ctx: ctx, end: end, news: make(chan struct{}, 1), after: func(last string) []letter {
		l.mu.Lock()
		defer l.mu.Unlock()
		return slices.DeleteFunc(slices.Clone(x.letters), func(y letter) bool { return y.id <= last })
	}}
	return x.now
}

// keepOnly ends the line of a session, but not the one with this endpoint.
func (l *lines) keepOnly(session []byte, endpoint string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if x := l.by[string(session)]; x != nil && x.endpoint != endpoint {
		x.stop()
		delete(l.by, string(session))
	}
}

// send encrypts a text and gives it to the line of a phone.
func (l *lines) send(session []byte, d webpush.Device, text []byte) error {
	secret, err := webpush.Encrypt(d, text)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	x := l.find(session, d.Endpoint)
	x.letters = append(x.letters, letter{newID(), now, base64.StdEncoding.EncodeToString(secret)})
	x.letters = x.letters[max(0, len(x.letters)-maxLetters):]
	if x.now != nil {
		select {
		case x.now.news <- struct{}{}:
		default: // The connection knows already that it must look.
		}
	}
	l.dropOld(now)
	return nil
}

// dropOld forgets the old letters of all the phones, and then the phones that
// logged out.
func (l *lines) dropOld(now time.Time) {
	maps.DeleteFunc(l.by, func(_ string, x *line) bool {
		x.letters = slices.DeleteFunc(x.letters, func(y letter) bool { return now.Sub(y.at) > letterTime })
		return len(x.letters) == 0 && (x.now == nil || x.now.ctx.Err() != nil)
	})
}

// write gives the letters to the phone until the connection ends. still returns
// an error when the phone has no right to them now.
func (c *connection) write(w http.ResponseWriter, last string, every time.Duration, still func() error) {
	out := http.NewResponseController(w)
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	const sign = ":\n\n"
	text := sign // The first one tells the phone that it is connected.
	for {
		for _, y := range c.after(last) {
			text += "id: " + y.id + "\ndata: " + y.text + "\n\n"
			last = y.id
		}
		_ = out.SetWriteDeadline(time.Now().Add(time.Minute)) // For a phone that reads nothing.
		if _, err := io.WriteString(w, text); err != nil || out.Flush() != nil {
			return
		}
		text = ""
		select {
		case <-c.ctx.Done():
			return
		case <-c.news:
		case <-ticker.C:
			if still() != nil {
				return
			}
			text = sign
		}
	}
}
