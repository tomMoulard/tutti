package hub_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/worldmap"
)

var office = &v1.Place{Name: "Agence Roy", Address: "3 rue Oberkampf", Latitude: 48.8647, Longitude: 2.366}

const officeNote = "Agence Roy\n3 rue Oberkampf\nhttps://www.openstreetmap.org/?mlat=48.864700&mlon=2.366000"

// withPublicAddress starts a hub with a public address.
func withPublicAddress(t *testing.T) *Env {
	t.Helper()
	e := Start(t)
	e.Site = Must(hub.ParseSite(appURL, apiURL))(t)
	e.Restart()
	return e
}

func sendPlace(t *testing.T, e *Env, person, network string, live int32) *v1.Message {
	t.Helper()
	id := Must(e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: person, Network: network, Place: office, LiveMinutes: live}))(t).MessageId
	return left(t, e, id)
}

func shares(t *testing.T, e *Env) []*v1.LiveShare {
	t.Helper()
	return Must(e.ListLive(t.Context(), &v1.ListLiveRequest{}))(t).Shares
}

func sentMessages(t *testing.T, e *Env) []*v1.SentMessage {
	t.Helper()
	return Must(e.Fake.ListSent(t.Context(), &v1.ListSentRequest{}))(t).Messages
}

func failWith(t *testing.T, e *Env, network, problem string) {
	t.Helper()
	Must(e.Fake.SetBehavior(t.Context(), &v1.SetBehaviorRequest{Network: network, SendError: problem}))(t)
}

func TestSendAPlace(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	changeSettings(t, e, func(s *v1.Settings) {
		s.NetworkRules = map[string]*v1.NetworkRules{"sms": {Signature: "Tom"}}
	})
	native := sendPlace(t, e, sam, "whatsapp", 0)
	if p := native.Place; p.GetName() != "Agence Roy" || p.GetLatitude() != 48.8647 || native.Body != "" || native.Live != nil || native.CanEdit {
		t.Errorf("message = %v", native)
	}
	sendPlace(t, e, sam, "sms", 0)
	all := sentMessages(t, e)
	if len(all) != 2 || all[0].Body != "" || all[0].Place.GetAddress() != "3 rue Oberkampf" || all[1].Body != officeNote || all[1].Place != nil {
		t.Errorf("sent = %v", all)
	}

	// A question about a place never has the position.
	answer := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "whatsapp", Body: "here", ReplyTo: native.Id}))(t).MessageId
	if q := left(t, e, answer).ReplyTo; !q.GetPlace() || q.Body != "" {
		t.Errorf("quote = %v", q)
	}

	// A copy keeps the place.
	Must(e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: native.Id, SayAuthor: true, Targets: []*v1.ForwardTarget{{PersonId: sam, Network: "sms"}, {PersonId: sam, Network: "whatsapp"}}}))(t)
	e.Eventually("the copies", func() bool { return len(e.Sent()) == 5 })
	for _, s := range e.Sent()[3:] {
		if !strings.HasSuffix(s, officeNote) || !strings.Contains(s, "Tom") {
			t.Errorf("copy = %q", s)
		}
	}

	later := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: sam, Network: "sms", Place: office, SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t).MessageId
	_, err := e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: later, Body: "x"})
	wantCode(t, err, connect.CodeInvalidArgument)
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: later, SendNow: true}))(t)
	if m := left(t, e, later); m.Place == nil || e.Sent()[5] != "sms:"+officeNote {
		t.Errorf("a planned place = %v, %v", m, e.Sent())
	}
}

