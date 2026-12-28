package email

import (
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const maxText = 60 << 10

// clean makes text safe for the database, and limits its size.
func clean(s string) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if len(s) > maxText {
		s = strings.ToValidUTF8(s[:maxText], "") + "\n[The rest is only in your mail program.]"
	}
	return strings.TrimSpace(s)
}

var (
	quoteIntro = regexp.MustCompile(`(?i)^(on|le|am|el|il)\b.{5,300}(wrote|a écrit|schrieb|escribió|ha scritto)\s*:$`)
	outlook    = regexp.MustCompile(`(?i)^-{3,}\s*(original message|message d'origine|message d’origine)\s*-{3,}$`)
)

// withoutQuote removes the copy of the earlier message at the end of a reply.
// The chat shows the earlier message already. It removes nothing when the
// person wrote below or between the quoted lines.
func withoutQuote(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if outlook.MatchString(strings.TrimSpace(line)) {
			return orAll(lines[:i], s)
		}
	}
	end := len(lines)
	for end > 0 && isQuoteOrEmpty(lines[end-1]) {
		end--
	}
	if !slices.ContainsFunc(lines[end:], func(l string) bool { return strings.HasPrefix(l, ">") }) {
		return s
	}
	// A mail program can break the introduction into two or three lines.
	for n := 1; n <= 3 && n <= end; n++ {
		if quoteIntro.MatchString(strings.Join(strings.Fields(strings.Join(lines[end-n:end], " ")), " ")) {
			return orAll(lines[:end-n], s)
		}
	}
	return s
}

func isQuoteOrEmpty(line string) bool {
	return strings.HasPrefix(line, ">") || strings.TrimSpace(line) == ""
}

func orAll(lines []string, all string) string {
	if short := strings.TrimSpace(strings.Join(lines, "\n")); short != "" {
		return short
	}
	return all
}

var (
	spaces     = regexp.MustCompile(`[ \t\r\n\p{Zs}]+`)
	emptyLines = regexp.MustCompile(`\n[ \n]*\n`)
)

// textOf changes an HTML mail to text.
func textOf(source string) string {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return ""
	}
	var b strings.Builder
	writeText(&b, doc)
	lines := strings.Split(b.String(), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.TrimSpace(emptyLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

func writeText(b *strings.Builder, n *html.Node) {
	block := false
	switch n.Type {
	case html.TextNode:
		b.WriteString(spaces.ReplaceAllString(n.Data, " "))
		return
	case html.ElementNode:
		switch n.DataAtom {
		case atom.Script, atom.Style, atom.Head, atom.Title:
			return
		case atom.Br:
			b.WriteString("\n")
			return
		case atom.Li:
			b.WriteString("\n- ")
		case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.Ul, atom.Ol, atom.Table, atom.Blockquote:
			b.WriteString("\n\n")
			block = true
		case atom.Div, atom.Tr, atom.Section, atom.Pre:
			b.WriteString("\n")
			block = true
		}
		if isQuote(n) {
			return
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		writeText(b, c)
	}
	if n.DataAtom == atom.A {
		// The text of a link can lie about its target, so show the target.
		if href := attribute(n, "href"); strings.HasPrefix(href, "http") && !strings.HasSuffix(b.String(), href) {
			b.WriteString(" (" + href + ")")
		}
	}
	if block {
		b.WriteString("\n")
	}
}

func isQuote(n *html.Node) bool {
	return slices.Contains(strings.Fields(attribute(n, "class")), "gmail_quote") ||
		(n.DataAtom == atom.Blockquote && attribute(n, "type") == "cite")
}

func attribute(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}
