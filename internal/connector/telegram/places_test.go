package telegram

import (
	"math"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

func TestPlaceMedia(t *testing.T) {
	t.Parallel()
	p := core.Place{Latitude: 1, Longitude: 2, Accuracy: 9.2}
	if g, ok := placeMedia(p, 0).(*tg.InputMediaGeoPoint); !ok || g.GeoPoint.(*tg.InputGeoPoint).AccuracyRadius != 10 {
		t.Errorf("a point = %+v", placeMedia(p, 0))
	}
	if g, ok := placeMedia(p, 90*time.Second).(*tg.InputMediaGeoLive); !ok || g.Period != 90 {
		t.Errorf("a live location = %+v", placeMedia(p, 90*time.Second))
	}
	if g, ok := placeMedia(p, core.UntilStopped-time.Minute).(*tg.InputMediaGeoLive); !ok || g.Period != math.MaxInt32 {
		t.Errorf("a live location without an end = %+v", g)
	}
	if place, _ := placeOfMessage(&tg.Message{Media: &tg.MessageMediaVenue{Geo: &tg.GeoPointEmpty{}, Title: "x"}}); place != nil {
		t.Errorf("a venue without a point = %+v", place)
	}
}

// Telegram also tells the moves of a person as edits that it hides.
func TestMoved(t *testing.T) {
	t.Parallel()
	now := int(time.Now().Unix())
	m := &tg.Message{ID: 7, PeerID: &tg.PeerUser{UserID: alice}, Date: now - 100, EditDate: now, EditHide: true}
	if _, live := moved(m); live {
		t.Error("a text moves")
	}
	for name, x := range map[string]struct {
		media *tg.MessageMediaGeoLive
		ended bool
	}{
		"it moves":   {&tg.MessageMediaGeoLive{Geo: &tg.GeoPoint{Lat: 3}, Period: 900}, false},
		"it stops":   {&tg.MessageMediaGeoLive{Geo: &tg.GeoPoint{Lat: 3}, Period: 100}, true},
		"it is lost": {&tg.MessageMediaGeoLive{Geo: &tg.GeoPointEmpty{}, Period: 900}, true},
	} {
		m.Media = x.media
		e, live := moved(m)
		if !live || e.Ended != x.ended || !x.ended && e.Place.Latitude != 3 || e.ExternalID != "7" {
			t.Errorf("%s = %+v, %v", name, e, live)
		}
	}
}

func TestMoveLiveProblems(t *testing.T) {
	move := connector.PositionChanged{ConversationID: "user:2", ExternalID: "1", Place: core.Place{Latitude: 1}}
	for code, works := range map[string]bool{"MESSAGE_NOT_MODIFIED": true, "MESSAGE_ID_INVALID": false} {
		c := known(func(bin.Encoder) (bin.Encoder, error) { return nil, tgerr.New(400, code) })
		if err := c.MoveLive(t.Context(), move); (err == nil) != works {
			t.Errorf("%s = %v", code, err)
		}
		wrong := move
		wrong.ExternalID = "x"
		if err := c.MoveLive(t.Context(), wrong); err == nil {
			t.Error("a wrong message moves")
		}
	}
	if err := newConnector(newServer().dial).MoveLive(t.Context(), move); err == nil {
		t.Error("a connector without a connection moves")
	}
}