func TestPlaceOnADifferentNetwork(t *testing.T) {
	t.Parallel()
	e := withPublicAddress(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	failWith(t, e, "whatsapp", "no network")
	for _, live := range []int32{0, 60} {
		m := sendPlace(t, e, sam, "whatsapp", live)
		if m.Deliveries[0].Error != "no network" || len(shares(t, e)) != 0 {
			t.Errorf("message = %v, shares = %v", m, shares(t, e))
		}
		id := Must(e.ResendDelivery(ctx, &v1.ResendDeliveryRequest{DeliveryId: m.Deliveries[0].Id, Network: "sms"}))(t).MessageId
		if again := left(t, e, id); again.Place.GetLatitude() != office.Latitude || (again.Live != nil) != (live > 0) {
			t.Errorf("the second try = %v", again)
		}
	}
	if sent := e.Sent(); len(sent) != 2 || sent[0] != "sms:"+officeNote || !strings.HasPrefix(sent[1], "sms:My live location, for 1 hour:\n"+appURL+"/live/") {
		t.Errorf("sent = %q", sent)
	}

	// A live location that ended does not leave any more.
	m := sendPlace(t, e, sam, "whatsapp", 15)
	Must(e.StopLive(ctx, &v1.StopLiveRequest{MessageId: m.Id}))(t)
	failWith(t, e, "whatsapp", "")
	Must(e.RetryDelivery(ctx, &v1.RetryDeliveryRequest{DeliveryId: m.Deliveries[0].Id}))(t)
	if m = left(t, e, m.Id); !strings.Contains(m.Deliveries[0].Error, "ended before") || len(e.Sent()) != 2 {
		t.Errorf("retry = %v", m.Deliveries)
	}
	_, err := e.ResendDelivery(ctx, &v1.ResendDeliveryRequest{DeliveryId: m.Deliveries[0].Id, Network: "sms"})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

func TestLiveLocationOnItsNetwork(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	gina := e.Receive("telegram", "@gina", "Gina", "where?")
	m := sendPlace(t, e, gina, "telegram", 60)
	if s := sentMessages(t, e)[0]; s.LiveMinutes != 60 || s.Place == nil || s.Body != "" || m.Live.Link != "" || m.Live.EndedAt != nil || m.Place == nil || m.CanEdit {
		t.Errorf("sent = %v, message = %v", s, m)
	}
	if all := shares(t, e); len(all) != 1 || all[0].MessageId != m.Id || all[0].PersonId != gina || all[0].Title != "Gina" {
		t.Errorf("shares = %v", all)
	}
	_, err := e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: m.Id, Targets: []*v1.ForwardTarget{{PersonId: gina, Network: "telegram"}}})
	wantCode(t, err, connect.CodeFailedPrecondition)

	Must(e.MoveLive(ctx, &v1.MoveLiveRequest{MessageId: m.Id, Place: &v1.Place{Latitude: 49, Longitude: 3}}))(t)
	if p := byID(t, e, m.Id).Place; p.GetLatitude() != 49 || p.GetName() != "" {
		t.Errorf("place = %v", p)
	}
	failWith(t, e, "telegram", "no network")
	_, err = e.MoveLive(ctx, &v1.MoveLiveRequest{MessageId: m.Id, Place: &v1.Place{Latitude: 50}})
	wantCode(t, err, connect.CodeUnavailable)
	// The end is complete in Tutti, also when the network refuses it.
	_, err = e.StopLive(ctx, &v1.StopLiveRequest{MessageId: m.Id})
	wantCode(t, err, connect.CodeUnavailable)
	if ended := byID(t, e, m.Id); ended.Place != nil || ended.Live.EndedAt == nil || len(shares(t, e)) != 0 {
		t.Errorf("ended = %v", ended)
	}
	_, err = e.MoveLive(ctx, &v1.MoveLiveRequest{MessageId: m.Id, Place: office})
	wantCode(t, err, connect.CodeFailedPrecondition)
	failWith(t, e, "telegram", "")
	Must(e.StopLive(ctx, &v1.StopLiveRequest{MessageId: m.Id}))(t)
	if all := signals(t, e); !slices.ContainsFunc(all, func(s string) bool { return strings.Contains(s, "move 49.0000,3.0000") }) || !strings.Contains(all[len(all)-1], "stop") {
		t.Errorf("signals = %v", all)
	}

	// A deletion ends it first.
	second := sendPlace(t, e, gina, "telegram", 15)
	Must(e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: second.Id}))(t)
	if all := signals(t, e); !strings.Contains(all[len(all)-1], "stop") || len(shares(t, e)) != 0 {
		t.Errorf("signals = %v, shares = %v", all, shares(t, e))
	}
	third := sendPlace(t, e, gina, "telegram", 15)
	failWith(t, e, "telegram", "no network")
	_, err = e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: third.Id})
	wantCode(t, err, connect.CodeUnavailable)
}

