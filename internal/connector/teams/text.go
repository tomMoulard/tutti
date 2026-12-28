package teams

import (
	"html"
	"regexp"
	"strings"

	xhtml "golang.org/x/net/html"
)

var manyLines = regexp.MustCompile(`\n{3,}`)

// readText changes the HTML of Teams to plain text. The pictures in the text
// come back as addresses.
func readText(contentType, content string) (text string, pictures []string) {
	if contentType != "html" {
		return strings.TrimSpace(content), nil
	}
	root, err := xhtml.Parse(strings.NewReader(content))
	if err != nil {
		return strings.TrimSpace(content), nil
	}
	var b strings.Builder
	line := func() {
		if s := b.String(); s != "" && !strings.HasSuffix(s, "\n") {
			b.WriteString("\n")
		}
	}
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		block := false
		if n.Type == xhtml.TextNode {
			b.WriteString(strings.ReplaceAll(n.Data, "\u00a0", " "))
		}
		if n.Type == xhtml.ElementNode {
			switch n.Data {
			case "br":
				b.WriteString("\n")
			case "p", "div", "ul", "ol", "blockquote", "pre", "tr", "h1", "h2", "h3":
				block = true
				line()
			case "li":
				block = true
				line()
				b.WriteString("- ")
			case "at":
				b.WriteString("@")
			case "emoji":
				b.WriteString(attribute(n, "alt"))
			case "img":
				if src := attribute(n, "src"); strings.Contains(src, "/hostedContents/") {
					pictures = append(pictures, src)
				} else {
					b.WriteString(attribute(n, "alt"))
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if block {
			line()
		}
		if n.Type == xhtml.ElementNode && n.Data == "a" {
			// Teams shortens the text of a link, so give the complete address.
			if href := attribute(n, "href"); href != "" && !strings.HasSuffix(b.String(), href) {
				b.WriteString(" (" + href + ")")
			}
		}
	}
	walk(root)
	return strings.TrimSpace(manyLines.ReplaceAllString(b.String(), "\n\n")), pictures
}

func attribute(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func writeText(s string) string {
	return strings.ReplaceAll(html.EscapeString(s), "\n", "<br>")
}

// old holds the names of the first reactions of Teams.
var old = map[string]string{"like": "👍", "heart": "❤️", "laugh": "😆", "surprised": "😮", "sad": "😢", "angry": "😠"}

func emojiOf(kind string) string {
	if e, ok := old[kind]; ok {
		return e
	}
	return kind
}
