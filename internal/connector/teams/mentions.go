package teams

import (
	"slices"
	"strconv"
	"strings"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// text returns the plain text of a message, its pictures, and its mentions.
func (c *Connector) text(m message) (string, []string, []connector.Mention) {
	var mentions []connector.Mention
	text, pictures := readText(m.Body.ContentType, m.Body.Content, func(id, text string) string {
		i := slices.IndexFunc(m.Mentions, func(x mention) bool { return strconv.Itoa(x.ID) == id })
		if i < 0 {
			return text
		}
		switch who := m.Mentions[i].Mentioned; {
		case who.User != nil:
			mentions = append(mentions, connector.Mention{Address: who.User.ID, Owner: who.User.ID == c.me.ID})
		case who.Conversation != nil:
			mentions = append(mentions, connector.Mention{Everyone: true})
		default:
			return text // For example a robot.
		}
		return core.Mark(len(mentions)-1, text)
	})
	text, mentions = connector.PlaceMentions(text, mentions)
	return text, pictures, joinNames(text, mentions)
}

// joinNames makes one mention of the words of one name, because Teams can write
// "Alice Martin" as two mentions.
func joinNames(text string, mentions []connector.Mention) []connector.Mention {
	var out []connector.Mention
	for _, m := range mentions {
		if n := len(out) - 1; n >= 0 && m.Address != "" && out[n].Address == m.Address &&
			core.TextAt(text, core.Part{Start: out[n].End(), Length: m.Start - out[n].End()}) == " " {
			out[n].Length = m.End() - out[n].Start
			continue
		}
		out = append(out, m)
	}
	return out
}

func writeMentions(chat, text string, mentions []connector.Mention) []mention {
	out := make([]mention, len(mentions))
	for i, x := range mentions {
		out[i].ID, out[i].Text = i, strings.TrimPrefix(core.TextAt(text, x.Part), "@")
		if x.Everyone {
			out[i].Mentioned.Conversation = &conversation{ID: chat, Name: out[i].Text, Kind: "chat"}
		} else {
			out[i].Mentioned.User = &person{ID: x.Address, Name: out[i].Text, Kind: "aadUser"}
		}
	}
	return out
}
