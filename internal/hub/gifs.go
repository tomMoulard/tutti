package hub

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"connectrpc.com/connect"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/gifs"
)

// gifPath is the address of one GIF of a search.
const gifPath = "/gifs/{id}"

var errNoGifs = precondition("this Tutti server has no key for a GIF search")

// FindGifs implements the API.
func (h *Hub) FindGifs(ctx context.Context, r *tuttiv1.FindGifsRequest) (*tuttiv1.FindGifsResponse, error) {
	if h.gifs == nil {
		return nil, errNoGifs
	}
	words := strings.TrimSpace(r.Query)
	if len(words) > 200 {
		return nil, invalid("write fewer words")
	}
	found, err := h.gifs.Find(ctx, words)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	res := &tuttiv1.FindGifsResponse{}
	for _, g := range found {
		res.Gifs = append(res.Gifs, &tuttiv1.Gif{Id: g.ID, Title: g.Title})
	}
	return res, nil
}

// serveGif sends a GIF of a search, so that no browser asks the service.
func (h *Hub) serveGif(w http.ResponseWriter, r *http.Request) {
	if h.gifs == nil {
		httpError(w, errNoGifs)
		return
	}
	data, err := h.gifs.Get(r.Context(), r.PathValue("id"), r.URL.Query().Has("full"))
	if err != nil {
		code := connect.CodeUnavailable
		if errors.Is(err, gifs.ErrUnknown) {
			code = connect.CodeNotFound
		}
		httpError(w, connect.NewError(code, err))
		return
	}
	serve(w, gifType, r.PathValue("id")+".gif", data)
}
