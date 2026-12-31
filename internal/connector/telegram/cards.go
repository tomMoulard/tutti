package telegram

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/tg"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// pollPlace is the message of a poll. Telegram names an answer with bytes, and
// a change of the counts has only the ID of the poll.
type pollPlace struct {
	conversation string
	message      int
	options      [][]byte
	several      bool
	answers      map[int64][]int // The last known answer of each person.
}

// pollMedia returns what a poll is on Telegram. The voters are public, because
// each other network also shows them.
func pollMedia(p core.Poll) *tg.InputMediaPoll {
	poll := tg.Poll{PublicVoters: true, MultipleChoice: p.Several, Question: tg.TextWithEntities{Text: p.Question}}
	for _, a := range p.Answers {
		poll.Answers = append(poll.Answers, &tg.InputPollAnswer{Text: tg.TextWithEntities{Text: a}})
	}
	return &tg.InputMediaPoll{Poll: poll}
}

// cardOfMessage reads the poll or the contact of a message.
func (c *Connector) cardOfMessage(m *tg.Message) *core.MessageCard {
	switch media := m.Media.(type) {
	case *tg.MessageMediaPoll:
		c.keepPoll(m, media.Poll)
		poll := &core.Poll{Question: media.Poll.Question.Text, Several: media.Poll.MultipleChoice}
		for _, a := range media.Poll.Answers {
			poll.Answers = append(poll.Answers, a.GetText().Text)
		}
		return &core.MessageCard{Poll: poll}
	case *tg.MessageMediaContact:
		contact := core.ReadContact(media.Vcard, strings.TrimSpace(media.FirstName+" "+media.LastName))
		if media.PhoneNumber != "" && len(contact.Phones) == 0 {
			contact.Phones = []string{media.PhoneNumber}
		}
		return &core.MessageCard{Contacts: []core.SharedContact{contact}}
	}
	return nil
}

