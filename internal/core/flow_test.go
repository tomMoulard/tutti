package core

import (
	"fmt"
	"testing"
	"time"
)

func TestFlow(t *testing.T) {
	t.Parallel()
	plain := FlowStep{}
	ask := FlowStep{Kind: FlowRepeat, Times: 2, Yes: []FlowStep{plain, plain}}
	goOn := ask
	goOn.GoOn = true
	for name, x := range map[string]struct {
		steps   []FlowStep
		answers string // One letter for each question.
		want    string
	}{
		"in a row":             {[]FlowStep{plain, plain}, "", "0 1 end"},
		"yes":                  {[]FlowStep{{Kind: FlowCondition, Yes: []FlowStep{plain}, No: []FlowStep{plain}}, plain}, "y", "?0 1 3 end"},
		"no":                   {[]FlowStep{{Kind: FlowCondition, Yes: []FlowStep{plain}, No: []FlowStep{plain}}, plain}, "n", "?0 2 3 end"},
		"no stops":             {[]FlowStep{{Kind: FlowCondition}, plain}, "n", "?0 stop"},
		"no goes on":           {[]FlowStep{{Kind: FlowCondition, GoOn: true}, plain}, "n", "?0 1 end"},
		"no writes other text": {[]FlowStep{{Kind: FlowCondition, Other: true}, plain}, "n", "?0 other"},
		"yes without steps":    {[]FlowStep{{Kind: FlowCondition}, plain}, "y", "?0 1 end"},
		"no repeat":            {[]FlowStep{ask, plain}, "y", "?0 3 end"},
		"one time":             {[]FlowStep{ask, plain}, "ny", "?0 1 2 ?0 3 end"},
		"gives up":             {[]FlowStep{ask, plain}, "nnn", "?0 1 2 ?0 1 2 ?0 gives up"},
		"goes on":              {[]FlowStep{goOn, plain}, "nnn", "?0 1 2 ?0 1 2 ?0 3 end"},
		"a repeat in a repeat": {[]FlowStep{{Kind: FlowRepeat, Times: 2, Yes: []FlowStep{{Kind: FlowRepeat, Times: 1, GoOn: true, Yes: []FlowStep{plain}}}}}, "nnnnnnn", "?0 ?1 2 ?1 ?0 ?1 2 ?1 ?0 gives up"},
	} {
		ops, f, got := Compile(x.steps), Flow{}, ""
		answers := x.answers
	run:
		for {
			if f.At == len(ops) {
				got += "end"
				break
			}
			op, yes := ops[f.At], false
			switch op.Kind {
			case OpOther:
				got += "other"
				break run
			case OpStop:
				got += "stop"
				break run
			case OpAsk, OpAgain:
				yes = answers[0] == 'y'
				answers = answers[1:]
				got += fmt.Sprintf("?%d ", op.Step)
			case OpDo:
				got += fmt.Sprintf("%d ", op.Step)
			}
			if !f.Next(op, yes) {
				got += "gives up"
				break
			}
		}
		if got != x.want {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}
}

func TestSetTime(t *testing.T) {
	t.Parallel()
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	week := []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}
	for name, x := range map[string]struct {
		at        SetTime
		now, want string
	}{
		"later today":          {SetTime{Minute: 8 * 60}, "2026-12-30 07:59", "2026-12-30 08:00"},
		"the same minute":      {SetTime{Minute: 8 * 60}, "2026-12-30 08:00", "2026-12-31 08:00"},
		"after the weekend":    {SetTime{Minute: 8 * 60, Weekdays: week}, "2027-01-01 09:00", "2027-01-04 08:00"},
		"one day of the week":  {SetTime{Minute: 9 * 60, Weekdays: []time.Weekday{time.Friday}}, "2027-01-01 09:00", "2027-01-08 09:00"},
		"a birthday":           {SetTime{Minute: 600, Month: time.March, Day: 3}, "2026-12-30 08:00", "2027-03-03 10:00"},
		"the next year":        {SetTime{Minute: 600, Month: time.March, Day: 3}, "2027-03-03 10:00", "2028-03-03 10:00"},
		"the 29th of February": {SetTime{Minute: 600, Month: time.February, Day: 29}, "2026-12-30 08:00", "2027-02-28 10:00"},
		"a leap year":          {SetTime{Minute: 600, Month: time.February, Day: 29}, "2027-03-01 08:00", "2028-02-29 10:00"},
		"the summer time":      {SetTime{Minute: 8 * 60}, "2027-03-27 09:00", "2027-03-28 08:00"},
	} {
		now, _ := time.ParseInLocation("2006-01-02 15:04", x.now, paris)
		if got := x.at.Next(now, paris).Format("2006-01-02 15:04"); got != x.want || !x.at.Valid() {
			t.Errorf("%s: %s, want %s", name, got, x.want)
		}
	}
	for _, bad := range []SetTime{{Minute: -1}, {Minute: 1440}, {Weekdays: []time.Weekday{7}}, {Month: 13, Day: 1}, {Month: time.April, Day: 31}, {Day: 3}, {Month: time.May}} {
		if bad.Valid() {
			t.Errorf("%v is valid", bad)
		}
	}
}

func TestInWords(t *testing.T) {
	t.Parallel()
	for d, want := range map[time.Duration]string{24 * time.Hour: "1 day", 48 * time.Hour: "2 days", 3 * time.Hour: "3 hours", 90 * time.Minute: "90 minutes"} {
		if got := InWords(d); got != want {
			t.Errorf("%v = %q", d, got)
		}
	}
}

func TestSeconds(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "1 second", time.Second: "1 second", 2400 * time.Millisecond: "2 seconds"} {
		if got := Seconds(d); got != want {
			t.Errorf("%v = %q, want %q", d, got, want)
		}
	}
}

func TestTurnsOn(t *testing.T) {
	for text, want := range map[string]bool{
		"Turn it on.": true, "Good. Turn it on, please": true, "turn it on please": true, "Active-le !": true,
		"Yes, turn it on": true, "OK turn it on": true, "Oui, active-le": true,
		"Do not, for now, turn it on.": false, "When I am back, turn it on.": false, "Not yet... turn it on": false,
		"Turn it on. No, wait": false, "Is it good? Turn it on": false,
		"Do not turn it on": false, "Turn it on?": false, "Turn it on tomorrow": false, "": false,
	} {
		if got := TurnsOn(text); got != want {
			t.Errorf("%q = %v", text, got)
		}
	}
}
