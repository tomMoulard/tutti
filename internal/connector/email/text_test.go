package email

import (
	"errors"
	"testing"
)

func TestWithoutQuote(t *testing.T) {
	for name, c := range map[string][2]string{
		"no quote":        {"Hello\n\nTom", "Hello\n\nTom"},
		"english":         {"Yes\n\nOn Mon, Jan 5, 2026 at 9:00, Tom <a@b.c> wrote:\n\n> Hi\n>\n> Tom\n", "Yes"},
		"french, 2 lines": {"Oui\n\nLe lun. 5 janv. 2026 à 09:00, Tom Example <a@b.c>\na écrit :\n> Salut", "Oui"},
		"outlook":         {"Yes\n\n-----Original Message-----\nFrom: Tom\nHi", "Yes"},
		"answers inside":  {"On Monday, Tom wrote:\n> Coffee?\nYes\n> Tea?\nNo", "On Monday, Tom wrote:\n> Coffee?\nYes\n> Tea?\nNo"},
		"a real citation": {"As he said:\n> To be", "As he said:\n> To be"},
		"only a quote":    {"On Monday, Tom wrote:\n> Hi", "On Monday, Tom wrote:\n> Hi"},
	} {
		if got := withoutQuote(c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", name, got, c[1])
		}
	}
}

func TestTextOf(t *testing.T) {
	for in, want := range map[string]string{
		"<p>One</p><p>Two<br>Three</p>":                              "One\n\nTwo\nThree",
		"<ul><li>A</li><li>B</li></ul>":                              "- A\n- B",
		`<div>Yes</div><div class="gmail_quote">On Monday: Hi</div>`: "Yes",
		`<a href="https://a.example/x">https://a.example/x</a>`:      "https://a.example/x",
		`<a href="https://bad.example">https://bank.example</a>`:     "https://bank.example (https://bad.example)",
		"<script>x()</script><b>Hi</b>   there":                      "Hi there",
	} {
		if got := textOf(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

func TestClean(t *testing.T) {
	if got := clean("a\x00b\xff\r\nc"); got != "ab\nc" {
		t.Errorf("clean = %q", got)
	}
}

func TestPrepare(t *testing.T) {
	l, err := Prepare(t.Context(), Login{Address: " Tom@Gmail.com ", Password: "abcd efgh"})
	if err != nil || l.IMAP != "imap.gmail.com:993" || l.SMTP != "smtp.gmail.com:465" || l.Address != "tom@gmail.com" || l.Password != "abcdefgh" {
		t.Errorf("Prepare = %+v, %v", l, err)
	}
	if l, err := Prepare(t.Context(), Login{Address: "a@b.example", IMAP: "mail.b.example", SMTP: "mail.b.example:587"}); err != nil || l.IMAP != "mail.b.example:993" {
		t.Errorf("Prepare = %+v, %v", l, err)
	}
	for _, bad := range []Login{{Address: "tom"}, {Address: "a@outlook.com"}, {Address: "a@b.example", IMAP: "x"}, {Address: "a@b.example", IMAP: "http://x", SMTP: "x"}} {
		if _, err := Prepare(t.Context(), bad); err == nil {
			t.Errorf("Prepare(%+v) gives no error", bad)
		}
	}
}

func TestFromMX(t *testing.T) {
	if s, err := fromMX([]string{"ASPMX.L.GOOGLE.COM."}); err != nil || s != gmail {
		t.Errorf("google = %v, %v", s, err)
	}
	if _, err := fromMX([]string{"x.mail.protection.outlook.com."}); !errors.Is(err, errMicrosoft) {
		t.Errorf("microsoft = %v", err)
	}
	if _, err := fromMX([]string{"google.com.bad.example."}); !errors.Is(err, ErrUnknownServer) {
		t.Errorf("other = %v", err)
	}
}

func TestSecurity(t *testing.T) {
	for server, want := range map[string]security{
		"imap.example.com:993": implicitTLS, "smtp.example.com:587": startTLS, "imap.example.com:9999": implicitTLS,
		"localhost.example.com:1": implicitTLS, "127.0.0.1:1": plain,
	} {
		if got, _ := securityOf(server); got != want {
			t.Errorf("%s = %d, want %d", server, got, want)
		}
	}
}
