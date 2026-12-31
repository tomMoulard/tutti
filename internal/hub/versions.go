package hub

import (
	"context"

	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const maxVersions = 50

// keepVersion stores the options of now, before a change.
func (h *Hub) keepVersion(ctx context.Context, q *db.Queries) error {
	if err := q.KeepSettingsVersion(ctx, db.KeepSettingsVersionParams{OwnerID: h.ownerID, ID: newID()}); err != nil {
		return err
	}
	return q.DropOldSettingsVersions(ctx, db.DropOldSettingsVersionsParams{OwnerID: h.ownerID, Limit: maxVersions})
}

// ListSettingsVersions implements the API.
func (h *Hub) ListSettingsVersions(ctx context.Context, _ *tuttiv1.ListSettingsVersionsRequest) (*tuttiv1.ListSettingsVersionsResponse, error) {
	rows, err := h.q.ListSettingsVersions(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.ListSettingsVersionsResponse{}
	for _, row := range rows {
		s, err := readOptions(db.Setting{Options: row.Options})
		if err != nil {
			return nil, err
		}
		res.Versions = append(res.Versions, &tuttiv1.SettingsVersion{Id: row.ID, Until: timestamppb.New(row.Until), Settings: s})
	}
	return res, nil
}
