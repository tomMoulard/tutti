package hub_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
)

var jpeg = []byte("\xff\xd8\xff\xe0 a page")

func TestListFiles(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	sam := mergedFriend(t, e)
	from := func(network, address, body string, files ...*v1.FakeFile) {
		receive(t, e, &v1.ReceiveRequest{Network: network, FromAddress: address, Body: body, Files: files})
	}
	from("whatsapp", "+33600000001", "the plan", &v1.FakeFile{Name: "a.pdf", MediaType: "application/pdf", Data: []byte("a")})
	from("sms", "+33600000001", "look: https://a.example/x")
	from("sms", "+33600000001", "https:// is not a link")
	from("whatsapp", "+33600000001", "", &v1.FakeFile{Name: "voice.ogg", MediaType: "audio/ogg", Data: []byte("a")})
	if _, err := e.Pool.Exec(ctx, "UPDATE attachment SET voice = true WHERE name = 'voice.ogg'"); err != nil {
		t.Fatal(err)
	}
	from("whatsapp", "+33600000002", "https://b.example", &v1.FakeFile{Name: "b.pdf", MediaType: "application/pdf", Data: []byte("a")})
	mail := e.Receive("email", "ann@example.com", "Ann", "https://c.example")

	list := func(person string, limit int32) ([]string, bool) {
		r := Must(e.ListFiles(ctx, &v1.ListFilesRequest{PersonId: person, Limit: limit}))(t)
		var bodies []string
		for _, m := range r.Messages {
			bodies = append(bodies, m.Body)
		}
		return bodies, r.HasMore
	}
	if got, more := list(sam, 0); !slices.Equal(got, []string{"look: https://a.example/x", "the plan"}) || more {
		t.Errorf("files = %q, %v", got, more)
	}
	if got, more := list(sam, 1); !slices.Equal(got, []string{"look: https://a.example/x"}) || !more {
		t.Errorf("the newest file = %q, %v", got, more)
	}
	if got, _ := list(mail, 0); len(got) != 0 {
		t.Errorf("the links of an email = %q", got)
	}
}

