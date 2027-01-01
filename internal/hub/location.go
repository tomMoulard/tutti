package hub

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
	"github.com/tomMoulard/tutti/internal/worldmap"
)

// tilePath is the address of one picture of the map.
const tilePath = "/map/{z}/{x}/{y}"

// live is a live location that the user wants to share.
type live struct {
	end time.Time
	// secret is the last part of the address of its page, or empty on a hub at
	// home.
	secret, link string
}

func storePlace(p *core.Place) []byte {
	if p == nil {
		return nil
	}
	data, _ := json.Marshal(p) // It has no type that can fail.
	return data
}

func storedPlace(data []byte) *core.Place {
	if len(data) == 0 {
		return nil
	}
	p := &core.Place{}
	_ = json.Unmarshal(data, p) // storePlace wrote it.
	return p
}

func protoPlace(p *core.Place) *tuttiv1.Place {
	if p == nil {
		return nil
	}
	return &tuttiv1.Place{Name: p.Name, Address: p.Address, Latitude: p.Latitude, Longitude: p.Longitude, Accuracy: p.Accuracy}
}

func readPlace(p *tuttiv1.Place) core.Place {
	return core.Place{Name: p.GetName(), Address: p.GetAddress(), Latitude: p.GetLatitude(), Longitude: p.GetLongitude(), Accuracy: p.GetAccuracy()}
}

// addPlace gives a place, or the start of a live location, to a message.
func (h *Hub) addPlace(o *outgoing, place *tuttiv1.Place, liveMinutes int32, later bool) error {
	if place == nil {
		if liveMinutes != 0 {
			return invalid("a live location needs its first position")
		}
		return nil
	}
	p := readPlace(place)
	if !p.Valid() {
		return invalid("this place is not on the map")
	}
	if o.body != "" || o.count() > 0 {
		return invalid("a place leaves alone: send the text in a different message")
	}
	o.place = &p
	if liveMinutes == 0 {
		return nil
	}
	long, ok := core.LiveTime(liveMinutes)
	if !ok {
		return invalid("a live location runs for 15 minutes, 1 hour, 8 hours, or until you stop it")
	}
	if later {
		return invalid("a live location starts now, not later")
	}
	o.live = h.newLive(time.Now().Add(long))
	return nil
}

func (h *Hub) newLive(end time.Time) *live {
	l := &live{end: end}
	if h.liveURL != "" {
		l.secret = newSecret()
		l.link = h.liveURL + l.secret
	}
	return l
}

// newSecret returns the last part of a public address, which nobody can guess.
func newSecret() string {
	secret := make([]byte, 32)
	_, _ = rand.Read(secret) // It never fails.
	return base64.RawURLEncoding.EncodeToString(secret)
}

// liveWay tells how a network shows a live location of the user.
func (h *Hub) liveWay(caps connector.Capabilities) tuttiv1.LiveWay {
	switch {
	case caps.Live:
		return tuttiv1.LiveWay_LIVE_WAY_NETWORK
	case h.liveURL != "":
		return tuttiv1.LiveWay_LIVE_WAY_LINK
	}
	return tuttiv1.LiveWay_LIVE_WAY_UNSPECIFIED
}

// alone tells if a place or a card has no text around it.
func (e envelope) alone(caps connector.Capabilities, isGroup bool, body string) bool {
	return body == "" && (e.tag == "" || isGroup && e.sender == "") && e.forwardedFrom == "" && (e.question == "" || caps.Replies)
}

// withPlace adds a place to a text. The text stays empty when the network shows
// the place itself. A place with a text around it, such as the tag of a team,
// leaves as text.
func (e envelope) withPlace(caps connector.Capabilities, isGroup bool, body string) string {
	alone := e.alone(caps, isGroup, body)
	switch {
	case e.live != nil && (!caps.Live || !alone):
		body += "\n" + core.LiveNote(time.Until(e.live.end), e.live.link)
	case e.live == nil && (!caps.Places || !alone):
		body += "\n" + core.PlaceNote(*e.place)
	}
	return strings.TrimSpace(body)
}

// checkLive makes sure that a person can see a live location, and that a link
// always ends. Without a public address, a link to this hub opens nowhere.
func checkLive(network string, l *live, wire string) error {
	if l == nil || wire == "" {
		return nil
	}
	if core.Endless(time.Until(l.end)) {
		return precondition("a live location on %s needs an end: 15 minutes, 1 hour, or 8 hours", core.Label(network))
	}
	if l.link == "" {
		return precondition("%s has no live location here, and this Tutti server has no public address for a link", core.Label(network))
	}
	return nil
}

