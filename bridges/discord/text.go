package main

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

const onlyThere = "[This message is only on Discord]"

// mark is a mention, an emoji of a server, or a time in a text.
var mark = regexp.MustCompile(`<(@[!&]?|#|a?:\w+:|t:)(\d+)(?::\w)?>|@everyone|@here`)

// readText returns the text of a message for the user.
func (d *directory) readText(m message) (string, []connector.Mention) {
	d.meet(m.Mentions...)
	var mentions []connector.Mention
	mention := func(x connector.Mention, name string) string {
		mentions = append(mentions, x)
		return core.Mark(len(mentions)-1, "@"+name)
	}
	d.mu.Lock()
	text := mark.ReplaceAllStringFunc(core.Unmarked(describe(m.content)), func(found string) string {
		parts := mark.FindStringSubmatch(found)
		switch kind, id := parts[1], parts[2]; kind {
		case "":
			if !m.MentionEveryone {
				return found
			}
			return mention(connector.Mention{Everyone: true}, found[1:])
		case "@", "@!":
			return mention(connector.Mention{Address: id, Owner: id == d.me}, d.people[id].name())
		case "@&":
			return "@" + cmp.Or(d.roles[id], "role")
		case "#":
			return "#" + cmp.Or(d.channels[id].Name, "channel")
		case "t:":
			seconds, _ := strconv.ParseInt(id, 10, 64)
			return time.Unix(seconds, 0).UTC().Format("2006-01-02 15:04 UTC")
		default:
			return strings.TrimPrefix(kind, "a")
		}
	})
	d.mu.Unlock()
	return connector.PlaceMentions(text, mentions)
}

// describe returns the text of a message, with a line for each part that Tutti
// cannot show.
func describe(c content) string {
	lines := []string{c.Content}
	for _, s := range c.Stickers {
		lines = append(lines, "[Sticker: "+s.Name+"]")
	}
	if c.Poll != nil {
		lines = append(lines, "[Poll: "+c.Poll.Question.Text+"]")
	}
	if c.Content == "" { // Below a text, these are only the previews of its links.
		for _, e := range c.Embeds {
			lines = append(lines, e.Title, e.Description, e.URL)
		}
	}
	lines = slices.DeleteFunc(lines, func(line string) bool { return line == "" })
	if len(lines) == 0 && len(c.Attachments) == 0 {
		return onlyThere
	}
	return strings.Join(lines, "\n")
}

func readFiles(c content) []connector.File {
	var out []connector.File
	for _, a := range c.Attachments {
		out = append(out, connector.File{
			Name: a.Filename, MediaType: cmp.Or(a.Type, "application/octet-stream"), Size: a.Size, Remote: a.URL,
			Voice: c.Flags&voiceFlag != 0, Duration: time.Duration(a.Seconds * float64(time.Second)),
		})
	}
	return out
}

// text is what a person writes, and who gets a notification for it.
type text struct {
	Content string  `json:"content"`
	Allowed allowed `json:"allowed_mentions"`
}

// allowed names the mentions of a text. Without it, Discord also takes an
// "@everyone" that another person wrote.
type allowed struct {
	Parse   []string `json:"parse"`
	Users   []string `json:"users"`
	Replied bool     `json:"replied_user"` // The author of the question.
}

// writeText returns a text with the mentions of Discord. They have the ID of the
// person, so the name of a contact stays in Tutti.
func writeText(body string, mentions []connector.Mention) text {
	who := allowed{Parse: []string{}, Users: []string{}, Replied: true}
	content, _ := connector.ReplaceMentions(body, mentions, func(i int, _ string) string {
		if mentions[i].Everyone {
			who.Parse = []string{"everyone"}
			return "@everyone"
		}
		id := mentions[i].Address
		if !slices.Contains(who.Users, id) { // Discord refuses an ID that is there two times.
			who.Users = append(who.Users, id)
		}
		return "<@" + id + ">"
	})
	return text{content, who}
}
