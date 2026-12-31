package hub

import (
	"context"
	"errors"
	"net/http"
	"time"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/speech"
)

// ListSpeechFiles implements the API.
func (h *Hub) ListSpeechFiles(context.Context, *tuttiv1.ListSpeechFilesRequest) (*tuttiv1.ListSpeechFilesResponse, error) {
	res := &tuttiv1.ListSpeechFilesResponse{}
	for _, f := range h.speech.Files {
		res.Files = append(res.Files, &tuttiv1.SpeechFile{Name: f.Name, Languages: f.Languages, Bytes: f.Bytes})
	}
	return res, nil
}

// serveSpeech gives a device one file of the list. The device keeps it itself.
func (h *Hub) serveSpeech(w http.ResponseWriter, r *http.Request) {
	file, err := h.speech.Open(r.Context(), r.PathValue("name"))
	if errors.Is(err, speech.ErrUnknown) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer file.Close() //nolint:errcheck // It only reads.
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", time.Time{}, file)
}
