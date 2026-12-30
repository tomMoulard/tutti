// Package worldmap gets the pictures of the map, the addresses, and the places
// for all the users of a server. The services of the map see only the server,
// never the device of a user.
package worldmap

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/sync/singleflight"

	"github.com/tomMoulard/tutti/internal/core"
)

// The services of OpenStreetMap, for a server without other addresses.
const (
	DefaultTiles  = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"
	DefaultSearch = "https://nominatim.openstreetmap.org"
)

const (
	// MaxZoom is the largest scale of the map.
	MaxZoom = 19
	timeout = 10 * time.Second
	maxBody = 2 << 20
	// maxNear is the number of places that LookAround returns, and around is
	// the distance in meters.
	maxNear, around = 6, 300
)

// ErrNoTile is the error for a picture that no map has.
var ErrNoTile = errors.New("the map does not have this picture")

// Services are the addresses that the operator of a server can change.
type Services struct {
	// Tiles is the address of a picture, with {z}, {x}, and {y}.
	Tiles string
	// Search is a Nominatim server.
	Search string
	// Near is an Overpass server. Without it, there are no places near a point,
	// because it is one more company that sees where the users are.
	Near string
}

// Map asks the services, and keeps their answers.
type Map struct {
	Services

	client  *http.Client
	answers cache
	asked   singleflight.Group
	// pause is the time between two questions to the search. Nominatim permits
	// one in each second.
	pause  time.Duration
	turnMu sync.Mutex
	turn   time.Time
}

// New returns a map of these services.
func New(s Services) *Map {
	return &Map{Services: s, client: &http.Client{Timeout: timeout}, pause: time.Second}
}

// Tile returns one picture of the map, and its type.
func (m *Map) Tile(ctx context.Context, z, x, y int) (picture []byte, mediaType string, err error) {
	if z < 0 || z > MaxZoom || x < 0 || y < 0 || x >= 1<<z || y >= 1<<z {
		return nil, "", ErrNoTile
	}
	address := strings.NewReplacer("{z}", strconv.Itoa(z), "{x}", strconv.Itoa(x), "{y}", strconv.Itoa(y)).Replace(m.Tiles)
	if picture, err = m.get(ctx, address, false); err != nil {
		return nil, "", err
	}
	mediaType = http.DetectContentType(picture)
	if !strings.HasPrefix(mediaType, "image/") {
		return nil, "", ErrNoTile
	}
	return picture, mediaType, nil
}

// found is a place in an answer of Nominatim.
type found struct {
	Name    string  `json:"name"`
	Display string  `json:"display_name"`
	Lat     float64 `json:"lat,string"`
	Lon     float64 `json:"lon,string"`
	Address struct {
		Number  string `json:"house_number"`
		Road    string `json:"road"`
		Village string `json:"village"`
		Town    string `json:"town"`
		City    string `json:"city"`
	} `json:"address"`
}

func (f found) place() core.Place {
	a := f.Address
	street := strings.TrimSpace(a.Number + " " + a.Road)
	town := cmp.Or(a.City, a.Town, a.Village)
	address := strings.Trim(street+", "+town, ", ")
	if street == "" { // A town or a mountain has no street.
		address = strings.TrimPrefix(f.Display, f.Name+", ")
	}
	name := cmp.Or(f.Name, street)
	if name == a.Road {
		name = street
	}
	return core.Place{Name: short(cmp.Or(name, f.Display)), Address: short(address), Latitude: f.Lat, Longitude: f.Lon}
}

// Find searches a name or an address. The places around near come first.
func (m *Map) Find(ctx context.Context, text string, near *core.Place) ([]core.Place, error) {
	q := url.Values{"q": {text}, "format": {"jsonv2"}, "addressdetails": {"1"}, "limit": {"8"}}
	if near != nil {
		const side = 0.2 // About 20 kilometers.
		q.Set("viewbox", fmt.Sprintf("%.1f,%.1f,%.1f,%.1f", near.Longitude-side, near.Latitude+side, near.Longitude+side, near.Latitude-side))
	}
	var all []found
	if err := m.ask(ctx, m.Search+"/search?"+q.Encode(), true, &all); err != nil {
		return nil, err
	}
	places := make([]core.Place, len(all))
	for i, f := range all {
		places[i] = f.place()
	}
	return places, nil
}

