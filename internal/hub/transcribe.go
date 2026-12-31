package hub

import (
	"context"
	"errors"
	"slices"
	"strings"

	"connectrpc.com/connect"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/store/db"
	"github.com/tomMoulard/tutti/internal/transcribe"
)

// TranscribeFile implements the API. It keeps the text, so each recording needs
// the work one time only.
func (h *Hub) TranscribeFile(ctx context.Context, r *tuttiv1.TranscribeFileRequest) (*tuttiv1.TranscribeFileResponse, error) {
	a, err := h.recording(ctx, r.FileId)
	if err != nil {
		return nil, err
	}
	if a.Transcript != nil {
		return &tuttiv1.TranscribeFileResponse{Text: *a.Transcript}, nil
	}
	if h.transcriber == nil {
		return nil, precondition("this computer cannot write voice messages as text")
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	if s.NoVoiceText {
		return nil, precondition("the text of voice messages is off")
	}
	data, err := h.fileData(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	done, err := h.transcriber.Wait(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	// A different device can ask for the same file at the same time.
	if a, err = h.recording(ctx, r.FileId); err != nil {
		return nil, err
	}
	if a.Transcript != nil {
		return &tuttiv1.TranscribeFileResponse{Text: *a.Transcript}, nil
	}
	text, err := h.transcriber.Text(ctx, data)
	if errors.Is(err, transcribe.ErrUnreadable) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if err != nil {
		return nil, err
	}
	return &tuttiv1.TranscribeFileResponse{Text: text}, h.q.SetTranscript(ctx, db.SetTranscriptParams{OwnerID: h.ownerID, ID: a.ID, Transcript: text})
}

func isRecording(voice bool, mediaType string) bool {
	return voice || strings.HasPrefix(mediaType, "audio/")
}

func hasRecording(m *tuttiv1.Message) bool {
	return slices.ContainsFunc(m.Attachments, func(a *tuttiv1.Attachment) bool { return isRecording(a.Voice, a.MediaType) })
}

// recording returns a sound file of a chat that the user can see now.
func (h *Hub) recording(ctx context.Context, id string) (db.GetAttachmentRow, error) {
	a, err := h.q.GetAttachment(ctx, db.GetAttachmentParams{OwnerID: h.ownerID, ID: id})
	if err != nil {
		return a, found(err, "file")
	}
	if err := h.guardFile(ctx, a); err != nil {
		return a, err
	}
	if !isRecording(a.Voice, a.MediaType) {
		return a, invalid("the file is not a recording")
	}
	return a, nil
}
