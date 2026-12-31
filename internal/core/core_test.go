package core

import (
	"reflect"
	"strings"
	"testing"
)

func groups(n string) bool { return n != "sms" && n != "email" }

func candidate(name string, networks ...string) Candidate {
	c := Candidate{PersonID: name, Name: name}
	for _, n := range networks {
		c.Addresses = append(c.Addresses, Address{IdentityID: name + n, Network: n, Address: name})
	}
	return c
}

func TestPlanTeam(t *testing.T) {
	picked := candidate("Bob", "whatsapp", "slack")
	picked.Network = "slack"
	tests := []struct {
		name string
		in   []Candidate
		mode Mode
		legs string
		err  string
	}{
		{"shared network", []Candidate{candidate("Alice", "sms", "whatsapp"), candidate("Bob", "whatsapp")}, Native, "whatsapp:2", ""},
		{"no shared network", []Candidate{candidate("Alice", "whatsapp"), candidate("Bob", "sms"), candidate("Carol", "slack")}, Relay, "whatsapp:1 sms:1 slack:1", ""},
		{"same network shares one leg", []Candidate{candidate("Alice", "whatsapp"), candidate("Dan", "whatsapp"), candidate("Bob", "sms")}, Relay, "whatsapp:2 sms:1", ""},
		{"shared network without groups", []Candidate{candidate("Alice", "sms"), candidate("Bob", "sms")}, Relay, "sms:1 sms:1", ""},
		{"user choice wins", []Candidate{candidate("Alice", "whatsapp"), picked}, Relay, "whatsapp:1 slack:1", ""},
		{"one person", []Candidate{candidate("Alice", "sms")}, "", "", "two people"},
		{"duplicate", []Candidate{candidate("Alice", "sms"), candidate("Alice", "sms")}, "", "", "two times"},
		{"no address", []Candidate{candidate("Alice", "sms"), candidate("Bob")}, "", "", "no address"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := PlanTeam(tt.in, groups)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("error = %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var legs []string
			for _, l := range p.Legs {
				legs = append(legs, l.Network+":"+string(rune('0'+len(l.Members))))
			}
			if got := strings.Join(legs, " "); p.Mode != tt.mode || got != tt.legs {
				t.Errorf("got %s %q, want %s %q", p.Mode, got, tt.mode, tt.legs)
			}
		})
	}
}

func TestWarningsNameTheCompanyNetwork(t *testing.T) {
	p, _ := PlanTeam([]Candidate{candidate("Bob", "sms"), candidate("Carol", "slack")}, groups)
	if w := strings.Join(p.Warnings(), "\n"); !strings.Contains(w, "Slack leave the company") {
		t.Errorf("warnings = %q", w)
	}
}

