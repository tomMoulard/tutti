package telegram

import (
	"bytes"
	"context"
	"errors"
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
	place := pollPlace{conversation: conversationID(m.PeerID), message: m.ID}
	for _, a := range p.Answers {
		var option []byte
		if a, ok := a.(*tg.PollAnswer); ok {
			option = a.Option
		}
		place.options = append(place.options, option)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.polls[p.ID] = place
	return place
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
	found, err := c.again(ctx, api, a.ConversationID, id)
	if err != nil {
		return err
	}
	for _, m := range found {
		media, ok := m.Media.(*tg.MessageMediaPoll)
		if !ok {
			continue
		}
		options := c.keepPoll(m, media.Poll).options
		vote := &tg.MessagesSendVoteRequest{Peer: peer, MsgID: id, Options: [][]byte{}}
		for _, choice := range a.Choices {
			if choice >= len(options) {
				return errors.New("this poll has other answers now")
			}
			vote.Options = append(vote.Options, options[choice])
		}
		answer, err := api.MessagesSendVote(ctx, vote)
		if err != nil {
			return err
		}
		return c.counted(ctx, answer)
	}
	return errors.New("the poll is not on Telegram anymore")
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

// count tells the answers to a poll. Telegram names only the last voters.
func (c *Connector) count(ctx context.Context, sink connector.Sink, poll int64, r tg.PollResults) error {
	c.mu.Lock()
	place, ok := c.polls[poll]
	self := c.self
	c.mu.Unlock()
	if !ok || len(r.Results) == 0 {
		return nil
	}
	id, now := strconv.Itoa(place.message), time.Now()
	mine, counts := []int{}, make([]int, len(place.options))
	named, voters := map[int64][]int{}, []int64{}
	for _, x := range r.Results {
		i := slices.IndexFunc(place.options, func(o []byte) bool { return bytes.Equal(o, x.Option) })
		if i < 0 {
			continue
		}
		counts[i] = x.Voters
		if x.Chosen {
			mine = append(mine, i)
		}
		for _, p := range x.RecentVoters {
			user, ok := p.(*tg.PeerUser)
			if !ok || user.UserID == self {
				continue
			}
			if named[user.UserID] == nil {
				voters = append(voters, user.UserID)
			}
			named[user.UserID] = append(named[user.UserID], i)
		}
	}
	var news []connector.Event
	for _, v := range voters {
		news = append(news, connector.CardAnswered{
			ConversationID: place.conversation, ExternalID: id, From: c.user(&tg.PeerUser{UserID: v}), Choices: named[v], At: now,
		})
	}
	if !r.Min { // The same results for everybody do not have the choice of the owner.
		news = append(news, connector.CardAnswered{ConversationID: place.conversation, ExternalID: id, Choices: mine, At: now})
	}
	news = append(news, connector.CardCounted{ConversationID: place.conversation, ExternalID: id, Counts: counts, People: r.TotalVoters})
	for _, e := range news {
		if err := connector.Deliver(ctx, sink, e); err != nil {
			return err
		}
	}
	return nil
}
