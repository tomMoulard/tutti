package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/gcmutil"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

func TestReadCards(t *testing.T) {
	t.Parallel()
	text := proto.String
	bob := &waE2E.ContactMessage{DisplayName: text("Bob"), Vcard: text("BEGIN:VCARD\nFN:Bob\nTEL;waid=33600000009:+33600000009\nEND:VCARD")}
	for want, m := range map[string]*waE2E.Message{
		"Bob\n+33600000009":      {ContactMessage: bob},
		"Bob\n+33600000009\nEve": {ContactsArrayMessage: &waE2E.ContactsArrayMessage{Contacts: []*waE2E.ContactMessage{bob, {DisplayName: text("Eve")}}}},
		"When?\n1. Now\nAnswer with a number.": {PollCreationMessageV3: &waE2E.PollCreationMessage{
			Name: text("When?"), SelectableOptionsCount: proto.Uint32(1), Options: []*waE2E.PollCreationMessage_Option{{OptionName: text("Now")}},
		}},
		"Canceled: Dinner\nThursday 1 January 1970, 01:00 UTC\nHome, 1 Long Road": {EventMessage: &waE2E.EventMessage{
			Name: text("Dinner"), StartTime: proto.Int64(3600), IsCanceled: proto.Bool(true), Location: &waE2E.LocationMessage{Name: text("Home"), Address: text("1 Long Road")},
		}},
	} {
		if card, _ := cardOf(m); card == nil || card.Note() != want {
			t.Errorf("card = %+v, want %q", card, want)
		}
	}
}

// receive gives the bridge a message of Alice in the group, and returns the news.
func receive(t *testing.T, w *whatsApp, id string, m *waE2E.Message) connector.Event {
	t.Helper()
	got := w.message(t.Context(), message(group, alice, id, m), false, "")
	if len(got) != 1 {
		t.Fatalf("%s = %+v", id, got)
	}
	return got[0]
}

func TestAnswersOfOthers(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	ctx := t.Context()
	poll := core.MessageCard{Poll: &core.Poll{Question: "When?", Answers: []string{"Now", "Later"}, Several: true}}
	event := core.MessageCard{Event: &core.PlannedEvent{Name: "Dinner", Start: time.Unix(3600, 0), Place: "https://example.com/room"}}
	for id, card := range map[string]core.MessageCard{"poll": poll, "event": event} {
		got, ok := receive(t, w, id, w.cardMessage(card, nil)).(connector.MessageReceived)
		if !ok || got.Card == nil || got.Card.Title() != card.Title() || got.Body != "" {
			t.Fatalf("%s = %+v", id, got)
		}
	}
	vote, _ := p.BuildPollVote(ctx, &types.MessageInfo{ID: "poll"}, []string{"Later", "Now"})
	coming, _ := p.buildEventAnswer(ctx, &types.MessageInfo{ID: "event"}, waE2E.EventResponseMessage_MAYBE)
	for _, x := range []struct {
		about string
		m     *waE2E.Message
		want  []int
	}{{"poll", vote, []int{0, 1}}, {"event", coming, []int{core.MaybeGoing}}} {
		got, ok := receive(t, w, "answer", x.m).(connector.CardAnswered)
		if !ok || got.ExternalID != x.about || got.From == nil || got.From.Phone != "+33600000001" || !slices.Equal(got.Choices, x.want) {
			t.Errorf("answer to the %s = %+v", x.about, got)
		}
	}
	unknown, _ := p.BuildPollVote(ctx, &types.MessageInfo{ID: "other"}, nil)
	if got := w.message(ctx, message(group, alice, "x", unknown), false, ""); got != nil {
		t.Errorf("an answer to an unknown poll = %+v", got)
	}
	p.fail = errors.New("no key")
	if got := w.message(ctx, message(group, alice, "x", vote), false, ""); got != nil {
		t.Errorf("an answer without a key = %+v", got)
	}
}

