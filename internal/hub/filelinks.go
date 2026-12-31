package hub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	// filePath starts the address of a file that left as a link. The rest is its
	// secret.
	filePath = "/shared/"
	// fileLinkDays is how long this address works after the send.
	fileLinkDays = 7
)

// fileLink is the public address of one file of a message.
type fileLink struct{ fileID, secret string }

// linkFiles gives each file a new link. Without a public address, a link to
// this hub opens nowhere, so there are none.
func (h *Hub) linkFiles(ids []string) []fileLink {
	if h.fileURL == "" {
		return nil
	}
	links := make([]fileLink, len(ids))
	for i, id := range ids {
		links[i] = fileLink{fileID: id, secret: newSecret()}
	}
	return links
}

// addresses returns what a visitor opens.
func (h *Hub) addresses(links []fileLink) []string {
	out := make([]string, len(links))
	for i, l := range links {
		out[i] = h.fileURL + l.secret
	}
	return out
}

// linkDays tells how long the link of a file works that a network cannot
// carry. It is 0 when no link leaves.
func (h *Hub) linkDays(caps connector.Capabilities) int32 {
	if caps.Files || h.fileURL == "" {
		return 0
	}
	return fileLinkDays
}

// storeLinks keeps the links that a delivery has. They work after the send.
func (h *Hub) storeLinks(ctx context.Context, q *db.Queries, d draft) error {
	for _, l := range d.links {
		if !d.has(l.secret) {
			continue
		}
		if err := q.CreateFileLink(ctx, db.CreateFileLinkParams{AttachmentID: l.fileID, OwnerID: h.ownerID, Secret: l.secret}); err != nil {
			return err
		}
	}
	return nil
}

func (d draft) has(secret string) bool {
	for _, x := range d.deliveries {
		if strings.Contains(x.body, secret) {
			return true
		}
	}
	return false
}

// leaveAsLinks starts the time of the links of a message right before the send,
// and returns the files that do not leave as a link.
func (h *Hub) leaveAsLinks(ctx context.Context, d db.GetDeliveryRow, files []db.ListAttachmentsRow) ([]db.ListAttachmentsRow, error) {
	var rest []db.ListAttachmentsRow
	for _, f := range files {
		if f.Secret == "" || !strings.Contains(d.Body, f.Secret) {
			rest = append(rest, f)
		} else if _, err := h.fileData(ctx, f.ID); err != nil { // The visitor cannot get it from a network.
			return nil, fmt.Errorf("the file %s: %w", f.Name, err)
		}
	}
	if len(rest) == len(files) {
		return files, nil
	}
	return rest, h.q.OpenFileLinks(ctx, db.OpenFileLinksParams{OwnerID: h.ownerID, MessageID: d.MessageID, EndsAt: time.Now().AddDate(0, 0, fileLinkDays)})
}

// showShared sends the file of a link. The visitor has no login. A link that
// never existed and one that ended look the same.
func (s *Server) showShared(w http.ResponseWriter, r *http.Request) {
	hideVisit(w)
	f, err := s.q.FindFileBySecret(r.Context(), r.PathValue("secret"))
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		http.Error(w, "This link does not work now. Ask for the file again.", http.StatusNotFound)
	case err != nil:
		slog.Error("find a shared file", "error", err)
		http.Error(w, "The file does not open now. Try again later.", http.StatusInternalServerError)
	default:
		// A photo never tells a visitor where it was made.
		serve(w, f.MediaType, f.Name, core.WithoutPlace(f.Data))
	}
}
