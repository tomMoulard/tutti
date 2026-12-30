package worldmap

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"strings"
)

// Simulated returns a map that never uses the internet. It knows some places
// in Paris.
func Simulated() *Map {
	m := New(Services{Tiles: "http://map.invalid/tile/{z}/{x}/{y}", Search: "http://map.invalid", Near: "http://map.invalid/near"})
	m.client.Transport, m.pause = paris{}, 0
	return m
}

type paris struct{}

type object = map[string]any

func (paris) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	switch q := r.URL.Query(); r.URL.Path {
	case "/search":
		all := []object{}
		for name, address := range map[string]object{
			"Agence Roy":   {"house_number": "3", "road": "rue Oberkampf", "city": "Paris"},
			"Le Marcadet":  {"house_number": "51", "road": "rue Marcadet", "city": "Paris"},
			"Gare du Nord": {"house_number": "18", "road": "rue de Dunkerque", "city": "Paris"},
		} {
			if strings.Contains(strings.ToLower(name), strings.ToLower(q.Get("q"))) {
				all = append(all, object{"name": name, "display_name": name + ", Paris", "lat": "48.8647", "lon": "2.3660", "address": address})
			}
		}
		body, _ = json.Marshal(all) // It has no type that can fail.
	case "/reverse":
		body, _ = json.Marshal(object{
			"display_name": "14, rue Oberkampf, Paris", "lat": q.Get("lat"), "lon": q.Get("lon"),
			"address": object{"house_number": "14", "road": "rue Oberkampf", "city": "Paris"},
		})
	case "/near":
		body, _ = json.Marshal(object{"elements": []object{
			{"center": object{"lat": 48.8622, "lon": 2.3752}, "tags": object{"name": "Square Gardette", "leisure": "park"}},
			{"lat": 48.8651, "lon": 2.3782, "tags": object{"name": "Café Oberkampf", "amenity": "cafe"}},
		}})
	default:
		body = streets()
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}

// streets draws two streets on a square of 256 pixels.
func streets() []byte {
	picture := image.NewPaletted(image.Rect(0, 0, 256, 256), color.Palette{color.RGBA{0xee, 0xec, 0xe6, 0xff}, color.White})
	for x := range 256 {
		for y := range 256 {
			if x > 60 && x < 76 || y > 150 && y < 162 {
				picture.SetColorIndex(x, y, 1)
			}
		}
	}
	var out bytes.Buffer
	_ = png.Encode(&out, picture) // A buffer accepts all.
	return out.Bytes()
}