func TestNewsOfARelay(t *testing.T) {
	member := func(name, network, address string) Member {
		return Member{Name: "Private", Address: Address{Network: network, Address: address, Name: name}}
	}
	p := Plan{Members: []Member{member("Bob", "sms", "+33600000001"), member("+33 6 00 00 00 02", "whatsapp", "+33600000002"), member("U0EVA", "slack", "U0EVA")}}
	const with = `"Trip" with Bob (SMS), a person (WhatsApp), a person (Slack). Messages of this team are copied to all these networks.`
	for got, want := range map[string]string{
		p.Joined("Tom", "Trip", "trip", false): "[#trip] Tom added a person (Slack) to the team " + with,
		p.Joined("Tom", "Trip", "trip", true):  "Tom added a person (Slack) to the team " + with,
		p.Notice("Tom", "Trip", "trip", Leg{}): "Tom added you to the team " + with + " To write to the team, start your message with #trip. Your other messages stay private.",
		Stopped("Tom", "Trip", "trip", false):  `[#trip] Tom stopped the team "Trip". Your messages are not copied to the other networks now.`,
	} {
		if got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}

func TestParseTag(t *testing.T) {
	for in, want := range map[string][2]string{
		"#trip hello":     {"trip", "hello"},
		" #Trip:  hello ": {"trip", "hello"},
		"hello #trip":     {"", "hello #trip"},
		"#trip":           {"", "#trip"},
		"hello":           {"", "hello"},
	} {
		tag, rest := ParseTag(in)
		if tag != want[0] || rest != want[1] {
			t.Errorf("ParseTag(%q) = %q, %q", in, tag, rest)
		}
	}
}

func TestNewTag(t *testing.T) {
	if got := NewTag("Été à Lyon!", nil); got != "tlyon" {
		t.Errorf("got %q", got)
	}
	if got := NewTag("Trip", []string{"trip", "trip2"}); got != "trip3" {
		t.Errorf("got %q", got)
	}
	if got := NewTag("旅行", nil); got != "team" {
		t.Errorf("got %q", got)
	}
}

func TestSamePeople(t *testing.T) {
	got := SamePeople(map[string][]string{
		"1": {"alice", "bob"}, "2": {"bob", "alice", "alice"}, "3": {"alice"}, "4": {}, "5": {},
	})
	want := [][]string{{"1", "2"}, {"3"}, {"4"}, {"5"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"+33 6 00-00.00 01": "+33600000001", "0033600000001": "+33600000001", "0600000001": "", "+12": "",
		"+123456789012345": "+123456789012345", "+33 6 12 34 56 78 / +33 6 12 34 56 79": "",
	} {
		if got := NormalizePhone(in); got != want {
			t.Errorf("NormalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSpacedPhone(t *testing.T) {
	for in, want := range map[string]string{
		"+33655504118": "+33 6 55 50 41 18", "+12025550143": "+1 202-555-0143", "not a number": "not a number",
	} {
		if got := SpacedPhone(in); got != want {
			t.Errorf("SpacedPhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizePhoneIn(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"06 12 34 56 78", "FR"}: "+33612345678", {"+33 (0)6 12 34 56 78", "US"}: "+33612345678",
		{"(212) 555-2368", "US"}: "+12125552368", {"06 12 34 56 78", ""}: "", {"3611", "FR"}: "", {"Bob", "FR"}: "",
		{"06 00 00 00 03", "FR"}: "+33600000003",
	} {
		if got := NormalizePhoneIn(in[0], in[1]); got != want {
			t.Errorf("NormalizePhoneIn(%q, %q) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestFullPhone(t *testing.T) {
	for _, c := range []struct {
		in, want string
		regions  []string
	}{
		{"06 12 34 56 78", "+33612345678", []string{"FR"}},
		{"(212) 555-2368", "+12125552368", []string{"FR", "US"}},
		{"06 12 34 56 78", "", nil},
		{"+33 (0)6 12 34 56 78", "+33612345678", nil},
		{"0033600000001", "+33600000001", nil},
		{"+999 1234567", "+9991234567", []string{"FR"}}, // The network knows better.
		{"Bob", "", []string{"FR"}},
	} {
		if got := FullPhone(c.in, c.regions...); got != c.want {
			t.Errorf("FullPhone(%q, %q) = %q, want %q", c.in, c.regions, got, c.want)
		}
	}
	for in, want := range map[string]string{"+33612345678": "FR", "me@example.com": "", "": ""} {
		if got := RegionOf(in); got != want {
			t.Errorf("RegionOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsNumber(t *testing.T) {
	for in, want := range map[string]bool{
		"+33600000001": true, "+33∙∙∙∙∙∙∙40": true, "+": false, "+Ultra": false, "+1 Zoé": false, "Bob": false, "": false,
	} {
		if got := IsNumber(in); got != want {
			t.Errorf("IsNumber(%q) = %v", in, got)
		}
	}
}

func TestDefaultNetwork(t *testing.T) {
	all := []string{"sms", "whatsapp", "slack"}
	tests := []struct {
		name          string
		filter, topic []string
		last, want    string
	}{
		{"last received", nil, nil, "whatsapp", "whatsapp"},
		{"nothing received", nil, nil, "", "sms"},
		{"filter wins over last", []string{"whatsapp"}, nil, "sms", "whatsapp"},
		{"topic rule wins over last", nil, []string{"slack"}, "sms", "slack"},
		{"filter wins over topic", []string{"sms"}, []string{"slack"}, "slack", "sms"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DefaultNetwork(all, tt.filter, tt.topic, tt.last); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOrderNetworks(t *testing.T) {
	t.Parallel()
	ids := []string{"whatsapp", "sms", "email"}
	for _, c := range []struct{ order, want string }{
		{"", "whatsapp sms email"},
		{"email", "email whatsapp sms"},
		{"slack email sms", "email sms whatsapp"},
	} {
		if got := strings.Join(OrderNetworks(ids, strings.Fields(c.order)), " "); got != c.want {
			t.Errorf("order %q = %q, want %q", c.order, got, c.want)
		}
	}
	if all := NetworkIDs(); len(all) != len(Networks) || all[0] != "whatsapp" {
		t.Errorf("all = %v", all)
	}
	if all := strings.Join(NetworkIDs(), " "); !strings.Contains(all, " linkedin imessage ") {
		t.Errorf("Apple Messages is not after LinkedIn: %s", all)
	}
}

func TestSign(t *testing.T) {
	t.Parallel()
	if got := Sign("Hi", " Tom\n"); got != "Hi\n\nTom" || Sign("Hi", " ") != "Hi" {
		t.Errorf("signed = %q", got)
	}
}

func TestLongestKeep(t *testing.T) {
	for _, tt := range []struct {
		days []int32
		want int32
	}{{nil, 0}, {[]int32{90}, 90}, {[]int32{90, 365, 30}, 365}, {[]int32{90, 0}, 0}} {
		if got := LongestKeep(tt.days...); got != tt.want {
			t.Errorf("LongestKeep(%v) = %d, want %d", tt.days, got, tt.want)
		}
	}
}

func TestReadQuote(t *testing.T) {
	t.Parallel()
	for body, want := range map[string][3]string{
		QuoteBody("Are you free?", "Yes"):          {"Are you free?", "Yes", ""},
		QuoteBody("Are you free?\nOr not?", "Yes"): {"Are you free?...", "Yes", "Are you free?"},
		"> one\n> two\n>\n> three\n\nAll of them":  {"one\ntwo\n\nthree", "All of them", ""},
		"> only a quote":                           {"", "> only a quote", ""},
		">:( no":                                   {"", ">:( no", ""},
		"3 > 2\nyes":                               {"", "3 > 2\nyes", ""},
		"> ...\nyes":                               {"...", "yes", ""},
		"":                                         {"", "", ""},
	} {
		question, answer := ReadQuote(body)
		if got := [3]string{question, answer, QuoteStart(question)}; got != want {
			t.Errorf("ReadQuote(%q) = %q, want %q", body, got, want)
		}
	}
}

func TestPlainReason(t *testing.T) {
	t.Parallel()
	for problem, want := range map[string]string{
		"552 5.2.2 The recipient's mailbox is full": "the mailbox is full",
		"452 4.2.2 Over quota":                      "the mailbox is full",
		"552-5.2.2 The inbox is out of space":       "the mailbox is full",
		"550 5.4.5 Daily sending quota exceeded":    "550 5.4.5 Daily sending quota exceeded",
		"no signal":                                 "your phone has no signal",
		"550 5.1.1 User unknown":                    "this address does not exist",
		"SMS is not connected":                      "SMS is not connected",
	} {
		if got := PlainReason(problem); got != want {
			t.Errorf("PlainReason(%q) = %q, want %q", problem, got, want)
		}
	}
}
