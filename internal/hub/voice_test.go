package hub_test

import (
	"path/filepath"
	"slices"
	"testing"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/voice"
)

func TestVoiceGetsTheFormatOfTheNetwork(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	person := e.Receive("instagram", "7", "Martin", "hi")
	var want []string
	send := func(content, name string) {
		t.Helper()
		file, _ := upload(t, e, "voice.webm&voice=true", content)
		Must(e.SendMessage(ctx, &v1.SendMessageRequest{PersonId: person, Network: "instagram", AttachmentIds: []string{file}}))(t)
		want = append(want, name)
		var got []string
		e.Eventually("the voice message "+name, func() bool {
			got = nil
			for _, m := range Must(e.Fake.ListSent(ctx, &v1.ListSentRequest{}))(t).Messages {
				got = append(got, m.FileNames...)
			}
			return slices.Equal(got, want)
		})
	}
	send("sound", "voice.webm") // Without the program, the network decides.
	e.Voice = voice.New(Must(filepath.Abs("../hubtest/voice/ffmpeg"))(t))
	e.Restart()
	send("sound", "voice.m4a")
	send("damaged", "voice.webm")
}
