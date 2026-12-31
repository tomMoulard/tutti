package voice

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/tomMoulard/tutti/internal/gifs"
)

func TestConvert(t *testing.T) {
	t.Parallel()
	path, err := filepath.Abs("../hubtest/voice/ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	c := New(path)
	name, data, err := c.Convert(t.Context(), "voice.webm", []byte("sound"), "audio/mp4")
	if err != nil || name != "voice.m4a" || string(data) != "sound" {
		t.Errorf("%q, %q, %v", name, data, err)
	}
	for what, err := range map[string]error{
		"damaged": third(c.Convert(t.Context(), "x", []byte("damaged"), "audio/ogg")),
		"type":    third(c.Convert(t.Context(), "x", nil, "audio/flac")),
		"nothing": third((*Converter)(nil).Convert(t.Context(), "x", nil, "audio/ogg")),
	} {
		if err == nil {
			t.Errorf("%s works", what)
		}
	}
	if !Is("audio/ogg; codecs=opus", "audio/ogg") || Is("audio/webm", "audio/ogg") {
		t.Error("Is")
	}
}

// The real program, on a computer that has it.
func TestRealProgram(t *testing.T) {
	t.Parallel()
	c := Find()
	if c == nil {
		t.Skip("ffmpeg is not installed")
	}
	webm, err := exec.CommandContext(t.Context(), c.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=duration=1", "-c:a", "libopus", "-f", "webm", "-").Output() //nolint:gosec // A test.
	if err != nil {
		t.Skip("this ffmpeg has no WebM")
	}
	for mediaType, mark := range map[string]string{"audio/mp4": "ftyp", "audio/ogg; codecs=opus": "OggS"} {
		_, data, err := c.Convert(t.Context(), "voice.webm", webm, mediaType)
		if err != nil || !bytes.Contains(data[:min(len(data), 12)], []byte(mark)) {
			t.Errorf("%s: %.12q, %v", mediaType, data, err)
		}
	}
}

func TestRealGIF(t *testing.T) {
	t.Parallel()
	c := Find()
	if c == nil {
		t.Skip("ffmpeg is not installed")
	}
	moving, err := gifs.Simulated().Get(t.Context(), "train", true)
	if err != nil {
		t.Fatal(err)
	}
	name, data, err := c.Convert(t.Context(), "train.gif", moving, "video/mp4")
	if err != nil || name != "train.mp4" || !bytes.Contains(data[:min(len(data), 12)], []byte("ftyp")) {
		t.Errorf("%s: %.12q, %v", name, data, err)
	}
}

func TestFindNothing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if Find() != nil {
		t.Error("found")
	}
}

func third(_ string, _ []byte, err error) error { return err }
