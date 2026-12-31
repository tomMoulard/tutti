// Package voice changes the format of a voice message or a GIF with ffmpeg. A
// browser records in WebM, and most networks do not play it.
package voice

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const timeout = time.Minute

// ErrMissing means that this computer has no ffmpeg.
var ErrMissing = errors.New("the program ffmpeg is not on the computer of Tutti")

// Converter uses the program ffmpeg of this computer.
type Converter struct{ ffmpeg string }

// New returns a converter with this program.
func New(ffmpeg string) *Converter { return &Converter{ffmpeg} }

// Find looks for the program. It returns nil when the program is missing.
func Find() *Converter {
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		slog.Warn("a voice message cannot leave on a network that needs a different format, install ffmpeg", "problem", err)
		return nil
	}
	return New(path)
}

type format struct {
	ending string
	args   []string
}

var formats = map[string]format{
	// A GIF. The sides of a picture must be even.
	"video/mp4": {".mp4", []string{"-map", "0:v:0", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2", "-movflags", "+faststart", "-f", "mp4"}},
	"audio/mp4": {".m4a", []string{"-map", "0:a:0", "-ac", "1", "-c:a", "aac", "-b:a", "64k", "-ar", "44100", "-movflags", "+faststart", "-f", "mp4"}},
	"audio/ogg": {".ogg", []string{"-map", "0:a:0", "-ac", "1", "-c:a", "libopus", "-b:a", "32k", "-ar", "48000", "-f", "ogg"}},
}

// Is tells if two media types are the same without their options, for example
// "audio/ogg" and "audio/ogg; codecs=opus".
func Is(a, b string) bool { return base(a) == base(b) }

func base(mediaType string) string {
	b, _, _ := strings.Cut(mediaType, ";")
	return strings.TrimSpace(b)
}

// Convert returns a recording or a GIF of the user in a different format, and
// its new name.
func (c *Converter) Convert(ctx context.Context, name string, data []byte, mediaType string) (string, []byte, error) {
	if c == nil {
		return "", nil, ErrMissing
	}
	to, ok := formats[base(mediaType)]
	if !ok {
		return "", nil, errors.New("no program writes " + mediaType)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "tutti-voice-")
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return "", nil, err
	}
	args := append([]string{
		"-nostdin", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "matroska,webm,ogg,mov,mp4,m4a,wav,mp3,aac,gif",
		"-i", in, "-map_metadata", "-1",
	}, to.args...)
	cmd := exec.CommandContext(ctx, c.ffmpeg, append(args, out)...) //nolint:gosec // No argument is from a message.
	var problem bytes.Buffer
	cmd.Stderr, cmd.WaitDelay = &problem, time.Second
	if err := cmd.Run(); err != nil {
		return "", nil, fmt.Errorf("ffmpeg: %w: %.300s", err, strings.TrimSpace(problem.String()))
	}
	changed, err := os.ReadFile(out) //nolint:gosec // The path is from above.
	return strings.TrimSuffix(name, filepath.Ext(name)) + to.ending, changed, err
}
