package hub

import (
	"context"
	"errors"
	"log/slog"
	"net/url"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// GetLinkPreview implements the API. The address comes from the message and not
// from the client. A link in an email can confirm an order or end a
// subscription, so Tutti never opens it alone.
func (h *Hub) GetLinkPreview(ctx context.Context, r *tuttiv1.GetLinkPreviewRequest) (*tuttiv1.GetLinkPreviewResponse, error) {
	m, err := h.visibleMessage(ctx, r.MessageId)
	if err != nil {
		return nil, err
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.GetLinkPreviewResponse{}
	address := core.FindLink(m.Body)
	if s.HideLinkPreviews || m.Network == "email" || address == "" {
		return res, nil
	}
	if !m.FromMe && m.personID != "" {
		// The page sees that somebody looks at it. A stranger must not learn
		// that the owner read the message.
		n, err := h.q.CountOwnMessages(ctx, db.CountOwnMessagesParams{OwnerID: h.ownerID, PersonID: m.personID, Network: m.Network})
		if err != nil || n == 0 {
			return res, err
		}
	}
	p, err := h.q.GetLinkPreview(ctx, address)
	if errors.Is(err, pgx.ErrNoRows) {
		p, err = h.loadPreview(ctx, address)
	}
	if err != nil || p.Title == "" {
		return res, err
	}
	site := ""
	if u, err := url.Parse(address); err == nil {
		site = u.Hostname()
	}
	res.Preview = &tuttiv1.LinkPreview{
		Url: address, Title: p.Title, Description: p.Description, Site: site, Image: p.Image, ImageType: p.ImageType,
	}
	return res, nil
}

// loadPreview also stores a page that has no preview, so that the next view of
// the chat does not load it again.
func (h *Hub) loadPreview(ctx context.Context, address string) (db.LinkPreview, error) {
	select {
	case h.previewSlots <- struct{}{}:
		defer func() { <-h.previewSlots }()
	case <-ctx.Done():
		return db.LinkPreview{}, ctx.Err()
	}
	page, err := h.pages.Read(ctx, address)
	if ctx.Err() != nil {
		return db.LinkPreview{}, ctx.Err()
	}
	if err != nil {
		slog.Debug("link preview", "error", err)
	}
	out := db.LinkPreview{Url: address, Title: page.Title, Description: page.Description, Image: page.Image, ImageType: page.ImageType}
	if out.Image == nil {
		out.Image = []byte{}
	}
	return out, h.q.SaveLinkPreview(ctx, db.SaveLinkPreviewParams{
		Url: out.Url, Title: out.Title, Description: out.Description, Image: out.Image, ImageType: out.ImageType,
	})
}
