package zulip

import (
	"cmp"
	"fmt"
	"mime"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/kyokomi/emoji/v2"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

const uploads = "/user_uploads/"

var (
	// person is a mention in the text of Zulip: @**Name**, @**Name|5**, or the
	// silent @_**Name|5**.
	person = regexp.MustCompile(`@(_?)\*\*([^*|\n]*)(?:\|(\d+))?\*\*`)
	// people is a mention of a group of users: @*support*.
	people = regexp.MustCompile(`@_?\*([^*\n]+)\*`)
	// channel is a link: #**general**, #**general>topic**, #**general>topic@5**.
	channel   = regexp.MustCompile(`#\*\*([^*>\n]+)(?:>([^*\n]*?)(?:@\d+)?)?\*\*`)
	emojiCode = regexp.MustCompile(`:[a-z0-9_+'-]+:`)
	// attached is a link to a file of the server.
	attached = regexp.MustCompile(`!?\[([^\]\n]*)\]\((?:https?://[^/\s)]+)?(/user_uploads/[^)\s]+)\)`)
	// quoted is the start of an answer, as the app of Zulip writes it.
	quoted = regexp.MustCompile("^@_\\*\\*[^*\n]*\\*\\* \\[[^\\]\n]*\\]\\([^)\\s]*/near/(\\d+)\\):\n(`{3,})quote\n")
	// inName are the marks that end a link or a mention.
	inName = strings.NewReplacer("[", "(", "]", ")", "\n", " ", "*", "", "|", " ")
)

// everyone holds the names that call all the people of a stream or a topic.
var everyone = map[string]bool{"all": true, "everyone": true, "channel": true, "stream": true, "topic": true}

// content is the text of a message in its parts.
type content struct {
	// answers is the message in the quote at the start, and quote is this quote.
	answers int64
	quote   string
	body    string
	files   []connector.File
	links   []string // The files as they are in the text.
}

func split(raw string) content {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	out := content{body: raw}
	if m := quoted.FindStringSubmatch(raw); m != nil {
		// The end of the quote is a line with the same marks.
		if text, rest, ok := strings.Cut(raw[len(m[0]):], "\n"+m[2]); ok && (rest == "" || rest[0] == '\n') {
			out.answers, _ = strconv.ParseInt(m[1], 10, 64)
			out.quote, out.body = m[0]+text+"\n"+m[2]+"\n", rest
		}
	}
	out.body = strings.TrimSpace(attached.ReplaceAllStringFunc(out.body, func(link string) string {
		m := attached.FindStringSubmatch(link)
		name := m[1]
		if name == "" {
			name = path.Base(m[2])
			if plain, err := url.PathUnescape(name); err == nil {
				name = plain
			}
		}
		out.links = append(out.links, link)
		out.files = append(out.files, connector.File{
			Name: name, Remote: m[2], MediaType: cmp.Or(mime.TypeByExtension(path.Ext(m[2])), "application/octet-stream"),
		})
		return ""
	}))
	return out
}

func (c content) String() string {
	return c.quote + strings.TrimSpace(c.body+"\n"+strings.Join(c.links, "\n"))
}

// quoteOf is the start of an answer to a message.
func quoteOf(m message, link string) string {
	text := split(m.Content).String()
	marks := "```"
	for strings.Contains(text, marks) {
		marks += "`"
	}
	return fmt.Sprintf("@_**%s|%d** [said](%s):\n%squote\n%s\n%s\n", inName.Replace(m.SenderName), m.Sender, link, marks, text, marks)
}

// readText changes the text of Zulip to plain text. find gives the ID of a
// person from the name, and name gives the name from the ID.
func (c *Connector) readText(s string) (string, []connector.Mention) {
	var mentions []connector.Mention
	s = person.ReplaceAllStringFunc(core.Unmarked(s), func(text string) string {
		m := person.FindStringSubmatch(text)
		name := m[2]
		if m[3] == "" && everyone[name] {
			if m[1] != "" {
				return "@" + name
			}
			mentions = append(mentions, connector.Mention{Everyone: true})
			return core.Mark(len(mentions)-1, "@"+name)
		}
		id, _ := strconv.ParseInt(m[3], 10, 64)
		if id == 0 {
			id = c.idOf(name)
		}
		if name == "" {
			name = c.nameOf(id)
		}
		if id == 0 || m[1] != "" {
			return "@" + name
		}
		mentions = append(mentions, connector.Mention{Address: c.address(id), Owner: id == c.me()})
		return core.Mark(len(mentions)-1, "@"+name)
	})
	s = people.ReplaceAllString(s, "@$1")
	s = channel.ReplaceAllStringFunc(s, func(text string) string {
		m := channel.FindStringSubmatch(text)
		if m[2] == "" {
			return "#" + m[1]
		}
		return "#" + m[1] + " > " + m[2]
	})
	s = emojiCode.ReplaceAllStringFunc(s, func(code string) string {
		if e := c.emojiOf(strings.Trim(code, ":")); e != "" {
			return e
		}
		return code
	})
	return connector.PlaceMentions(s, mentions)
}

func (c *Connector) writeText(s string, mentions []connector.Mention) string {
	return core.WriteParts(s, connector.Parts(mentions), func(s string) string { return s }, func(i int, old string) string {
		if mentions[i].Everyone {
			return "@**all**"
		}
		id, err := c.idAt(mentions[i].Address)
		if err != nil {
			return old
		}
		return fmt.Sprintf("@**%s|%d**", inName.Replace(c.nameOf(id)), id)
	})
}

// fromCode changes the code of Zulip, such as "1f44d" or "1f1eb-1f1f7", to an
// emoji.
func fromCode(code string) string {
	var out strings.Builder
	for part := range strings.SplitSeq(code, "-") {
		r, err := strconv.ParseInt(part, 16, 32)
		if err != nil {
			return ""
		}
		out.WriteRune(rune(r))
	}
	// Zulip removes the mark that makes a sign a picture, for example in a heart.
	e := out.String()
	if _, ok := emoji.RevCodeMap()[e+"\ufe0f"]; ok {
		return e + "\ufe0f"
	}
	return e
}

func toCode(e string) string {
	var out []string
	for _, r := range e {
		if r != '\ufe0f' {
			out = append(out, fmt.Sprintf("%04x", r))
		}
	}
	return strings.Join(out, "-")
}

// emojiOf returns the emoji of a name, or nothing.
func (c *Connector) emojiOf(name string) string {
	c.mu.Lock()
	code := c.codes[name]
	c.mu.Unlock()
	if code != "" {
		return fromCode(code)
	}
	return strings.TrimSpace(emoji.CodeMap()[":"+name+":"])
}

// usual are the names that Zulip gives to the reactions of Tutti. They work
// when the server does not give its list.
var usual = map[string]string{"1f44d": "+1", "1f44e": "-1", "2764": "heart", "1f602": "joy", "1f389": "tada", "1f64f": "pray", "1f62e": "open_mouth", "1f622": "cry"}

// emojiName returns the name of an emoji. Zulip accepts its own names only.
func (c *Connector) emojiName(e string) string {
	code := toCode(e)
	c.mu.Lock()
	name := c.names[code]
	c.mu.Unlock()
	if name = cmp.Or(name, usual[code]); name != "" {
		return name
	}
	for _, form := range []string{e, e + "\ufe0f", strings.TrimSuffix(e, "\ufe0f")} {
		if codes := emoji.RevCodeMap()[form]; len(codes) > 0 {
			return strings.Trim(codes[0], ":")
		}
	}
	return strings.Trim(e, ":") // An emoji that the company made.
}
