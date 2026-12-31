package hub

import (
	"context"
	"errors"
	"net/http"
	"time"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/ondevice"
)

// ListDeviceFiles implements the API.
func (h *Hub) ListDeviceFiles(context.Context, *tuttiv1.ListDeviceFilesRequest) (*tuttiv1.ListDeviceFilesResponse, error) {
	return &tuttiv1.ListDeviceFilesResponse{
		Speech: deviceFiles(h.onDevice.Speech), Translation: deviceFiles(h.onDevice.Translation),
	}, nil
}

func deviceFiles(files []ondevice.File) []*tuttiv1.DeviceFile {
	out := make([]*tuttiv1.DeviceFile, len(files))
	for i, f := range files {
		out[i] = &tuttiv1.DeviceFile{Name: f.Name, Languages: f.Languages, Bytes: f.Bytes}
	}
	return out
}

// serveDeviceFile gives a device one file of the list. The device keeps it itself.
func (h *Hub) serveDeviceFile(w http.ResponseWriter, r *http.Request) {
	file, err := h.onDevice.Open(r.Context(), r.PathValue("name"))
	if errors.Is(err, ondevice.ErrUnknown) {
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
