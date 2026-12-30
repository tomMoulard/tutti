package core

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const (
	// MaxTopicName is the longest name of a topic, in bytes.
	MaxTopicName = 100
	// newTopicLines is the number of messages that a new topic needs. A topic
	// for each message helps nobody.
	newTopicLines = 2
)

// TopicLines is a topic with the numbers of its messages.
type TopicLines struct {
	Name  string
	Lines []int
}

// ReadTopics reads the answer of an LLM that sorted messages by topic: the
// names of the topics with the numbers of their messages. open has the numbers
// that need a topic, and known has the topics that exist. A message gets one
// topic at most.
func ReadTopics(answer string, open []int, known []string) ([]TopicLines, error) {
	from, to := strings.Index(answer, "{"), strings.LastIndex(answer, "}")
	if from < 0 || to < from {
		return nil, errors.New("the model did not answer with a list of topics")
	}
	var sorted map[string][]int
	if err := json.Unmarshal([]byte(answer[from:to+1]), &sorted); err != nil {
		return nil, errors.New("the list of topics of the model is not valid")
	}
	names := make([]string, 0, len(sorted))
	for name := range sorted {
		names = append(names, name)
	}
	slices.Sort(names)
	free := map[int]bool{}
	for _, n := range open {
		free[n] = true
	}
	var out []TopicLines
	for _, written := range names {
		name := strings.TrimSpace(written)
		if name == "" || len(name) > MaxTopicName {
			continue
		}
		exists := slices.IndexFunc(known, func(k string) bool { return strings.EqualFold(k, name) })
		if exists >= 0 {
			name = known[exists]
		}
		var lines []int
		for _, n := range sorted[written] {
			if free[n] && !slices.Contains(lines, n) {
				lines = append(lines, n)
			}
		}
		if len(lines) == 0 || (exists < 0 && len(lines) < newTopicLines) {
			continue
		}
		for _, n := range lines {
			delete(free, n)
		}
		out = append(out, TopicLines{name, lines})
	}
	return out, nil
}
