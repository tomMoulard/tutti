package hub

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/calendar"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// answerTime is how long a number in a chat is the answer to a poll that left
// as a numbered list.
const answerTime = 7 * 24 * time.Hour

// cardRow is a card in the database. The list of the chats and a quote read the
// title there.
type cardRow struct {
	core.MessageCard

	Title string `json:"title"`
}

func storeCard(c *core.MessageCard) []byte {
	if c == nil {
		return nil
	}
	data, _ := json.Marshal(cardRow{*c, c.Title()}) // It has no type that can fail.
	return data
}

func storedCard(data []byte) *core.MessageCard {
	if len(data) == 0 {
		return nil
	}
	var row cardRow
	_ = json.Unmarshal(data, &row) // storeCard wrote it.
	return &row.MessageCard
}

func protoCard(c *core.MessageCard) *tuttiv1.Card {
	if c == nil {
		return nil
	}
	out := &tuttiv1.Card{}
	if p := c.Poll; p != nil {
		out.Poll = &tuttiv1.Poll{Question: p.Question, Answers: p.Answers, Several: p.Several}
	}
	if e := c.Event; e != nil {
		out.Event = &tuttiv1.PlannedEvent{Name: e.Name, Start: timestamppb.New(e.Start), AllDay: e.AllDay, Place: e.Place}
	}
	for _, x := range c.Contacts {
		out.Contacts = append(out.Contacts, &tuttiv1.SharedContact{Name: x.Name, Phones: x.Phones, Emails: x.Emails})
	}
	if c.Counted != nil { // addCards takes the people with a name out of these.
		out.People = int32(c.Counted.People) //nolint:gosec // The people of a chat.
		for i, n := range c.Counted.Choices {
			choiceOf(out, int32(i)).Unnamed = int32(n) //nolint:gosec // The people of a chat.
		}
	}
	return out
}

// readCard reads a card of a client, with the event in the time zone of the user.
func readCard(c *tuttiv1.Card, loc *time.Location) *core.MessageCard {
	out := &core.MessageCard{}
	if p := c.Poll; p != nil {
		out.Poll = &core.Poll{Question: p.Question, Answers: p.Answers, Several: p.Several}
	} else if e := c.Event; e != nil {
		out.Event = &core.PlannedEvent{Name: e.Name, AllDay: e.AllDay, Place: e.Place}
		if e.Start != nil {
			out.Event.Start = e.Start.AsTime()
		}
	}
	for _, x := range c.Contacts {
		out.Contacts = append(out.Contacts, core.SharedContact{Name: x.Name, Phones: x.Phones, Emails: x.Emails})
	}
	return out.In(loc)
}

// addCard gives a poll or an event to a message.
func (h *Hub) addCard(ctx context.Context, o *outgoing, card *tuttiv1.Card) error {
	if card == nil {
		return nil
	}
	c, err := h.localCard(ctx, card)
	if err != nil {
		return err
	}
	if problem := c.Problem(); problem != "" {
		return invalid("%s", problem)
	}
	if o.body != "" || o.count() > 0 || o.place != nil {
		return invalid("a poll and an event leave alone: send the text in a different message")
	}
	o.card = c
	return nil
}

// copyCard gives the card of a message to its copy. A card that the user cannot
// send leaves as text: contacts, and a poll that is too long.
func (h *Hub) copyCard(ctx context.Context, o *outgoing, card *tuttiv1.Card) error {
	if card == nil {
		return nil
	}
	c, err := h.localCard(ctx, card)
	if err != nil {
		return err
	}
	if c.Problem() == "" {
		o.card = c
	} else {
		o.body = c.Note()
	}
	return nil
}

// localCard reads a card, with the event in the time zone of the user.
func (h *Hub) localCard(ctx context.Context, card *tuttiv1.Card) (*core.MessageCard, error) {
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	return readCard(card, location(s)), nil
}

// showsCard tells if the network gets the card itself, and not its text.
func (e envelope) showsCard(caps connector.Capabilities, isGroup bool, body string) bool {
	return caps.Shows(e.card) && e.alone(caps, isGroup, body) && (!e.answers || caps.CardReplies)
}

