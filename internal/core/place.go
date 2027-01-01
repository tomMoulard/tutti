package core

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
)

// Place is a point on the map. A place that a person sends has a name or an
// address, or none of them.
type Place struct {
	Name, Address       string
	Latitude, Longitude float64
	// Accuracy is the number of meters around the point, or zero.
	Accuracy float64
}

const maxPlaceName = 300

// Valid tells if a map can show the place.
func (p Place) Valid() bool {
	in := func(v, limit float64) bool { return math.Abs(v) <= limit } // Never true for NaN.
	return in(p.Latitude, 90) && in(p.Longitude, 180) && p.Accuracy >= 0 && !math.IsInf(p.Accuracy, 1) &&
		len(p.Name) <= maxPlaceName && len(p.Address) <= maxPlaceName
}

// PlaceNote is a place as text, for a network without places.
func PlaceNote(p Place) string {
	link := fmt.Sprintf("https://www.openstreetmap.org/?mlat=%.6f&mlon=%.6f", p.Latitude, p.Longitude)
	return strings.TrimLeft(strings.Join([]string{p.Name, p.Address, link}, "\n"), "\n")
}

// LiveNote is a live location as text, for a network without live locations.
func LiveNote(left time.Duration, link string) string {
	minutes := int(math.Ceil(left.Minutes()))
	long := fmt.Sprintf("%d minutes", minutes)
	switch {
	case minutes == 1:
		long = "1 minute"
	case minutes == 60:
		long = "1 hour"
	case minutes%60 == 0:
		long = fmt.Sprintf("%d hours", minutes/60)
	}
	return "My live location, for " + long + ":\n" + link
}

// UntilStopped is the time of a live location that ends only when the user
// stops it. It is the largest one of Telegram.
const UntilStopped = math.MaxInt32 * time.Second

// Endless tells if a live location has no end for a person.
func Endless(left time.Duration) bool { return left > 365*24*time.Hour }

// LiveTime tells how long a live location can run.
func LiveTime(minutes int32) (time.Duration, bool) {
	switch minutes {
	case -1:
		return UntilStopped, true
	case 15, 60, 8 * 60:
		return time.Duration(minutes) * time.Minute, true
	}
	return 0, false
}

var positions = regexp.MustCompile(`(?i)\bgeo:-?\d\S*` +
	`|https?://[^\s/]*(openstreetmap\.org|osm\.org|maps\.google\.[a-z.]+|google\.[a-z.]+/maps|goo\.gl/maps|maps\.app\.goo\.gl|maps\.apple\.com|waze\.com)\S*` +
	`|https?://\S+/live/[\w-]{43}` +
	`|-?\d{1,3}\.\d{4,}\s*,\s*-?\d{1,3}\.\d{4,}`)

// HidePlaces removes each position from a text. A model never gets one.
func HidePlaces(text string) string { return positions.ReplaceAllString(text, "[a place on the map]") }

// Distance returns the meters between two places.
func (p Place) Distance(to Place) float64 {
	const earth, radian = 6371000, math.Pi / 180
	half := func(a, b float64) float64 { s := math.Sin((b - a) * radian / 2); return s * s }
	h := half(p.Latitude, to.Latitude) + math.Cos(p.Latitude*radian)*math.Cos(to.Latitude*radian)*half(p.Longitude, to.Longitude)
	return 2 * earth * math.Asin(math.Sqrt(min(h, 1)))
}
