package secret

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSealSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "key")
	first, err := LoadBox(path)
	if err != nil {
		t.Fatal(err)
	}
	sealed := first.Seal("sk-123", "me")
	if bytes.Contains(sealed, []byte("sk-123")) {
		t.Error("the value is readable")
	}
	second, err := LoadBox(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := second.Open(sealed, "me"); err != nil || got != "sk-123" {
		t.Errorf("Open = %q, %v", got, err)
	}
	if _, err := second.Open(sealed, "other"); err == nil {
		t.Error("a different context opened the value")
	}
}

func TestDerive(t *testing.T) {
	box, err := NewBox(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, use := range []string{"a", "b", "a"} {
		key, err := box.Derive(use)
		if err != nil || len(key) != 32 {
			t.Fatalf("Derive = %x, %v", key, err)
		}
		keys[string(key)] = true
	}
	if len(keys) != 2 {
		t.Errorf("%d different keys, not 2", len(keys))
	}
}

func TestWrongKeyFile(t *testing.T) {
	dir := t.TempDir()
	short := filepath.Join(dir, "short")
	if err := os.WriteFile(short, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{short, dir, filepath.Join(short, "sub", "key")} {
		if _, err := LoadBox(path); err == nil {
			t.Errorf("%s works", path)
		}
	}
}
