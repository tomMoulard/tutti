package bluesky

import (
	"cmp"
	"slices"
	"strings"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

// The kinds of a feature of a text.
const (
	mentionKind = "app.bsky.richtext.facet#mention"
	linkKind    = "app.bsky.richtext.facet#link"
)

// facet is a part of a text with a meaning. It counts the bytes of the text.
type facet struct {
	Index struct {
		Start int `json:"byteStart"`
		End   int `json:"byteEnd"`
	} `json:"index"`
	Features []feature `json:"features"`
}

type feature struct {
	Kind string `json:"$type"`
	DID  string `json:"did,omitempty"`
	URI  string `json:"uri,omitempty"`
}

func newFacet(start, length int, f feature) facet {
	out := facet{Features: []feature{f}}
	out.Index.Start, out.Index.End = start, start+length
	return out
}

// readText returns the text for the user. A link shows its complete address,
// because Bluesky shows a short one, and a person can hide a different one.
func readText(text string, facets []facet, self string) (string, []connector.Mention) {
	facets = slices.Clone(facets)
	slices.SortFunc(facets, func(a, b facet) int { return cmp.Compare(a.Index.Start, b.Index.Start) })
	var out strings.Builder
	var mentions []connector.Mention
	last := 0
	for _, f := range facets {
		start, end := f.Index.Start, f.Index.End
		if start < last || end <= start || end > len(text) {
			continue
		}
		out.WriteString(core.Unmarked(text[last:start]))
		shown := core.Unmarked(text[start:end])
		for _, x := range f.Features {
			switch x.Kind {
			case mentionKind:
				mentions = append(mentions, connector.Mention{Address: x.DID, Owner: x.DID == self})
				shown = core.Mark(len(mentions)-1, "@"+strings.TrimPrefix(shown, "@"))
			case linkKind:
				shown = showLink(shown, x.URI)
			}
		}
		out.WriteString(shown)
		last = end
	}
	out.WriteString(core.Unmarked(text[last:]))
	return connector.PlaceMentions(out.String(), mentions)
}

func showLink(shown, address string) string {
	if strings.Contains(address, strings.TrimSuffix(shown, "...")) {
		return address
	}
	return shown + " (" + address + ")"
}

// writeText returns the text of a message with its links and its mentions. The
// app of Bluesky opens a link only when a facet has it. A mention has the
// handle, so that the name of a contact stays in Tutti.
func writeText(text string, mentions []connector.Mention, handles map[string]string) (string, []facet) {
	text, mentions = connector.ReplaceMentions(text, mentions, func(i int, _ string) string { return "@" + handles[mentions[i].Address] })
	var out []facet
	for _, m := range mentions {
		before := core.TextAt(text, core.Part{Length: m.Start})
		out = append(out, newFacet(len(before), len(core.TextAt(text, m.Part)), feature{Kind: mentionKind, DID: m.Address}))
	}
	for last := 0; ; {
		link := core.FindLink(text[last:])
		if link == "" {
			return text, out
		}
		start := last + strings.Index(text[last:], link)
		last = start + len(link)
		out = append(out, newFacet(start, len(link), feature{Kind: linkKind, URI: link}))
	}
}

// embed is a post, or the invitation to a group.
type embed struct {
	Record struct {
		URI string `json:"uri"`
	} `json:"record"`
	Invitation struct {
		Code string `json:"code"`
	} `json:"joinLinkPreview"`
}

// pages are the parts of the website of Bluesky for each kind of record.
var pages = map[string]string{"app.bsky.feed.post": "post", "app.bsky.feed.generator": "feed", "app.bsky.graph.list": "lists"}

// link returns the page of the embed on the website of Bluesky, or nothing.
func (e *embed) link() string {
	if e == nil {
		return ""
	}
	if e.Invitation.Code != "" {
		return "https://bsky.app/chat/" + e.Invitation.Code
	}
	// The address is at://did:plc:author/app.bsky.feed.post/key.
	parts := strings.Split(strings.TrimPrefix(e.Record.URI, "at://"), "/")
	if len(parts) != 3 || pages[parts[1]] == "" {
		return ""
	}
	return "https://bsky.app/profile/" + parts[0] + "/" + pages[parts[1]] + "/" + parts[2]
}
