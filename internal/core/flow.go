package core

import (
	"fmt"
	"time"
	"unicode"
	"unicode/utf8"
)

// FlowKind is what a step does with the order of the steps.
type FlowKind int

// A plain step does its work, then the next one comes.
const (
	FlowPlain FlowKind = iota
	FlowCondition
	FlowRepeat
)

// FlowStep is one step of a workflow, with the steps inside it.
type FlowStep struct {
	Kind FlowKind
	// Yes and No are the branches of a condition. Yes also holds the steps of a repeat.
	Yes, No []FlowStep
	// Other tells that "no" writes a different text and does no other step.
	Other bool
	// GoOn tells that the run continues after a "no" without steps, or after the
	// last time of a repeat.
	GoOn  bool
	Times int
}

// OpKind is one instruction of a flow.
type OpKind int

// The instructions. OpAsk and OpAgain need an answer, see Flow.Next.
const (
	OpDo    OpKind = iota
	OpAsk          // "No" goes to To.
	OpAgain        // "Yes" leaves the repeat and goes to To.
	OpJump         // Goes to To.
	OpOther        // Writes the other text, and does no other step.
	OpStop         // Ends the run without a text.
)

// Op is one instruction. Step is the place of its step, when all the steps are
// in one list: each step comes before the steps inside it, and "yes" before "no".
type Op struct {
	Kind     OpKind
	Step, To int
	Times    int
	GoOn     bool
}

// Compile writes the steps as one list, so that a number is sufficient to
// remember where a run waits.
func Compile(steps []FlowStep) []Op {
	var ops []Op
	at := 0
	var add func([]FlowStep)
	add = func(list []FlowStep) {
		for _, s := range list {
			step, start := at, len(ops)
			at++
			switch s.Kind {
			case FlowCondition:
				ops = append(ops, Op{Kind: OpAsk, Step: step})
				add(s.Yes)
				jump := len(ops)
				ops = append(ops, Op{Kind: OpJump, Step: step})
				ops[start].To = len(ops)
				switch {
				case len(s.No) > 0:
					add(s.No)
				case s.Other:
					ops = append(ops, Op{Kind: OpOther, Step: step})
				case !s.GoOn:
					ops = append(ops, Op{Kind: OpStop, Step: step})
				}
				ops[jump].To = len(ops)
			case FlowRepeat:
				ops = append(ops, Op{Kind: OpAgain, Step: step, Times: s.Times, GoOn: s.GoOn})
				add(s.Yes)
				ops = append(ops, Op{Kind: OpJump, Step: step, To: start})
				ops[start].To = len(ops)
			default:
				ops = append(ops, Op{Kind: OpDo, Step: step})
			}
		}
	}
	add(steps)
	return ops
}

// Flow is the place of a run in its instructions.
type Flow struct {
	At int `json:"at"`
	// Times counts the passes of each repeat, by the place of its instruction.
	Times map[int]int `json:"times,omitempty"`
}

// Next goes to the next instruction. yes is the answer to OpAsk and OpAgain. It
// returns false when a repeat did its last pass and must not continue.
func (f *Flow) Next(op Op, yes bool) bool {
	switch op.Kind {
	case OpJump:
		f.At = op.To
		return true
	case OpAsk:
		if !yes {
			f.At = op.To
			return true
		}
	case OpAgain:
		if !yes && f.Times[f.At] < op.Times {
			if f.Times == nil {
				f.Times = map[int]int{}
			}
			f.Times[f.At]++
			break
		}
		delete(f.Times, f.At) // A repeat around this one starts it again.
		if !yes && !op.GoOn {
			return false
		}
		f.At = op.To
		return true
	}
	f.At++
	return true
}

// InWords writes a time to wait in its largest unit.
func InWords(d time.Duration) string {
	n, unit := int(d/time.Minute), "minute"
	switch {
	case d%(24*time.Hour) == 0:
		n, unit = int(d/(24*time.Hour)), "day"
	case d%time.Hour == 0:
		n, unit = int(d/time.Hour), "hour"
	}
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// Seconds writes how long a step worked.
func Seconds(d time.Duration) string {
	if n := int(d.Round(time.Second) / time.Second); n > 1 {
		return fmt.Sprintf("%d seconds", n)
	}
	return "1 second"
}

// InSentence writes the start of a text as the end of a longer sentence. A word
// such as SMS keeps its letters.
func InSentence(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if next, _ := utf8.DecodeRuneInString(text[size:]); unicode.IsUpper(next) {
		return text
	}
	return string(unicode.ToLower(first)) + text[size:]
}