// eventWay tells how an event leaves on a network.
func eventWay(caps connector.Capabilities) tuttiv1.EventWay {
	switch {
	case caps.Events:
		return tuttiv1.EventWay_EVENT_WAY_NETWORK
	case caps.CarriesCalendar():
		return tuttiv1.EventWay_EVENT_WAY_FILE
	}
	return tuttiv1.EventWay_EVENT_WAY_UNSPECIFIED
}

// cardToSend gives a card to a network that shows it. An event that leaves as
// text has a calendar file, when the network carries one.
func cardToSend(out *connector.Outgoing, d db.GetDeliveryRow, caps connector.Capabilities) {
	card := storedCard(d.Card)
	switch {
	case card == nil:
	case out.Body == "":
		out.Card = card
	case card.Event != nil && caps.CarriesCalendar():
		data := calendar.Write(d.MessageID, *card.Event)
		out.Files = append(out.Files, connector.File{Name: "event.ics", MediaType: "text/calendar", Size: int64(len(data)), Data: data})
	}
}

func (h *Hub) addCards(ctx context.Context, ids []string, byID map[string]*tuttiv1.Message) error {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return byID[id].Card == nil })
	if len(ids) == 0 {
		return nil
	}
	rows, err := h.q.ListCardAnswers(ctx, db.ListCardAnswersParams{OwnerID: h.ownerID, MessageIds: ids})
	if err != nil {
		return err
	}
	known := map[string]int32{}
	for _, r := range rows {
		card := byID[r.MessageID].Card
		known[r.MessageID]++
		for _, index := range r.Choices {
			choice := choiceOf(card, index)
			choice.Unnamed = max(0, choice.Unnamed-1)
			if r.IdentityID == nil {
				choice.Mine = true
			} else {
				choice.People = append(choice.People, &tuttiv1.Reactor{Name: r.Name, PersonId: r.PersonID})
			}
		}
	}
	for _, id := range ids {
		m := byID[id]
		m.CanEdit = false // Only a text can change.
		m.Card.People = max(m.Card.People, known[id])
	}
	return nil
}

func choiceOf(card *tuttiv1.Card, index int32) *tuttiv1.CardChoice {
	for _, c := range card.Choices {
		if c.Index == index {
			return c
		}
	}
	c := &tuttiv1.CardChoice{Index: index}
	card.Choices = append(card.Choices, c)
	return c
}

// AnswerCard implements the API.
func (h *Hub) AnswerCard(ctx context.Context, r *tuttiv1.AnswerCardRequest) (*tuttiv1.AnswerCardResponse, error) {
	m, err := h.visibleMessage(ctx, r.MessageId)
	if err != nil {
		return nil, err
	}
	data, err := h.q.GetCard(ctx, db.GetCardParams{OwnerID: h.ownerID, ID: m.Id})
	if err != nil {
		return nil, found(err, "poll or event")
	}
	card, choices := storedCard(data), ints(r.Choices)
	if !card.Accepts(choices) {
		return nil, invalid("this answer is not possible")
	}
	if m.AuthorDeleted {
		return nil, precondition("the author deleted this message, so an answer would tell that you keep it")
	}
	if err := h.tellAnswer(ctx, m.Id, *card, choices); err != nil {
		return nil, err
	}
	err = storeAnswer(ctx, h.q, h.ownerID, m.Id, nil, choices, time.Now())
	h.bus.chat(m.personID, m.TeamId)
	return &tuttiv1.AnswerCardResponse{}, err
}

