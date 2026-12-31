package core

import "strings"

// AgentMove is what an agent wants to do next.
type AgentMove string

// The moves have the words that the LLM writes.
const (
	AgentCode AgentMove = "CODE"
	AgentPage AgentMove = "PAGE"
	AgentDone AgentMove = "DONE"
)

// ReadAgentMove reads the answer of an agent. An answer without the word of a
// move is the result.
func ReadAgentMove(answer string) (move AgentMove, text string) {
	word, rest, _ := strings.Cut(answer, ":")
	switch move = AgentMove(strings.TrimSpace(word)); move {
	case AgentCode:
		return move, withoutFence(rest)
	case AgentPage, AgentDone:
		return move, strings.TrimSpace(rest)
	}
	return AgentDone, strings.TrimSpace(answer)
}

// withoutFence takes code out of its Markdown block.
func withoutFence(code string) string {
	code = strings.TrimSpace(code)
	inside, ok := strings.CutPrefix(code, "```")
	if !ok {
		return code
	}
	_, inside, _ = strings.Cut(inside, "\n") // The first line has the name of the language.
	return strings.TrimSpace(strings.TrimSuffix(inside, "```"))
}
