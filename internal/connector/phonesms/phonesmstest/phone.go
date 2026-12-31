// Package phonesmstest simulates the Android app that carries the SMS of its
// phone. It does what apps/android/src/app/tutti/Texts.java does.
package phonesmstest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// SMS is a message in the list of the phone.
type SMS struct {
	Address string `json:"address"`
	Body    string `json:"body"`
	At      int64  `json:"at"`
	Mine    bool   `json:"mine"`
	Read    bool   `json:"read"`
	// Ref is the ID of the order when Tutti sent it.
	Ref string `json:"ref"`
}

type order struct {
	ID, To, Body string
	Before       int64
	Limit        int
}

// Phone is a simulated phone in France. Its secret is 64 hex letters.
type Phone struct {
	URL, Secret string
	// Refuse is the answer of Android to a send, for example an SMS without a
	// network. Unsure tells that a part of it possibly left.
	Refuse string
	Unsure bool
	// Forgets hides what the phone sent, as a phone does that does not keep it.
	Forgets bool

	t       *testing.T
	mu      sync.Mutex
	all     []SMS
	told    int
	since   int64
	silent  bool
	mute    bool
	results []map[string]any
	sent    []string
}

// New returns a phone that is not connected.
func New(t *testing.T, url, digit string) *Phone {
	return &Phone{URL: url, Secret: strings.Repeat(digit, 64), t: t, since: time.Now().UnixMilli()}
}

// Has puts a message in the list of the phone, without a word to the hub.
func (p *Phone) Has(m SMS) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.all = append(p.all, m)
}

// Receive gets an SMS and tells it to the hub.
func (p *Phone) Receive(address, body string) {
	p.t.Helper()
	p.Has(SMS{Address: address, Body: body, At: time.Now().UnixMilli()})
	p.Report()
}

// Sent returns "number:text" for each SMS that left.
func (p *Phone) Sent() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.sent)
}

// Sleep lets the phone take no order, although its connection looks open.
func (p *Phone) Sleep(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.silent = on
}

// Lose lets the phone send without a word about the result.
func (p *Phone) Lose() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.mute = true
}

// Status gives a report to the hub, and returns the status of its answer.
func (p *Phone) Status(report string) int {
	p.t.Helper()
	res, err := p.request(p.t.Context(), http.MethodPost, []byte(report))
	if err != nil {
		p.t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func (p *Phone) request(ctx context.Context, method string, body []byte) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, p.URL+"/phone/sms", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Authorization", "Bearer "+p.Secret)
	return http.DefaultClient.Do(r)
}

// Connect keeps one connection open. The channel has the status of its end:
// 200 for a normal one. The function closes it.
func (p *Phone) Connect() (ended <-chan int, end func()) {
	ctx, cancel := context.WithCancel(p.t.Context())
	done := make(chan int, 1)
	go func() {
		res, err := p.request(ctx, http.MethodGet, nil)
		if err != nil {
			done <- 0
			return
		}
		defer res.Body.Close() //nolint:errcheck // It only reads.
		for s := bufio.NewScanner(res.Body); s.Scan(); {
			if res.StatusCode == http.StatusOK && strings.HasPrefix(s.Text(), "data:") {
				go p.Report()
			}
		}
		done <- res.StatusCode
	}()
	return done, cancel
}

// Report gives the news to the hub, and does its orders. The phone does it
// again when the hub refuses the messages.
func (p *Phone) Report() {
	for range 100 {
		more, err := p.report()
		if err == nil && !more {
			return
		}
		if err != nil {
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func (p *Phone) report() (more bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.silent || p.t.Context().Err() != nil {
		return false, nil
	}
	news := slices.DeleteFunc(slices.Clone(p.all[p.told:]), func(m SMS) bool { return m.At < p.since })
	body, err := json.Marshal(map[string]any{"region": "FR", "messages": news, "results": p.results})
	if err != nil {
		return false, err
	}
	res, err := p.request(p.t.Context(), http.MethodPost, body)
	if err != nil {
		return false, err
	}
	defer res.Body.Close() //nolint:errcheck // It only reads.
	if res.StatusCode != http.StatusOK {
		return false, fmt.Errorf("the hub answers %d", res.StatusCode)
	}
	var in struct {
		Refused bool
		Since   int64
		Orders  []order
	}
	if err := json.NewDecoder(res.Body).Decode(&in); err != nil {
		return false, err
	}
	p.results = nil
	if !in.Refused {
		p.told = len(p.all)
	}
	if in.Since < p.since {
		p.told, p.since, more = 0, in.Since, true
	}
	for _, o := range in.Orders {
		if r := p.obey(o); !p.mute {
			p.results, more = append(p.results, r), true
		}
	}
	if in.Refused && !more {
		return false, errors.New("the hub did not take the messages")
	}
	return more, nil
}

func (p *Phone) obey(o order) map[string]any {
	if o.Before > 0 {
		return map[string]any{"id": o.ID, "messages": p.older(o)}
	}
	if p.Refuse != "" {
		return map[string]any{"id": o.ID, "error": p.Refuse, "unsure": p.Unsure}
	}
	p.sent = append(p.sent, o.To+":"+o.Body)
	if p.Forgets {
		return map[string]any{"id": o.ID}
	}
	m := SMS{Address: o.To, Body: o.Body, At: time.Now().UnixMilli(), Mine: true, Read: true, Ref: o.ID}
	p.all = append(p.all, m)
	return map[string]any{"id": o.ID, "message": m}
}

// older compares the last digits only, as Android does.
func (p *Phone) older(o order) []SMS {
	last := o.To[max(0, len(o.To)-7):]
	out := []SMS{}
	for _, m := range slices.SortedFunc(slices.Values(p.all), func(a, b SMS) int { return int(b.At - a.At) }) {
		if m.At <= o.Before && strings.HasSuffix(m.Address, last) && len(out) < o.Limit {
			out = append(out, m)
		}
	}
	return out
}
