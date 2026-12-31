package hub

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/fonts"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	maxFont  = 5 << 20
	maxFonts = 20
)

// fontName has no sign that means something in a style sheet.
var fontName = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} ._+-]{0,79}$`)

// checkFonts refuses a name that cannot be one. An unknown font is not a
// problem: a device shows Geist in its place.
func checkFonts(names ...string) error {
	for _, name := range names {
		if name != "" && !fontName.MatchString(name) {
			return invalid("the name of a font has only letters, digits, spaces, and the signs . _ + -")
		}
	}
	return nil
}

var fontKinds = map[string]tuttiv1.FontKind{
	"sans": tuttiv1.FontKind_FONT_KIND_SANS, "serif": tuttiv1.FontKind_FONT_KIND_SERIF, "mono": tuttiv1.FontKind_FONT_KIND_MONO,
	"hand": tuttiv1.FontKind_FONT_KIND_HAND, "display": tuttiv1.FontKind_FONT_KIND_DISPLAY,
}

// ListFonts implements the API.
func (h *Hub) ListFonts(ctx context.Context, _ *tuttiv1.ListFontsRequest) (*tuttiv1.ListFontsResponse, error) {
	own, err := h.q.ListFonts(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	all := make([]*tuttiv1.Font, 0, len(own)+len(fonts.All))
	for _, name := range own {
		all = append(all, &tuttiv1.Font{Name: name, Kind: tuttiv1.FontKind_FONT_KIND_OWN})
	}
	for _, f := range fonts.All {
		all = append(all, &tuttiv1.Font{Name: f.Name, Kind: fontKinds[f.Kind]})
	}
	return &tuttiv1.ListFontsResponse{Fonts: all}, nil
}

// fontStarts are the first bytes of a .woff2, a .ttf, and an .otf file.
var fontStarts = [][]byte{[]byte("wOF2"), {0, 1, 0, 0}, []byte("true"), []byte("OTTO")}

// AddFont implements the API.
func (h *Hub) AddFont(ctx context.Context, r *tuttiv1.AddFontRequest) (*tuttiv1.AddFontResponse, error) {
	if r.Name == "" {
		return nil, invalid("the font has no name")
	}
	if err := checkFonts(r.Name); err != nil {
		return nil, err
	}
	if len(r.Data) > maxFont {
		return nil, invalid("the font is larger than 5 MB")
	}
	if !slices.ContainsFunc(fontStarts, func(start []byte) bool { return bytes.HasPrefix(r.Data, start) }) {
		return nil, invalid("this file is not a .woff2, .ttf, or .otf font")
	}
	own, err := h.q.ListFonts(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	if len(own) >= maxFonts {
		return nil, invalid("you can add %d fonts at most", maxFonts)
	}
	taken := slices.ContainsFunc(fonts.All, func(f fonts.Font) bool { return f.Name == r.Name })
	if !taken {
		added, err := h.q.AddFont(ctx, db.AddFontParams{OwnerID: h.ownerID, Name: r.Name, Data: r.Data})
		if err != nil {
			return nil, err
		}
		taken = added == 0
	}
	if taken {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("a different font has this name. Give the file a new name"))
	}
	return &tuttiv1.AddFontResponse{}, nil
}

// DeleteFont implements the API.
func (h *Hub) DeleteFont(ctx context.Context, r *tuttiv1.DeleteFontRequest) (*tuttiv1.DeleteFontResponse, error) {
	deleted, err := h.q.DeleteFont(ctx, db.DeleteFontParams{OwnerID: h.ownerID, Name: r.Name})
	if err != nil {
		return nil, err
	}
	if deleted == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("you have no font with this name"))
	}
	return &tuttiv1.DeleteFontResponse{}, nil
}

// serveFont gives a device one file. A file of the user has only one cut.
func (h *Hub) serveFont(w http.ResponseWriter, r *http.Request) {
	name, cut := r.PathValue("name"), r.PathValue("cut")
	own, err := h.q.GetFont(r.Context(), db.GetFontParams{OwnerID: h.ownerID, Name: name})
	data := own.Data
	switch {
	case err == nil && cut == "bold":
		err = fonts.ErrNoBold
	case errors.Is(err, pgx.ErrNoRows):
		data, err = h.fonts.File(r.Context(), name, cut)
	}
	switch {
	case errors.Is(err, fonts.ErrNoBold):
		w.WriteHeader(http.StatusNoContent)
		return
	case errors.Is(err, fonts.ErrUnknown):
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "font/sfnt")
	// The device keeps it, so the font is there without a connection.
	w.Header().Set("Cache-Control", "private, max-age=2592000")
	if own.Data != nil {
		// The user can give the same name to a different file.
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("ETag", fmt.Sprintf(`"%d"`, own.AddedAt.UnixMicro()))
	}
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}