// tellAnswer gives the answer of the user to each network that shows the card.
// The other ones got a text, so the answer stays in Tutti.
func (h *Hub) tellAnswer(ctx context.Context, messageID string, card core.MessageCard, choices []int) error {
	places, err := h.q.ListPlaces(ctx, db.ListPlacesParams{OwnerID: h.ownerID, ID: messageID})
	if err != nil {
		return err
	}
	for _, at := range places {
		if at.Status == "queued" || at.Status == "sending" {
			return precondition("this message did not leave yet: answer after that")
		}
	}
	for _, at := range places {
		if at.Status != "sent" || at.Body != "" || at.ExternalID == nil {
			continue
		}
		x, err := h.linkOf(at.AccountID, at.Network)
		if err != nil {
			return err
		}
		if err := h.links.refusal(x); err != nil {
			return err
		}
		answerer, ok := x.connector.(connector.Answerer)
		if !ok {
			return precondition("%s does not take an answer", core.Label(at.Network))
		}
		err = answerer.AnswerCard(ctx, connector.Answer{
			ConversationID: at.ConversationExternalID, ExternalID: *at.ExternalID, Card: card, Choices: choices,
		})
		if err != nil {
			return precondition("%s refused the answer: %w", core.Label(at.Network), err)
		}
	}
	return nil
}

func ints(all []int32) []int {
	out := make([]int, len(all))
	for i, n := range all {
		out[i] = int(n)
	}
	return out
}

func storeAnswer(ctx context.Context, q *db.Queries, ownerID, messageID string, identityID *string, choices []int, at time.Time) error {
	stored := make([]int32, len(choices))
	for i, c := range choices {
		stored[i] = int32(c) //nolint:gosec // At most the answers of a poll.
	}
	return q.SetCardAnswer(ctx, db.SetCardAnswerParams{MessageID: messageID, OwnerID: ownerID, IdentityID: identityID, Choices: stored, AnsweredAt: at})
}

// ingestAnswer stores the answer of a person to a poll or an event.
func (h *Hub) ingestAnswer(ctx context.Context, x *link, e connector.CardAnswered) error {
	return h.changeCard(ctx, x, e.ConversationID, e.ExternalID, func(q *db.Queries, id string, card *core.MessageCard) error {
		if !card.Accepts(e.Choices) {
			return nil
		}
		var identityID *string
		if e.From != nil {
			from, err := h.findIdentity(ctx, q, x.network, *e.From)
			if err != nil {
				return err
			}
			identityID = &from.ID
		}
		return storeAnswer(ctx, q, h.ownerID, id, identityID, e.Choices, orNow(e.At))
	})
}

func (h *Hub) ingestCounts(ctx context.Context, x *link, e connector.CardCounted) error {
	return h.changeCard(ctx, x, e.ConversationID, e.ExternalID, func(q *db.Queries, id string, card *core.MessageCard) error {
		if len(e.Counts) != card.Choices() {
			return nil
		}
		card.Counted = &core.Counted{Choices: e.Counts, People: e.People}
		return q.SetCard(ctx, db.SetCardParams{OwnerID: h.ownerID, ID: id, Card: storeCard(card)})
	})
}

// changeCard runs fn on the card that a network names. A message that Tutti
// does not have changes nothing.
func (h *Hub) changeCard(ctx context.Context, x *link, conversationID, externalID string, fn func(q *db.Queries, id string, card *core.MessageCard) error) error {
	return h.ingestChange(ctx, x, conversationID, func(q *db.Queries, conv string) (string, *string, error) {
		m, err := q.FindMessageByExternalID(ctx, db.FindMessageByExternalIDParams{OwnerID: h.ownerID, ConversationID: &conv, ExternalID: externalID})
		if err != nil {
			return "", nil, err
		}
		data, err := q.GetCard(ctx, db.GetCardParams{OwnerID: h.ownerID, ID: m.ID})
		if err != nil {
			return "", nil, err
		}
		return m.ID, m.TeamID, fn(q, m.ID, storedCard(data))
	})
}

// readNumbers takes a message with only numbers as the answer to the last poll
// that left as a numbered list.
func (h *Hub) readNumbers(ctx context.Context, q *db.Queries, m db.CreateMessageParams) error {
	if !core.HasOnlyNumbers(m.Body) {
		return nil
	}
	last, err := q.LastPollAsText(ctx, db.LastPollAsTextParams{OwnerID: h.ownerID, ConversationID: value(m.ConversationID), Since: m.SentAt.Add(-answerTime)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	choices, ok := storedCard(last.Card).Poll.ReadAnswer(m.Body)
	if !ok {
		return nil
	}
	return storeAnswer(ctx, q, h.ownerID, last.ID, m.SenderIdentityID, choices, m.SentAt)
}