func TestAnswerCardProblems(t *testing.T) {
	t.Parallel()
	w, p := start(t)
	event := core.MessageCard{Event: &core.PlannedEvent{Name: "Dinner", Start: time.Unix(3600, 0)}}
	receive(t, w, "event", w.cardMessage(event, nil))
	answer := connector.Answer{ConversationID: group.String(), ExternalID: "event", Card: event, Choices: []int{core.Going}}
	for name, change := range map[string]func(*connector.Answer){
		"the chat":    func(a *connector.Answer) { a.ConversationID = "a:b:c@d" },
		"the message": func(a *connector.Answer) { a.ExternalID = "other" },
		"no answer":   func(a *connector.Answer) { a.Choices = nil },
	} {
		a := answer
		if change(&a); w.AnswerCard(t.Context(), a) == nil {
			t.Errorf("%s has no error", name)
		}
	}
	p.fail = errors.New("offline")
	if err := w.AnswerCard(t.Context(), answer); !errors.Is(err, p.fail) {
		t.Error(err)
	}
}

// oneSecret is a store with the secret of one message.
type oneSecret struct {
	store.MsgSecretStore
	author types.JID
	secret []byte
}

func (s oneSecret) GetMessageSecret(context.Context, types.JID, types.JID, types.MessageID) ([]byte, types.JID, error) {
	return s.secret, s.author, nil
}

func phoneOf(number, hidden, author types.JID, secret []byte) client {
	return client{&whatsmeow.Client{Store: &store.Device{ID: &number, LID: hidden, MsgSecrets: oneSecret{author: author, secret: secret}}}}
}

// Two phones use the same keys for the answers to an event. The one for a poll
// is of the library, and both follow the same rule.
func TestEventAnswerIsEncrypted(t *testing.T) {
	t.Parallel()
	ctx, secret := t.Context(), randomBytes(32)
	sender, receiver := phoneOf(me, mine, lid, secret), phoneOf(alice, lid, lid, secret)
	for name, card := range map[string]types.MessageSource{
		"a group": {Chat: group, Sender: lid, IsGroup: true},
		"a chat":  {Chat: lid, Sender: lid},
	} {
		info := &types.MessageInfo{ID: "event", MessageSource: card}
		msg, err := sender.buildEventAnswer(ctx, info, waE2E.EventResponseMessage_NOT_GOING)
		if err != nil {
			t.Fatal(err)
		}
		e := &events.Message{Message: msg, Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: card.Chat, Sender: mine, IsGroup: card.IsGroup}}}
		if got, err := receiver.readEventAnswer(ctx, e); err != nil || got != waE2E.EventResponseMessage_NOT_GOING {
			t.Errorf("%s: %v, %v", name, got, err)
		}
		e.Info.Sender = carol
		if _, err := receiver.readEventAnswer(ctx, e); err == nil {
			t.Errorf("%s: a different person gave this answer", name)
		}
	}
	if _, err := phoneOf(me, mine, lid, nil).buildEventAnswer(ctx, &types.MessageInfo{ID: "event"}, 1); !errors.Is(err, whatsmeow.ErrOriginalMessageSecretNotFound) {
		t.Error(err)
	}
	if got, err := authorOf(&waCommon.MessageKey{FromMe: proto.Bool(true)}, types.MessageInfo{MessageSource: types.MessageSource{Sender: lid}}); err != nil || got != lid {
		t.Error(got, err)
	}
}

// The library makes the key of a vote with the same rule.
func TestSecretKeyIsTheOneOfTheLibrary(t *testing.T) {
	t.Parallel()
	secret := randomBytes(32)
	c := phoneOf(me, mine, lid, secret)
	msg, err := c.EncryptPollVote(t.Context(), &types.MessageInfo{ID: "poll", MessageSource: types.MessageSource{Chat: group, Sender: lid, IsGroup: true}}, &waE2E.PollVoteMessage{})
	if err != nil {
		t.Fatal(err)
	}
	key, additional := secretKey(string(whatsmeow.EncSecretPollVote), "poll", lid, mine, secret)
	if _, err := gcmutil.Decrypt(key, msg.GetVote().GetEncIV(), msg.GetVote().GetEncPayload(), additional); err != nil {
		t.Error(err)
	}
}
