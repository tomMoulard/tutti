package telegram

import (
	"strconv"
	"strings"

	"github.com/gotd/td/tg"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// readMentions returns the persons that a text names. Telegram names a person
// with "@username", or with any text for a person that has no username.
func (c *Connector) readMentions(m *tg.Message) []connector.Mention {
	var out []connector.Mention
	for _, e := range m.Entities {
		part := core.Part{Start: e.GetOffset(), Length: e.GetLength()}
		id := int64(0)
		switch e := e.(type) {
		case *tg.MessageEntityMentionName:
			id = e.UserID
		case *tg.MessageEntityMention:
			id = c.userNamed(strings.TrimPrefix(core.TextAt(m.Message, part), "@"))
		}
		if id != 0 {
			out = append(out, connector.Mention{Part: part, Address: strconv.FormatInt(id, 10), Owner: id == c.self})
		}
	}
	return out
}

func (c *Connector) userNamed(username string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, u := range c.users {
		if username != "" && strings.EqualFold(u.Username, username) {
			return id
		}
	}
	return 0
}

// writeMentions makes a link to each person. A person without a key stays a
// name in the text.
func (c *Connector) writeMentions(mentions []connector.Mention) []tg.MessageEntityClass {
	var out []tg.MessageEntityClass
	for _, m := range mentions {
		p, err := c.peer(userPrefix + m.Address)
		if u, ok := p.(*tg.InputPeerUser); err == nil && ok {
			out = append(out, &tg.InputMessageEntityMentionName{
				Offset: m.Start, Length: m.Length, UserID: &tg.InputUser{UserID: u.UserID, AccessHash: u.AccessHash},
			})
		}
	}
	return out
}