// Only a network that moves the location itself can have one without an end.
func TestLiveLocationUntilTheUserStops(t *testing.T) {
	t.Parallel()
	e := withPublicAddress(t)
	ctx := t.Context()
	gina := e.Receive("telegram", "@gina", "Gina", "where?")
	m := sendPlace(t, e, gina, "telegram", -1)
	if s := sentMessages(t, e)[0]; s.LiveMinutes < 365*24*60 || s.Body != "" || m.Live.EndsAt != nil || m.Live.EndedAt != nil {
		t.Errorf("sent = %v, message = %v", s, m)
	}
	if all := shares(t, e); len(all) != 1 || all[0].EndsAt != nil {
		t.Errorf("shares = %v", all)
	}
	Must(e.StopLive(ctx, &v1.StopLiveRequest{MessageId: m.Id}))(t)
	if ended := byID(t, e, m.Id); ended.Live.EndedAt == nil || len(shares(t, e)) != 0 {
		t.Errorf("ended = %v", ended)
	}

	failWith(t, e, "telegram", "no network")
	failed := sendPlace(t, e, gina, "telegram", -1)
	failWith(t, e, "telegram", "")
	id := Must(e.ResendDelivery(ctx, &v1.ResendDeliveryRequest{DeliveryId: failed.Deliveries[0].Id, Network: "telegram"}))(t).MessageId
	if again := left(t, e, id); again.Live == nil || again.Live.EndsAt != nil {
		t.Errorf("the second try = %v", again)
	}

	_, err := e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: e.Receive("sms", "+33600000009", "Zoe", "hi"), Network: "sms", Place: office, LiveMinutes: -1})
	wantCode(t, err, connect.CodeFailedPrecondition)
}

