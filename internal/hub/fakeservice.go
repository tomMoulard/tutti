package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/gen/tutti/v1/tuttiv1connect"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/connector/fake"
	"github.com/tomMoulard/tutti/internal/core"
)

// FakeService controls the simulated networks.
type FakeService struct {
	hub      *Hub
	mu       sync.Mutex
	networks map[string]*fake.Network
	log      *fake.Log
}

var _ tuttiv1connect.FakeServiceHandler = (*FakeService)(nil)

// newFakeService creates the service for the networks of a hub.
func newFakeService(h *Hub, networks []*fake.Network, log *fake.Log) *FakeService {
	s := &FakeService{hub: h, networks: map[string]*fake.Network{}, log: log}
	for _, n := range networks {
		s.networks[n.Network()] = n
	}
	return s
}

func (s *FakeService) network(id string) (*fake.Network, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.networks[id]
	if !ok {
		return nil, invalid("unknown network %q", id)
	}
	return n, nil
}

// AddAccount implements the API.
func (s *FakeService) AddAccount(ctx context.Context, r *tuttiv1.AddAccountRequest) (*tuttiv1.AddAccountResponse, error) {
	first, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	if r.Address == "" {
		return nil, invalid("the address is missing")
	}
	n := first.Second(r.Address)
	s.mu.Lock()
	s.networks[r.Network+":"+r.Address] = n
	s.mu.Unlock()
	err = s.hub.attach(ctx, n, r.Address, "", nil)
	s.hub.bus.account()
	return &tuttiv1.AddAccountResponse{}, err
}

// Receive implements the API.
func (s *FakeService) Receive(_ context.Context, r *tuttiv1.ReceiveRequest) (*tuttiv1.ReceiveResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	if r.FromAddress == "" {
		return nil, invalid("from_address is missing")
	}
	m := connector.MessageReceived{Body: r.Body, ReplyTo: r.ReplyTo, At: time.Now(), Mentioned: r.Mentioned, Timer: time.Duration(r.TimerSeconds) * time.Second, Mentions: fakeMentions(r.Mentions)}
	if r.QuoteBody != "" {
		m.Quote = &connector.Quote{Body: r.QuoteBody, Author: r.QuoteAuthor}
	}
	for _, f := range r.Files {
		m.Files = append(m.Files, connector.File{Name: f.Name, MediaType: f.MediaType, Data: f.Data, Once: f.Once, GIF: f.Gif})
	}
	if r.Place != nil {
		p := readPlace(r.Place)
		m.Place = &p
	}
	if r.Card != nil {
		m.Card = readCard(r.Card, time.UTC)
	}
	if r.LiveMinutes > 0 {
		m.LiveUntil = m.At.Add(time.Duration(r.LiveMinutes) * time.Minute)
	}
	from := connector.Contact{Address: r.FromAddress, Name: r.FromName, Phone: r.FromPhone, Email: r.FromEmail}
	m.Subject = r.Subject // Of an email, or the topic of a stream.
	network, _, _ := strings.Cut(r.Network, ":")
	if core.IsMail(network) && r.Subject != "" && r.ReplyTo == "" {
		m.Body = r.Subject + "\n\n" + r.Body
	}
	var e connector.MessageReceived
	switch {
	case len(r.To)+len(r.Copy) > 0:
		m.InChat = true
		if !r.HiddenCopy {
			m.Receivers = []connector.Receiver{{}}
		}
		e, err = n.ReceiveMail(from, fakeContacts(r.To), fakeContacts(r.Copy), m)
	case r.DaysAgo > 0:
		m.At = m.At.AddDate(0, 0, -int(r.DaysAgo))
		e, err = n.ReceiveOld(from, r.GroupId, m)
	default:
		e, err = n.ReceiveMessage(from, r.GroupId, m)
	}
	if err != nil {
		return nil, invalid("%w", err)
	}
	return &tuttiv1.ReceiveResponse{ConversationId: e.Conversation.ID, ExternalId: e.ExternalID}, nil
}

