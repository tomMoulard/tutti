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
		"nothing": "", "no command": "SID a=b", "a different site": strings.Replace(copied, "example.com", "example.org", 1),
		"no address": "curl -b", "a wrong address": "curl 'https://%'",
	} {
		if _, ok := Read(command, "example.com"); ok {
			t.Errorf("%s works", name)
		}
	}
}

// An app of Tutti gives the cookies of its login window as headers.
func TestReadOfHeaders(t *testing.T) {
	t.Parallel()
	h, ok := Read("Cookie: SID=a:b; HSID=c\nUser-Agent: Mozilla/5.0 (Linux; wv)\n", "example.com")
	if !ok || h.Get("Cookie") != "SID=a:b; HSID=c" || h.Get("User-Agent") != "Mozilla/5.0 (Linux; wv)" {
		t.Errorf("headers = %v, %v", h, ok)
	}
	if h, ok := Read("SID=a:b; HSID=c"); !ok || h.Get("Cookie") != "SID=a:b; HSID=c" {
		t.Errorf("cookies without a name = %v, %v", h, ok)
	}
	if h, ok := Read("User-Agent: Mozilla/5.0"); ok {
		t.Errorf("headers without cookies = %v", h)
	}
}

// A browser on Windows also copies for the command prompt, with a ^ before each
// special character.
func TestReadOfTheCommandPrompt(t *testing.T) {
	t.Parallel()
	command := `curl ^"https://example.com/web/config?a=1^&b=2^" ^
  -H ^"accept: */*^" ^
  -b ^"SID=1^%^3Ab^^c; HSID=^\^"b^\^"^" ^
  --data-raw ^"^{^\^"a^\^":1^}^"`
	for name, text := range map[string]string{"lines": command, "Windows lines": strings.ReplaceAll(command, "\n", "\r\n"), "one line": strings.ReplaceAll(command, "\n", "")} {
		h, ok := Read(text, "example.com")
		if !ok || h.Get("Accept") != "*/*" || h.Get("Cookie") != `SID=1%3Ab^c; HSID="b"` {
			t.Errorf("%s = %v, %v", name, h, ok)
		}
	}
	if h, _ := Read(`curl 'https://example.com' -b 'SID=a^b'`, "example.com"); h.Get("Cookie") != "SID=a^b" {
		t.Errorf("a cookie with a caret = %v", h)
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