// The user starts a live location in the app of the network, and stops it in
// Tutti or there.
func TestLiveLocationFromThePhone(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	e.Receive("telegram", "@gina", "Gina", "where?")
	conv := connector.Conversation{ID: "direct:@gina", Peer: &connector.Contact{Address: "@gina"}}
	start := func(id string) {
		t.Helper()
		if err := e.Hub.Ingest(ctx, "telegram", connector.MessageReceived{Conversation: conv, ExternalID: id, At: time.Now(), Place: &core.Place{Latitude: 1}, LiveUntil: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	start("one")
	if err := e.Hub.Ingest(ctx, "telegram", connector.PositionChanged{ConversationID: conv.ID, ExternalID: "one", Ended: true}); err != nil {
		t.Fatal(err)
	}
	start("two")
	all := shares(t, e)
	if len(all) != 1 {
		t.Fatalf("shares = %v", all)
	}
	Must(e.StopLive(ctx, &v1.StopLiveRequest{MessageId: all[0].MessageId}))(t)
	if all := signals(t, e); len(all) == 0 || !strings.Contains(all[len(all)-1], "stop") {
		t.Errorf("signals = %v", all)
	}
}

// visit reads the public address of a hub, as a person with the link.
func visit(t *testing.T, e *Env, path string) answer {
	t.Helper()
	r := Must(http.NewRequestWithContext(t.Context(), http.MethodGet, e.URL+path, nil))(t)
	r.Host = strings.TrimPrefix(appURL, "https://")
	res := Must(http.DefaultClient.Do(r))(t) //nolint:bodyclose // The next line closes it.
	defer res.Body.Close()                   //nolint:errcheck // Nothing depends on it.
	return answer{status: res.StatusCode, body: string(Must(io.ReadAll(res.Body))(t)), header: res.Header}
}

func TestLinkOfALiveLocation(t *testing.T) {
	t.Parallel()
	e := withPublicAddress(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	m := sendPlace(t, e, sam, "sms", 60)
	path, public := strings.CutPrefix(m.Live.Link, appURL)
	if !public || !regexp.MustCompile(`^/live/[\w-]{43}$`).MatchString(path) || e.Sent()[0] != "sms:My live location, for 1 hour:\n"+m.Live.Link {
		t.Fatalf("link = %q, sent = %q", m.Live.Link, e.Sent())
	}
	page := visit(t, e, path)
	if policy := page.header.Get("Content-Security-Policy"); page.status != http.StatusOK || !strings.Contains(policy, "default-src 'none'") || page.header.Get("Cache-Control") != "no-store" || page.header.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("page = %d, %v", page.status, page.header)
	}
	Must(e.MoveLive(ctx, &v1.MoveLiveRequest{MessageId: m.Id, Place: office}))(t)
	var position map[string]float64
	if p := visit(t, e, path+"/position"); json.Unmarshal([]byte(p.body), &position) != nil || position["latitude"] != office.Latitude || len(position) != 4 {
		t.Errorf("position = %s", p.body)
	}
	// The page knows no name, and shows only the map around the position.
	for _, secret := range []string{"Sam", "Tom", "Agence", "Oberkampf"} {
		if strings.Contains(page.body, secret) || strings.Contains(visit(t, e, path+"/position").body, secret) {
			t.Errorf("a visitor reads %q", secret)
		}
	}
	for tile, want := range map[string]int{
		"16/33198/22541": 200, "16/33206/22549": 200, "16/33210/22541": 404, "15/16599/11270": 404, "16/x/22541": 404, "16/33198/x": 404,
	} {
		if got := visit(t, e, path+"/map/"+tile); got.status != want {
			t.Errorf("tile %s = %d", tile, got.status)
		}
	}
	Must(e.StopLive(ctx, &v1.StopLiveRequest{MessageId: m.Id}))(t)
	ended, unknown := visit(t, e, path), visit(t, e, "/live/none")
	if ended.status != http.StatusNotFound || ended.body != unknown.body || ended.status != unknown.status {
		t.Errorf("after the end = %v, and an unknown link = %v", ended, unknown)
	}
	for _, rest := range []string{"/position", "/map/16/33198/22541"} {
		if got := visit(t, e, path+rest).status; got != http.StatusNotFound {
			t.Errorf("%s after the end = %d", rest, got)
		}
	}
	if strings.Contains(byID(t, e, m.Id).String(), "live/") {
		t.Error("the message still has its link")
	}
	if _, err := e.Pool.Exec(ctx, "ALTER TABLE live_location RENAME TO gone"); err != nil {
		t.Fatal(err)
	}
	if got := visit(t, e, path).status; got != http.StatusInternalServerError {
		t.Errorf("a problem of the database = %d", got)
	}
}

// The hub stops before the network tells the result, so the message possibly left.
func interrupt(t *testing.T, e *Env, m *v1.Message) *v1.Message {
	t.Helper()
	if _, err := e.Pool.Exec(t.Context(), "UPDATE delivery SET status = 'sending', external_id = NULL WHERE message_id = $1", m.Id); err != nil {
		t.Fatal(err)
	}
	e.Restart()
	return left(t, e, m.Id)
}

func TestLinkThatPossiblyLeft(t *testing.T) {
	t.Parallel()
	e := withPublicAddress(t)
	sam := mergedFriend(t, e)
	m := interrupt(t, e, sendPlace(t, e, sam, "sms", 60))
	path := strings.TrimPrefix(m.Live.Link, appURL)
	if all := shares(t, e); len(all) != 1 || visit(t, e, path).status != http.StatusOK {
		t.Errorf("shares = %v", all)
	}
	Must(e.StopLive(t.Context(), &v1.StopLiveRequest{MessageId: m.Id}))(t)
	if all := shares(t, e); len(all) != 0 || visit(t, e, path).status != http.StatusNotFound {
		t.Errorf("shares after the stop = %v", all)
	}

	// The link of a message that did not leave opens nothing.
	failWith(t, e, "sms", "no network")
	m = sendPlace(t, e, sam, "sms", 60)
	if got := visit(t, e, strings.TrimPrefix(m.Live.Link, appURL)).status; got != http.StatusNotFound || len(shares(t, e)) != 0 {
		t.Errorf("a link without a share = %d", got)
	}
}

func TestLiveLocationThatPossiblyLeft(t *testing.T) {
	t.Parallel()
	e := withPublicAddress(t)
	ctx := t.Context()
	gina := e.Receive("telegram", "@gina", "Gina", "where?")
	m := interrupt(t, e, sendPlace(t, e, gina, "telegram", 60))
	if all := shares(t, e); len(all) != 1 {
		t.Errorf("shares = %v", all)
	}
	// A different message would hide the one that is possibly there.
	_, err := e.ResendDelivery(ctx, &v1.ResendDeliveryRequest{DeliveryId: m.Deliveries[0].Id, Network: "telegram"})
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = e.StopLive(ctx, &v1.StopLiveRequest{MessageId: m.Id})
	if wantCode(t, err, connect.CodeUnavailable); !strings.Contains(err.Error(), "stop it in Telegram too") {
		t.Errorf("stop = %v", err)
	}
	if ended := byID(t, e, m.Id); ended.Live.EndedAt == nil || len(shares(t, e)) != 0 {
		t.Errorf("ended = %v", ended)
	}
	Must(e.DeleteMessage(ctx, &v1.DeleteMessageRequest{MessageId: m.Id}))(t)
}

func TestLiveLocationInATeam(t *testing.T) {
	t.Parallel()
	e := withPublicAddress(t)
	ctx := t.Context()
	team, _, _ := relayTeam(t, e)
	before := len(e.Sent())
	m := left(t, e, Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Place: office, LiveMinutes: 60}))(t).MessageId)
	left(t, e, Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: team.Id, Place: office}))(t).MessageId)
	links, notes := 0, 0
	for _, s := range e.Sent()[before:] {
		if strings.Contains(s, "My live location, for 1 hour:\n"+m.Live.Link) {
			links++
		}
		if strings.HasSuffix(s, officeNote) {
			notes++
		}
	}
	// The group on WhatsApp shows the place itself. A direct conversation needs
	// the tag of the team, so it gets a text.
	if links != 3 || notes != 2 || !slices.Contains(e.Sent(), "whatsapp:") || !slices.Contains(e.Sent(), "sms:[#trip] "+officeNote) {
		t.Errorf("sent = %q", e.Sent()[before:])
	}
	if all := shares(t, e); len(all) != 1 || all[0].TeamId != team.Id || all[0].PersonId != "" || all[0].Title != "Trip" {
		t.Errorf("shares = %v", all)
	}
}

