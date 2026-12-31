package webpush

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The Android app reads what Encrypt writes. apps/android/src/app/tutti/Secret.java
// uses nothing of Android, so the Java of this computer runs it.
func TestTheAndroidAppReadsIt(t *testing.T) {
	t.Parallel()
	const app = "../../apps/android"
	classes := t.TempDir()
	compile := exec.CommandContext(t.Context(), "javac", "-d", classes, //nolint:gosec // The paths are of this test.
		filepath.Join(app, "src/app/tutti/Secret.java"), filepath.Join(app, "test/SecretTest.java"))
	if out, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("the Android app needs a JDK: %v\n%s", err, out)
	}
	testPhone(t, exec.CommandContext(t.Context(), "java", "-cp", classes, "app.tutti.SecretTest")) //nolint:gosec // As before.
}

// The iPhone app reads it too.
func TestTheIPhoneAppReadsIt(t *testing.T) {
	t.Parallel()
	testPhone(t, iPhone(t, "ios/test/main.swift", "apple/shared/Secret.swift"))
}

// While Tutti is open, the iPhone app shows a notification only when the user asked for a test.
func TestTheIPhoneShowsATest(t *testing.T) {
	t.Parallel()
	phone := iPhone(t, "ios/test/notice/main.swift", "ios/Notice/Notice.swift", "apple/shared/Notices.swift", "apple/shared/Secret.swift")
	phone.Stdin = strings.NewReader(`{"title":"Bob","body":"","target":"","silent":false}
{"title":"Tutti","body":"","target":"","silent":false,"test":true}`)
	out, err := phone.Output()
	if want := "Bob false\nTutti true\n"; err != nil || string(out) != want {
		t.Errorf("the phone shows %q, not %q: %v", out, want, err)
	}
}

// iPhone compiles a program from files of the iPhone app. Only a Mac can do it.
func iPhone(t *testing.T, files ...string) *exec.Cmd {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("this needs a Mac")
	}
	program := filepath.Join(t.TempDir(), "phone")
	args := []string{"-o", program}
	for _, file := range files {
		args = append(args, filepath.Join("../../apps", file))
	}
	if out, err := exec.CommandContext(t.Context(), "swiftc", args...).CombinedOutput(); err != nil { //nolint:gosec // The paths are of this test.
		t.Fatalf("the iPhone app needs the command line tools of Xcode: %v\n%s", err, out)
	}
	return exec.CommandContext(t.Context(), program) //nolint:gosec // As before.
}

// testPhone encrypts texts for a phone that prints what it reads.
func testPhone(t *testing.T, phone *exec.Cmd) {
	t.Helper()
	in, err := phone.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := phone.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := phone.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(stdout)
	next := func() string {
		t.Helper()
		if !lines.Scan() {
			t.Fatalf("the phone stopped: %v", lines.Err())
		}
		return lines.Text()
	}
	bytes := func(s string) []byte {
		t.Helper()
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	d := Device{Endpoint: "https://push.example/1", Key: bytes(next()), Auth: bytes(next())}
	if err := d.Check(); err != nil {
		t.Fatal(err)
	}
	give := func(body []byte) string {
		t.Helper()
		if _, err := fmt.Fprintln(in, base64.StdEncoding.EncodeToString(body)); err != nil {
			t.Fatal(err)
		}
		return next()
	}
	for _, text := range []string{"", `{"title":"Zoé 🎉"}`, string(make([]byte, 2900))} {
		body, err := Encrypt(d, []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if got := give(body); got != base64.StdEncoding.EncodeToString([]byte(text)) {
			t.Errorf("the phone reads %q, not %q", got, text)
		}
		body[len(body)-1] ^= 1
		if got := give(body); got != "error" {
			t.Errorf("the phone reads a changed text: %q", got)
		}
	}
	if got := give([]byte("short")); got != "error" {
		t.Errorf("the phone reads %q", got)
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}
	if err := phone.Wait(); err != nil {
		t.Error(err)
	}
}
