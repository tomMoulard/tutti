package slack

import (
	"cmp"
	"regexp"
	"strings"

	"github.com/kyokomi/emoji/v2"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// special is a mention or a link in the text of Slack: <@U1>, <#C1|general>,
// <!here>, or <https://example.com|text>.
var special = regexp.MustCompile(`<([^<>|]+)(?:\|([^<>]*))?>`)

var emojiCode = regexp.MustCompile(`:[a-z0-9_+'-]+:`)

var (
	entities = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&")
	escapes  = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
)

// readText changes the text of Slack to plain text. name gives the name of a
// person.
func readText(s string, name func(id string) string) (string, []connector.Mention) {
	var mentions []connector.Mention
	mark := func(m connector.Mention, text string) string {
		mentions = append(mentions, m)
		return core.Mark(len(mentions)-1, text)
	}
	s = core.Unmarked(s)
	s = special.ReplaceAllStringFunc(s, func(m string) string {
		parts := special.FindStringSubmatch(m)
		target, label := parts[1], parts[2]
		switch target[0] {
		case '@':
			return mark(connector.Mention{Address: target[1:]}, "@"+name(target[1:]))
		case '#':
			return "#" + label
		case '!':
			word, _, _ := strings.Cut(target[1:], "^")
			if word == "channel" || word == "here" || word == "everyone" {
				return mark(connector.Mention{Everyone: true}, "@"+word)
			}
			if id, ok := strings.CutPrefix(target, "!subteam^"); ok {
				return mark(connector.Mention{Group: id}, "@"+strings.TrimPrefix(cmp.Or(label, "group"), "@"))
			}
			if label != "" {
				return label
			}
			return "@" + word
		}
		if label == "" || strings.Contains(target, label) {
			return strings.TrimPrefix(target, "mailto:")
		}
		return label + " (" + target + ")"
	})
	s = emojiCode.ReplaceAllStringFunc(s, func(code string) string {
		if e, ok := emoji.CodeMap()[code]; ok {
			return strings.TrimSpace(e)
		}
		return code
	})
	return connector.PlaceMentions(entities.Replace(s), mentions)
}

func writeText(s string, mentions []connector.Mention) string {
	return core.WriteParts(s, connector.Parts(mentions), escapes.Replace, func(i int, _ string) string {
		if mentions[i].Everyone {
			return "<!channel>"
		}
		if group := mentions[i].Group; group != "" {
			return "<!subteam^" + escapes.Replace(group) + ">"
		}
		return "<@" + escapes.Replace(mentions[i].Address) + ">"
	})
}

// emojiOf changes the name of a reaction to an emoji. An emoji that a company
// made has no other form, so it keeps its name.
func emojiOf(name string) string {
	base, _, _ := strings.Cut(name, "::")
	if e, ok := emoji.CodeMap()[":"+base+":"]; ok {
		return strings.TrimSpace(e)
	}
	return ":" + name + ":"
}

// names holds the name that Slack uses, where the library has more than one.
var names = map[string]string{"👍": "+1", "👎": "-1", "❤️": "heart", "❤": "heart", "😂": "joy", "🎉": "tada", "🙏": "pray", "😮": "open_mouth", "😢": "cry"}

func nameOf(e string) string {
	if n, ok := names[e]; ok {
		return n
	}
	for _, form := range []string{e, e + "\ufe0f", strings.TrimSuffix(e, "\ufe0f")} {
		if codes := emoji.RevCodeMap()[form]; len(codes) > 0 {
			return strings.Trim(codes[0], ":")
		}
	}
	return strings.Trim(e, ":")
}
