package main

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

func TestReadCards(t *testing.T) {
	t.Parallel()
	s, _ := connected(t)
	for want, message := range map[string]string{
		"Bob B\n+33600000009\nbob@example.com\nEve":      `{"contacts":[{"name":{"given":"Bob","family":"B"},"phone":[{"value":"+33600000009"}],"email":[{"value":"bob@example.com"}]},{"name":{"nickname":"Eve"}}]}`,
		"When?\n1. Now\n2. Later\nAnswer with a number.": `{"pollCreate":{"question":"When?","allowMultiple":false,"options":["Now","Later"]}}`,
	} {
		if e := one[connector.MessageReceived](t, s.line(t, from(alice, message))); e.Card == nil || e.Card.Note() != want || e.Body != "" {
			t.Errorf("message = %+v, want %q", e, want)
		}
	}
	vote := one[connector.CardAnswered](t, s.line(t, from(alice, `{"timestamp":1200,"pollVote":{"authorUuid":"`+me+`","targetSentTimestamp":1100,"optionIndexes":[1],"voteCount":2}}`)))
	if vote.ExternalID != "1100/"+me || vote.From == nil || !slices.Equal(vote.Choices, []int{1}) {
		t.Errorf("vote = %+v", vote)
	}
}

func TestVoteCount(t *testing.T) {
	t.Parallel()
	s, f := connected(t)
	poll := core.MessageCard{Poll: &core.Poll{Question: "When?", Answers: []string{"Now", "Later"}}}
	answer := connector.Answer{ConversationID: alice, ExternalID: "1100/" + alice, Card: poll, Choices: []int{1}}
	// The owner voted three times on the phone.
	s.line(t, `{"sourceUuid":"`+me+`","syncMessage":{"sentMessage":{"destinationUuid":"`+alice+`","timestamp":1,"pollVote":{"authorUuid":"`+alice+`","targetSentTimestamp":1100,"voteCount":3}}}}`)
	for _, want := range []float64{4, 5} {
		if err := s.AnswerCard(t.Context(), answer); err != nil {
			t.Fatal(err)
		}
		if p := f.params("sendPollVote"); p["voteCount"] != want || p["pollAuthor"] != alice || p["pollTimestamp"] != 1100.0 || fmt.Sprint(p["option"]) != "[1]" {
			t.Errorf("vote = %v, want the number %v", p, want)
		}
	}
	answer.ExternalID = "x"
	if s.AnswerCard(t.Context(), answer) == nil {
		t.Error("a wrong ID has an answer")
	}
	boom := errors.New("boom")
	f.fail["sendPollVote"], f.fail["sendPollCreate"] = boom, boom
	answer.ExternalID = "1100/" + alice
	if err := s.AnswerCard(t.Context(), answer); !errors.Is(err, boom) {
		t.Error(err)
	}
	if _, err := s.Send(t.Context(), connector.Outgoing{ConversationID: alice, Card: &poll}); !errors.Is(err, boom) {
		t.Error(err)
	}
}
