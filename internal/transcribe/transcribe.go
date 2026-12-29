// Package transcribe writes a voice message as text. It uses the programs
// ffmpeg and whisper-cli of this computer, so the recording stays there.
package transcribe

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	maxSeconds = 600 // Only the start of a longer recording gets a text.
	wavSecond  = 2 * 16000
	timeout    = 5 * time.Minute
	// A stranger can send the file, so ffmpeg gets only the usual types of sound.
	formats = "wav,mp3,ogg,mov,mp4,m4a,3gp,3g2,mj2,matroska,webm,aac,flac,amr,caf"
)

// ErrUnreadable means that the file has no sound that ffmpeg knows.
var ErrUnreadable = errors.New("this recording is damaged or has an unknown type, so it has no text")

// Program writes one recording at a time, because each one needs about 1 GB of
// memory and all of the processor.
type Program struct {
	ffmpeg, whisper, model string
	free                   chan struct{}
}

// New returns the program with these files.
func New(ffmpeg, whisper, model string) *Program {
	return &Program{ffmpeg: ffmpeg, whisper: whisper, model: model, free: make(chan struct{}, 1)}
}

// Find looks for the programs. It returns nil when the model or a program
// is missing.
func Find(model string) *Program {
	if model == "" {
		return nil
	}
	if _, err := os.Stat(model); err != nil {
		slog.Warn("voice messages get no text", "problem", err)
		return nil
	}
	p := New("", "", model)
	for name, path := range map[string]*string{"ffmpeg": &p.ffmpeg, "whisper-cli": &p.whisper} {
		var err error
		if *path, err = exec.LookPath(name); err != nil {
			slog.Warn("voice messages get no text", "problem", err)
			return nil
		}
	}
	return p
}

// Wait returns when the program is free. Call done at the end.
func (p *Program) Wait(ctx context.Context) (done func(), err error) {
	select {
	case p.free <- struct{}{}:
		return func() { <-p.free }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Text returns the words of a recording, or an empty text when it has none.
// Call Wait first.
func (p *Program) Text(ctx context.Context, data []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "tutti-voice-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	in, wav := filepath.Join(dir, "in"), filepath.Join(dir, "out.wav")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return "", err
	}
	if _, err := run(ctx, p.ffmpeg, "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", formats,
		"-i", in, "-map", "0:a:0", "-t", strconv.Itoa(maxSeconds), "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", wav); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		slog.Warn("ffmpeg refused a voice message", "problem", err)
		return "", ErrUnreadable
	}
	out, err := run(ctx, p.whisper, "-m", p.model, "-f", wav, "-l", "auto", "-nt", "-np", "-sns")
	if err != nil {
		return "", err
	}
	text := clean(out)
	if info, err := os.Stat(wav); err == nil && info.Size() >= maxSeconds*wavSecond && text != "" {
		text += " [...]"
	}
	return text, nil
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // Find selected the program, and no argument is from a message.
	var out, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problem
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%s: %w: %.300s", filepath.Base(name), err, strings.TrimSpace(problem.String()))
	}
	return out.String(), nil
}

// The model writes sounds that are not words in this form, for example
// [BLANK_AUDIO] or (music).
var noise = regexp.MustCompile(`\[[^\]]*\]|\([^)]*\)|\*[^*]*\*|♪`)

func clean(s string) string {
	s = noise.ReplaceAllString(s, " ")
	if !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return "" // A silent recording gives a point only.
	}
	return strings.Join(strings.Fields(s), " ")
}
