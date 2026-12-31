package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"go.mau.fi/whatsmeow/util/gcmutil"
	"go.mau.fi/whatsmeow/util/hkdfutil"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

var _ connector.Answerer = (*whatsApp)(nil)

// responses holds the answers to an event, in the order of the choices.
var responses = []waE2E.EventResponseMessage_EventResponseType{
	core.Going:      waE2E.EventResponseMessage_GOING,
	core.MaybeGoing: waE2E.EventResponseMessage_MAYBE,
	core.NotGoing:   waE2E.EventResponseMessage_NOT_GOING,
}

// cardMessage returns what a poll or an event is on WhatsApp.
func (w *whatsApp) cardMessage(c core.MessageCard, info *waE2E.ContextInfo) *waE2E.Message {
	if p := c.Poll; p != nil {
		selectable := 1
		if p.Several {
			selectable = 0 // No limit.
		}
		msg := w.phone.BuildPollCreation(p.Question, p.Answers, selectable)
		msg.PollCreationMessage.ContextInfo = info
		return msg
	}
	e := &waE2E.EventMessage{Name: &c.Event.Name, StartTime: proto.Int64(c.Event.Start.Unix()), ContextInfo: info}
	switch place := c.Event.Place; {
	case strings.HasPrefix(place, "https://"):
		e.JoinLink = &place
	case place != "":
		e.Location = &waE2E.LocationMessage{Name: &place}
	}
	return &waE2E.Message{EventMessage: e, MessageContextInfo: &waE2E.MessageContextInfo{MessageSecret: randomBytes(32)}}
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b) // It never fails.
	return b
}

// pollOf returns the poll of a message. WhatsApp has one field for each version.
func pollOf(m *waE2E.Message) *waE2E.PollCreationMessage {
	for _, p := range []*waE2E.PollCreationMessage{
		m.GetPollCreationMessage(), m.GetPollCreationMessageV2(), m.GetPollCreationMessageV3(), m.GetPollCreationMessageV5(), m.GetPollCreationMessageV6(),
	} {
		if p != nil {
			return p
		}
	}
	return nil
}

// cardOf reads the poll, the event, or the contacts of a message.
func cardOf(m *waE2E.Message) (*core.MessageCard, *waE2E.ContextInfo) {
	contact := func(c *waE2E.ContactMessage) core.SharedContact {
		return core.ReadContact(c.GetVcard(), c.GetDisplayName())
	}
	if p := pollOf(m); p != nil {
		poll := &core.Poll{Question: p.GetName(), Several: p.GetSelectableOptionsCount() != 1}
		for _, o := range p.GetOptions() {
			poll.Answers = append(poll.Answers, o.GetOptionName())
		}
		return &core.MessageCard{Poll: poll}, p.GetContextInfo()
	}
	switch {
	case m.GetEventMessage() != nil:
		e := m.GetEventMessage()
		event := &core.PlannedEvent{Name: e.GetName(), Start: time.Unix(e.GetStartTime(), 0).UTC(), Place: placeName(e)}
		if e.GetIsCanceled() {
			event.Name = "Canceled: " + event.Name
		}
		return &core.MessageCard{Event: event}, e.GetContextInfo()
	case m.GetContactMessage() != nil:
		c := m.GetContactMessage()
		return &core.MessageCard{Contacts: []core.SharedContact{contact(c)}}, c.GetContextInfo()
	case len(m.GetContactsArrayMessage().GetContacts()) > 0:
		all := &core.MessageCard{}
		for _, c := range m.GetContactsArrayMessage().GetContacts() {
			all.Contacts = append(all.Contacts, contact(c))
		}
		return all, m.GetContactsArrayMessage().GetContextInfo()
	}
	return nil, nil
}

func placeName(e *waE2E.EventMessage) string {
	parts := []string{e.GetLocation().GetName(), e.GetLocation().GetAddress(), e.GetJoinLink()}
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), ", ")
}

// AnswerCard implements connector.Answerer.
func (w *whatsApp) AnswerCard(ctx context.Context, a connector.Answer) error {
	chat, err := types.ParseJID(a.ConversationID)
	if err != nil {
		return err
	}
	if err := w.ready(ctx); err != nil {
		return err
	}
	sender, _, err := w.history.card(ctx, chat, a.ExternalID)
	if err != nil {
		return err
	}
	me, hidden := w.phone.own()
	info := &types.MessageInfo{ID: a.ExternalID, MessageSource: types.MessageSource{
		Chat: chat, Sender: sender, IsFromMe: sender == me || sender == hidden, IsGroup: chat.Server == types.GroupServer,
	}}
	msg, err := w.answerMessage(ctx, info, a)
	if err != nil {
		return err
	}
	if _, err := w.phone.SendMessage(ctx, chat, msg); err != nil {
		return err
	}
	w.echo(connector.CardAnswered{ConversationID: a.ConversationID, ExternalID: a.ExternalID, Choices: a.Choices, At: time.Now()})
	return nil
}

func (w *whatsApp) answerMessage(ctx context.Context, card *types.MessageInfo, a connector.Answer) (*waE2E.Message, error) {
	if a.Card.Event != nil {
		if len(a.Choices) == 0 {
			return nil, fmt.Errorf("%w: WhatsApp has no way to take back this answer, select a different one", connector.ErrUnsupported)
		}
		return w.phone.buildEventAnswer(ctx, card, responses[a.Choices[0]])
	}
	var names []string
	for _, choice := range a.Choices {
		names = append(names, a.Card.Poll.Answers[choice])
	}
	return w.phone.BuildPollVote(ctx, card, names)
}

