package core

import "testing"

func TestSafeLine(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"send a message: the network does not answer":           "send a message: the network does not answer",
		`refused "See you at 8" for +33 6 12 34 56 78`:          "refused … for …",
		"login of anna@example.com: 401 Unauthorized":           "login of …: 401 Unauthorized",
		"dial tcp 10.0.0.1:443: refused after 3 tries":          "dial tcp 10.0.0.1:443: refused after 3 tries",
		"a “long secret text” and `code`, sent to 0612345678":   "a … and …, sent to …",
		"error=anna@example.com does not exist, status 404 now": "error=… does not exist, status 404 now",
	} {
		if got := SafeLine(line); got != want {
			t.Errorf("%s:\n got %q\nwant %q", line, got, want)
		}
	}
}
