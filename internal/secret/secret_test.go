package secret

import (
	"bytes"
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