// storeLive keeps the first position, and plans the end.
func (h *Hub) storeLive(ctx context.Context, tx pgx.Tx, q *db.Queries, messageID string, d draft) error {
	if d.live == nil {
		return nil
	}
	params := db.CreateLiveParams{MessageID: messageID, OwnerID: h.ownerID, Place: storePlace(d.place), SeenAt: time.Now(), EndsAt: d.live.end}
	for _, x := range d.deliveries {
		if x.body != "" { // Without a link in a text, nobody needs the page.
			params.Secret = optional(d.live.secret)
		}
	}
	if err := q.CreateLive(ctx, params); err != nil {
		return err
	}
	return h.planEnd(ctx, tx, messageID, d.live.end)
}

type endLiveArgs struct {
	MessageID string `json:"message_id"`
}

func (endLiveArgs) Kind() string { return "end_live" }

func (h *Hub) planEnd(ctx context.Context, tx pgx.Tx, messageID string, at time.Time) error {
	if core.Endless(time.Until(at)) {
		return nil
	}
	return h.insert(ctx, tx, endLiveArgs{messageID}, river.InsertOpts{ScheduledAt: at})
}

type endLiveWorker struct {
	river.WorkerDefaults[endLiveArgs]
	hub *Hub
}

// Work removes the last position of a live location. The networks end it alone.
func (w *endLiveWorker) Work(ctx context.Context, job *river.Job[endLiveArgs]) error {
	h, id := w.hub, job.Args.MessageID
	n, err := h.q.EndLive(ctx, db.EndLiveParams{OwnerID: h.ownerID, MessageID: id, At: time.Now()})
	if err == nil && n > 0 {
		h.messageChanged(ctx, id)
	}
	return err
}

// placeToSend gives a place to a network that shows it. A live location that
// ended does not leave, also not as a link.
func placeToSend(out *connector.Outgoing, d db.GetDeliveryRow) error {
	if d.LiveEndsAt == nil {
		if out.Body == "" {
			out.Place = storedPlace(d.Place)
		}
		return nil
	}
	left := time.Until(*d.LiveEndsAt)
	if left <= 0 || d.LivePlace == nil {
		return errors.New("the live location ended before it left")
	}
	if out.Body == "" {
		out.Place, out.LiveFor = storedPlace(d.LivePlace), left
	}
	return nil
}

// receivePlace adds the place of a new message. The hub keeps the position of
// a live location in a separate table, which forgets it at the end.
func (h *Hub) receivePlace(ctx context.Context, tx pgx.Tx, q *db.Queries, messageID string, e connector.MessageReceived) error {
	if e.LiveUntil.IsZero() {
		return nil
	}
	params := db.CreateLiveParams{MessageID: messageID, OwnerID: h.ownerID, Place: storePlace(e.Place), SeenAt: e.At, EndsAt: e.LiveUntil}
	if e.Place == nil || !e.LiveUntil.After(time.Now()) {
		params.Place, params.EndedAt = nil, &params.EndsAt
		return q.CreateLive(ctx, params)
	}
	if err := q.CreateLive(ctx, params); err != nil {
		return err
	}
	return h.planEnd(ctx, tx, messageID, e.LiveUntil)
}

// ingestPosition moves or ends a live location. The network also tells it for
// one of the user, for example when the user stopped it on the phone.
func (h *Hub) ingestPosition(ctx context.Context, x *link, e connector.PositionChanged) error {
	return h.ingestChange(ctx, x, e.ConversationID, func(q *db.Queries, conv string) (string, *string, error) {
		m, err := q.FindMessageByExternalID(ctx, db.FindMessageByExternalIDParams{OwnerID: h.ownerID, ConversationID: &conv, ExternalID: e.ExternalID})
		if err != nil {
			return "", nil, err
		}
		if e.Ended || !e.Place.Valid() {
			_, err = q.EndLive(ctx, db.EndLiveParams{OwnerID: h.ownerID, MessageID: m.ID, At: orNow(e.At)})
		} else {
			_, err = q.MoveLive(ctx, db.MoveLiveParams{OwnerID: h.ownerID, MessageID: m.ID, Place: storePlace(&e.Place), At: orNow(e.At)})
		}
		return m.ID, m.TeamID, err
	})
}

// protoEnd is empty for a live location without an end.
func protoEnd(at time.Time) *timestamppb.Timestamp {
	if core.Endless(time.Until(at)) {
		return nil
	}
	return timestamppb.New(at)
}

// endOf reads what protoEnd wrote.
func endOf(l *tuttiv1.Live) time.Time {
	if l.EndsAt == nil {
		return time.Now().Add(core.UntilStopped)
	}
	return l.EndsAt.AsTime()
}

