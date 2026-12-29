package teams

import (
	"html"
	"regexp"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

var manyLines = regexp.MustCompile(`\n{3,}`)

// readText changes the HTML of Teams to plain text. The pictures in the text
// come back as addresses. mark gets the number of each mention, and puts a mark
// around its text.
func readText(contentType, content string, mark func(id, text string) string) (text string, pictures []string) {
	content = core.Unmarked(content)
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
				b.WriteString(mark(attribute(n, "id"), "@"+strings.TrimPrefix(textOf(n), "@")))
				return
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

func textOf(n *xhtml.Node) string {
	if n.Type == xhtml.TextNode {
		return strings.ReplaceAll(n.Data, "\u00a0", " ")
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(textOf(c))
	}
	return b.String()
}

func attribute(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func escape(s string) string {
	return strings.ReplaceAll(html.EscapeString(s), "\n", "<br>")
}

// writeText changes a text to the HTML of Teams. A mention has only its number
// there. The request holds the persons.
func writeText(s string, mentions []connector.Mention) string {
	return core.WriteParts(s, connector.Parts(mentions), escape, func(i int, old string) string {
		return `<at id="` + strconv.Itoa(i) + `">` + escape(strings.TrimPrefix(old, "@")) + "</at>"
	})
}

// old holds the names of the first reactions of Teams.
var old = map[string]string{"like": "👍", "heart": "❤️", "laugh": "😆", "surprised": "😮", "sad": "😢", "angry": "😠"}

func emojiOf(kind string) string {
	if e, ok := old[kind]; ok {
		return e
	}
	return kind
}
