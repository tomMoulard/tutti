package hub_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/voice"
)

func ffmpeg(t *testing.T) *voice.Converter {
	t.Helper()
	return voice.New(Must(filepath.Abs("../hubtest/voice/ffmpeg"))(t))
}

func sendVoice(t *testing.T, e *Env, person, network, content string) {
	t.Helper()
	file, _ := upload(t, e, "voice.webm&voice=true", content)
	Must(e.SendMessage(t.Context(), &v1.SendMessageRequest{PersonId: person, Network: network, AttachmentIds: []string{file}}))(t)
}

// failure waits until the last message of a chat failed.
func failure(t *testing.T, e *Env, person string) *v1.Delivery {
	t.Helper()
	var d *v1.Delivery
	e.Eventually("failure", func() bool {
		m := last(t, e, person)
		if len(m.Deliveries) == 0 {
			return false
		}
		d = m.Deliveries[0]
		return d.Status == v1.DeliveryStatus_DELIVERY_STATUS_FAILED
	})
	return d
}

func sentFiles(t *testing.T, e *Env) (out []string) {
	t.Helper()
	for _, m := range Must(e.Fake.ListSent(t.Context(), &v1.ListSentRequest{}))(t).Messages {
		out = append(out, m.Network+":"+strings.Join(m.FileNames, ",")+m.Body)
	}
	return out
}

func TestVoiceGetsTheFormatOfTheNetwork(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	person := e.Receive("instagram", "7", "Martin", "hi")
	// The network would refuse the format of the browser, so nothing leaves.
	sendVoice(t, e, person, "instagram", "sound")
	d := failure(t, e, person)
	if want := "Tutti cannot change this voice message to the format of Instagram: the program ffmpeg is not on the computer of Tutti"; d.Error != want {
		t.Errorf("error = %q", d.Error)
	}
	// An old message gets the format too, when the user tries again.
	e.Voice = ffmpeg(t)
	e.Restart()
	Must(e.RetryDelivery(ctx, &v1.RetryDeliveryRequest{DeliveryId: d.Id}))(t)
	e.Eventually("the voice message", func() bool { return slices.Equal(sentFiles(t, e), []string{"instagram:voice.m4a"}) })
	sendVoice(t, e, person, "instagram", "damaged")
	if d := failure(t, e, person); d.Error != "Tutti cannot change this voice message to the format of Instagram: the program ffmpeg refused the recording" {
		t.Errorf("error = %q", d.Error)
	}
	if got := sentFiles(t, e); len(got) != 1 {
		t.Errorf("sent = %q", got)
	}
}

func TestVoiceLeavesByADifferentNetwork(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	e.Voice = ffmpeg(t)
	e.Restart()
	person := e.Receive("instagram", "7", "Martin", "hi")
	Must(e.MergePersons(ctx, &v1.MergePersonsRequest{KeepPersonId: person, MergePersonId: e.Receive("whatsapp", "+33600000007", "Martin", "yo")}))(t)
	Must(e.Fake.SetBehavior(ctx, &v1.SetBehaviorRequest{Network: "instagram", SendError: "refused"}))(t)
	sendVoice(t, e, person, "instagram", "sound")
	d := failure(t, e, person).Id
	r := &v1.ResendDeliveryRequest{DeliveryId: d, Network: "whatsapp"}
	// A problem in the middle changes nothing, so the user can try again.
	for at := 1; ; at++ {
		_, err := e.Hub.ResendDelivery(WithFault(ctx, at), r)
		if err == nil {
			break
		}
		if m := last(t, e, person); m.Network != "instagram" || len(m.Attachments) != 1 || m.Deliveries[0].Id != d {
			t.Fatalf("after the fault %d: %v", at, m)
		}
		if at > 200 {
			t.Fatal(err)
		}
	}
	e.Eventually("the voice message", func() bool { return slices.Equal(sentFiles(t, e), []string{"whatsapp:voice.webm"}) })
	m := last(t, e, person)
	if m.Network != "whatsapp" || len(m.Attachments) != 1 || !m.Attachments[0].Voice {
		t.Fatalf("message = %v", m)
	}
	if data, status, _ := download(t, e, m.Attachments[0].Id, ""); data != "sound" || status != 200 {
		t.Errorf("file = %q, %d", data, status)
	}
	if _, err := e.ResendDelivery(ctx, r); err == nil {
		t.Error("a second copy was accepted")
	}
}

