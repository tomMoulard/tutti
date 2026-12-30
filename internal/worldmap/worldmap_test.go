package worldmap

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/core"
)

func TestSimulated(t *testing.T) {
	t.Parallel()
	m, ctx := Simulated(), t.Context()
	picture, kind, err := m.Tile(ctx, 16, 33200, 22540)
	if err != nil || kind != "image/png" || len(picture) == 0 {
		t.Errorf("tile = %q, %v", kind, err)
	}
	for _, p := range [][3]int{{-1, 0, 0}, {20, 0, 0}, {1, 2, 0}, {1, 0, 2}, {1, -1, 0}, {1, 0, -1}} {
		if _, _, err := m.Tile(ctx, p[0], p[1], p[2]); !errors.Is(err, ErrNoTile) {
			t.Errorf("tile %v = %v", p, err)
		}
	}
	found, err := m.Find(ctx, "roy", &core.Place{Latitude: 48.8, Longitude: 2.3})
	if err != nil || len(found) != 1 || found[0] != (core.Place{Name: "Agence Roy", Address: "3 rue Oberkampf, Paris", Latitude: 48.8647, Longitude: 2.366}) {
		t.Errorf("found = %+v, %v", found, err)
	}
	here, err := m.Address(ctx, 48.865, 2.378)
	if err != nil || here != (core.Place{Name: "14 rue Oberkampf", Address: "14 rue Oberkampf, Paris", Latitude: 48.865, Longitude: 2.378}) {
		t.Errorf("address = %+v, %v", here, err)
	}
	near, err := m.Near(ctx, 48.865, 2.378)
	if err != nil || len(near) != 2 || near[0].Name != "Café Oberkampf" || near[1].Address != "park" {
		t.Errorf("near = %+v, %v", near, err)
	}
}

func TestPlaceOfAnAnswer(t *testing.T) {
	t.Parallel()
	town := found{Name: "Lyon", Display: "Lyon, Rhône, France"}
	if p := town.place(); p.Name != "Lyon" || p.Address != "Rhône, France" {
		t.Errorf("town = %+v", p)
	}
	road := found{Name: "rue Oberkampf", Display: "14, rue Oberkampf, Paris"}
	road.Address.Number, road.Address.Road, road.Address.Village = "14", "rue Oberkampf", "Paris"
	if p := road.place(); p.Name != "14 rue Oberkampf" || p.Address != "14 rue Oberkampf, Paris" {
		t.Errorf("road = %+v", p)
	}
	if p := (found{}).place(); p.Name != "" || p.Address != "" {
		t.Errorf("sea = %+v", p)
	}
}

// server answers with status and body, and counts the questions.
func server(t *testing.T, status int, body string) (*Map, *atomic.Int32) {
	t.Helper()
	var asked atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if a := r.UserAgent(); strings.Contains(a, "Go-http") || r.Referer() != "" {
			t.Errorf("the service learns %q and %q", a, r.Referer())
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return New(Services{Tiles: s.URL + "/{z}/{x}/{y}", Search: s.URL}), &asked
}

func TestTheMapKeepsItsAnswers(t *testing.T) {
	t.Parallel()
	m, asked := server(t, http.StatusOK, "GIF89a")
	for range 3 {
		if _, kind, err := m.Tile(t.Context(), 1, 0, 0); err != nil || kind != "image/gif" {
			t.Fatalf("tile = %q, %v", kind, err)
		}
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("%d questions", n)
	}
	if near, err := m.Near(t.Context(), 1, 2); err != nil || near != nil || asked.Load() != 1 {
		t.Errorf("a server without this service asks %d times: %v, %v", asked.Load(), near, err)
	}
}

func TestCache(t *testing.T) {
	t.Parallel()
	var c cache
	now := time.Now()
	big := make([]byte, maxCache/2)
	c.add("a", big, now)
	c.add("b", big, now)
	c.add("b", big, now) // It takes its own place.
	if c.get("a", now) == nil || c.get("b", now) == nil {
		t.Error("the cache lost a line")
	}
	c.get("a", now)
	c.add("c", big, now)
	if c.get("b", now) != nil || c.get("a", now) == nil {
		t.Error("the cache did not drop the oldest line")
	}
	if c.get("a", now.Add(keep+time.Second)) != nil || c.size != len(big) {
		t.Errorf("an old line stays, and the size is %d", c.size)
	}
}

func TestProblemsOfAService(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for body, status := range map[string]int{"no": http.StatusTooManyRequests, "<html>": http.StatusOK} {
		m, _ := server(t, status, body)
		m.pause, m.Services.Near = 0, m.Search
		_, find := m.Find(ctx, "x", nil)
		_, address := m.Address(ctx, 1, 2)
		_, near := m.Near(ctx, 1, 2)
		_, _, tile := m.Tile(ctx, 1, 0, 0)
		for name, err := range map[string]error{"find": find, "address": address, "near": near, "tile": tile} {
			if err == nil || strings.Contains(err.Error(), "127.0.0.1") {
				t.Errorf("%s with %q = %v", name, body, err)
			}
		}
	}
	for _, address := range []string{"http://127.0.0.1:1", ":"} {
		if _, err := New(Services{Search: address}).Address(ctx, 48.86501, 2); err == nil || strings.Contains(err.Error(), "48.8") {
			t.Errorf("%s = %v", address, err)
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("GIF89a"))
	}))
	defer s.Close()
	if _, _, err := New(Services{Tiles: s.URL}).Tile(ctx, 0, 0, 0); err == nil {
		t.Error("the map shows half of a picture")
	}
}

func TestTheSearchWaitsForItsTurn(t *testing.T) {
	t.Parallel()
	m, _ := server(t, http.StatusOK, "[]")
	m.pause = 60 * time.Millisecond
	start := time.Now()
	for _, text := range []string{"a", "b", "c"} {
		if _, err := m.Find(t.Context(), text, nil); err != nil {
			t.Fatal(err)
		}
	}
	if took := time.Since(start); took < 120*time.Millisecond {
		t.Errorf("three questions in %s", took)
	}
	m.turn = time.Now().Add(time.Hour)
	if err := m.wait(); err == nil {
		t.Error("a question waits for one hour")
	}
}
