package main

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// forAll is the text of a mention for all the members of a group.
const forAll = "@all"

// places returns each place of a word that is complete in a text.
func places(text, word string) []core.Part {
	var out []core.Part
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return out
		}
		start, end := from+i, from+i+len(word)
		if !strings.ContainsFunc(text[end:min(end+1, len(text))], func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			out = append(out, core.Part{Start: core.TextLength(text[:start]), Length: core.TextLength(word)})
		}
		from = end
	}
}

// readMentions writes the names of persons in a text, because WhatsApp has only
// the number or the hidden ID of a person there: "@33612345678".
func (w *whatsApp) readMentions(ctx context.Context, text string, info *waE2E.ContextInfo) (string, []connector.Mention) {
	var mentions []connector.Mention
	names := map[string]string{}
	me, hidden := w.phone.own()
	for _, id := range slices.Compact(slices.Sorted(slices.Values(info.GetMentionedJID()))) {
		jid, err := types.ParseJID(id)
		if err != nil || jid.IsEmpty() {
			continue
		}
		jid = jid.ToNonAD()
		who := w.contact(ctx, w.person(ctx, jid, types.EmptyJID), "")
		m := connector.Mention{Address: who.Address, Owner: jid == me || jid == hidden}
		names[m.Address] = who.Name
		for _, m.Part = range places(text, "@"+jid.User) {
			mentions = append(mentions, m)
		}
	}
	if info.GetNonJIDMentions() > 0 {
		for _, p := range places(text, forAll) {
			mentions = append(mentions, connector.Mention{Part: p, Everyone: true})
		}
	}
	slices.SortFunc(mentions, func(a, b connector.Mention) int { return cmp.Compare(a.Start, b.Start) })
	return connector.ReplaceMentions(text, mentions, func(i int, old string) string {
		if name := names[mentions[i].Address]; name != "" && !mentions[i].Owner {
			return "@" + name
		}
		return old
	})
}

// writeMentions changes the names in a text to the IDs that the group uses.
// The other phones show the name that they know.
func (w *whatsApp) writeMentions(ctx context.Context, chat types.JID, m connector.Outgoing, info *waE2E.ContextInfo) (string, *waE2E.ContextInfo, error) {
	if len(m.Mentions) == 0 {
		return m.Body, info, nil
	}
	if _, err := w.conversation(ctx, chat, ""); err != nil { // It reads the IDs.
		return "", nil, err
	}
	w.mu.Lock()
	ids := w.members[chat]
	w.mu.Unlock()
	if info == nil {
		info = &waE2E.ContextInfo{}
	}
	text, _ := core.ReplaceParts(m.Body, connector.Parts(m.Mentions), func(i int, old string) string {
		if m.Mentions[i].Everyone {
			info.NonJIDMentions = proto.Uint32(1)
			return forAll
		}
		jid, ok := ids[m.Mentions[i].Address]
		if !ok {
			return old // The person left the group.
		}
		if id := jid.String(); !slices.Contains(info.MentionedJID, id) {
			info.MentionedJID = append(info.MentionedJID, id)
		}
		return "@" + jid.User
	})
	return text, info, nil
}
