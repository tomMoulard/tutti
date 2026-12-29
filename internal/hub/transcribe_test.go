package hub_test

import (
	"context"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/transcribe"
)

func TestTranscribeFile(t *testing.T) {
	t.Parallel()
	e := Start(t)
	ctx := t.Context()
	recording := func(content, mediaType string) string {
		m := alice("")
		m.Files = []*v1.FakeFile{{Name: "a", MediaType: mediaType, Data: []byte(content)}}
		receive(t, e, m)
		return last(t, e, personOf(t, e, "Alice")).Attachments[0].Id
	}
	write := func(id string) (string, error) {
		r, err := e.TranscribeFile(ctx, &v1.TranscribeFileRequest{FileId: id})
		if err != nil {
			return "", err
		}
		return r.Text, nil
	}
	first := recording("words: one", "audio/x-wav")
	_, err := write(first)
	wantCode(t, err, connect.CodeFailedPrecondition)
	if Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).CanTranscribe {
		t.Error("the client asks for a text that cannot come")
	}

	voice := Must(filepath.Abs("../hubtest/voice"))(t)
	e.Transcriber = transcribe.New(filepath.Join(voice, "ffmpeg"), filepath.Join(voice, "whisper-cli"), "model")
	e.Restart()
	if !Must(e.GetSettings(ctx, &v1.GetSettingsRequest{}))(t).CanTranscribe {
		t.Error("the client does not know that the text can come")
	}
	if a := last(t, e, personOf(t, e, "Alice")).Attachments[0]; a.Transcript != nil {
		t.Errorf("a text that nobody asked for: %v", a)
	}
	if text := Must(write(first))(t); text != "one" {
		t.Errorf("text = %q", text)
	}
	if a := last(t, e, personOf(t, e, "Alice")).Attachments[0]; a.GetTranscript() != "one" {
		t.Errorf("stored = %v", a)
	}
	for content, want := range map[string]connect.Code{"damaged": connect.CodeFailedPrecondition, "broken": connect.CodeUnknown} {
		_, err := write(recording(content, "audio/x-wav"))
		wantCode(t, err, want)
	}
	_, err = write(recording("a letter", "text/plain"))
	wantCode(t, err, connect.CodeInvalidArgument)
	_, err = write("nothing")
	wantCode(t, err, connect.CodeNotFound)

	// The user reads the words of a recording before it leaves.
	draft, _ := upload(t, e, "voice.ogg&voice=true", "words:draft")
	if text := Must(write(draft))(t); text != "draft" {
		t.Errorf("text of an upload = %q", text)
	}

	// Two devices ask at the same time, and the program works one time.
	twice, both := recording("words:twice", "audio/ogg"), make(chan string, 2)
	for range 2 {
		go func() { text, _ := write(twice); both <- text }()
	}
	if a, b := <-both, <-both; a != "twice" || b != "twice" {
		t.Errorf("two devices got %q and %q", a, b)
	}

	EachFault(t, func() func(context.Context) error {
		return run1(e.Hub.TranscribeFile, &v1.TranscribeFileRequest{FileId: recording("words:fault", "audio/ogg")})
	})

	changeSettings(t, e, func(s *v1.Settings) { s.NoVoiceText = true })
	later := recording("words:later", "audio/ogg")
	_, err = write(later)
	wantCode(t, err, connect.CodeFailedPrecondition)
	changeSettings(t, e, func(s *v1.Settings) { s.NoVoiceText = false })

	Must(e.SetPassphrase(ctx, &v1.SetPassphraseRequest{New: "open sesame"}))(t)
	Must(e.SetChatFlags(ctx, &v1.SetChatFlagsRequest{Target: &v1.SetChatFlagsRequest_PersonId{PersonId: personOf(t, e, "Alice")}, Flags: &v1.ChatFlags{Hidden: true}}))(t)
	for _, id := range []string{first, later} {
		_, err = write(id)
		wantCode(t, err, connect.CodePermissionDenied)
	}
}