// A network without captions takes a file alone.
func TestFileWithoutACaption(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	person := e.Receive("imessage", "+33600000007", "Martin", "hi")
	file, _ := upload(t, e, "voice.m4a&voice=true", "sound")
	r := &v1.SendMessageRequest{PersonId: person, Network: "imessage", AttachmentIds: []string{file}, ReplyTo: last(t, e, person).Id}
	// The network cannot link the question, and has no place for its text.
	answer := Must(e.SendMessage(ctx, r))(t).MessageId
	e.Eventually("the answer", func() bool { return slices.Equal(sentFiles(t, e), []string{"imessage:voice.m4a"}) })

	forward := &v1.ForwardMessageRequest{MessageId: answer, SayAuthor: true, Targets: []*v1.ForwardTarget{{PersonId: person, Network: "imessage"}}}
	_, err := e.ForwardMessage(ctx, forward)
	wantCode(t, err, connect.CodeFailedPrecondition)

	file, _ = upload(t, e, "voice.m4a&voice=true", "sound")
	r = &v1.SendMessageRequest{PersonId: person, Network: "imessage", AttachmentIds: []string{file}, SendAt: timestamppb.New(time.Now().Add(time.Hour))}
	id := Must(e.SendMessage(ctx, r))(t).MessageId
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: id, SendNow: true}))(t)
	e.Eventually("the scheduled file", func() bool { return len(sentFiles(t, e)) == 2 })
}

// WhatsApp shows a recording as a voice message only when it has no text.
func TestVoiceAndTextLeaveApart(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	person := e.Receive("whatsapp", "+33600000007", "Martin", "hi")
	voice := func(text string, at *timestamppb.Timestamp) string {
		file, _ := upload(t, e, "voice.webm&voice=true", "sound")
		return Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", AttachmentIds: []string{file}, Body: text, SendAt: at}))(t).MessageId
	}
	wantSent := func(want ...string) {
		t.Helper()
		e.Eventually("the messages", func() bool { return slices.Equal(sentFiles(t, e), want) })
	}
	first := voice("at the door", nil)
	want := []string{"whatsapp:voice.webm", "whatsapp:at the door"}
	wantSent(want...)
	chat := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person}))(t).Messages
	if n := len(chat); n != 3 || chat[1].Id != first || chat[1].Body != "" || len(chat[1].Attachments) != 1 || chat[2].Body != "at the door" || len(chat[2].Attachments) != 0 {
		t.Fatalf("chat = %v", chat)
	}

	// A message that waits is one message, so a cancel gives back all of it.
	later := voice("later", timestamppb.New(time.Now().Add(time.Hour)))
	planned := Must(e.GetPersonChat(ctx, &v1.GetPersonChatRequest{PersonId: person}))(t).Scheduled
	if len(planned) != 1 || planned[0].Body != "later" || len(planned[0].Attachments) != 1 {
		t.Fatalf("planned = %v", planned)
	}
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: later, Body: "now", SendNow: true}))(t)
	want = append(want, "whatsapp:voice.webm", "whatsapp:now")
	wantSent(want...)

	// The name of the first author stays with the recording.
	e.Receive("telegram", "@martin", "Bob", "hi")
	bob := personOf(t, e, "Bob")
	file, _ := upload(t, e, "voice.webm&voice=true", "sound")
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: bob, Network: "telegram", AttachmentIds: []string{file}, Body: "both"}))(t)
	want = append(want, "telegram:voice.webmboth") // This network joins them.
	wantSent(want...)
	Must(e.ForwardMessage(ctx, &v1.ForwardMessageRequest{MessageId: last(t, e, bob).Id, Targets: []*v1.ForwardTarget{{PersonId: person, Network: "whatsapp"}}}))(t)
	wantSent(append(want, "whatsapp:voice.webm", "whatsapp:both")...)
}

func TestVoiceAndTextLeaveTogetherOrNotAtAll(t *testing.T) {
	t.Parallel()
	e := Start(t)
	person := e.Receive("whatsapp", "+33600000007", "Martin", "hi")
	file, _ := upload(t, e, "voice.webm&voice=true", "sound")
	r := &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", AttachmentIds: []string{file}, Body: "text"}
	for at := range 200 {
		if _, err := e.Hub.SendMessage(WithFault(t.Context(), at), r); err == nil {
			break
		}
		if m := last(t, e, person); m.Body != "hi" {
			t.Fatalf("after the fault %d: %v", at, m)
		}
	}
	e.Eventually("the two parts", func() bool { return len(sentFiles(t, e)) == 2 })
}