func TestReceiveAPlace(t *testing.T) {
	t.Parallel()
	e := Start(t)
	id, _ := receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", FromName: "Alice", Place: office})
	if m := byID(t, e, id); m.Place.GetName() != "Agence Roy" || m.Live != nil || m.Body != "" {
		t.Errorf("message = %v", m)
	}
	if len(shares(t, e)) != 0 {
		t.Error("the place of a different person is a share of the user")
	}
}

func TestReceiveALiveLocation(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	id, at := receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@gina", FromName: "Gina", Place: office, LiveMinutes: 60})
	if m := byID(t, e, id); m.Live.GetEndsAt() == nil || m.Live.EndedAt != nil || m.Place == nil {
		t.Errorf("message = %v", m)
	}
	if len(shares(t, e)) != 0 {
		t.Error("a live location of Gina is a share of the user")
	}
	// The user can move and end only an own one.
	_, err := e.MoveLive(ctx, &v1.MoveLiveRequest{MessageId: id, Place: office})
	wantCode(t, err, connect.CodeFailedPrecondition)
	Must(e.StopLive(ctx, &v1.StopLiveRequest{MessageId: id}))(t)
	if m := byID(t, e, id); m.Live.EndedAt != nil || len(signals(t, e)) != 0 {
		t.Errorf("the user ended the live location of Gina: %v", m)
	}
	move := func(latitude float64, ended bool) {
		Must(e.Fake.MoveReceived(ctx, &v1.MoveReceivedRequest{Network: "telegram", ConversationId: at.ConversationId, ExternalId: at.ExternalId, Place: &v1.Place{Latitude: latitude}, Ended: ended}))(t)
	}
	move(49, false)
	e.Eventually("the new position", func() bool { return byID(t, e, id).Place.GetLatitude() == 49 })
	// An old position arrives late.
	old := connector.PositionChanged{ConversationID: at.ConversationId, ExternalID: at.ExternalId, Place: core.Place{Latitude: 12}, At: time.Now().Add(-time.Hour)}
	if err := e.Hub.Ingest(ctx, "telegram", old); err != nil || byID(t, e, id).Place.GetLatitude() != 49 {
		t.Errorf("an old position wins: %v", err)
	}
	unknown := connector.PositionChanged{ConversationID: at.ConversationId, ExternalID: "none"}
	if err := e.Hub.Ingest(ctx, "telegram", unknown); err != nil {
		t.Error(err)
	}
	move(0, true)
	e.Eventually("the end", func() bool { return byID(t, e, id).Live.EndedAt != nil })
	if p := byID(t, e, id).Place; p != nil {
		t.Errorf("the position is still here: %v", p)
	}
	_, err = e.Fake.MoveReceived(ctx, &v1.MoveReceivedRequest{Network: "none"})
	wantCode(t, err, connect.CodeInvalidArgument)
}

