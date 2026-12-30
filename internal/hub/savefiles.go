package hub

import (
	"context"
	"time"

	"connectrpc.com/connect"
	"github.com/riverqueue/river"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	// newAge is the age of a message whose files arrive by themselves. After a
	// login, a network gives many older messages. A download of all their files
	// is much work for it.
	newAge = 48 * time.Hour
	// fileQueue is apart, so that slow downloads never stop the other jobs.
	fileQueue = "files"
	// fileTries is the number of downloads of one file, in about 6 minutes.
	fileTries = 5
	// rollAge is the age of the oldest photo for the photos of a phone.
	rollAge = 7 * 24 * time.Hour
)

type fileArgs struct {
	FileID string `json:"file_id"`
}

func (fileArgs) Kind() string { return "file" }

type fileWorker struct {
	river.WorkerDefaults[fileArgs]
	hub *Hub
}

// Work gets a file from its network. The hub keeps it, as when the user opens it.
func (w *fileWorker) Work(ctx context.Context, job *river.Job[fileArgs]) error {
	_, err := w.hub.fileData(ctx, job.Args.FileID)
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil // The message is gone.
	}
	return err
}

// savedFiles tells which files of a message the hub gets by itself. The result
// takes the ID of the person or of the team.
func (h *Hub) savedFiles(ctx context.Context, network string, e connector.MessageReceived) (func(chatID string, f connector.File) bool, error) {
	if len(e.Files) == 0 || time.Since(e.At) > newAge {
		return func(string, connector.File) bool { return false }, nil
	}
	s, err := h.options(ctx)
	if err != nil {
		return nil, err
	}
	flags, err := h.chatFlags(ctx)
	if err != nil {
		return nil, err
	}
	return func(chatID string, f connector.File) bool {
		// The network gives a small file together with its message.
		if f.Data != nil {
			return false
		}
		chat, err := readChatOptions(flags[chatID])
		return err == nil && core.SavesFile(cleanType(f.MediaType, f.Name), f.Size,
			core.SaveFiles(s.SaveFiles), core.SaveFiles(s.NetworkRules[network].GetSaveFiles()), core.SaveFiles(chat.SaveFiles))
	}, nil
}

// ListCameraRoll implements the API.
func (h *Hub) ListCameraRoll(ctx context.Context, _ *tuttiv1.ListCameraRollRequest) (*tuttiv1.ListCameraRollResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListCameraRollResponse, error) {
		s, err := h.options(ctx)
		if err != nil {
			return nil, err
		}
		closed, err := h.hiddenNow(ctx)
		if err != nil {
			return nil, err
		}
		hidden, err := h.allHidden(ctx)
		if err != nil {
			return nil, err
		}
		flags, err := h.chatFlags(ctx)
		if err != nil {
			return nil, err
		}
		rows, err := h.q.ListNewPhotos(ctx, db.ListNewPhotosParams{OwnerID: h.ownerID, After: time.Now().Add(-rollAge), MediaTypes: core.CameraTypes})
		if err != nil {
			return nil, err
		}
		res := &tuttiv1.ListCameraRollResponse{}
		for _, r := range rows {
			if closed[r.ChatID] {
				continue
			}
			chat, err := readChatOptions(flags[r.ChatID])
			if err != nil {
				return nil, err
			}
			roll := core.Roll{Settings: s.CameraRoll, Chat: chat.CameraRoll, Hidden: hidden[r.ChatID], Open: s.HiddenCameraRoll}
			if rule := s.NetworkRules[r.Network]; rule != nil {
				roll.Network = rule.CameraRoll
			}
			res.Photos = append(res.Photos, &tuttiv1.CameraRollPhoto{
				AttachmentId: r.ID, Name: r.Name, MediaType: r.MediaType, ReceivedAt: timestamppb.New(r.CreatedAt), Save: roll.Saves(r.Network),
			})
		}
		return res, nil
	})
}
