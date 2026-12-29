package transcribe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func program(t *testing.T) *Program {
	t.Helper()
	dir, err := filepath.Abs("../hubtest/voice")
	if err != nil {
		t.Fatal(err)
	}
	return New(filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "whisper-cli"), "model")
}

func TestText(t *testing.T) {
	t.Parallel()
	p := program(t)
	for in, want := range map[string]string{
		"sound":                      "I am at the door, which floor is it?",
		"words: *sighs* (music) ♪ .": "",
		"words:one":                  "one",
		"words:long" + strings.Repeat("\x00", maxSeconds*wavSecond): "long [...]",
	} {
		if got, err := p.Text(t.Context(), []byte(in)); got != want || err != nil {
			t.Errorf("%.20q = %q, %v", in, got, err)
		}
	}
	if _, err := p.Text(t.Context(), []byte("damaged")); !errors.Is(err, ErrUnreadable) {
		t.Errorf("a damaged file = %v", err)
	}
	if _, err := p.Text(t.Context(), []byte("broken")); err == nil || !strings.Contains(err.Error(), "no memory") {
		t.Errorf("a problem of the program = %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if _, err := p.Text(ctx, []byte("slow")); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a slow program = %v", err)
	}
	if _, err := p.Text(ctx, []byte("sound")); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a stopped request = %v", err)
	}
}

func TestWait(t *testing.T) {
	t.Parallel()
	p := program(t)
	done, err := p.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Wait(ctx); err == nil {
		t.Error("two recordings at the same time")
	}
	done()
	if done, err = p.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	done()
}

func TestFind(t *testing.T) {
	model := filepath.Join(t.TempDir(), "model")
	t.Setenv("PATH", program(t).ffmpeg[:len(program(t).ffmpeg)-len("/ffmpeg")])
	if Find("") != nil || Find(model) != nil {
		t.Error("found without a model")
	}
	if err := os.WriteFile(model, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if Find(model) == nil {
		t.Error("the programs are missing")
	}
	t.Setenv("PATH", t.TempDir())
	if Find(model) != nil {
		t.Error("found without the programs")
	}
}
