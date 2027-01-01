// Package contracttest is the test suite that every connector must pass.
package contracttest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// Run checks c against the contract. address is a person that the network can
// reach, and that answers calls.
func Run(t *testing.T, c connector.Connector, address string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	events := make(chan connector.Event, 64)
	failed := false
	go func() {
		connected := false
		_ = c.Run(ctx, func(_ context.Context, e connector.Event) error {
			if _, ok := e.(connector.Connected); ok {
				connected = true
				return nil
			}
			if !connected {
				t.Error("the first event is not Connected")
			}
			switch e.(type) {
			case connector.TimerChanged, connector.BlocksChanged, connector.PresenceChanged:
				return nil // checkSafety asks for them.
			case connector.ReactionsCounted, connector.CardCounted:
				return nil // Only some networks have it.
			}
			if !failed { // Refuse the first event one time.
				failed = true
				return errors.New("try again")
			}
			events <- e
			return nil
		})
	}()
	next := func(t *testing.T) connector.Event {
		t.Helper()
		select {
		case e := <-events:
			return e
		case <-ctx.Done():
			t.Fatal("no event")
			return nil
		}
	}

	if _, ok := core.FindNetwork(c.Network()); !ok {
		t.Errorf("network %q is not in core.Networks", c.Network())
	}
	conv, err := c.OpenDirect(ctx, address)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := c.OpenDirect(ctx, address); err != nil || again != conv {
		t.Errorf("OpenDirect is not stable: %q then %q (%v)", conv, again, err)
	}

	finder, isFinder := c.(connector.Finder)
	if c.Capabilities().Numbers {
		if !isFinder {
			t.Fatal("the connector has no FindNumber")
		}
		phone := "+33600000001"
		if strings.HasPrefix(address, "+") { // A network can reach only some countries.
			phone = address
		}
		if who, err := finder.FindNumber(ctx, phone); err != nil || who.Address == "" || who.Phone != phone {
			t.Errorf("FindNumber = %+v, %v", who, err)
		}
	}

	if _, ok := c.(connector.Historian); c.Capabilities().History && !ok {
		t.Error("the connector has no Older")
	}

	if _, ok := c.(connector.Grouper); c.Capabilities().NamedGroups && !ok {
		t.Error("the connector has no NamedGroup")
	}

	if c.Capabilities().Photos {
		source, ok := c.(connector.Photographer)
		if !ok {
			t.Fatal("the connector has no Photo")
		}
		p, err := source.Photo(ctx, connector.PhotoRequest{Address: address})
		if err != nil || (len(p.Data) > 0 && p.Version == "") {
			t.Errorf("Photo = %d bytes of %q, %v", len(p.Data), p.Version, err)
		}
		if again, err := source.Photo(ctx, connector.PhotoRequest{Address: address, Version: p.Version}); err != nil || again.Version != p.Version || len(again.Data) > 0 {
			t.Errorf("the same Photo = %d bytes of %q, %v", len(again.Data), again.Version, err)
		}
	}

	// The refused event must arrive again, so this also tests redelivery.
	id, err := c.Send(ctx, connector.Outgoing{Ref: "ref-1", ConversationID: conv, Body: "hello"})
	if err != nil || id == "" {
		t.Fatalf("Send = %q, %v", id, err)
	}
	echo, ok := next(t).(connector.MessageReceived)
	if !ok || echo.Sender != nil || (echo.Ref != "ref-1" && echo.ExternalID != id) {
		t.Errorf("the echo does not identify the sent message: %+v", echo)
	}

	file := connector.File{Name: "contract.txt", MediaType: "text/plain", Size: 4, Data: []byte("data")}
	if c.Capabilities().MediaOnly {
		file.Name, file.MediaType = "contract.png", "image/png"
	}
	if c.Capabilities().Files {
		body := "file"
		if c.Capabilities().NoCaption {
			body = ""
		}
		if _, err := c.Send(ctx, connector.Outgoing{Ref: "ref-2", ConversationID: conv, Body: body, Files: []connector.File{file}, ReplyTo: echo.ExternalID}); err != nil {
			t.Fatal(err)
		}
		got, ok := next(t).(connector.MessageReceived)
		if !ok || len(got.Files) != 1 || got.Files[0].Name != file.Name {
			t.Fatalf("the echo of a file = %+v", got)
		}
		if c.Capabilities().Replies && got.ReplyTo != echo.ExternalID {
			t.Errorf("reply to %q, want %q", got.ReplyTo, echo.ExternalID)
		}
		data := got.Files[0].Data
		if data == nil {
			if data, err = c.Download(ctx, got.Files[0].Remote); err != nil {
				t.Fatal(err)
			}
		}
		if string(data) != "data" {
			t.Errorf("content = %q", data)
		}
	}
	err = c.React(ctx, connector.Reaction{ConversationID: conv, ExternalID: echo.ExternalID, Emoji: "👍"})
	switch {
	case !c.Capabilities().Reactions:
		if !errors.Is(err, connector.ErrUnsupported) {
			t.Errorf("React error = %v, want ErrUnsupported", err)
		}
	case err != nil:
		t.Errorf("React = %v", err)
	default:
		if e, ok := next(t).(connector.ReactionChanged); !ok || e.From != nil || e.Emoji != "👍" || e.ExternalID != echo.ExternalID {
			t.Errorf("reaction = %+v", e)
		}
	}

	checkEditor(ctx, t, c, conv, echo.ExternalID, next)
	checkSafety(ctx, t, c, conv, address)
	checkPlaces(ctx, t, c, conv, next)
	checkCards(ctx, t, c, conv, next)

	if err := c.MarkRead(ctx, conv, echo.ExternalID); errors.Is(err, connector.ErrUnsupported) == c.Capabilities().Receipts {
		t.Errorf("MarkRead = %v, but Receipts is %v", err, c.Capabilities().Receipts)
	}
	if err := c.Typing(ctx, conv); errors.Is(err, connector.ErrUnsupported) == c.Capabilities().Typing {
		t.Errorf("Typing = %v, but Capabilities.Typing is %v", err, c.Capabilities().Typing)
	}

	group, err := c.CreateGroup(ctx, "Contract", []string{address})
	switch {
	case c.Capabilities().Groups && (err != nil || group == ""):
		t.Errorf("CreateGroup = %q, %v", group, err)
	case !c.Capabilities().Groups && !errors.Is(err, connector.ErrUnsupported):
		t.Errorf("CreateGroup error = %v, want ErrUnsupported", err)
	}

	if c.Capabilities().Mentions {
		mention := func(name string, m connector.Mention) {
			t.Helper()
			m.Part = core.Part{Start: 3, Length: len(name)}
			if _, err := c.Send(ctx, connector.Outgoing{Ref: "ref-" + name, ConversationID: group, Body: "🎉 " + name + " look", Mentions: []connector.Mention{m}}); err != nil {
				t.Fatal(err)
			}
			got, ok := next(t).(connector.MessageReceived)
			if !ok || len(got.Mentions) != 1 || got.Mentions[0].Address != m.Address || got.Mentions[0].Everyone != m.Everyone {
				t.Fatalf("the echo of a mention = %+v", got)
			}
			text := core.TextAt(got.Body, got.Mentions[0].Part)
			if !strings.HasPrefix(text, "@") || got.Body != "🎉 "+text+" look" {
				t.Errorf("the mention %q is not at its place in %q", text, got.Body)
			}
		}
		mention("@Contract", connector.Mention{Address: address})
		if c.Capabilities().Everyone {
			mention("@everyone", connector.Mention{Everyone: true})
		}
	}

	if e, ok := c.(connector.GroupEditor); ok {
		for _, change := range []connector.GroupChange{{Rename: "New name"}, {Add: address}, {Remove: address}, {Leave: true}} {
			change.ConversationID = group
			err := e.ChangeGroup(ctx, change)
			switch permitted := c.Capabilities().Permits(change); {
			case !permitted && !errors.Is(err, connector.ErrUnsupported):
				t.Errorf("ChangeGroup %+v = %v, want ErrUnsupported", change, err)
			case permitted && c.Capabilities().Groups && err != nil:
				t.Errorf("ChangeGroup %+v = %v", change, err)
			}
		}
	}

	err = c.PlaceCall(ctx, "call-1", address)
	if !c.Capabilities().Calls {
		if !errors.Is(err, connector.ErrUnsupported) {
			t.Errorf("PlaceCall error = %v, want ErrUnsupported", err)
		}
		for _, err := range []error{c.AnswerCall(ctx, "call-1"), c.EndCall(ctx, "call-1")} {
			if err == nil {
				t.Error("a call without calls works")
			}
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []core.CallState{core.Connected, core.Ended} {
		if want == core.Ended {
			caps := c.Capabilities()
			if control, ok := c.(connector.CallController); caps.Mute || caps.Video {
				if !ok {
					t.Fatal("mute or video without a CallController")
				}
				if err := control.SetCallMedia(ctx, "call-1", caps.Mute, caps.Video); err != nil {
					t.Errorf("SetCallMedia: %v", err)
				}
			}
			if err := c.EndCall(ctx, "call-1"); err != nil {
				t.Fatal(err)
			}
		}
		if e, ok := next(t).(connector.CallChanged); !ok || e.CallID != "call-1" || e.State != want {
			t.Errorf("call event = %+v, want %s", e, want)
		}
	}
}

// checkPlaces sends a place, then a live location, and ends it.
func checkPlaces(ctx context.Context, t *testing.T, c connector.Connector, conv string, next func(*testing.T) connector.Event) {
	t.Helper()
	send := func(ref string, live time.Duration) (string, connector.MessageReceived) {
		t.Helper()
		id, err := c.Send(ctx, connector.Outgoing{Ref: ref, ConversationID: conv, Place: &core.Place{Name: "Office", Latitude: 48.5, Longitude: 2.5}, LiveFor: live})
		if err != nil {
			t.Fatal(err)
		}
		got, ok := next(t).(connector.MessageReceived)
		if !ok || got.Place == nil || got.Place.Latitude != 48.5 || got.Place.Longitude != 2.5 {
			t.Fatalf("the echo of a place = %+v", got)
		}
		return id, got
	}
	if c.Capabilities().Places {
		if _, got := send("ref-place", 0); got.Place.Name != "Office" || !got.LiveUntil.IsZero() {
			t.Errorf("the echo of a place = %+v until %s", got.Place, got.LiveUntil)
		}
	}
	if !c.Capabilities().Live {
		return
	}
	mover, ok := c.(connector.Locator)
	if !ok {
		t.Fatal("the connector has no MoveLive")
	}
	id, got := send("ref-live", time.Hour)
	if left := time.Until(got.LiveUntil); left < 59*time.Minute || left > time.Hour+time.Second {
		t.Errorf("the live location runs for %s", left)
	}
	for _, move := range []connector.PositionChanged{{Place: core.Place{Latitude: 49.5, Longitude: 3.5}}, {Ended: true}} {
		move.ConversationID, move.ExternalID = conv, id
		if err := mover.MoveLive(ctx, move); err != nil {
			t.Fatal(err)
		}
		e, ok := next(t).(connector.PositionChanged)
		if !ok || e.ConversationID != conv || e.ExternalID != id || e.Ended != move.Ended || !move.Ended && e.Place.Latitude != 49.5 {
			t.Errorf("position = %+v", e)
		}
	}
}

// checkCards sends a poll and an event, and answers them.
func checkCards(ctx context.Context, t *testing.T, c connector.Connector, conv string, next func(*testing.T) connector.Event) {
	t.Helper()
	start := time.Date(2030, 1, 9, 20, 0, 0, 0, time.UTC)
	for _, card := range []core.MessageCard{
		{Poll: &core.Poll{Question: "Which train?", Answers: []string{"08:46", "10:12"}}},
		{Event: &core.PlannedEvent{Name: "Dinner", Start: start, Place: "Lille"}},
	} {
		if !c.Capabilities().Shows(&card) {
			continue
		}
		answerer, ok := c.(connector.Answerer)
		if !ok {
			t.Fatal("the connector has no AnswerCard")
		}
		id, err := c.Send(ctx, connector.Outgoing{Ref: "ref-" + card.Title(), ConversationID: conv, Card: &card})
		if err != nil {
			t.Fatal(err)
		}
		got, ok := next(t).(connector.MessageReceived)
		if !ok || got.Card == nil || got.Body != "" || got.Card.Note() != card.Note() {
			t.Fatalf("the echo of %q = %+v", card.Title(), got)
		}
		for _, choices := range [][]int{{1}, {}} {
			if err := answerer.AnswerCard(ctx, connector.Answer{ConversationID: conv, ExternalID: id, Card: card, Choices: choices}); err != nil {
				if card.Event != nil && len(choices) == 0 && errors.Is(err, connector.ErrUnsupported) {
					continue // Some networks do not take back the answer to an event.
				}
				t.Fatal(err)
			}
			if e, ok := next(t).(connector.CardAnswered); !ok || e.From != nil || e.ConversationID != conv || e.ExternalID != id || !slices.Equal(e.Choices, choices) {
				t.Errorf("answer = %+v", e)
			}
		}
	}
}

// checkEditor changes a message, then deletes it.
func checkEditor(ctx context.Context, t *testing.T, c connector.Connector, conv, id string, next func(*testing.T) connector.Event) {
	t.Helper()
	caps := c.Capabilities()
	editor, ok := c.(connector.Editor)
	if !ok {
		if caps.EditFor > 0 || caps.DeleteFor > 0 {
			t.Error("the connector has no Edit and no Delete")
		}
		return
	}
	// A network can give the message again with its new text.
	change := func() connector.Event {
		for {
			e := next(t)
			if again, ok := e.(connector.MessageReceived); !ok || again.ExternalID != id {
				return e
			}
		}
	}
	err := editor.Edit(ctx, connector.Edit{ConversationID: conv, ExternalID: id, Body: "changed"})
	switch {
	case caps.EditFor == 0:
		if !errors.Is(err, connector.ErrUnsupported) {
			t.Errorf("Edit error = %v, want ErrUnsupported", err)
		}
	case err != nil:
		t.Errorf("Edit = %v", err)
	default:
		if e, ok := change().(connector.MessageEdited); !ok || e.ConversationID != conv || e.ExternalID != id || e.Body != "changed" {
			t.Errorf("edit = %+v", e)
		}
	}
	err = editor.Delete(ctx, conv, id)
	switch {
	case caps.DeleteFor == 0:
		if !errors.Is(err, connector.ErrUnsupported) {
			t.Errorf("Delete error = %v, want ErrUnsupported", err)
		}
	case err != nil:
		t.Errorf("Delete = %v", err)
	default:
		if e, ok := change().(connector.MessageDeleted); !ok || e.ConversationID != conv || e.ExternalID != id {
			t.Errorf("deletion = %+v", e)
		}
	}
}

// checkSafety changes the timer of a conversation, blocks a person, and reads
// who is online and the profile of the owner.
func checkSafety(ctx context.Context, t *testing.T, c connector.Connector, conv, address string) {
	t.Helper()
	caps := c.Capabilities()
	if len(caps.Timers) > 0 {
		x, ok := c.(connector.TimerSetter)
		if !ok || !caps.Timed {
			t.Fatal("the connector has timers, but no SetTimer or no Timed")
		}
		for _, timer := range []time.Duration{caps.Timers[0], 0} {
			if err := x.SetTimer(ctx, conv, timer); err != nil {
				t.Errorf("SetTimer(%s) = %v", timer, err)
			}
		}
	}
	if caps.Block {
		x, ok := c.(connector.Blocker)
		if !ok {
			t.Fatal("the connector has no SetBlocked")
		}
		if err := x.SetBlocked(ctx, address, true); err != nil {
			t.Errorf("SetBlocked = %v", err)
		}
		people, err := x.Blocked(ctx)
		if !errors.Is(err, connector.ErrUnsupported) && (err != nil || len(people) != 1 || people[0].Address == "" || people[0].Name == "") {
			t.Errorf("Blocked = %+v, %v", people, err)
		}
		if err := x.SetBlocked(ctx, address, false); (caps.Unblock && err != nil) || (!caps.Unblock && !errors.Is(err, connector.ErrUnsupported)) {
			t.Errorf("SetBlocked to false = %v, but Unblock is %v", err, caps.Unblock)
		}
	}
	if caps.Presence {
		x, ok := c.(connector.Watcher)
		if !ok {
			t.Fatal("the connector has no Presence")
		}
		if _, err := x.Presence(ctx, address); err != nil {
			t.Errorf("Presence = %v", err)
		}
	}
	if caps.Profile {
		x, ok := c.(connector.Profiler)
		if !ok {
			t.Fatal("the connector has no Profile")
		}
		name := "New name"
		if err := x.SetProfile(ctx, connector.ProfileChange{Name: &name}); err != nil {
			t.Errorf("SetProfile = %v", err)
		}
		if p, err := x.Profile(ctx); err != nil || p.CanName && p.Name != name {
			t.Errorf("Profile = %+v, %v", p, err)
		}
	}
}