func (h *Hub) addLives(ctx context.Context, ids []string, byID map[string]*tuttiv1.Message) error {
	rows, err := h.q.ListLives(ctx, db.ListLivesParams{OwnerID: h.ownerID, MessageIds: ids})
	for _, id := range ids {
		byID[id].CanEdit = byID[id].CanEdit && byID[id].Place == nil // Only a text can change.
	}
	for _, r := range rows {
		m := byID[r.MessageID]
		m.CanEdit = false
		m.Live = &tuttiv1.Live{SeenAt: timestamppb.New(r.SeenAt), EndsAt: protoEnd(r.EndsAt)}
		m.Place = protoPlace(storedPlace(r.Place))
		switch {
		case r.EndedAt != nil:
			m.Live.EndedAt = timestamppb.New(*r.EndedAt)
		case r.EndsAt.Before(time.Now()):
			m.Live.EndedAt = timestamppb.New(r.EndsAt)
		case r.Secret != nil:
			m.Live.Link = h.liveURL + *r.Secret
		}
	}
	return err
}

// newsText is the text of a message in a notification.
func newsText(m db.CreateMessageParams, isLive bool, files []string) string {
	switch {
	case strings.TrimSpace(m.Body) != "":
		return m.Body
	case m.Card != nil:
		return storedCard(m.Card).Title()
	case isLive:
		return "Live location"
	case m.Place != nil:
		return "Location"
	case len(files) > 0:
		return "File: " + files[0]
	}
	return m.Body
}

// errPossiblyShown tells that only the app of the network can end a live
// location.
var errPossiblyShown = errors.New("the network did not tell if it has the message")

// locators returns the networks that move this live location on their own map.
func (h *Hub) locators(ctx context.Context, messageID string, p connector.PositionChanged) ([]change, error) {
	places, err := h.q.ListPlaces(ctx, db.ListPlacesParams{OwnerID: h.ownerID, ID: messageID})
	if err != nil {
		return nil, err
	}
	var all []change
	for _, at := range places {
		if p.Ended && at.Unsure && at.Body == "" {
			all = append(all, change{at.Network, func(context.Context) error { return errPossiblyShown }})
		}
		if at.Status != "sent" || at.Body != "" || at.ExternalID == nil {
			continue
		}
		all = append(all, change{at.Network, func(ctx context.Context) error {
			x, err := h.linkOf(at.AccountID, at.Network)
			if err != nil {
				return err
			}
			if err := h.links.refusal(x); err != nil {
				return err
			}
			mover, ok := x.connector.(connector.Locator)
			if !ok {
				return connector.ErrUnsupported
			}
			p := p
			p.ConversationID, p.ExternalID = at.ConversationExternalID, *at.ExternalID
			return mover.MoveLive(ctx, p)
		}})
	}
	return all, nil
}

// moveTimeout is the time for the networks to take a new position.
const moveTimeout = 20 * time.Second

// MoveLive implements the API. It returns nothing of the chat, so it also works
// for a hidden one.
func (h *Hub) MoveLive(ctx context.Context, r *tuttiv1.MoveLiveRequest) (*tuttiv1.MoveLiveResponse, error) {
	place := readPlace(r.Place)
	if r.Place == nil || !place.Valid() {
		return nil, invalid("this place is not on the map")
	}
	h.liveMu.Lock() // The end does not pass a position that is on its way.
	defer h.liveMu.Unlock()
	n, err := h.q.MoveLive(ctx, db.MoveLiveParams{OwnerID: h.ownerID, MessageID: r.MessageId, Mine: true, Place: storePlace(&place), At: time.Now()})
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, precondition("this live location ended")
	}
	h.messageChanged(ctx, r.MessageId)
	ctx, cancel := context.WithTimeout(ctx, moveTimeout)
	defer cancel()
	networks, err := h.locators(ctx, r.MessageId, connector.PositionChanged{Place: place})
	if err == nil {
		err = changeAll(ctx, networks)
	}
	return &tuttiv1.MoveLiveResponse{}, err
}

// StopLive implements the API. The link and the position go away first, because
// a network can refuse.
func (h *Hub) StopLive(ctx context.Context, r *tuttiv1.StopLiveRequest) (*tuttiv1.StopLiveResponse, error) {
	return &tuttiv1.StopLiveResponse{}, h.stopLive(context.WithoutCancel(ctx), r.MessageId)
}

func (h *Hub) stopLive(ctx context.Context, messageID string) error {
	n, err := h.q.StopLive(ctx, db.StopLiveParams{OwnerID: h.ownerID, MessageID: messageID, At: time.Now()})
	if err != nil || n == 0 {
		return err
	}
	h.messageChanged(ctx, messageID)
	return h.stopOnNetworks(ctx, messageID)
}

