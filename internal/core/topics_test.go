package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestReadTopics(t *testing.T) {
	t.Parallel()
	known := []string{"Flat visit"}
	open := []int{1, 2, 3, 4}
	for name, tt := range map[string]struct {
		answer string
		want   []TopicLines
	}{
		"a new topic and a known topic": {`{"flat VISIT": [1], "Lille": [2, 3]}`, []TopicLines{{"Lille", []int{2, 3}}, {"Flat visit", []int{1}}}},
		"text around the answer":        {"Here it is:\n```json\n{\"Lille\": [2, 3]}\n```", []TopicLines{{"Lille", []int{2, 3}}}},
		"a new topic for one message":   {`{"Lille": [2]}`, nil},
		"numbers that nobody asked for": {`{"Lille": [0, 2, 2, 9]}`, nil},
		"one topic for each message":    {`{"A": [1, 2], "B": [2, 3, 4]}`, []TopicLines{{"A", []int{1, 2}}, {"B", []int{3, 4}}}},
		"names that are not good":       {`{" ": [1, 2], "` + strings.Repeat("x", 101) + `": [3, 4]}`, nil},
		"nothing to sort":               {`{}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := ReadTopics(tt.answer, open, known)
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, %v, want %v", got, err, tt.want)
			}
		})
	}
	for _, answer := range []string{"I cannot do this.", "} {", `{"A": "all"}`} {
		if _, err := ReadTopics(answer, open, known); err == nil {
			t.Errorf("%s: no error", answer)
		}
	}
}