// answered reads the encrypted answer to a poll or an event.
func (w *whatsApp) answered(ctx context.Context, chat types.JID, from *connector.Contact, e *events.Message) []connector.Event {
	key := e.Message.GetPollUpdateMessage().GetPollCreationMessageKey()
	if key == nil {
		key = e.Message.GetEncEventResponseMessage().GetEventCreationMessageKey()
	}
	_, card, err := w.history.card(ctx, chat, key.GetID())
	if err != nil {
		return nil // The card is from before the login.
	}
	choices, err := w.readAnswer(ctx, card, e)
	if err != nil {
		return nil
	}
	return []connector.Event{connector.CardAnswered{ConversationID: chat.String(), ExternalID: key.GetID(), From: from, Choices: choices, At: e.Info.Timestamp}}
}

func (w *whatsApp) readAnswer(ctx context.Context, card core.MessageCard, e *events.Message) ([]int, error) {
	choices := []int{}
	if card.Poll == nil {
		response, err := w.phone.readEventAnswer(ctx, e)
		if i := slices.Index(responses, response); i >= 0 {
			choices = append(choices, i)
		}
		return choices, err
	}
	vote, err := w.phone.DecryptPollVote(ctx, e)
	if err != nil {
		return nil, err
	}
	for i, hash := range whatsmeow.HashPollOptions(card.Poll.Answers) {
		if slices.ContainsFunc(vote.GetSelectedOptions(), func(o []byte) bool { return bytes.Equal(o, hash) }) {
			choices = append(choices, i)
		}
	}
	return choices, nil
}

// eventResponse names the use of the secret of a message. The library knows it,
// but has no public function for the answers to an event.
const eventResponse = "Event Response"

// secretKey returns the key of an answer, and the data that the key also protects.
func secretKey(use, id string, author, answerer types.JID, secret []byte) (key, additional []byte) {
	from := answerer.ToNonAD().String()
	return hkdfutil.SHA256(secret, nil, []byte(id+author.ToNonAD().String()+from+use), 32), fmt.Appendf(nil, "%s\x00%s", id, from)
}

func (c client) buildEventAnswer(ctx context.Context, card *types.MessageInfo, r waE2E.EventResponseMessage_EventResponseType) (*waE2E.Message, error) {
	secret, author, err := c.Store.MsgSecrets.GetMessageSecret(ctx, card.Chat, card.Sender, card.ID)
	if err != nil {
		return nil, err
	}
	if secret == nil {
		return nil, whatsmeow.ErrOriginalMessageSecretNotFound
	}
	now := time.Now().UnixMilli()
	plain, err := proto.Marshal(&waE2E.EventResponseMessage{Response: &r, TimestampMS: &now})
	if err != nil {
		return nil, err
	}
	number, hidden := c.own()
	answerer := hidden
	if card.Sender.Server == types.DefaultUserServer {
		answerer = number
	}
	key, additional := secretKey(eventResponse, card.ID, author, answerer, secret)
	iv := randomBytes(12)
	sealed, err := gcmutil.Encrypt(key, iv, plain, additional)
	if err != nil {
		return nil, err
	}
	about := &waCommon.MessageKey{RemoteJID: proto.String(card.Chat.String()), FromMe: &card.IsFromMe, ID: &card.ID}
	if card.IsGroup {
		about.Participant = proto.String(card.Sender.String())
	}
	return &waE2E.Message{EncEventResponseMessage: &waE2E.EncEventResponseMessage{EventCreationMessageKey: about, EncPayload: sealed, EncIV: iv}}, nil
}

func (c client) readEventAnswer(ctx context.Context, e *events.Message) (waE2E.EventResponseMessage_EventResponseType, error) {
	answer := e.Message.GetEncEventResponseMessage()
	about := answer.GetEventCreationMessageKey()
	named, err := authorOf(about, e.Info)
	if err != nil {
		return 0, err
	}
	secret, stored, err := c.Store.MsgSecrets.GetMessageSecret(ctx, e.Info.Chat, named, about.GetID())
	if err != nil {
		return 0, err
	}
	// The answer can name the author by the number, and the secret by the hidden ID.
	for _, author := range []types.JID{named, stored} {
		key, additional := secretKey(eventResponse, about.GetID(), author, e.Info.Sender, secret)
		plain, err := gcmutil.Decrypt(key, answer.GetEncIV(), answer.GetEncPayload(), additional)
		if err != nil {
			continue
		}
		var response waE2E.EventResponseMessage
		err = proto.Unmarshal(plain, &response)
		return response.GetResponse(), err
	}
	return 0, errors.New("no key opens this answer")
}

// authorOf returns who wrote the message that an answer is about.
func authorOf(about *waCommon.MessageKey, answer types.MessageInfo) (types.JID, error) {
	switch {
	case about.GetFromMe():
		return answer.Sender, nil
	case answer.IsGroup:
		return types.ParseJID(about.GetParticipant())
	}
	return types.ParseJID(about.GetRemoteJID())
}