// stopLate ends a live location that the user stopped while it left.
func (h *Hub) stopLate(ctx context.Context, messageID string) {
	rows, err := h.q.ListLives(ctx, db.ListLivesParams{OwnerID: h.ownerID, MessageIds: []string{messageID}})
	if err == nil && len(rows) == 1 && rows[0].EndedAt != nil {
		err = h.stopOnNetworks(ctx, messageID)
	}
	if err != nil {
		slog.Error("stop a live location that left late", "error", err)
	}
}

func (h *Hub) stopOnNetworks(ctx context.Context, messageID string) error {
	h.liveMu.Lock()
	defer h.liveMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, moveTimeout)
	defer cancel()
	networks, err := h.locators(ctx, messageID, connector.PositionChanged{Ended: true})
	if err != nil {
		return err
	}
	// Each network gets the end, also after one that refused.
	var refused error
	for _, n := range networks {
		if err := n.run(ctx); err != nil && refused == nil {
			refused = connect.NewError(connect.CodeUnavailable,
				fmt.Errorf("the position does not change now, but %s did not end the live location: stop it in %s too: %w", core.Label(n.network), core.Label(n.network), err))
		}
	}
	return refused
}

// ListLive implements the API. The user must see each share, so a hidden chat
// and one of a closed space are in the list without their names.
func (h *Hub) ListLive(ctx context.Context, _ *tuttiv1.ListLiveRequest) (*tuttiv1.ListLiveResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListLiveResponse, error) {
		unseen, err := h.unseen(ctx)
		if err != nil {
			return nil, err
		}
		rows, err := h.q.ListOwnLives(ctx, h.ownerID)
		if err != nil {
			return nil, err
		}
		res := &tuttiv1.ListLiveResponse{}
		for _, r := range rows {
			share := &tuttiv1.LiveShare{MessageId: r.MessageID, EndsAt: protoEnd(r.EndsAt)}
			if !unseen.chats[r.PersonID] && !unseen.chats[r.TeamID] && !slices.Contains(unseen.closed, r.AccountID) {
				share.PersonId, share.TeamId, share.Title = r.PersonID, r.TeamID, r.Title
			}
			res.Shares = append(res.Shares, share)
		}
		return res, nil
	})
}

func protoPlaces(all []core.Place) []*tuttiv1.Place {
	out := make([]*tuttiv1.Place, len(all))
	for i := range all {
		out[i] = protoPlace(&all[i])
	}
	return out
}

func mapProblem(err error) error {
	if err == nil {
		return nil
	}
	return connect.NewError(connect.CodeUnavailable, err)
}

// FindPlaces implements the API.
func (h *Hub) FindPlaces(ctx context.Context, r *tuttiv1.FindPlacesRequest) (*tuttiv1.FindPlacesResponse, error) {
	text := strings.TrimSpace(r.Query)
	if text == "" || len(text) > 200 {
		return nil, invalid("write the name of a place, or an address")
	}
	var near *core.Place
	if p := readPlace(r.Near); r.Near != nil && p.Valid() {
		near = &p
	}
	found, err := h.world.Find(ctx, text, near)
	return &tuttiv1.FindPlacesResponse{Places: protoPlaces(found)}, mapProblem(err)
}

// LookAround implements the API. Without the places near the point, the address
// is still useful.
func (h *Hub) LookAround(ctx context.Context, r *tuttiv1.LookAroundRequest) (*tuttiv1.LookAroundResponse, error) {
	if !(core.Place{Latitude: r.Latitude, Longitude: r.Longitude}).Valid() {
		return nil, invalid("this place is not on the map")
	}
	here, err := h.world.Address(ctx, r.Latitude, r.Longitude)
	if err != nil {
		return nil, mapProblem(err)
	}
	near, err := h.world.Near(ctx, r.Latitude, r.Longitude)
	if err != nil {
		slog.Warn("no places near a point", "error", err)
	}
	return &tuttiv1.LookAroundResponse{Here: protoPlace(&here), Near: protoPlaces(near)}, nil
}

// serveTile sends one picture of the map to a user.
func (h *Hub) serveTile(w http.ResponseWriter, r *http.Request) {
	number := func(name string) int {
		n, err := strconv.Atoi(r.PathValue(name))
		if err != nil {
			return -1
		}
		return n
	}
	sendTile(w, r, h.world, number("z"), number("x"), number("y"))
}

func sendTile(w http.ResponseWriter, r *http.Request, world *worldmap.Map, z, x, y int) {
	picture, mediaType, err := world.Tile(r.Context(), z, x, y)
	if errors.Is(err, worldmap.ErrNoTile) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=604800")
	_, _ = w.Write(picture)
}