func (c *Connector) keepPoll(m *tg.Message, p tg.Poll) pollPlace {
	place := pollPlace{conversation: conversationID(m.PeerID), message: m.ID, several: p.MultipleChoice}
	for _, a := range p.Answers {
		var option []byte
		if a, ok := a.(*tg.PollAnswer); ok {
			option = a.Option
		}
		place.options = append(place.options, option)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	place.answers = c.polls[p.ID].answers
	c.polls[p.ID] = place
	return place
}

// readPoll reads the message of a poll again.
func (c *Connector) readPoll(ctx context.Context, conversation string, id int) (pollPlace, *tg.MessageMediaPoll, error) {
	api, err := c.client(ctx)
	if err != nil {
		return pollPlace{}, nil, err
	}
	found, err := c.again(ctx, api, conversation, id)
	if err != nil {
		return pollPlace{}, nil, err
	}
	for _, m := range found {
		if media, ok := m.Media.(*tg.MessageMediaPoll); ok {
			return c.keepPoll(m, media.Poll), media, nil
		}
	}
	return pollPlace{}, nil, errors.New("the poll is not on Telegram anymore")
}

// AnswerCard implements connector.Answerer.
func (c *Connector) AnswerCard(ctx context.Context, a connector.Answer) error {
	api, err := c.client(ctx)
	if err != nil {
		return err
	}
	peer, id, err := c.message(a.ConversationID, a.ExternalID)
	if err != nil {
		return err
	}
	place, _, err := c.readPoll(ctx, a.ConversationID, id)
	if err != nil {
		return err
	}
	vote := &tg.MessagesSendVoteRequest{Peer: peer, MsgID: id, Options: [][]byte{}}
	for _, choice := range a.Choices {
		if choice >= len(place.options) {
			return errors.New("this poll has other answers now")
		}
		vote.Options = append(vote.Options, place.options[choice])
	}
	answer, err := api.MessagesSendVote(ctx, vote)
	if err != nil {
		return err
	}
	return c.counted(ctx, answer)
}

// counted reads the counts in the answer to a vote. Telegram shows them only to
// a person who voted.
func (c *Connector) counted(ctx context.Context, answer tg.UpdatesClass) error {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	all, ok := answer.(*tg.Updates)
	if !ok || sink == nil {
		return nil
	}
	c.remember(all.Users, all.Chats)
	for _, u := range all.Updates {
		if u, ok := u.(*tg.UpdateMessagePoll); ok {
			if err := c.count(ctx, sink, u.PollID, u.Results); err != nil {
				return err
			}
		}
	}
	return nil
}

// pollChanged tells the new answers to a poll. After a start, the connector
// does not know an older poll, so it reads the message again.
func (c *Connector) pollChanged(ctx context.Context, sink connector.Sink, u *tg.UpdateMessagePoll) error {
	c.mu.Lock()
	_, known := c.polls[u.PollID]
	c.mu.Unlock()
	peer, named := u.GetPeer()
	if known || !named {
		return c.count(ctx, sink, u.PollID, u.Results)
	}
	_, media, err := c.readPoll(ctx, conversationID(peer), u.MsgID)
	if err != nil {
		return err
	}
	return c.count(ctx, sink, u.PollID, media.Results)
}

// count tells the answers to a poll.
func (c *Connector) count(ctx context.Context, sink connector.Sink, poll int64, r tg.PollResults) error {
	c.mu.Lock()
	place, ok := c.polls[poll]
	self := c.self
	c.mu.Unlock()
	if !ok || len(r.Results) == 0 {
		return nil
	}
	votes := place.read(r, self)
	id, now := strconv.Itoa(place.message), time.Now()
	var news []connector.Event
	for _, person := range slices.Sorted(maps.Keys(votes.others)) {
		news = append(news, connector.CardAnswered{
			ConversationID: place.conversation, ExternalID: id, From: c.user(&tg.PeerUser{UserID: person}), Choices: votes.others[person], At: now,
		})
	}
	if !r.Min { // The same results for everybody do not have the choice of the owner.
		news = append(news, connector.CardAnswered{ConversationID: place.conversation, ExternalID: id, Choices: votes.mine, At: now})
	}
	news = append(news, connector.CardCounted{ConversationID: place.conversation, ExternalID: id, Counts: votes.counts, People: r.TotalVoters})
	for _, e := range news {
		if err := connector.Deliver(ctx, sink, e); err != nil {
			return err
		}
	}
	maps.DeleteFunc(votes.others, func(_ int64, choices []int) bool { return len(choices) == 0 })
	place.answers = votes.others
	c.mu.Lock()
	c.polls[poll] = place
	c.mu.Unlock()
	return nil
}

// votes are the answers to a poll. A person of others without a choice took the
// answer back.
type votes struct {
	mine, counts []int
	others       map[int64][]int
}

// read finds who selected what. Telegram names only the last voters of an
// answer, so a person who is not in a short list keeps the last known answer.
func (p pollPlace) read(r tg.PollResults, self int64) votes {
	out := votes{mine: []int{}, counts: make([]int, len(p.options)), others: map[int64][]int{}}
	for person := range p.answers {
		out.others[person] = []int{}
	}
	short := make([]bool, len(p.options))
	for _, x := range r.Results {
		i := slices.IndexFunc(p.options, func(o []byte) bool { return bytes.Equal(o, x.Option) })
		if i < 0 {
			continue
		}
		voters, counted := x.GetVoters()
		out.counts[i], short[i] = voters, !counted || len(x.RecentVoters) < voters
		if x.Chosen {
			out.mine = append(out.mine, i)
		}
		for _, v := range x.RecentVoters {
			if user, ok := v.(*tg.PeerUser); ok && user.UserID != self {
				out.others[user.UserID] = append(out.others[user.UserID], i)
			}
		}
	}
	for person, before := range p.answers {
		named := out.others[person]
		if len(named) > 0 && !p.several {
			continue // The new answer took the place of the old one.
		}
		for _, i := range before {
			if i < len(short) && short[i] && !slices.Contains(named, i) {
				out.others[person] = append(out.others[person], i)
			}
		}
	}
	return out
}