// voiceDriver is a network that wants the same format as WhatsApp.
type voiceDriver struct {
	scanDriver
	mu      sync.Mutex
	files   []connector.File
	refused chan struct{}
}

type voiceConnector struct {
	connector.Connector
	d *voiceDriver
}

func (*voiceDriver) Start(context.Context, map[string]string) (*connector.Pending, error) {
	return connector.Done("login", "tom")
}

func (d *voiceDriver) Open(login json.RawMessage, save func(json.RawMessage) error) (connector.Connector, error) {
	c, err := d.scanDriver.Open(login, save)
	return voiceConnector{c, d}, err
}

func (voiceConnector) Capabilities() connector.Capabilities {
	return connector.Capabilities{Files: true, VoiceType: "audio/ogg; codecs=opus"}
}

func (c voiceConnector) Run(ctx context.Context, sink connector.Sink) error {
	from := connector.Contact{Address: "U1", Name: "Martin"}
	for _, e := range []connector.Event{connector.Connected{}, connector.MessageReceived{
		Conversation: connector.Conversation{ID: "direct:U1", Peer: &from}, Sender: &from, ExternalID: "1", Body: "hi", At: time.Now(),
	}} {
		if err := sink(ctx, e); err != nil {
			return err
		}
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-c.d.refused:
		return fmt.Errorf("%w: the phone removed this device, so link it again", connector.ErrLogin)
	}
}

func (c voiceConnector) lost() bool {
	select {
	case <-c.d.refused:
		return true
	default:
		return false
	}
}

func (c voiceConnector) OpenDirect(ctx context.Context, address string) (string, error) {
	if c.lost() {
		return "", errors.New("slack is not connected now")
	}
	return c.Connector.OpenDirect(ctx, address)
}

func (c voiceConnector) Send(_ context.Context, m connector.Outgoing) (string, error) {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	c.d.files = append(c.d.files, m.Files...)
	return m.Ref, nil
}

func TestVoiceTypeIsComplete(t *testing.T) {
	d := &voiceDriver{refused: make(chan struct{})}
	e, ctx := StartReal(t, d), t.Context()
	e.Voice = ffmpeg(t)
	e.Restart()
	Must(e.ConnectAccount(ctx, &v1.ConnectAccountRequest{Login: &v1.ConnectAccountRequest_Form{Form: &v1.FormLogin{Network: "slack", Values: map[string]string{"token": "x"}}}}))(t)
	e.Eventually("the first message", func() bool { return len(Must(e.ListChats(ctx, &v1.ListChatsRequest{}))(t).Chats) == 1 })
	person := personOf(t, e, "Martin")
	for i, name := range []string{"voice.webm", "voice.ogg"} { // Firefox records in Ogg.
		file, _ := upload(t, e, name+"&voice=true&duration_ms=900", "sound")
		Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "slack", AttachmentIds: []string{file}}))(t)
		e.Eventually(name, func() bool {
			d.mu.Lock()
			defer d.mu.Unlock()
			return len(d.files) == i+1
		})
		if f := d.files[i]; f.MediaType != "audio/ogg; codecs=opus" || f.Name != "voice.ogg" || !f.Voice || f.Duration != 900*time.Millisecond {
			t.Errorf("%s = %+v", name, f)
		}
	}
	file, _ := upload(t, e, "voice.webm&voice=true", "sound")
	hold := Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "slack", AttachmentIds: []string{file}, SendAt: timestamppb.New(time.Now().Add(time.Hour))}))(t).MessageId
	close(d.refused)
	e.Eventually("the lost login", func() bool {
		for _, a := range Must(e.ListAccounts(ctx, &v1.ListAccountsRequest{}))(t).Accounts {
			if a.Network == "slack" {
				return a.State == v1.AccountState_ACCOUNT_STATE_FAILED
			}
		}
		return false
	})
	const want = "Slack is not connected: the phone removed this device, so link it again"
	Must(e.UpdateScheduled(ctx, &v1.UpdateScheduledRequest{MessageId: hold, SendNow: true}))(t)
	if f := failure(t, e, person); f.Error != want {
		t.Errorf("error = %q", f.Error)
	}
	_, err := e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "slack", Body: "hi"})
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("a new message = %v", err)
	}
	if len(d.files) != 2 {
		t.Errorf("sent %d files", len(d.files))
	}
}