func fakeContacts(list []*tuttiv1.FakeContact) []connector.Contact {
	var out []connector.Contact
	for _, c := range list {
		out = append(out, connector.Contact{Address: c.Address, Name: c.Name})
	}
	return out
}

func fakeMentions(in []*tuttiv1.FakeMention) []connector.Mention {
	var out []connector.Mention
	for _, m := range in {
		out = append(out, connector.Mention{
			Part: core.Part{Start: int(m.Start), Length: int(m.Length)}, Address: m.Address, Owner: m.Owner, Everyone: m.Everyone, Group: m.GroupId,
		})
	}
	return out
}

// CreateGroup implements the API.
func (s *FakeService) CreateGroup(_ context.Context, r *tuttiv1.CreateGroupRequest) (*tuttiv1.CreateGroupResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	id, err := n.AddGroup(r.Title, fakeContacts(r.Members))
	if err != nil {
		return nil, invalid("%w", err)
	}
	return &tuttiv1.CreateGroupResponse{GroupId: id}, nil
}

// EditReceived implements the API.
func (s *FakeService) EditReceived(_ context.Context, r *tuttiv1.EditReceivedRequest) (*tuttiv1.EditReceivedResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	n.Emit(connector.MessageEdited{ConversationID: r.ConversationId, ExternalID: r.ExternalId, Body: r.Body, Mentions: fakeMentions(r.Mentions), At: time.Now()})
	return &tuttiv1.EditReceivedResponse{}, nil
}

// AnswerReceived implements the API.
func (s *FakeService) AnswerReceived(_ context.Context, r *tuttiv1.AnswerReceivedRequest) (*tuttiv1.AnswerReceivedResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	if r.FromAddress == "" {
		counted := connector.CardCounted{ConversationID: r.ConversationId, ExternalID: r.ExternalId, Counts: ints(r.Counts)}
		for _, n := range counted.Counts {
			counted.People += n // Each person selected one answer.
		}
		n.Emit(counted)
		return &tuttiv1.AnswerReceivedResponse{}, nil
	}
	from := connector.Contact{Address: r.FromAddress, Name: r.FromName}
	n.Emit(connector.CardAnswered{ConversationID: r.ConversationId, ExternalID: r.ExternalId, From: &from, Choices: ints(r.Choices), At: time.Now()})
	return &tuttiv1.AnswerReceivedResponse{}, nil
}

// MoveReceived implements the API.
func (s *FakeService) MoveReceived(_ context.Context, r *tuttiv1.MoveReceivedRequest) (*tuttiv1.MoveReceivedResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	n.Emit(connector.PositionChanged{ConversationID: r.ConversationId, ExternalID: r.ExternalId, Place: readPlace(r.Place), Ended: r.Ended, At: time.Now()})
	return &tuttiv1.MoveReceivedResponse{}, nil
}

// DeleteReceived implements the API.
func (s *FakeService) DeleteReceived(_ context.Context, r *tuttiv1.DeleteReceivedRequest) (*tuttiv1.DeleteReceivedResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	n.Emit(connector.MessageDeleted{ConversationID: r.ConversationId, ExternalID: r.ExternalId, At: time.Now()})
	return &tuttiv1.DeleteReceivedResponse{}, nil
}

// ReactReceived implements the API.
func (s *FakeService) ReactReceived(_ context.Context, r *tuttiv1.ReactReceivedRequest) (*tuttiv1.ReactReceivedResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	if r.Count > 0 {
		n.Emit(connector.ReactionsCounted{ConversationID: r.ConversationId, ExternalID: r.ExternalId, Counts: map[string]int{r.Emoji: int(r.Count)}})
		return &tuttiv1.ReactReceivedResponse{}, nil
	}
	n.Emit(connector.ReactionChanged{
		ConversationID: r.ConversationId, ExternalID: r.ExternalId, From: &connector.Contact{Address: r.FromAddress, Name: r.FromName},
		Emoji: r.Emoji, Removed: r.Removed, At: time.Now(),
	})
	return &tuttiv1.ReactReceivedResponse{}, nil
}

