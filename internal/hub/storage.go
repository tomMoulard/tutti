package hub

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	// oldCheck is the time between two searches for messages that are too old.
	oldCheck = time.Hour
	// minKeepDays protects the user from a mistake.
	minKeepDays = 30
)

// GetStorage implements the API.
func (h *Hub) GetStorage(ctx context.Context, _ *tuttiv1.GetStorageRequest) (*tuttiv1.GetStorageResponse, error) {
	messages, err := h.q.CountMessages(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	files, err := h.q.GetFileSpace(ctx, db.GetFileSpaceParams{OwnerID: h.ownerID, Networks: h.links.networks()})
	return &tuttiv1.GetStorageResponse{Messages: messages, Files: files.Files, FileBytes: files.Bytes, FreeBytes: files.Free}, err
}

// CleanUpFiles implements the API. A file that only Tutti has always stays.
func (h *Hub) CleanUpFiles(ctx context.Context, _ *tuttiv1.CleanUpFilesRequest) (*tuttiv1.CleanUpFilesResponse, error) {
	networks := h.links.networks()
	res := &tuttiv1.CleanUpFilesResponse{}
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		space, err := q.GetFileSpace(ctx, db.GetFileSpaceParams{OwnerID: h.ownerID, Networks: networks})
		if err != nil {
			return err
		}
		res.Bytes = space.Free
		blobs, err := q.ListFreeBlobs(ctx, db.ListFreeBlobsParams{OwnerID: h.ownerID, Networks: networks})
		if err != nil {
			return err
		}
		if err := q.ForgetBlobs(ctx, db.ForgetBlobsParams{OwnerID: h.ownerID, Blobs: blobs}); err != nil {
			return err
		}
		return q.DeleteBlobs(ctx, blobs)
	})
	return res, err
}

// keptSince returns the time of the oldest message that the user keeps. It is
// zero when the user keeps all the messages.
func keptSince(s *tuttiv1.Settings) time.Time {
	if s.KeepDays == 0 {
		return time.Time{}
	}
	return time.Now().AddDate(0, 0, -int(s.KeepDays))
}

// tooOld is true for a message that the hub must not store. A network can send
// its old messages again, for example after a new login.
func (h *Hub) tooOld(ctx context.Context, at time.Time) (bool, error) {
	if time.Since(at) < (minKeepDays-1)*24*time.Hour {
		return false, nil
	}
	s, err := h.options(ctx)
	return err == nil && at.Before(keptSince(s)), err
}

// deleteOld deletes the messages that are older than the user wants.
func (h *Hub) deleteOld(ctx context.Context) error {
	s, err := h.options(ctx)
	if err != nil {
		return err
	}
	before := keptSince(s)
	if before.IsZero() {
		return nil
	}
	for {
		var ids []string
		err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) (err error) {
			if ids, err = q.ListOldMessages(ctx, db.ListOldMessagesParams{OwnerID: h.ownerID, Before: before}); err != nil || len(ids) == 0 {
				return err
			}
			blobs, err := q.ListBlobsOfMessages(ctx, db.ListBlobsOfMessagesParams{OwnerID: h.ownerID, Messages: ids})
			if err != nil {
				return err
			}
			if err := q.DeleteDeliveriesOfMessages(ctx, db.DeleteDeliveriesOfMessagesParams{OwnerID: h.ownerID, Messages: ids}); err != nil {
				return err
			}
			if err := q.DeleteMessages(ctx, db.DeleteMessagesParams{OwnerID: h.ownerID, Messages: ids}); err != nil {
				return err
			}
			return q.DeleteBlobs(ctx, blobs)
		})
		if err != nil || len(ids) == 0 {
			return err
		}
		h.bus.directory()
	}
}

// watchOld runs deleteOld until ctx ends.
func (h *Hub) watchOld(ctx context.Context) {
	for {
		if err := h.deleteOld(ctx); err != nil && ctx.Err() == nil {
			slog.Error("delete old messages", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(oldCheck):
		}
	}
}
