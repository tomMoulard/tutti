package telegram

import (
	"context"
	"math"
	"strconv"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

func inputPoint(p core.Place) *tg.InputGeoPoint {
	point := &tg.InputGeoPoint{Lat: p.Latitude, Long: p.Longitude}
	if p.Accuracy > 0 {
		point.SetAccuracyRadius(int(math.Ceil(p.Accuracy)))
	}
	return point
}

// placeMedia returns what a place is on Telegram. Only a venue has a name.
func placeMedia(p core.Place, live time.Duration) tg.InputMediaClass {
	switch {
	case live > 0:
		if core.Endless(live) {
			live = core.UntilStopped // Telegram knows only this one value, and some of it is over.
		}
		media := &tg.InputMediaGeoLive{GeoPoint: inputPoint(p)}
		media.SetPeriod(int(math.Ceil(live.Seconds())))
		return media
	case p.Name != "":
		return &tg.InputMediaVenue{GeoPoint: inputPoint(p), Title: p.Name, Address: p.Address}
	}
	return &tg.InputMediaGeoPoint{GeoPoint: inputPoint(p)}
}

// placeOfMessage reads the place of a message. until is zero for a place that stays.
func placeOfMessage(m *tg.Message) (place *core.Place, until time.Time) {
	point := func(g tg.GeoPointClass) *core.Place {
		if g, ok := g.(*tg.GeoPoint); ok {
			return &core.Place{Latitude: g.Lat, Longitude: g.Long, Accuracy: float64(g.AccuracyRadius)}
		}
		return nil
	}
	switch media := m.Media.(type) {
	case *tg.MessageMediaGeo:
		return point(media.Geo), until
	case *tg.MessageMediaVenue:
		if place = point(media.Geo); place != nil {
			place.Name, place.Address = media.Title, media.Address
		}
		return place, until
	case *tg.MessageMediaGeoLive:
		// The largest period means "until I stop". It is then years from now.
		return point(media.Geo), time.Unix(int64(m.Date)+int64(media.Period), 0)
	}
	return nil, until
}

// moved reads an edit of a live location. Telegram makes the period shorter
// when the person stops it.
func moved(m *tg.Message) (connector.PositionChanged, bool) {
	if _, live := m.Media.(*tg.MessageMediaGeoLive); !live {
		return connector.PositionChanged{}, false
	}
	place, until := placeOfMessage(m)
	at := time.Unix(int64(max(m.EditDate, m.Date)), 0)
	e := connector.PositionChanged{ConversationID: conversationID(m.PeerID), ExternalID: strconv.Itoa(m.ID), At: at}
	if e.Ended = place == nil || !until.After(at); !e.Ended {
		e.Place = *place
	}
	return e, true
}

// MoveLive implements connector.Locator.
func (c *Connector) MoveLive(ctx context.Context, p connector.PositionChanged) error {
	api, err := c.client(ctx)
	if err != nil {
		return err
	}
	peer, id, err := c.message(p.ConversationID, p.ExternalID)
	if err != nil {
		return err
	}
	media := &tg.InputMediaGeoLive{GeoPoint: inputPoint(p.Place)}
	if p.Ended {
		media = &tg.InputMediaGeoLive{Stopped: true, GeoPoint: &tg.InputGeoPointEmpty{}}
	}
	r := &tg.MessagesEditMessageRequest{Peer: peer, ID: id}
	r.SetMedia(media)
	_, err = api.MessagesEditMessage(ctx, r)
	if tgerr.Is(err, "MESSAGE_NOT_MODIFIED") {
		return nil
	}
	return err
}
