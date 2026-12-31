package gifs

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"io"
	"net/http"
	"path"
	"strings"
)

// examples has the GIFs of a simulated hub.
var examples = []GIF{
	{"train", "A train arrives"},
	{"dance", "A happy dance"},
	{"cat", "A cat waves"},
	{"party", "A party with friends"},
	{"thumbs", "Thumbs up"},
	{"rain", "Rain on the window"},
}

// Simulated returns a library for the example data and the tests. It never asks
// the internet.
func Simulated() *Library {
	l := New("simulated")
	l.client = &http.Client{Transport: roundTrip(answer)}
	return l
}

type roundTrip func(*http.Request) *http.Response

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func answer(r *http.Request) *http.Response {
	if strings.HasPrefix(r.URL.Path, "/media/") {
		picture := draw(path.Base(path.Dir(r.URL.Path)))
		if picture == nil {
			return respond(r, http.StatusNotFound, nil)
		}
		return respond(r, http.StatusOK, picture)
	}
	words := strings.ToLower(r.URL.Query().Get("q"))
	found := []GIF{}
	for _, g := range examples {
		if strings.Contains(strings.ToLower(g.Title), words) {
			found = append(found, g)
		}
	}
	list, _ := json.Marshal(map[string]any{"data": found}) // It has no type that can fail.
	return respond(r, http.StatusOK, list)
}

func respond(r *http.Request, status int, body []byte) *http.Response {
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(bytes.NewReader(body)), Request: r}
}

// draw makes a picture with a bar that moves. Each example has its own color.
func draw(id string) []byte {
	const width, height, frames = 240, 150, 6
	for i, g := range examples {
		if g.ID != id {
			continue
		}
		shade := uint8(40 * i) //nolint:gosec // There are six examples.
		colors := color.Palette{color.RGBA{shade, 120, 200 - shade, 255}, color.RGBA{250, 250, 240, 255}}
		film := gif.GIF{}
		for f := range frames {
			frame := image.NewPaletted(image.Rect(0, 0, width, height), colors)
			for y := range height {
				for x := f * width / frames; x < (f+1)*width/frames; x++ {
					frame.SetColorIndex(x, y, 1)
				}
			}
			film.Image, film.Delay = append(film.Image, frame), append(film.Delay, 20)
		}
		var b bytes.Buffer
		_ = gif.EncodeAll(&b, &film) // The frames have the same size and colors.
		return b.Bytes()
	}
	return nil
}

// Broken returns a library of a service that never answers well.
func Broken() *Library {
	l := New("simulated")
	l.client = &http.Client{Transport: roundTrip(func(r *http.Request) *http.Response {
		return respond(r, http.StatusBadGateway, nil)
	})}
	return l
}