// ReadReceived implements the API.
func (s *FakeService) ReadReceived(_ context.Context, r *tuttiv1.ReadReceivedRequest) (*tuttiv1.ReadReceivedResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	var from *connector.Contact
	if r.FromAddress != "" {
		from = &connector.Contact{Address: r.FromAddress}
	}
	if r.OnlyReceived {
		n.Emit(connector.MessagesArrived{ConversationID: r.ConversationId, ExternalID: r.ExternalId, From: from, At: time.Now()})
	} else {
		n.Emit(connector.MessagesRead{ConversationID: r.ConversationId, ExternalID: r.ExternalId, From: from, At: time.Now()})
	}
	return &tuttiv1.ReadReceivedResponse{}, nil
}

// TypeReceived implements the API.
func (s *FakeService) TypeReceived(_ context.Context, r *tuttiv1.TypeReceivedRequest) (*tuttiv1.TypeReceivedResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	n.ReceiveTyping(r.FromAddress, r.GroupId)
	return &tuttiv1.TypeReceivedResponse{}, nil
}

// ListSignals implements the API.
func (s *FakeService) ListSignals(context.Context, *tuttiv1.ListSignalsRequest) (*tuttiv1.ListSignalsResponse, error) {
	return &tuttiv1.ListSignalsResponse{Signals: s.log.Signals()}, nil
}

// fakePage is a web page for a link preview.
func fakePage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html")
	_, _ = fmt.Fprint(w, `<title>Two rooms, 14 rue Oberkampf</title><meta name="description" content="Third floor, with a lift."><meta property="og:image" content="/fake/page.png">`)
}

func fakePagePicture(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(seedPicture())
}

// fakeCalendar has one event now, and one tomorrow from 14:00 to 15:00.
func fakeCalendar(w http.ResponseWriter, _ *http.Request) {
	const layout = "20060102T150405Z"
	now := time.Now().UTC()
	next := time.Date(now.Year(), now.Month(), now.Day()+1, 14, 0, 0, 0, time.UTC)
	event := func(title string, start, end time.Time) string {
		return "BEGIN:VEVENT\r\nUID:" + title + "\r\nDTSTAMP:" + now.Format(layout) + "\r\nSUMMARY:" + title +
			"\r\nDTSTART:" + start.Format(layout) + "\r\nDTEND:" + end.Format(layout) + "\r\nEND:VEVENT\r\n"
	}
	w.Header().Set("Content-Type", "text/calendar")
	_, _ = fmt.Fprint(w, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:fake\r\n"+
		event("Secret meeting", now.Add(-time.Hour), now.Add(time.Hour))+event("Dentist", next, next.Add(time.Hour))+"END:VCALENDAR\r\n")
}

// MissCall implements the API.
func (s *FakeService) MissCall(ctx context.Context, r *tuttiv1.MissCallRequest) (*tuttiv1.MissCallResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	return &tuttiv1.MissCallResponse{}, n.EndCall(ctx, r.CallId)
}

// SetBehavior implements the API.
func (s *FakeService) SetBehavior(_ context.Context, r *tuttiv1.SetBehaviorRequest) (*tuttiv1.SetBehaviorResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	n.SetBehavior(r.SendError, r.SendDelay.AsDuration())
	n.SetNotSent(r.NotSent)
	var problem error
	if r.LinkError != "" {
		if problem = errors.New(r.LinkError); r.SignedOut {
			problem = fmt.Errorf("%w: %s", connector.ErrLogin, r.LinkError)
		}
	}
	n.Break(problem)
	return &tuttiv1.SetBehaviorResponse{}, nil
}

