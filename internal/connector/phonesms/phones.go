package phonesms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
)

// Path is the address of the hub for the phones. GET is the connection that
// wakes a phone, and POST brings a report.
const Path = "/phone/sms"

// maxReport is far more than the messages that a phone gives at one time.
const maxReport = 16 << 20

// Times are the limits of the waits. A test makes them shorter.
type Times struct {
	// Sign is the time between two signs of life. See signOfLife of the hub.
	Sign time.Duration
	// Away is the time without a connection after which a phone is away, and
	// Change the same for a phone that was connected.
	Away, Change time.Duration
	// Take is the time to take an order, and Answer the time to finish it.
	Take, Answer time.Duration
}

// Usual are the times of a hub with real phones.
var Usual = Times{Sign: 4 * time.Minute, Away: 30 * time.Second, Change: 10 * time.Second, Take: 30 * time.Second, Answer: time.Minute}

// Phones has the phones of all the users. A phone has no session, because it
// works while its page is closed. Its secret is the proof.
type Phones struct {
	times Times

	mu  sync.Mutex
	all map[string]*Connector // By the hash of the secret.
}

// New returns a server without phones.
func New(times Times) *Phones { return &Phones{times: times, all: map[string]*Connector{}} }

// Login is what the hub stores of a phone. It has only a hash, so a person who
// reads it cannot act as the phone.
type Login struct {
	Phone string `json:"android_phone"`
}

var secretForm = regexp.MustCompile(`^[0-9a-f]{64}$`)

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// Start returns the login of a phone. The app makes a new secret for each
// login, so one phone never belongs to two users.
func (p *Phones) Start(secret string) (Login, error) {
	if !secretForm.MatchString(secret) {
		return Login{}, fmt.Errorf("%w: the secret of the phone needs 64 small hex letters", connector.ErrLogin)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.all[hash(secret)] != nil {
		return Login{}, fmt.Errorf("%w: this phone is connected already", connector.ErrLogin)
	}
	return Login{hash(secret)}, nil
}

// Open returns the connector of a login. The phone can connect from now on.
func (p *Phones) Open(l Login) *Connector {
	c := &Connector{phones: p, key: l.Phone, arrived: make(chan struct{}), taken: map[string]*job{}}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.all[c.key] = c
	return c
}

func (p *Phones) remove(c *Connector) {
	p.mu.Lock()
	delete(p.all, c.key)
	p.mu.Unlock()
	c.hangUp()
}

func (p *Phones) find(r *http.Request) *Connector {
	secret, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.all[hash(secret)]
}

// ServeHTTP answers a phone. "Gone" tells it that it must not come back.
func (p *Phones) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c := p.find(r)
	switch {
	case c == nil:
		http.Error(w, "this server does not know the phone", http.StatusGone)
	case r.Method == http.MethodPost:
		c.report(w, r)
	default:
		c.connect(w, r)
	}
}

func (c *Connector) report(w http.ResponseWriter, r *http.Request) {
	var in report
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReport)).Decode(&in); err != nil {
		http.Error(w, "the report is not valid", http.StatusBadRequest)
		return
	}
	c.finish(in)
	refused := c.tell(r.Context(), in) != nil
	if r.Context().Err() != nil {
		return // The phone does not get the orders of this answer.
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(answer{Refused: refused, Since: time.Now().Add(-c.Age()).UnixMilli(), Orders: c.take()})
}

// line is one connection of a phone.
type line struct {
	ctx  context.Context
	end  context.CancelFunc
	news chan struct{}
}

// wake tells the phone that it must report now.
func (l *line) wake() {
	select {
	case l.news <- struct{}{}:
	default: // The phone will know it.
	}
}

// open starts a connection. The one before it ends, because a phone with a new
// network does not read the old one.
func (c *Connector) open(ctx context.Context) *line {
	ctx, end := context.WithCancel(ctx)
	l := &line{ctx, end, make(chan struct{}, 1)}
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.line
	c.line = l
	close(c.arrived)
	c.arrived = make(chan struct{})
	if old != nil {
		old.end()
	}
	return l
}

func (c *Connector) connect(w http.ResponseWriter, r *http.Request) {
	l := c.open(r.Context())
	defer l.end()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	ticker := time.NewTicker(c.phones.times.Sign)
	defer ticker.Stop()
	out := http.NewResponseController(w)
	for text := ":\n\n"; ; {
		_ = out.SetWriteDeadline(time.Now().Add(time.Minute)) // For a phone that reads nothing.
		if _, err := io.WriteString(w, text); err != nil || out.Flush() != nil {
			return
		}
		select {
		case <-l.ctx.Done():
			return
		case <-l.news:
			text = "data: \n\n"
		case <-ticker.C:
			text = ":\n\n"
		}
	}
}
