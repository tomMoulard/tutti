package hub

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/photo"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	maxFiles    = 10
	maxFileSize = 25 << 20
)

// inlineTypes are the types that a browser shows without a danger. All other
// types are a download, because a page of a different person could otherwise
// use the API.
var inlineTypes = []string{
	"image/png", "image/jpeg", "image/gif", "image/webp", "image/avif",
	"audio/mpeg", "audio/mp4", "audio/ogg", "audio/webm", "audio/wav", "audio/x-wav", "audio/aac",
	"video/mp4", "video/webm", "application/pdf",
}

// saveFile stores the content of a file, or its place on the network.
func (h *Hub) saveFile(ctx context.Context, q *db.Queries, messageID *string, f connector.File, roll bool) (db.CreateAttachmentParams, error) {
	p := db.CreateAttachmentParams{
		ID: newID(), OwnerID: h.ownerID, MessageID: messageID, Name: cleanName(f.Name), MediaType: cleanType(f.MediaType, f.Name),
		Size: f.Size, Voice: f.Voice, DurationMs: int32(min(f.Duration/time.Millisecond, 1<<30)), Remote: f.Remote, CameraRoll: roll, Gif: f.GIF, //nolint:gosec // The limit fits.
	}
	if p.Once = f.Once; f.Once {
		f.Data, p.Size = nil, 0 // Tutti keeps no copy of it.
	}
	if f.Data != nil {
		id := newID()
		if err := q.CreateBlob(ctx, db.CreateBlobParams{ID: id, Data: f.Data}); err != nil {
			return p, err
		}
		p.BlobID, p.Size = &id, int64(len(f.Data))
		if photo.CanBeClear(p.MediaType) {
			p.Clear = new(string(photo.LookClear(f.Data)))
		}
	}
	return p, q.CreateAttachment(ctx, p)
}

var protoClear = map[string]tuttiv1.Clear{
	string(photo.Colored): tuttiv1.Clear_CLEAR_COLORED,
	string(photo.Dark):    tuttiv1.Clear_CLEAR_DARK,
	string(photo.Light):   tuttiv1.Clear_CLEAR_LIGHT,
}

// findClear looks one time at a file that was not in Tutti when its message
// arrived, or that is older than this look. A film takes long, so it always
// waits for its first download.
func (h *Hub) findClear(ctx context.Context, a db.GetAttachmentRow, data []byte) {
	var clear photo.Clear
	switch {
	case a.Clear != nil:
		return
	case photo.CanBeClear(a.MediaType):
		clear = photo.LookClear(data)
	case a.MediaType == "video/webm":
		clear = photo.LookFilm(ctx, data)
	default:
		return
	}
	if err := h.q.SetClear(ctx, db.SetClearParams{OwnerID: h.ownerID, ID: a.ID, Clear: string(clear)}); err != nil {
		slog.Error("keep what a picture shows", "error", err)
		return
	}
	if clear != photo.NotClear && a.MessageID != nil {
		h.messageChanged(ctx, *a.MessageID)
	}
}

// cleanName removes the folders and the control characters of a name.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, filepath.Base(strings.ReplaceAll(name, `\`, "/")))
	if r := []rune(name); len(r) > 200 {
		name = string(r[len(r)-200:])
	}
	if name == "" || name == "." || name == "/" {
		return "file"
	}
	return name
}

func cleanType(mediaType, name string) string {
	t, _, err := mime.ParseMediaType(mediaType)
	if err == nil && t != "application/octet-stream" {
		return t
	}
	if t, _, err = mime.ParseMediaType(mime.TypeByExtension(filepath.Ext(name))); err == nil {
		return t
	}
	return "application/octet-stream"
}

