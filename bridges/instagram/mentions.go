package main

import (
	"cmp"
	"slices"
	"strconv"

	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// readMentions returns the persons that a text names. Instagram writes their
// user names, and "@everyone" for all the members.
func (g *instagram) readMentions(all slidetypes.MentionList) []connector.Mention {
	var out []connector.Mention
	for _, m := range all {
		x := connector.Mention{Part: core.Part{Start: m.Offset, Length: m.Length}}
		if m.ProfileRangeType == slidetypes.ProfileRangeTypeThread {
			x.Everyone = true
		} else {
			x.Address, x.Owner = strconv.FormatInt(m.UserFBID, 10), m.UserFBID == g.me
		}
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b connector.Mention) int { return cmp.Compare(a.Start, b.Start) })
	return out
}

func addMentions(r *slidetypes.SendTextRequest, chat int64, mentions []connector.Mention) {
	for _, m := range mentions {
		if m.Everyone {
			r.Commands = append(r.Commands, slidetypes.InputCommand{Offset: m.Start, Length: m.Length, Type: "EVERYONE", UserOrThreadFBID: chat})
			continue
		}
		id, err := strconv.ParseInt(m.Address, 10, 64)
		if err != nil {
			continue // The name stays a text.
		}
		r.Mentions = append(r.Mentions, slidetypes.InputMention{Offset: m.Start, Length: m.Length, FBID: id})
		r.MentionedUserIDs = append(r.MentionedUserIDs, m.Address)
	}
}
