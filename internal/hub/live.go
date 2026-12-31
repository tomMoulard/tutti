package hub

import (
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// livePath starts the address of the public page of a live location. The rest
// is its secret.
const livePath = "/live/"

// liveZoom is the only scale of the public map.
const liveZoom = 16

// liveReach is the number of pictures on each side of the position. They fill a
// window of 4096 pixels.
const liveReach = 8

//go:embed live.html
var liveHTML string

var livePage = template.Must(template.New("live").Parse(liveHTML))

// servesLive adds the public page of a live location. A visitor has no login,
// so the page tells only the position and the end, and not who it is.
func (s *Server) servesLive(mux *http.ServeMux) {
	mux.HandleFunc("GET "+livePath+"{secret}", s.showLive)
	mux.HandleFunc("GET "+livePath+"{secret}/position", s.livePosition)
	mux.HandleFunc("GET "+livePath+"{secret}/map/{z}/{x}/{y}", s.liveTile)
}

// hideVisit keeps the secret of a public page out of a cache, a search engine,
// and the next page.
func hideVisit(w http.ResponseWriter) {
	header := w.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("X-Robots-Tag", "noindex, nofollow")
	header.Set("X-Content-Type-Options", "nosniff")
}

// findLive returns the live location of a request, or writes the end of the
// answer. A secret that never existed and one that ended look the same.
func (s *Server) findLive(w http.ResponseWriter, r *http.Request) (db.FindLiveBySecretRow, core.Place, bool) {
	hideVisit(w)
	row, err := s.q.FindLiveBySecret(r.Context(), r.PathValue("secret"))
	if err == nil {
		return row, *storedPlace(row.Place), true
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		slog.Error("find a live location", "error", err)
		http.Error(w, "The map does not work now. Try again later.", http.StatusInternalServerError)
		return row, core.Place{}, false
	}
	http.Error(w, "This link does not work now. The live location ended.", http.StatusNotFound)
	return row, core.Place{}, false
}

func (s *Server) showLive(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := s.findLive(w, r); !ok {
		return
	}
	nonce := rand.Text()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; connect-src 'self'; style-src 'nonce-"+nonce+
		"'; script-src 'nonce-"+nonce+"'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	if err := livePage.Execute(w, map[string]any{"Nonce": nonce, "Zoom": liveZoom, "Reach": liveReach}); err != nil {
		slog.Debug("the visitor of a live location left", "error", err)
	}
}

func (s *Server) livePosition(w http.ResponseWriter, r *http.Request) {
	live, place, ok := s.findLive(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"latitude": place.Latitude, "longitude": place.Longitude,
		"seen": int(time.Since(live.SeenAt).Seconds()), "end": live.EndsAt.UnixMilli(),
	})
}

// liveTile sends the pictures around the position only, so that a link is not a
// free map for all.
func (s *Server) liveTile(w http.ResponseWriter, r *http.Request) {
	_, place, ok := s.findLive(w, r)
	if !ok {
		return
	}
	x, errX := strconv.Atoi(r.PathValue("x"))
	y, errY := strconv.Atoi(r.PathValue("y"))
	atX, atY := tileOf(place, liveZoom)
	if r.PathValue("z") != strconv.Itoa(liveZoom) || errX != nil || errY != nil || max(atX-x, x-atX, atY-y, y-atY) > liveReach {
		http.Error(w, "this picture is too far from the position", http.StatusNotFound)
		return
	}
	sendTile(w, r, s.cfg.World, liveZoom, x, y)
}

// tileOf returns the picture of the map that has a place.
func tileOf(p core.Place, zoom int) (x, y int) {
	side := math.Exp2(float64(zoom))
	const limit = 85.0511 // The map has no poles.
	latitude := max(-limit, min(limit, p.Latitude)) * math.Pi / 180
	return int((p.Longitude + 180) / 360 * side), int((1 - math.Asinh(math.Tan(latitude))/math.Pi) / 2 * side)
}
