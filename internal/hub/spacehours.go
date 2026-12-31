package hub

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

func coreHours(h *tuttiv1.SpaceHours) core.Hours {
	return core.Hours{Weekdays: weekdays(h.GetWeekdays()), Start: int(h.GetStartMinute()), End: int(h.GetEndMinute())}
}

func protoHours(s db.Space) *tuttiv1.SpaceHours {
	return &tuttiv1.SpaceHours{Weekdays: s.Weekdays, StartMinute: s.StartMinute, EndMinute: s.EndMinute, Switches: s.Switches}
}

func coreSpaces(rows []db.Space) []core.Space {
	out := make([]core.Space, len(rows))
	for i, s := range rows {
		out[i] = core.Space{ID: s.ID, Accounts: s.Accounts, Hours: coreHours(protoHours(s)), Switches: s.Switches}
	}
	return out
}

// watchSpaces opens and closes the spaces at their hours, until ctx ends.
func (h *Hub) watchSpaces(ctx context.Context) {
	for {
		if err := h.switchSpace(ctx); err != nil && ctx.Err() == nil {
			slog.Error("open a space at its hours", "error", err)
		}
		nextMinute := time.Now().Truncate(time.Minute).Add(time.Minute)
		select {
		case <-ctx.Done():
			return
		case <-h.spaceWake:
		case <-time.After(time.Until(nextMinute)):
		}
	}
}

// switchSpace opens the space that the hours ask for now.
func (h *Hub) switchSpace(ctx context.Context) error {
	row, err := h.settingsRow(ctx)
	if err != nil || row.OpenSpaceID == nil || row.SpaceStays {
		return err
	}
	s, err := readOptions(row)
	if err != nil {
		return err
	}
	spaces, err := h.q.ListSpaces(ctx, h.ownerID)
	if err != nil {
		return err
	}
	open := *row.OpenSpaceID
	to, at := core.SpaceAt(coreSpaces(spaces), open, row.SpaceSince, time.Now().In(location(s)))
	if to == open {
		return nil
	}
	return h.changeProfile(ctx, func(q *db.Queries) error {
		return q.SwitchSpace(ctx, db.SwitchSpaceParams{OwnerID: h.ownerID, FromID: open, ToID: to, Since: row.SpaceSince, At: at})
	})
}

// switched tells which space the hours closed, until the user saw it.
func (h *Hub) switched(ctx context.Context, spaces []db.Space) (*tuttiv1.SpaceSwitch, error) {
	row, err := h.settingsRow(ctx)
	if err != nil {
		return nil, err
	}
	left := slices.IndexFunc(spaces, func(s db.Space) bool { return s.ID == value(row.SpaceLeftID) })
	if left < 0 {
		return nil, nil
	}
	s, err := readOptions(row)
	if err != nil {
		return nil, err
	}
	out := &tuttiv1.SpaceSwitch{FromSpaceId: spaces[left].ID, At: timestamppb.New(row.SpaceSince)}
	hours, now := coreHours(protoHours(spaces[left])), time.Now().In(location(s))
	if next := hours.Next(now); !next.IsZero() && !hours.Contains(now) {
		out.QuietUntil = timestamppb.New(next)
	}
	return out, nil
}

// outOfHours tells that each account of the news is only in spaces that are
// outside their hours.
func (h *Hub) outOfHours(ctx context.Context, n news, now time.Time) (bool, error) {
	rows, err := h.q.ListSpaces(ctx, h.ownerID)
	spaces := coreSpaces(rows)
	isOpen := func(account string) bool { return !core.OutOfHours(spaces, account, now) }
	return len(n.accounts) > 0 && !slices.ContainsFunc(n.accounts, isOpen), err
}