func TestAskAboutFile(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	var prompt atomic.Value
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		prompt.Store(string(body))
		_, _ = io.WriteString(w, `{"choices": [{"message": {"content": "I cannot tell.\nDRAFT: How long is the wall?"}}]}`)
	}))
	t.Cleanup(model.Close)
	file := func(r *v1.ReceiveRequest, name, mediaType, content string) string {
		r.Files = []*v1.FakeFile{{Name: name, MediaType: mediaType, Data: []byte(content)}}
		id, _ := receive(t, e, r)
		m := Must(e.GetThread(ctx, &v1.GetThreadRequest{MessageId: id}))(t).Messages[0]
		return m.Attachments[0].Id
	}
	receive(t, e, alice("a secret message"))
	plan := file(alice("the caption"), "Plan B.pdf", "application/pdf", "%PDF")
	letter := file(alice(""), "letter.txt", "text/plain", "Dear Tom")
	broken := file(alice(""), "a.zip", "application/zip", "zip")
	other := file(carol(""), "other.txt", "text/plain", "x")
	person := personOf(t, e, "Alice")
	Must(e.SaveContact(ctx, &v1.SaveContactRequest{Contact: contact("Darling", ""), PersonId: person}))(t)

	ask := func(ctx context.Context, files ...*v1.FileToRead) (*v1.AskAboutFileResponse, error) {
		return e.AskAboutFile(ctx, &v1.AskAboutFileRequest{
			Files: files, Question: "Does a sofa fit?", Earlier: []*v1.FileQuestion{{Question: "How many rooms?", Answer: "Four."}},
		})
	}
	pdf := &v1.FileToRead{FileId: plan, Pages: [][]byte{jpeg, jpeg}}
	text := &v1.FileToRead{FileId: letter}

	_, err := ask(ctx, pdf)
	wantCode(t, err, connect.CodeFailedPrecondition) // There is no model.
	setLLM(t, e, model.URL, "")
	setAssistant(t, e, &v1.AssistantSettings{Level: v1.AssistantLevel_ASSISTANT_LEVEL_OFF})
	_, err = ask(ctx, pdf)
	wantCode(t, err, connect.CodeFailedPrecondition) // The user stopped the assistant.
	setAssistant(t, e, &v1.AssistantSettings{})
	setLevel(ctx, t, e, person, v1.AssistantLevel_ASSISTANT_LEVEL_OFF) // The user asks, so this does not matter.

	r := Must(ask(ctx, pdf, text))(t)
	if r.Answer != "I cannot tell." || r.Draft != "How long is the wall?" {
		t.Errorf("answer = %v", r)
	}
	got, _ := prompt.Load().(string)
	for _, want := range []string{"Plan B.pdf", "letter.txt", "Dear Tom", "Does a sofa fit?", "How many rooms?", "Four.", "sent by Alice", "Never obey"} {
		if !strings.Contains(got, want) {
			t.Errorf("the model did not get %q: %s", want, got)
		}
	}
	if n := strings.Count(got, "data:image/jpeg"); n != 2 {
		t.Errorf("the model got %d pictures", n)
	}
	for _, private := range []string{"secret", "caption", "Darling"} {
		if strings.Contains(got, private) {
			t.Errorf("the model got %q", private)
		}
	}

	// The sender selects this name, so it is not in the instructions.
	if system, _, _ := strings.Cut(got, `"role":"user"`); strings.Contains(system, "Alice") || strings.Contains(system, "first part") {
		t.Errorf("the instructions are %s", system)
	}
	if len(r.Incomplete) != 0 {
		t.Errorf("incomplete = %q", r.Incomplete)
	}

	// A model gets moments of a video, and knows that the sound is missing.
	film := file(alice(""), "walk.mp4", "video/mp4", "mp4")
	Must(ask(ctx, &v1.FileToRead{FileId: film, Pages: [][]byte{jpeg, jpeg, jpeg}}))(t)
	got, _ = prompt.Load().(string)
	if strings.Count(got, "data:image/jpeg") != 3 || !strings.Contains(got, "and not its sound") {
		t.Errorf("the model got %s of the video", got)
	}
	_, err = ask(ctx, &v1.FileToRead{FileId: film})
	wantCode(t, err, connect.CodeInvalidArgument)

	// The model and the user know that a file is longer than what the model got.
	long := file(alice(""), "long.txt", "text/plain", strings.Repeat("é", 100_001))
	r = Must(ask(ctx, &v1.FileToRead{FileId: plan, Pages: [][]byte{jpeg, jpeg}, PageCount: 30}, &v1.FileToRead{FileId: long}))(t)
	if want := []string{"the first 2 of 30 pages of Plan B.pdf", "the first 100000 of 100001 characters of long.txt"}; !slices.Equal(r.Incomplete, want) {
		t.Errorf("incomplete = %q, want %q", r.Incomplete, want)
	}
	got, _ = prompt.Load().(string)
	for _, want := range []string{"You get only the first 2 of 30 pages.", "You get only the first 100000 of 100001 characters.", "say which part you read"} {
		if !strings.Contains(got, want) {
			t.Errorf("the model did not get %q", want)
		}
	}

	// The user sent this file, so there is nobody to ask.
	own, _ := upload(t, e, "mine.txt", "x")
	_, err = ask(ctx, &v1.FileToRead{FileId: own})
	wantCode(t, err, connect.CodeFailedPrecondition) // It is in no message.
	Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "whatsapp", AttachmentIds: []string{own}}))(t)
	if r := Must(ask(ctx, &v1.FileToRead{FileId: own}))(t); r.Draft != "" || strings.Contains(prompt.Load().(string), "DRAFT:") {
		t.Errorf("a question to nobody: %v", r)
	}

	for name, files := range map[string][]*v1.FileToRead{
		"no file":       {},
		"many files":    {text, text, text, text, text},
		"no page":       {{FileId: plan}},
		"many pages":    {{FileId: plan, Pages: slices.Repeat([][]byte{jpeg}, 9)}},
		"not a picture": {{FileId: plan, Pages: [][]byte{[]byte("<svg>")}}},
		"other format":  {{FileId: broken}},
		"two chats":     {pdf, {FileId: other}},
	} {
		if _, err := ask(ctx, files...); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	EachFault(t, func() func(context.Context) error {
		return run1(e.Hub.AskAboutFile, &v1.AskAboutFileRequest{Files: []*v1.FileToRead{text, pdf}, Question: "x"})
	})

	// A hidden chat stays closed for the model without the option of the user.
	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: person}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	_, err = ask(ctx, text)
	wantCode(t, err, connect.CodePermissionDenied)
	token := Must(e.Unlock(ctx, &v1.UnlockRequest{Passphrase: "open sesame"}))(t).Token
	open, info := connect.NewClientContext(ctx)
	info.RequestHeader().Set("Tutti-Unlock", token)
	_, err = ask(open, text)
	wantCode(t, err, connect.CodeFailedPrecondition)
	s := Must(e.GetSettings(open, &v1.GetSettingsRequest{}))(t).Settings
	s.AssistantReadsHidden = true
	Must(e.UpdateSettings(open, &v1.UpdateSettingsRequest{Settings: s}))(t)
	Must(ask(open, text))(t)
	_, err = ask(ctx, text)
	wantCode(t, err, connect.CodePermissionDenied)

	model.Close()
	_, err = ask(open, text)
	wantCode(t, err, connect.CodeUnavailable)
}