// The end comes at its time, without the network and without the job.
func TestEndOfALiveLocation(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	gina := connector.Contact{Address: "@gina", Name: "Gina"}
	conv := connector.Conversation{ID: "direct:@gina", Peer: &gina}
	add := func(id string, until time.Time) string {
		t.Helper()
		if err := e.Hub.Ingest(ctx, "telegram", connector.MessageReceived{Conversation: conv, Sender: &gina, ExternalID: id, At: time.Now().Add(-time.Minute), Place: &core.Place{Latitude: 1}, LiveUntil: until}); err != nil {
			t.Fatal(err)
		}
		var message string
		if err := e.Pool.QueryRow(ctx, "SELECT id FROM message WHERE external_id = $1", id).Scan(&message); err != nil {
			t.Fatal(err)
		}
		return message
	}
	if m := byID(t, e, add("old", time.Now().Add(-time.Second))); m.Live.EndedAt == nil || m.Place != nil {
		t.Errorf("a live location of the history = %v", m)
	}
	if m := byID(t, e, add("no end", time.Now().Add(20*365*24*time.Hour))); m.Live.EndsAt != nil || m.Live.EndedAt != nil {
		t.Errorf("a live location without an end = %v", m)
	}
	id := add("late job", time.Now().Add(time.Hour))
	if _, err := e.Pool.Exec(ctx, "UPDATE live_location SET ends_at = now() WHERE message_id = $1", id); err != nil {
		t.Fatal(err)
	}
	if m := byID(t, e, id); m.Live.EndedAt == nil || m.Place != nil {
		t.Errorf("the position lives longer than its end: %v", m)
	}
	EachFault(t, func() func(context.Context) error {
		if _, err := e.Pool.Exec(ctx, "UPDATE live_location SET ended_at = NULL, place = '{}' WHERE message_id = $1", id); err != nil {
			t.Fatal(err)
		}
		return func(ctx context.Context) error { return e.Hub.WorkEndLive(ctx, id) }
	}, "GetMessageTarget")
	var kept bool
	if err := e.Pool.QueryRow(ctx, "SELECT place IS NOT NULL FROM live_location WHERE message_id = $1", id).Scan(&kept); err != nil || kept {
		t.Errorf("the database keeps the last position: %v", err)
	}
}

// The other person deletes the message of a live location.
func TestDeletedLiveLocation(t *testing.T) {
	t.Parallel()
	e := Start(t)
	id, at := receive(t, e, &v1.ReceiveRequest{Network: "telegram", FromAddress: "@gina", Place: office, LiveMinutes: 60})
	Must(e.Fake.DeleteReceived(t.Context(), &v1.DeleteReceivedRequest{Network: "telegram", ConversationId: at.ConversationId, ExternalId: at.ExternalId}))(t)
	e.Eventually("the deletion", func() bool { m := byID(t, e, id); return m.Deleted && m.Place == nil && m.Live == nil })
}

// The user stops while the network takes the message.
func TestStopDuringTheSend(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	gina := e.Receive("telegram", "@gina", "Gina", "where?")
	id := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: gina, Network: "telegram", Place: office, LiveMinutes: 60}))(t).MessageId
	Must(e.StopLive(ctx, &v1.StopLiveRequest{MessageId: id}))(t)
	m := left(t, e, id)
	if d := m.Deliveries[0]; d.Status == v1.DeliveryStatus_DELIVERY_STATUS_SENT {
		e.Eventually("the end on the network", func() bool { return strings.Contains(strings.Join(signals(t, e), " "), "stop") })
	} else if !strings.Contains(d.Error, "ended before") {
		t.Errorf("delivery = %v", d)
	}
}