// ListSent implements the API.
func (s *FakeService) ListSent(context.Context, *tuttiv1.ListSentRequest) (*tuttiv1.ListSentResponse, error) {
	res := &tuttiv1.ListSentResponse{}
	for _, m := range s.log.All() {
		var mentions []*tuttiv1.FakeMention
		for _, x := range m.Mentions {
			mentions = append(mentions, &tuttiv1.FakeMention{
				Address: x.Address, Everyone: x.Everyone, GroupId: x.Group, Start: int32(x.Start), Length: int32(x.Length), //nolint:gosec // A text has 64 KB at most.
			})
		}
		res.Messages = append(res.Messages, &tuttiv1.SentMessage{
			Mentions: mentions,
			Network:  m.Network, ConversationId: m.ConversationID, To: m.To, Body: m.Body, Group: m.Group,
			ExternalId: m.ExternalID, ReplyTo: m.ReplyTo, FileNames: m.Files, FileData: m.Data, NewThread: m.NewThread,
			Copy: m.Copy, Subject: m.Subject, Names: m.Names,
			Card:  protoCard(m.Card),
			Place: protoPlace(m.Place), LiveMinutes: int32(m.LiveFor.Round(time.Minute) / time.Minute), //nolint:gosec // 8 hours at most.
		})
	}
	return res, nil
}

// ReceiveCall implements the API.
func (s *FakeService) ReceiveCall(_ context.Context, r *tuttiv1.ReceiveCallRequest) (*tuttiv1.ReceiveCallResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	id, err := n.ReceiveCall(connector.Contact{Address: r.FromAddress, Name: r.FromName})
	if err != nil {
		return nil, invalid("%w", err)
	}
	return &tuttiv1.ReceiveCallResponse{CallId: id}, nil
}

// SetProfilePhoto implements the API. The network tells the change, so the hub
// looks at the photo immediately.
func (s *FakeService) SetProfilePhoto(_ context.Context, r *tuttiv1.SetProfilePhotoRequest) (*tuttiv1.SetProfilePhotoResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	if err := n.SetPhoto(r.Address, r.Data); err != nil {
		return nil, invalid("%w", err)
	}
	n.TellPhoto(r.Address)
	return &tuttiv1.SetProfilePhotoResponse{}, nil
}

// SetPeerTimer implements the API.
func (s *FakeService) SetPeerTimer(_ context.Context, r *tuttiv1.SetPeerTimerRequest) (*tuttiv1.SetPeerTimerResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	n.PeerTimer(r.ConversationId, time.Duration(r.Seconds)*time.Second)
	return &tuttiv1.SetPeerTimerResponse{}, nil
}

// BlockElsewhere implements the API.
func (s *FakeService) BlockElsewhere(_ context.Context, r *tuttiv1.BlockElsewhereRequest) (*tuttiv1.BlockElsewhereResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	n.BlockElsewhere(connector.Contact{Address: r.Person.GetAddress(), Name: r.Person.GetName()}, r.Blocked)
	return &tuttiv1.BlockElsewhereResponse{}, nil
}

// SetPresence implements the API.
func (s *FakeService) SetPresence(_ context.Context, r *tuttiv1.SetPresenceRequest) (*tuttiv1.SetPresenceResponse, error) {
	n, err := s.network(r.Network)
	if err != nil {
		return nil, err
	}
	n.SetPresence(r.Address, connector.Presence{Known: true, Online: r.Online, LastSeen: time.Now().Add(-time.Duration(r.SecondsAgo) * time.Second)})
	return &tuttiv1.SetPresenceResponse{}, nil
}

