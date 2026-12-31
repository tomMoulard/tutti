package curl

import (
	"maps"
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

func TestSession(t *testing.T) {
	t.Parallel()
	read := func(text string) (map[string]string, error) {
		return Session(text, []string{"SID"}, []string{"HSID", "NID"}, "www.example.com", "example.com")
	}
	header := `SID=a; HSID="b"; other=c`
	for name, text := range map[string]string{
		"a command": copied, "a header": "Cookie: " + header, "a header in small letters": "cookie:" + header, "the text of a header": " " + header + "\n",
	} {
		if got, err := read(text); err != nil || !maps.Equal(got, map[string]string{"SID": "a", "HSID": "b"}) {
			t.Errorf("%s = %v, %v", name, got, err)
		}
	}
	for text, want := range map[string]string{
		"": "www.example.com", "hello": "www.example.com", "curl 'https://example.org/' -b 'SID=a'": "www.example.com", "a b=c": "www.example.com",
		"HSID=b": "no session", "SID=": "no session",
	} {
		if got, err := read(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q = %v, %v", text, got, err)
		}
	}
}

func TestSplit(t *testing.T) {
	t.Parallel()
	got := split(`a 'b c' "d \"e\" \f" $'g\'h\ni' j\k ''`)
	if want := []string{"a", "b c", `d "e" \f`, "g'h\ni", "jk", ""}; !slices.Equal(got, want) {
		t.Errorf("split = %q, not %q", got, want)
	}
}