func TestPlacesInARelay(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	team, _, _ := relayTeam(t, e)
	from := connector.Contact{Address: "+33600000003", Name: "Bob"}
	conv := connector.Conversation{ID: "direct:+33600000003", Peer: &from}
	for id, until := range map[string]time.Time{"place": {}, "live": time.Now().Add(time.Hour)} {
		before := len(e.Sent())
		if err := e.Hub.Ingest(ctx, "sms", connector.MessageReceived{Conversation: conv, Sender: &from, ExternalID: id, Body: "#trip here", At: time.Now(), Place: &core.Place{Name: "Agence Roy", Address: "3 rue Oberkampf", Latitude: 48.8647, Longitude: 2.366}, LiveUntil: until}); err != nil {
			t.Fatal(err)
		}
		e.Eventually("the relay of "+id, func() bool { return len(e.Sent()) == before+2 })
		want := "Bob: here\n" + officeNote
		if id == "live" { // The other members did not get the consent of Bob.
			want = "Bob: here\n[Live location, only on SMS]"
		}
		for _, s := range e.Sent()[before:] {
			if !strings.HasSuffix(s, want) {
				t.Errorf("%s = %q", id, s)
			}
		}
	}
	if m := chatOf(t, e, "Trip"); m.GetTeamId() != team.Id {
		t.Errorf("chat = %v", m)
	}
}

// The user must see each share and stop it, also while the chat is locked. The
// list then tells no name.
func TestLiveLocationInAHiddenChat(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	gina := e.Receive("telegram", "@gina", "Gina", "where?")
	m := sendPlace(t, e, gina, "telegram", 60)
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "correct horse"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: gina}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	Must(e.Lock(ctx, &v1.LockRequest{}))(t)
	if all := shares(t, e); len(all) != 1 || all[0].MessageId != m.Id || all[0].Title != "" || all[0].PersonId != "" {
		t.Errorf("shares = %v", all)
	}
	_, err := e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: gina, Network: "telegram", Place: office})
	wantCode(t, err, connect.CodePermissionDenied)
	Must(e.MoveLive(ctx, &v1.MoveLiveRequest{MessageId: m.Id, Place: office}))(t)
	Must(e.StopLive(ctx, &v1.StopLiveRequest{MessageId: m.Id}))(t)
	if all := shares(t, e); len(all) != 0 {
		t.Errorf("shares = %v", all)
	}
}

// A model never gets a position: not from a place, and not from a text.
func TestLiveLocationInAClosedSpace(t *testing.T) {
	t.Parallel()
	e := withPublicAddress(t)
	ctx := t.Context()
	work, private := newSpaces(t, e)
	openSpace(ctx, t, e, private.Id)
	direct := sendPlace(t, e, e.Receive("sms", "+33600000001", "Sam", "where?"), "sms", 60)
	group := Must(e.Fake.CreateGroup(ctx, &v1.CreateGroupRequest{Network: "whatsapp", Title: "Trip", Members: []*v1.FakeContact{{Address: "+33600000002", Name: "Alice"}}}))(t).GroupId
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", GroupId: group, Body: "where?"})
	Must(e.SendTeamMessage(ctx, &v1.SendTeamMessageRequest{TeamId: chatOf(t, e, "Trip").GetTeamId(), Place: office, LiveMinutes: 60}))(t)
	for _, s := range shares(t, e) {
		if s.Title == "" {
			t.Errorf("a share in its own space has no name: %v", s)
		}
	}
	openSpace(ctx, t, e, work.Id)
	all := shares(t, e)
	if len(all) != 2 {
		t.Errorf("shares = %v", all)
	}
	for _, s := range all {
		if s.Title != "" || s.PersonId != "" || s.TeamId != "" {
			t.Errorf("a share of a closed space = %v", s)
		}
		Must(e.StopLive(ctx, &v1.StopLiveRequest{MessageId: s.MessageId}))(t)
	}
	openSpace(ctx, t, e, private.Id)
	if all := shares(t, e); len(all) != 0 || byID(t, e, direct.Id).Live.EndedAt == nil {
		t.Errorf("shares after the stop = %v", all)
	}
}

