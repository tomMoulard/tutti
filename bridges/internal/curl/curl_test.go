package curl

import (
	"slices"
	"strings"
	"testing"
)

const copied = `curl 'https://example.com/web/config' \
  -H 'accept: */*' \
  -b 'SID=a; HSID="b"' --compressed`

func TestRead(t *testing.T) {
	t.Parallel()
	firefox := strings.NewReplacer("-b '", "-H 'Cookie: ").Replace(copied)
	for name, command := range map[string]string{"Chrome": copied, "Firefox": firefox, "one line": strings.ReplaceAll(copied, "\n", "")} {
		h, ok := Read(command, "example.com")
		if !ok || h.Get("Accept") != "*/*" || h.Get("Cookie") != `SID=a; HSID="b"` {
			t.Errorf("%s = %v, %v", name, h, ok)
		}
	}
	for name, command := range map[string]string{
		"nothing": "", "no command": "SID=a b", "a different site": strings.Replace(copied, "example.com", "example.org", 1),
		"no address": "curl -b", "a wrong address": "curl 'https://%'",
	} {
		if _, ok := Read(command, "example.com"); ok {
			t.Errorf("%s works", name)
		}
	}
}

func TestCookies(t *testing.T) {
	t.Parallel()
	h, _ := Read(copied, "example.com")
	if got := Cookies(h); len(got) != 2 || got["SID"] != "a" || got["HSID"] != "b" {
		t.Errorf("cookies = %v", got)
	}
}

func TestSplit(t *testing.T) {
	t.Parallel()
	got := split(`a 'b c' "d \"e\" \f" $'g\'h\ni' j\k ''`)
	if want := []string{"a", "b c", `d "e" \f`, "g'h\ni", "jk", ""}; !slices.Equal(got, want) {
		t.Errorf("split = %q, not %q", got, want)
	}
}