// fakeModels is the list of models of the fake endpoint. It needs a key, as a
// real one does.
func fakeModels(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer sk-") {
		http.Error(w, "wrong key", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"object": "list", "data": [{"id": "named-large"}, {"id": "fake"}]}`))
}

// fakePrompt is a text, or a list of texts and pictures.
type fakePrompt struct {
	text     string
	pictures int
}

func (p *fakePrompt) UnmarshalJSON(raw []byte) error {
	if json.Unmarshal(raw, &p.text) == nil {
		return nil
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	err := json.Unmarshal(raw, &parts)
	for _, x := range parts {
		p.text += x.Text + "\n"
		if x.Type == "image_url" {
			p.pictures++
		}
	}
	return err
}

var (
	fakeLine = regexp.MustCompile(`(?m)^(\d+)\. \[[^]]*\] ([^:]*): (.*)$`)
	fakeDue  = regexp.MustCompile(`\d{4}-\d\d-\d\d( \d\d:\d\d)?`)
)

// fakeDigest finds a question at its question mark, and a promise at "I will".
func fakeDigest(prompt string) string {
	d := core.Digest{}
	lines := fakeLine.FindAllStringSubmatch(prompt, -1)
	for _, x := range lines {
		n, _ := strconv.Atoi(x[1])
		if strings.Contains(x[3], "?") {
			d.Waiting = append(d.Waiting, core.DigestLine{
				Message: n, Text: x[2] + " asks: " + x[3], Call: strings.Contains(strings.ToLower(x[3]), "call"),
			})
		}
		if _, what, ok := strings.Cut(x[3], "I will "); ok {
			due := fakeDue.FindString(what)
			d.Promised = append(d.Promised, core.DigestLine{Message: n, Text: strings.TrimSpace(strings.TrimSuffix(what, due)), Due: due})
		}
	}
	d.Changed = fmt.Sprintf("Fake digest of %d messages.", len(lines))
	raw, _ := json.Marshal(d)
	return string(raw)
}

// FakeLLM is a chat completions endpoint that needs no model. Its answer says
// how many messages it received, so that a test can detect a leak.
func FakeLLM(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Model    string `json:"model"`
		Messages []struct {
			Content fakePrompt `json:"content"`
		} `json:"messages"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&in); err != nil || len(in.Messages) != 2 {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	prompt := in.Messages[1].Content.text
	system := in.Messages[0].Content.text
	n := strings.Count(prompt, "\n[2")
	answer := fmt.Sprintf("Fake analysis of %d messages.", n)
	switch {
	case strings.HasPrefix(system, "You sort the messages"):
		answer = fakeTopics(prompt)
	case strings.Contains(system, "Answer only yes or no"):
		answer = "Yes."
		if strings.Contains(prompt, "impossible") {
			answer = "No."
		}
	case strings.Contains(system, "about a file from a chat"):
		answer = fmt.Sprintf("Fake answer from %d files and %d pictures, after %d questions.",
			strings.Count(prompt, ", sent by "), in.Messages[1].Content.pictures, strings.Count(prompt, "Question before: "))
		if strings.Contains(prompt[strings.LastIndex(prompt, "Question: "):], "sofa") && strings.Contains(system, core.DraftMark) {
			answer += "\n" + core.DraftMark + " How long is the wall?"
		}
	case strings.HasPrefix(system, "You write a digest"):
		answer = fakeDigest(prompt)
	case strings.HasPrefix(system, "Translate the text"):
		// The only foreign language that this model knows is a word of French.
		french := strings.Contains(strings.ToLower(prompt), "bonjour")
		switch {
		case french:
			answer = "[French]\nTranslation of: " + prompt
		case strings.Contains(system, sameLanguage):
			answer = sameLanguage
		default:
			answer = "Translation of: " + prompt // A small model forgets the name.
		}
	case strings.Contains(system, "Find the answer"):
		answer = "The fake LLM found it."
	case strings.HasPrefix(system, "You help "):
		answer = fakeWorkflow(prompt[strings.LastIndex(prompt, "User: "):])
	case strings.Contains(system, "You are the assistant"):
		answer = fmt.Sprintf("Fake answer from %d messages.", n)
		question := prompt[strings.LastIndex(prompt, "User: "):]
		if card := fakeCard(prompt, question); card != "" {
			answer = card
		} else if strings.Contains(question, "workflow for ") {
			answer = fakeWorkflow(question)
		}
	case strings.Contains(prompt, "Change the draft: "):
		_, change, _ := strings.Cut(prompt, "Change the draft: ")
		change, _, _ = strings.Cut(change, "\n")
		answer = "Fake draft, " + strings.ToLower(change) + "."
	case strings.HasPrefix(prompt, "The time is") && !strings.Contains(prompt, "Instructions: "):
		answer = fmt.Sprintf("Fake draft from %d messages.", n)
	case strings.Contains(prompt, "Instructions: stay silent"):
		answer = skipAnswer
	case strings.Contains(prompt, "Instructions: "):
		answer = fmt.Sprintf("Hello from the fake LLM, I read %d messages.", n)
	}
	if strings.Contains(prompt, "Your calendar") {
		answer += " I see your calendar."
	}
	if strings.HasPrefix(in.Model, "named-") { // A test reads which model wrote it.
		answer = in.Model + ": " + answer
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": answer}}},
	})
}