func TestModelGetsNoPosition(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	var mu sync.Mutex
	var prompts strings.Builder
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		_, _ = io.Copy(&prompts, r.Body)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer model.Close()
	alice := e.Receive("whatsapp", "+33600000002", "Alice", "I am here: https://maps.google.com/?q=48.8647,2.366")
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", Place: office})
	receive(t, e, &v1.ReceiveRequest{Network: "whatsapp", FromAddress: "+33600000002", Place: office, LiveMinutes: 60})
	setLLM(t, e, model.URL, "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_DRAFT})
	Must(e.DraftReply(ctx, &v1.DraftReplyRequest{Target: &v1.DraftReplyRequest_PersonId{PersonId: alice}, Network: "whatsapp"}))(t)
	mu.Lock()
	defer mu.Unlock()
	if text := prompts.String(); strings.Contains(text, "48.8") || strings.Contains(text, "Oberkampf") || !strings.Contains(text, "[Location]") || !strings.Contains(text, "[a place on the map]") {
		t.Errorf("prompt = %s", text)
	}
}

func TestMap(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	found := Must(e.FindPlaces(ctx, &v1.FindPlacesRequest{Query: "roy", Near: office}))(t).Places
	if len(found) != 1 || found[0].Name != "Agence Roy" {
		t.Errorf("found = %v", found)
	}
	around := Must(e.LookAround(ctx, &v1.LookAroundRequest{Latitude: 48.865, Longitude: 2.378}))(t)
	if around.Here.Name != "14 rue Oberkampf" || len(around.Near) != 2 {
		t.Errorf("around = %v", around)
	}
	for path, want := range map[string]int{"/map/16/33198/22541": 200, "/map/30/1/1": 404, "/map/x/1/1": 404} {
		if got := status(t, e.HTTP, e.URL+path, ""); got != want {
			t.Errorf("%s = %d", path, got)
		}
	}
}

// brokenMap is a map whose services all have this answer.
func brokenMap(t *testing.T, answer http.Handler) *worldmap.Map {
	t.Helper()
	s := httptest.NewServer(answer)
	t.Cleanup(s.Close)
	return worldmap.New(worldmap.Services{Tiles: s.URL, Search: s.URL, Near: s.URL})
}

func TestMapServiceThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	e.World = brokenMap(t, http.NotFoundHandler())
	e.Restart()
	_, err := e.FindPlaces(ctx, &v1.FindPlacesRequest{Query: "roy"})
	wantCode(t, err, connect.CodeUnavailable)
	_, err = e.LookAround(ctx, &v1.LookAroundRequest{})
	wantCode(t, err, connect.CodeUnavailable)
	if got := status(t, e.HTTP, e.URL+"/map/1/0/0", ""); got != http.StatusBadGateway {
		t.Errorf("tile = %d", got)
	}
	// The address is useful without the places near it.
	e.World = brokenMap(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/reverse" {
			_, _ = w.Write([]byte(`{"display_name": "Sea", "lat": "1", "lon": "0"}`))
			return
		}
		http.NotFound(w, r)
	}))
	e.Restart()
	if a := Must(e.LookAround(ctx, &v1.LookAroundRequest{Latitude: 1}))(t); a.Here == nil || len(a.Near) != 0 {
		t.Errorf("around = %v", a)
	}
}

func TestNetworksTellHowTheyShowAPlace(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		env  *Env
		link v1.LiveWay
	}{"at home": {Start(t), v1.LiveWay_LIVE_WAY_UNSPECIFIED}, "on the internet": {withPublicAddress(t), v1.LiveWay_LIVE_WAY_LINK}} {
		for _, n := range Must(x.env.ListNetworks(t.Context(), &v1.ListNetworksRequest{}))(t).Networks {
			want := x.link
			if n.Id == "telegram" {
				want = v1.LiveWay_LIVE_WAY_NETWORK
			}
			if n.Live != want || n.HasPlaces != (n.Id == "telegram" || n.Id == "whatsapp") {
				t.Errorf("%s: %s = %v, places %v", name, n.Id, n.Live, n.HasPlaces)
			}
		}
	}
}