// fileData returns the content of a file. The first call downloads it from the
// network and keeps it.
func (h *Hub) fileData(ctx context.Context, id string) ([]byte, error) {
	a, err := h.q.GetAttachment(ctx, db.GetAttachmentParams{OwnerID: h.ownerID, ID: id})
	if err != nil {
		return nil, found(err, "file")
	}
	if a.BlobID != nil {
		return h.q.GetBlob(ctx, *a.BlobID)
	}
	if a.Once {
		return nil, errOnce
	}
	// Two devices often open the same chat at the same moment. One download
	// serves the two, and the hub keeps one copy. The download continues when
	// the first device leaves, because the other one waits for it.
	result := h.downloads.DoChan(id, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		return h.download(ctx, id)
	})
	select {
	case r := <-result:
		data, _ := r.Val.([]byte)
		return data, r.Err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// download gets a file from its network and keeps it.
func (h *Hub) download(ctx context.Context, id string) ([]byte, error) {
	a, err := h.q.GetAttachment(ctx, db.GetAttachmentParams{OwnerID: h.ownerID, ID: id})
	if err != nil {
		return nil, found(err, "file")
	}
	if a.BlobID != nil { // A download ended between the two reads.
		return h.q.GetBlob(ctx, *a.BlobID)
	}
	x, err := h.linkOf(a.AccountID, a.Network)
	if err != nil {
		return nil, err
	}
	data, err := x.connector.Download(ctx, a.Remote)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	blob := newID()
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := q.CreateBlob(ctx, db.CreateBlobParams{ID: blob, Data: data}); err != nil {
			return err
		}
		n, err := q.SetAttachmentBlob(ctx, db.SetAttachmentBlobParams{ID: id, BlobID: &blob, Size: int64(len(data))})
		if err == nil && n == 0 {
			return errFileKept
		}
		return err
	})
	if errors.Is(err, errFileKept) {
		return data, nil
	}
	return data, err
}

// errOnce protects a file that the person sent to open one time. Only openOnce
// reads it. Thus no forward, no export, no model and no device gets a copy.
var errOnce = precondition("this file opens one time, so Tutti keeps no copy of it")

// errOpened tells that a file for one time has no content to give.
var errOpened = errors.New("this file is not here to open: it opens one time")

// onceLease is how long a download of a file for one time holds the file. The
// query OpenOnce has the same time. It is longer than a download can be.
const onceLease = 2 * time.Minute

// onceOpened tells if a file for one time is open: the user saw it, or a
// device downloads it now. A download that never ended, because the hub
// stopped, holds the file only for onceLease.
func onceOpened(at *time.Time, remote string) bool {
	return at != nil && (remote == "" || time.Since(*at) < onceLease)
}

