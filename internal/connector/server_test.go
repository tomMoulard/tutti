package connector

import "testing"

func TestCleanServer(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"Example.com/path#part":    "https://example.com",
		"https://example.com:8443": "https://example.com:8443",
		"http://127.0.0.1:80/":     "http://127.0.0.1:80",
		"http://example.com":       "",
		"ftp://127.0.0.1":          "",
		"https://me@example.com":   "",
		"https://":                 "",
		"https://%zz":              "",
	} {
		if got, err := CleanServer(text, "chat.example.com"); got != want || (err == nil) != (want != "") {
			t.Errorf("CleanServer(%q) = %q, %v, want %q", text, got, err, want)
		}
	}
}
