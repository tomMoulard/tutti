package contacts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// helper builds an app that writes a fixed answer in place of real contacts.
func helper(t *testing.T, answer string) string {
	t.Helper()
	app := filepath.Join(t.TempDir(), "Helper.app")
	bin := filepath.Join(app, "Contents", "MacOS")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>run</string>
<key>CFBundleIdentifier</key><string>app.tutti.test</string><key>CFBundlePackageType</key><string>APPL</string><key>LSUIElement</key><true/></dict></plist>`
	script := "#!/bin/sh\nprintf '%s' '" + answer + "' > \"$1\"\n"
	for path, content := range map[string]string{filepath.Join(app, "Contents", "Info.plist"): plist, filepath.Join(bin, "run"): script} {
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return app
}

// The user can write in a different program during a read without a question.
func TestQuietMacStaysBehind(t *testing.T) {
	real := opener
	t.Cleanup(func() { opener = real })
	opener = filepath.Join(t.TempDir(), "open")
	script := `#!/bin/sh
place=front
while [ "$1" != --args ]; do [ "$1" = -g ] && place=behind; shift; done
printf '{"region":"%s"}' $place > "$2"
`
	if err := os.WriteFile(opener, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for asks, want := range map[bool]string{true: "front", false: "behind"} {
		book, err := Mac(t.TempDir())(t.Context(), asks)
		if err != nil || book.Region != want {
			t.Errorf("with the question %v: %q, %v", asks, book.Region, err)
		}
	}
}

func TestMac(t *testing.T) {
	if runtime.GOOS != "darwin" { // The arguments are: the options, -a app --args file, and maybe quiet.
		opener = filepath.Join(t.TempDir(), "open")
		if err := os.WriteFile(opener, []byte("#!/bin/sh\nwhile [ \"$1\" != -a ]; do shift; done; app=$2; shift 3; exec \"$app/Contents/MacOS/run\" \"$@\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	book, err := Mac(helper(t, `{"region":"FR","contacts":[{"name":"Zoé","phones":["06"],"emails":[]}],"denied":false,"error":""}`))(t.Context(), true)
	if err != nil || book.Region != "FR" || len(book.Contacts) != 1 || book.Contacts[0].Name != "Zoé" {
		t.Errorf("book = %+v, %v", book, err)
	}
	if _, err := Mac(helper(t, `{"region":"FR","contacts":[],"denied":true,"error":"no"}`))(t.Context(), true); !errors.Is(err, ErrDenied) {
		t.Errorf("error = %v, want ErrDenied", err)
	}
	if _, err := Mac(helper(t, `{"denied":false,"error":"broken"}`))(t.Context(), true); err == nil || err.Error() != "broken" {
		t.Errorf("error = %v, want broken", err)
	}
	// The helper gets the wish for a question, and answers with it.
	for asks, want := range map[bool]string{true: "asks", false: "quiet"} {
		book, err := Mac(helper(t, `{"region":"'"${2:-asks}"'"}`))(t.Context(), asks)
		if err != nil || book.Region != want {
			t.Errorf("with the question %v: %q, %v", asks, book.Region, err)
		}
	}
	if _, err := Mac(helper(t, `[`))(t.Context(), true); err == nil {
		t.Error("an answer that is not valid works")
	}
	broken := helper(t, "")
	if err := os.WriteFile(filepath.Join(broken, "Contents", "MacOS", "run"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Mac(broken)(t.Context(), true); err == nil {
		t.Error("no answer works")
	}
	if err := os.RemoveAll(filepath.Join(broken, "Contents")); err != nil {
		t.Fatal(err)
	}
	if _, err := Mac(broken)(t.Context(), true); err == nil || !strings.Contains(err.Error(), "cannot start") {
		t.Errorf("a broken app = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Mac(helper(t, "{}"))(ctx, true); err == nil || !strings.Contains(err.Error(), "nobody answered") {
		t.Errorf("a cancelled question = %v", err)
	}
	if Mac(filepath.Join(t.TempDir(), "missing.app")) != nil {
		t.Error("a missing app gives a reader")
	}
}