// openOnce gives the content of a file that opens one time. The file is open
// from the start of the download: a second request gets nothing, also from a
// different device. After a download that failed, the user can try again. Each
// change tells the other devices.
func (h *Hub) openOnce(ctx context.Context, id string) (db.GetAttachmentRow, []byte, error) {
	a, err := h.q.GetAttachment(ctx, db.GetAttachmentParams{OwnerID: h.ownerID, ID: id})
	if err != nil {
		return a, nil, found(err, "file")
	}
	if err := h.guardFile(ctx, a); err != nil {
		return a, nil, err
	}
	if !a.Once {
		return a, nil, precondition("this file does not open one time: read it with GET")
	}
	x, err := h.linkOf(a.AccountID, a.Network)
	if err != nil {
		return a, nil, err
	}
	remote, err := h.q.OpenOnce(ctx, db.OpenOnceParams{OwnerID: h.ownerID, ID: a.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return a, nil, errOpened
	}
	if err != nil {
		return a, nil, err
	}
	// A page that closes during the download did not show the file.
	limited, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	ctx = context.WithoutCancel(ctx)
	h.messageChanged(ctx, value(a.MessageID))
	data, err := x.connector.Download(limited, remote)
	if err == nil {
		err = limited.Err()
	}
	if err != nil {
		err = connect.NewError(connect.CodeUnavailable, err)
	} else {
		// Without this, the file opens a second time: give nothing.
		err = h.q.FinishOnce(ctx, db.FinishOnceParams{OwnerID: h.ownerID, ID: a.ID})
	}
	if err != nil {
		if back := h.q.CloseOnce(ctx, db.CloseOnceParams{OwnerID: h.ownerID, ID: a.ID}); back != nil {
			slog.Error("give a file for one time back", "error", back)
		}
		h.messageChanged(ctx, value(a.MessageID))
		return a, nil, err
	}
	return a, data, nil
}

func (h *Hub) serveOnce(w http.ResponseWriter, r *http.Request) {
	a, data, err := h.openOnce(context.WithValue(r.Context(), tokenKey{}, r.Header.Get(UnlockHeader)), r.PathValue("id"))
	if errors.Is(err, errOpened) {
		http.Error(w, err.Error(), http.StatusGone)
		return
	}
	if err != nil {
		httpError(w, err)
		return
	}
	serve(w, a.MediaType, a.Name, data)
}

// errFileKept ends the transaction of a download without a second copy of the
// file: a different request for the same file was faster.
var errFileKept = errors.New("the file is kept already")

// copyFiles makes uploads from the files of a message, for a forward.
func (h *Hub) copyFiles(ctx context.Context, files []*tuttiv1.Attachment) ([]string, error) {
	var out []string
	for _, f := range files {
		if _, err := h.fileData(ctx, f.Id); err != nil {
			return nil, err
		}
		a, err := h.q.GetAttachment(ctx, db.GetAttachmentParams{OwnerID: h.ownerID, ID: f.Id})
		if err != nil {
			return nil, err
		}
		id := newID()
		err = h.q.CreateAttachment(ctx, db.CreateAttachmentParams{
			ID: id, OwnerID: h.ownerID, Name: a.Name, MediaType: a.MediaType, Size: a.Size, Voice: a.Voice,
			DurationMs: a.DurationMs, BlobID: a.BlobID, Clear: a.Clear, Gif: a.Gif,
		})
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func httpError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch connect.CodeOf(err) {
	case connect.CodeNotFound:
		status = http.StatusNotFound
	case connect.CodePermissionDenied:
		status = http.StatusForbidden
	case connect.CodeFailedPrecondition, connect.CodeUnavailable:
		status = http.StatusBadGateway
	}
	http.Error(w, err.Error(), status)
}

func (h *Hub) serveFile(w http.ResponseWriter, r *http.Request) {
	ctx := context.WithValue(r.Context(), tokenKey{}, r.Header.Get(UnlockHeader))
	a, err := h.q.GetAttachment(ctx, db.GetAttachmentParams{OwnerID: h.ownerID, ID: r.PathValue("id")})
	if err != nil {
		httpError(w, found(err, "file"))
		return
	}
	if err := h.guardFile(ctx, a); err != nil {
		httpError(w, err)
		return
	}
	data, err := h.fileData(ctx, a.ID)
	if err != nil {
		httpError(w, err)
		return
	}
	h.findClear(ctx, a, data)
	serve(w, a.MediaType, a.Name, data)
}

// serve writes a file that no browser keeps.
func serve(w http.ResponseWriter, fileType, name string, data []byte) {
	disposition, mediaType := "attachment", "application/octet-stream"
	for _, t := range inlineTypes {
		if t == fileType {
			disposition, mediaType = "inline", t
		}
	}
	header := w.Header()
	header.Set("Content-Type", mediaType)
	header.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data) //nolint:gosec // The headers above make it a download, or a type that runs no script.
}

func (h *Hub) uploadFile(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxFileSize))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "the file is larger than 25 MB", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil || len(data) == 0 {
		http.Error(w, "the file is empty", http.StatusBadRequest)
		return
	}
	query := r.URL.Query()
	duration, _ := strconv.Atoi(query.Get("duration_ms"))
	var file db.CreateAttachmentParams
	err = h.inTx(r.Context(), func(_ pgx.Tx, q *db.Queries) error {
		file, err = h.saveFile(r.Context(), q, nil, connector.File{
			Name: query.Get("name"), MediaType: r.Header.Get("Content-Type"), Voice: query.Get("voice") == "true",
			Duration: time.Duration(max(0, duration)) * time.Millisecond, Data: data,
		}, false)
		return err
	})
	if err != nil {
		httpError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"id": file.ID, "clear": protoClear[value(file.Clear)]})
}
