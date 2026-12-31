package telegram

import (
	"errors"
	"slices"
	"testing"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// votes returns the results of a poll with the choices of the owner.
func (s *server) votes(mine [][]byte) tg.PollResults {
	r := tg.PollResults{}
	var all []tg.PollAnswerVoters
	for _, option := range []string{"a", "b"} {
		v := tg.PollAnswerVoters{Option: []byte(option), Chosen: slices.ContainsFunc(mine, func(o []byte) bool { return string(o) == option })}
		if v.Chosen {
			v.Voters++
		}
		if option == "a" && s.bobVoted {
			v.Voters += 2
			v.SetRecentVoters([]tg.PeerClass{&tg.PeerUser{UserID: bob}, &tg.PeerUser{UserID: me}, &tg.PeerChat{ChatID: 1}})
		}
		v.SetVoters(v.Voters)
		all = append(all, v)
	}
	r.SetResults(append(all, tg.PollAnswerVoters{Option: []byte("new")}))
	r.SetTotalVoters(3)
	return r
}

func TestReadCards(t *testing.T) {
	t.Parallel()
	c := known(nil)
	for want, media := range map[string]tg.MessageMediaClass{
		"Bob B\n+33600000009": &tg.MessageMediaContact{FirstName: "Bob", LastName: "B", PhoneNumber: "+33600000009"},
		"Bobby\n+1":           &tg.MessageMediaContact{FirstName: "Bob", PhoneNumber: "+33600000009", Vcard: "FN:Bobby\nTEL:+1"},
		"When?\n1. Now\nAnswer with one or more numbers.": &tg.MessageMediaPoll{Poll: tg.Poll{
			MultipleChoice: true, Question: tg.TextWithEntities{Text: "When?"}, Answers: []tg.PollAnswerClass{&tg.PollAnswer{Text: tg.TextWithEntities{Text: "Now"}}},
		}},
	} {
		e, ok := c.received(t.Context(), at(&tg.Message{Media: media}, 5, &tg.PeerUser{UserID: alice}, 0))
		if !ok || e.Card == nil || e.Card.Note() != want {
			t.Errorf("card = %+v, want %q", e.Card, want)
		}
	}
}

func TestVoteGivesCounts(t *testing.T) {
	t.Parallel()
	server := newServer()
	server.bobVoted = true
	c := newConnector(server.dial)
	next := listen(t, c)
	card := core.MessageCard{Poll: &core.Poll{Question: "When?", Answers: []string{"Now", "Later"}}}
	var id string
	for id == "" { // The connection is not there at the start.
		id, _ = c.Send(t.Context(), connector.Outgoing{Ref: "r", ConversationID: "user:2", Card: &card})
	}
	if err := c.AnswerCard(t.Context(), connector.Answer{ConversationID: "user:2", ExternalID: id, Card: card, Choices: []int{1}}); err != nil {
		t.Fatal(err)
	}
	news := func() connector.Event { // The start gives other events, in no fixed order.
		for {
			switch e := next().(type) {
			case connector.CardAnswered, connector.CardCounted:
				return e
			}
		}
	}
	other, mine, all := news().(connector.CardAnswered), news().(connector.CardAnswered), news().(connector.CardCounted)
	if other.From == nil || other.From.Name != "Bob" || !slices.Equal(other.Choices, []int{0}) || mine.From != nil || !slices.Equal(mine.Choices, []int{1}) {
		t.Errorf("answers = %+v, %+v", other, mine)
	}
	if !slices.Equal(all.Counts, []int{2, 1}) || all.People != 3 || all.ExternalID != id {
		t.Errorf("counts = %+v", all)
	}
}

func TestAnswerCardProblems(t *testing.T) {
	t.Parallel()
	refused := errors.New("refused")
	card := core.MessageCard{Poll: &core.Poll{Question: "When?", Answers: []string{"Now", "Later"}}}
	poll := &tg.Message{ID: 1, PeerID: &tg.PeerUser{UserID: alice}, Media: &tg.MessageMediaPoll{Poll: tg.Poll{Answers: []tg.PollAnswerClass{&tg.PollAnswer{Option: []byte("a")}}}}}
	for name, x := range map[string]struct {
		id     string
		choice int
		found  *tg.MessagesMessages
	}{
		"the ID": {"x", 0, nil}, "the network": {"1", 0, nil}, "no message": {"1", 0, &tg.MessagesMessages{}},
		"a text":        {"1", 0, &tg.MessagesMessages{Messages: []tg.MessageClass{&tg.Message{ID: 1, PeerID: poll.PeerID}}}},
		"other answers": {"1", 1, &tg.MessagesMessages{Messages: []tg.MessageClass{poll}}},
		"the vote":      {"1", 0, &tg.MessagesMessages{Messages: []tg.MessageClass{poll}}},
	} {
		c := known(func(in bin.Encoder) (bin.Encoder, error) {
			if _, ok := in.(*tg.MessagesGetMessagesRequest); ok && x.found != nil {
				return x.found, nil
			}
			return nil, refused
		})
		if c.AnswerCard(t.Context(), connector.Answer{ConversationID: "user:2", ExternalID: x.id, Card: card, Choices: []int{x.choice}}) == nil {
			t.Errorf("%s has no error", name)
		}
	}
	if newConnector(newServer().dial).AnswerCard(t.Context(), connector.Answer{}) == nil {
		t.Error("a connector without a connection answers")
	}
}