// Address returns the address of a point. It is empty on the sea.
func (m *Map) Address(ctx context.Context, lat, lon float64) (core.Place, error) {
	q := url.Values{"lat": {degrees(lat)}, "lon": {degrees(lon)}, "format": {"jsonv2"}, "zoom": {"18"}}
	var f found
	if err := m.ask(ctx, m.Search+"/reverse?"+q.Encode(), true, &f); err != nil {
		return core.Place{}, err
	}
	p := f.place()
	p.Latitude, p.Longitude = lat, lon
	return p, nil
}

// Near returns the places with a name around a point, the nearest first.
func (m *Map) Near(ctx context.Context, lat, lon float64) ([]core.Place, error) {
	if m.Services.Near == "" {
		return nil, nil
	}
	point := fmt.Sprintf("(around:%d,%s,%s)", around, degrees(lat), degrees(lon))
	query := "[out:json][timeout:8];("
	for _, kind := range []string{"amenity", "shop", "leisure", "tourism", "railway"} {
		query += "nwr[name][" + kind + "]" + point + ";"
	}
	var answer struct {
		Elements []struct {
			Lat, Lon float64
			Center   struct{ Lat, Lon float64 }
			Tags     map[string]string
		}
	}
	if err := m.ask(ctx, m.Services.Near+"?"+url.Values{"data": {query + ");out center 60;"}}.Encode(), false, &answer); err != nil {
		return nil, err
	}
	places := make([]core.Place, 0, len(answer.Elements))
	for _, e := range answer.Elements {
		t := e.Tags
		kind := cmp.Or(t["amenity"], t["shop"], t["leisure"], t["tourism"], t["railway"])
		places = append(places, core.Place{
			Name: short(t["name"]), Address: short(kindName(kind)),
			Latitude: cmp.Or(e.Lat, e.Center.Lat), Longitude: cmp.Or(e.Lon, e.Center.Lon),
		})
	}
	here := core.Place{Latitude: lat, Longitude: lon}
	slices.SortStableFunc(places, func(a, b core.Place) int { return cmp.Compare(here.Distance(a), here.Distance(b)) })
	return places[:min(len(places), maxNear)], nil
}

// kindName writes a kind of place as words, for example "Fast food".
func kindName(kind string) string {
	words := []rune(strings.ReplaceAll(kind, "_", " "))
	if len(words) > 0 {
		words[0] = unicode.ToUpper(words[0])
	}
	return string(words)
}

// degrees has the precision of one meter. A service needs no more.
func degrees(v float64) string { return strconv.FormatFloat(v, 'f', 5, 64) }

func short(s string) string {
	r := []rune(s)
	return string(r[:min(len(r), 70)])
}

func (m *Map) ask(ctx context.Context, address string, inTurn bool, answer any) error {
	data, err := m.get(ctx, address, inTurn)
	if err != nil {
		return err
	}
	if json.Unmarshal(data, answer) != nil {
		return errors.New("the map service gave an answer that Tutti cannot read")
	}
	return nil
}

// get returns the answer to one address. Two users who ask the same thing make
// one request.
func (m *Map) get(ctx context.Context, address string, inTurn bool) ([]byte, error) {
	if data := m.answers.get(address, time.Now()); data != nil {
		return data, nil
	}
	data, err, _ := m.asked.Do(address, func() (any, error) {
		// The other user still waits when the first one leaves.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		if inTurn {
			if err := m.wait(); err != nil {
				return nil, err
			}
		}
		data, err := m.load(ctx, address)
		if err == nil {
			m.answers.add(address, data, time.Now())
		}
		return data, err
	})
	if err != nil {
		return nil, err
	}
	return data.([]byte), nil
}

// wait gives each question to the search its turn.
func (m *Map) wait() error {
	m.turnMu.Lock()
	wait := max(0, time.Until(m.turn))
	if wait > timeout/2 {
		m.turnMu.Unlock()
		return errors.New("the map service has too many questions: try again later")
	}
	m.turn = time.Now().Add(wait + m.pause)
	m.turnMu.Unlock()
	time.Sleep(wait)
	return nil
}

// load never tells the address in an error, because it has a position.
func (m *Map) load(ctx context.Context, address string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("the address of the map service is not valid")
	}
	// The services refuse the name of the library. This one tells what the
	// program is, and nothing about its operator.
	r.Header.Set("User-Agent", "SelfHostedMessenger/1.0")
	res, err := m.client.Do(r)
	if err != nil {
		return nil, errors.New("the map service does not answer")
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the map service refused: %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return nil, errors.New("the map service stopped its answer")
	}
	return data, nil
}
