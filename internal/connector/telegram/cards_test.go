package telegram

import (
	"context"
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

func trainPoll(several bool) *tg.MessageMediaPoll {
	return &tg.MessageMediaPoll{Poll: tg.Poll{ID: 9, MultipleChoice: several, Question: tg.TextWithEntities{Text: "Which train?"}, Answers: []tg.PollAnswerClass{
		&tg.PollAnswer{Text: tg.TextWithEntities{Text: "08:46"}, Option: []byte("a")},
		&tg.PollAnswer{Text: tg.TextWithEntities{Text: "10:12"}, Option: []byte("b")},
	}}}
}

// voted returns the results of the answer "a", then "b". It names these people only.
func voted(a, b int, named ...[]int64) tg.PollResults {
	r := tg.PollResults{}
	var all []tg.PollAnswerVoters
	for i, voters := range []int{a, b} {
		v := tg.PollAnswerVoters{Option: []byte{'a' + byte(i)}}
		v.SetVoters(voters)
		if i < len(named) {
			var people []tg.PeerClass
			for _, id := range named[i] {
				people = append(people, &tg.PeerUser{UserID: id})
			}
			v.SetRecentVoters(people)
		}
		all = append(all, v)
	}
	r.SetResults(all)
	r.SetTotalVoters(a + b)
	return r
}

// After a new start, the connector knows only the ID of an older poll.
func TestVoteInAnOldPoll(t *testing.T) {
	t.Parallel()
	media := trainPoll(false)
	media.Results = voted(1, 0, []int64{bob})
	c := known(func(in bin.Encoder) (bin.Encoder, error) {
		if _, ok := in.(*tg.MessagesGetMessagesRequest); !ok {
			return nil, errors.New("refused")
		}
		return &tg.MessagesMessages{Messages: []tg.MessageClass{&tg.Message{ID: 5, PeerID: &tg.PeerUser{UserID: alice}, Media: media}}}, nil
	})
	var got []connector.Event
	sink := func(_ context.Context, e connector.Event) error { got = append(got, e); return nil }
	d := tg.NewUpdateDispatcher()
	c.listen(d, sink)
	update := &tg.UpdateMessagePoll{PollID: 9, Results: voted(1, 0)}
	push := func() {
		t.Helper()
		if err := d.Handle(t.Context(), &tg.Updates{Updates: []tg.UpdateClass{update}}); err != nil {
			t.Fatal(err)
		}
	}
	push()
	if len(got) != 0 {
		t.Errorf("an update without a message gives %+v", got)
	}
	update.SetPeer(&tg.PeerUser{UserID: alice})
	update.SetMsgID(5)
	push()
	if len(got) != 3 {
		t.Fatalf("events = %+v", got)
	}
	if e := got[2].(connector.CardCounted); e.ConversationID != "user:2" || e.ExternalID != "5" || !slices.Equal(e.Counts, []int{1, 0}) {
		t.Errorf("counts = %+v", e)
	}
}

// Telegram names only the last voters of each answer.
func TestShortListOfVoters(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		several     bool
		first, then tg.PollResults
		want        []int
	}{
		"a person took the answer back":        {false, voted(1, 0, []int64{alice}), voted(0, 0), []int{}},
		"the list became too short":            {false, voted(1, 0, []int64{alice}), voted(4, 0, []int64{bob}), []int{0}},
		"a different answer":                   {false, voted(2, 0, []int64{alice}), voted(2, 1, []int64{bob}, []int64{alice}), []int{1}},
		"one of two answers is in a long list": {true, voted(1, 1, []int64{alice}, []int64{alice}), voted(4, 1, []int64{bob}, []int64{alice}), []int{0, 1}},
	} {
		c := known(nil)
		c.keepPoll(&tg.Message{ID: 5, PeerID: &tg.PeerUser{UserID: alice}}, trainPoll(x.several).Poll)
		var last []int
		sink := func(_ context.Context, e connector.Event) error {
			if e, ok := e.(connector.CardAnswered); ok && e.From != nil && e.From.Address == "2" {
				last = slices.Sorted(slices.Values(e.Choices))
			}
			return nil
		}
		for _, r := range []tg.PollResults{x.first, x.then} {
			if err := c.count(t.Context(), sink, 9, r); err != nil {
				t.Fatal(err)
			}
		}
		if !slices.Equal(last, x.want) {
			t.Errorf("%s: the answer is %v, want %v", name, last, x.want)
		}
	}
}