var fakeChat = regexp.MustCompile(`(?m)^Chat: (.*) \(number: (\d+); networks: .*; unread messages: (\d+); name in a message: (.*)\)$`)

// fakeCard answers a question about many chats, or writes to the people that the
// question names. A question mark in the last message waits for an answer.
func fakeCard(prompt, question string) string {
	tell, isTell := strings.CutPrefix(question, "User: Tell ")
	names, what, _ := strings.Cut(tell, " I am ")
	isShort := strings.Contains(question, "What did I miss")
	isReply := strings.Contains(question, "Draft repl") || strings.Contains(question, askForReplies)
	if !isTell && !isShort && !isReply {
		return ""
	}
	out := core.ChatLines{Unread: isShort || strings.Contains(question, "unread")}
	places := fakeChat.FindAllStringSubmatchIndex(prompt, -1)
	for i, at := range places {
		part := func(n int) string { return prompt[at[2*n]:at[2*n+1]] }
		end := strings.Index(prompt, "\nYour conversation with the user")
		if i+1 < len(places) {
			end = places[i+1][0]
		}
		last := ""
		for line := range strings.Lines(prompt[at[1]:end]) {
			if _, text, ok := strings.Cut(line, "] "); ok {
				last = strings.TrimSpace(text)
			}
		}
		first, _, _ := strings.Cut(part(1), " ")
		number, _ := strconv.Atoi(part(2))
		line := core.ChatLine{Chat: number, Text: last, Waits: strings.Contains(last, "?")}
		switch {
		case isTell && strings.Contains(names, first):
			line.Text = "Hi " + first + ". I am " + strings.TrimSpace(what) + "."
		case isTell:
			continue
		case isReply:
			line.Text = "Fake reply to " + part(4) + "."
		}
		out.Chats = append(out.Chats, line)
	}
	start := batchBlock
	if isShort {
		start = shortBlock
	}
	raw, _ := json.Marshal(out)
	return start + "\n" + string(raw) + "\n```"
}

// fakeWorkflow writes a workflow for a courier, or for the person that the
// question names.
func fakeWorkflow(question string) string {
	if strings.Contains(question, "courier") {
		return "Here is a workflow for the couriers.\n```workflow\n" +
			`{"name": "Answer couriers", "sender": "a courier", "networks": ["sms"], "instructions": "Say that the parcel can stay at the door", "trigger": "message"}` + "\n```"
	}
	_, name, ok := strings.Cut(question, "workflow for ")
	if !ok {
		return "Who is this workflow for?"
	}
	return "I made a workflow.\n```workflow\n" +
		fmt.Sprintf(`{"name": "Fake workflow", "person": %q, "instructions": "Say hello", "trigger": "message", "steps": [{"kind": "find", "text": "The plan"}]}`,
			strings.TrimSpace(name)) + "\n```"
}

// fakeTopics sorts the messages with a number by their words.
func fakeTopics(prompt string) string {
	topics := map[string][]int{}
	for line := range strings.Lines(prompt) {
		var n int
		if _, err := fmt.Sscanf(line, "#%d ", &n); err != nil {
			continue
		}
		for word, topic := range map[string]string{"flat": "Flat visit", "lille": "Weekend in Lille"} {
			if strings.Contains(strings.ToLower(line), word) {
				topics[topic] = append(topics[topic], n)
			}
		}
	}
	data, _ := json.Marshal(topics) // Numbers and texts always have a JSON form.
	return string(data)
}

// FakeTranslation does the work of a LibreTranslate server. It knows French and
// English.
func FakeTranslation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Q string `json:"q"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	language, confidence := "en", 90
	if strings.Contains(strings.ToLower(in.Q), "bonjour") {
		language = "fr"
	} else if strings.Contains(in.Q, "unknown") {
		confidence = 0
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"translatedText":   "Free translation of: " + in.Q,
		"detectedLanguage": map[string]any{"language": language, "confidence": confidence},
	})
}
