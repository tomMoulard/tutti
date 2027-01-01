package core

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestPlace(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		place Place
		valid bool
	}{
		{Place{}, true},
		{Place{Name: "Agence Roy", Latitude: 48.865, Longitude: 2.378, Accuracy: 10}, true},
		{Place{Latitude: -90, Longitude: 180}, true},
		{Place{Latitude: 90.1}, false},
		{Place{Longitude: -180.1}, false},
		{Place{Latitude: math.NaN()}, false},
		{Place{Accuracy: -1}, false},
		{Place{Accuracy: math.NaN()}, false},
		{Place{Accuracy: math.Inf(1)}, false},
		{Place{Name: strings.Repeat("x", 301)}, false},
		{Place{Address: strings.Repeat("x", 301)}, false},
	} {
		if got := x.place.Valid(); got != x.valid {
			t.Errorf("%+v is valid: %v", x.place, got)
		}
	}
}

func TestPlaceNote(t *testing.T) {
	t.Parallel()
	const link = "https://www.openstreetmap.org/?mlat=48.865000&mlon=2.378000"
	for want, p := range map[string]Place{
		link:                                   {},
		"Agence Roy\n3 rue Oberkampf\n" + link: {Name: "Agence Roy", Address: "3 rue Oberkampf"},
		"3 rue Oberkampf\n" + link:             {Address: "3 rue Oberkampf"},
	} {
		p.Latitude, p.Longitude = 48.865, 2.378
		if got := PlaceNote(p); got != want {
			t.Errorf("%+v = %q", p, got)
		}
	}
}

func TestLiveNote(t *testing.T) {
	t.Parallel()
	for left, want := range map[time.Duration]string{
		time.Hour: "1 hour", 8*time.Hour - time.Second: "8 hours", 14*time.Minute + time.Second: "15 minutes", 30 * time.Second: "1 minute",
	} {
		if got := LiveNote(left, "https://x/live/y"); got != "My live location, for "+want+":\nhttps://x/live/y" {
			t.Errorf("%s = %q", left, got)
		}
	}
	for minutes, want := range map[int32]bool{0: false, -15: false, -1: true, 15: true, 60: true, 480: true, 481: false} {
		if _, ok := LiveTime(minutes); ok != want {
			t.Errorf("%d minutes = %v", minutes, ok)
		}
	}
}

func TestHidePlaces(t *testing.T) {
	t.Parallel()
	const hidden = "[a place on the map]"
	for text, want := range map[string]string{
		"Meet me here: geo:48.8650,2.3780?z=17 now":                                      "Meet me here: " + hidden + " now",
		"Home\nhttps://www.openstreetmap.org/?mlat=1.500000&mlon=2.000000":               "Home\n" + hidden,
		"https://maps.google.com/?q=48.8,2.3 and https://www.google.fr/maps/@48.8,2.3,1": hidden + " and " + hidden,
		"https://maps.app.goo.gl/abc":                                                    hidden,
		"https://maps.apple.com/?ll=1,2":                                                 hidden,
		"I am at 48.86500, 2.37800.":                                                     "I am at " + hidden + ".",
		"https://app.example.com/live/" + strings.Repeat("aB3_-9x", 6) + "Z":             hidden,
		"The rent is 1200.50, or 1300 with the garage":                                   "The rent is 1200.50, or 1300 with the garage",
		"https://example.com/live/music":                                                 "https://example.com/live/music",
	} {
		if got := HidePlaces(text); got != want {
			t.Errorf("%q = %q", text, got)
		}
	}
}

func TestDistance(t *testing.T) {
	t.Parallel()
	paris, london := Place{Latitude: 48.8566, Longitude: 2.3522}, Place{Latitude: 51.5074, Longitude: -0.1278}
	for name, x := range map[string]struct {
		a, b Place
		want float64
	}{
		"the same place":      {paris, paris, 0},
		"Paris and London":    {paris, london, 343556},
		"the other side":      {Place{}, Place{Longitude: 180}, 20015087},
		"across the 180 line": {Place{Longitude: 179.999}, Place{Longitude: -179.999}, 222},
	} {
		if got := x.a.Distance(x.b); math.Abs(got-x.want) > 5 {
			t.Errorf("%s = %f", name, got)
		}
	}
}
