package main

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

var _ connector.Answerer = (*signal)(nil)

// sharedContact is a person that somebody shared.
type sharedContact struct {
	Name         struct{ Nickname, Given, Family string }
	Phone, Email []struct{ Value string }
}

// cardOf reads the poll or the contacts of a message.
func cardOf(m *dataMessage) *core.MessageCard {
	if p := m.PollCreate; p != nil {
		return &core.MessageCard{Poll: &core.Poll{Question: p.Question, Answers: p.Options, Several: p.AllowMultiple}}
	}
	if len(m.Contacts) == 0 {
		return nil
	}
	card := &core.MessageCard{}
	for _, x := range m.Contacts {
		contact := core.SharedContact{Name: cmp.Or(strings.TrimSpace(x.Name.Given+" "+x.Name.Family), x.Name.Nickname)}
		for _, p := range x.Phone {
			contact.Phones = append(contact.Phones, p.Value)
		}
		for _, e := range x.Email {
			contact.Emails = append(contact.Emails, e.Value)
		}
		card.Contacts = append(card.Contacts, contact)
	}
	return card
}

// sendPoll sends a poll. signal-cli selects the time of a poll, which is a part
// of its ID.
func (s *signal) sendPoll(ctx context.Context, m connector.Outgoing) (string, error) {
	params, p := target(m.ConversationID), m.Card.Poll
	params["question"], params["option"], params["noMulti"] = p.Question, p.Answers, !p.Several
	var sent struct{ Timestamp int64 }
	if err := s.call(ctx, "sendPollCreate", params, &sent); err != nil {
		return "", err
	}
	id, at := idOf(s.own, sent.Timestamp), time.UnixMilli(sent.Timestamp)
	_ = s.store.add(ctx, entry{id: id, chat: m.ConversationID, text: m.Card.Title(), at: at}, true) // The poll left already.
	timer, _ := s.timer(ctx, m.ConversationID)                                                      // Without it, Tutti never deletes the poll.
	s.echo(connector.MessageReceived{Conversation: s.conversation(ctx, m.ConversationID, ""), ExternalID: id, Ref: m.Ref, Card: m.Card, At: at, Seen: true, Timer: timer})
	return id, nil
}

// AnswerCard implements connector.Answerer. Signal has only polls.
func (s *signal) AnswerCard(ctx context.Context, a connector.Answer) error {
	author, timestamp, err := parseID(a.ExternalID)
	if err != nil {
		return err
	}
	count, err := s.store.nextVote(ctx, a.ExternalID)
	if err != nil {
		return err
	}
	params := target(a.ConversationID)
	params["pollAuthor"], params["pollTimestamp"], params["option"], params["voteCount"] = author, timestamp, a.Choices, count
	if err := s.call(ctx, "sendPollVote", params, nil); err != nil {
		return err
	}
	s.echo(connector.CardAnswered{ConversationID: a.ConversationID, ExternalID: a.ExternalID, Choices: a.Choices, At: time.Now()})
	return nil
}
