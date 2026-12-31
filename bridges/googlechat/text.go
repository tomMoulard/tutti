package main

import (
	"cmp"
	"slices"
	"strings"

	pb "github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow/proto"
	"google.golang.org/protobuf/proto"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
)

const onlyThere = "[This message is only on Google Chat]"

// everyone is the mention of all the members, as Google Chat writes it.
const everyone = "@all"

func part(a *pb.Annotation) core.Part {
	return core.Part{Start: int(a.GetStartIndex()), Length: int(a.GetLength())}
}

// readText returns the text for the user. The names and the links are in
// annotations, and Google shows some links only as a card below the text.
func readText(m *pb.Message, self string) (string, []connector.Mention) {
	notes := slices.DeleteFunc(slices.Clone(m.GetAnnotations()), func(a *pb.Annotation) bool {
		return a.GetLength() == 0 || a.GetUserMentionMetadata() == nil && a.GetUrlMetadata() == nil
	})
	slices.SortStableFunc(notes, func(a, b *pb.Annotation) int { return cmp.Compare(a.GetStartIndex(), b.GetStartIndex()) })
	parts := make([]core.Part, len(notes))
	for i, a := range notes {
		parts[i] = part(a)
	}
	var mentions []connector.Mention
	text := core.WriteParts(m.GetTextBody(), parts, core.Unmarked, func(i int, shown string) string {
		shown = core.Unmarked(shown)
		who := notes[i].GetUserMentionMetadata()
		if who == nil {
			return connector.ShowLink(shown, notes[i].GetUrlMetadata().GetUrl().GetUrl())
		}
		mention := connector.Mention{Everyone: who.GetType() == pb.UserMentionMetadata_MENTION_ALL}
		if !mention.Everyone {
			mention.Address = who.GetId().GetId()
			mention.Owner = mention.Address == self
		}
		mentions = append(mentions, mention)
		return core.Mark(len(mentions)-1, "@"+strings.TrimPrefix(shown, "@"))
	})
	for _, a := range m.GetAnnotations() {
		if link := card(a); link != "" && !strings.Contains(text, link) {
			text = strings.TrimSpace(text + "\n" + link)
		}
	}
	return connector.PlaceMentions(text, mentions)
}

// card returns the address of a card below a text, or nothing.
func card(a *pb.Annotation) string {
	switch {
	case a.GetVideoCallMetadata() != nil:
		return a.GetVideoCallMetadata().GetMeetingSpace().GetMeetingUrl()
	case a.GetDriveMetadata().GetId() != "":
		return "https://drive.google.com/open?id=" + a.GetDriveMetadata().GetId()
	case a.GetUploadMetadata().GetClonedDriveId() != "" && a.GetUploadMetadata().GetAttachmentToken() == "":
		return "https://drive.google.com/open?id=" + a.GetUploadMetadata().GetClonedDriveId()
	case a.GetYoutubeMetadata().GetId() != "":
		return "https://www.youtube.com/watch?v=" + a.GetYoutubeMetadata().GetId()
	case a.GetLength() == 0:
		return a.GetUrlMetadata().GetUrl().GetUrl()
	}
	return ""
}

func readFiles(m *pb.Message) []connector.File {
	var out []connector.File
	for _, a := range m.GetAnnotations() {
		if u := a.GetUploadMetadata(); u.GetAttachmentToken() != "" {
			out = append(out, connector.File{
				Name: cmp.Or(u.GetContentName(), "file"), MediaType: cmp.Or(u.GetContentType(), "application/octet-stream"), Remote: fileAddress(u),
			})
		}
	}
	return out
}

// writeText returns a text with its mentions for Google Chat. A mention has the
// name from Google, so that the name of a contact stays in Tutti.
func writeText(text string, mentions []connector.Mention, names map[string]string) (string, []*pb.Annotation) {
	text, mentions = connector.ReplaceMentions(text, mentions, func(i int, _ string) string {
		if mentions[i].Everyone {
			return everyone
		}
		return "@" + names[mentions[i].Address]
	})
	var out []*pb.Annotation
	for _, m := range mentions {
		who := &pb.UserMentionMetadata{Type: pb.UserMentionMetadata_MENTION_ALL.Enum()}
		if !m.Everyone {
			who = &pb.UserMentionMetadata{Type: pb.UserMentionMetadata_MENTION.Enum(), Id: &pb.UserId{Id: proto.String(m.Address)}}
		}
		out = append(out, &pb.Annotation{
			Type: pb.AnnotationType_USER_MENTION.Enum(), ChipRenderType: pb.Annotation_DO_NOT_RENDER.Enum(),
			StartIndex: proto.Int32(int32(m.Start)), Length: proto.Int32(int32(m.Length)), //nolint:gosec // A text is short.
			Metadata: &pb.Annotation_UserMentionMetadata{UserMentionMetadata: who},
		})
	}
	return text, out
}
