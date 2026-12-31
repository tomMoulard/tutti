package hub

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const maxProfiles = 20

// A profile never changes these options: the lock, the time that messages stay,
// who can use Tutti from outside, and what a device writes by itself. If not, the
// opening of a space could delete messages, or open Tutti to a program.
var (
	sameInProfiles = append([]protoreflect.Name{
		"keep_days", "keep_timed", "keep_deleted", "pause_import", "time_zone", "own_time_zone", "no_api", "no_command_line", "mcp",
	}, lockOptions...)
	sameInNetworks = []protoreflect.Name{"keep_days", "keep_timed", "import_days"}
)

func copyFields(names []protoreflect.Name, from, to protoreflect.Message) {
	for _, name := range names {
		f := from.Descriptor().Fields().ByName(name)
		if from.Has(f) {
			to.Set(f, from.Get(f))
		} else {
			to.Clear(f)
		}
	}
}

// keepCommon gives the options of now that no profile changes to the options of
// a profile. A pause of the notifications also continues.
func keepCommon(now, profile *tuttiv1.Settings) {
	copyFields(sameInProfiles, now.ProtoReflect(), profile.ProtoReflect())
	profile.Notifications = cmp.Or(profile.Notifications, &tuttiv1.NotificationSettings{})
	profile.Notifications.PausedUntil = now.Notifications.GetPausedUntil()
	rules := map[string]*tuttiv1.NetworkRules{}
	maps.Copy(rules, profile.NetworkRules)
	for id := range now.NetworkRules {
		rules[id] = cmp.Or(rules[id], &tuttiv1.NetworkRules{})
	}
	for id, rule := range rules {
		copyFields(sameInNetworks, now.NetworkRules[id].ProtoReflect(), rule.ProtoReflect())
	}
	profile.NetworkRules = rules
}

// changeProfile runs change, which can be the opening of a space, and turns on
// the profile that is then the right one.
func (h *Hub) changeProfile(ctx context.Context, change func(q *db.Queries) error) error {
	before, err := h.options(ctx)
	if err != nil {
		return err
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := change(q); err != nil {
			return err
		}
		return h.followSpace(ctx, q)
	})
	if err != nil {
		return err
	}
	h.spacesChanged()
	now, err := h.options(ctx)
	if err != nil {
		return err
	}
	h.useSettings(ctx, before, now)
	return nil
}

// followSpace turns on the profile of the open space.
func (h *Hub) followSpace(ctx context.Context, q *db.Queries) error {
	row, err := q.LockSettings(ctx, h.ownerID)
	if err != nil {
		return err
	}
	profiles, err := q.ListProfiles(ctx, h.ownerID)
	if err != nil {
		return err
	}
	all := make([]core.Profile, len(profiles))
	for i, p := range profiles {
		all[i] = core.Profile{ID: p.ID, Space: value(p.SpaceID)}
	}
	return h.turnOn(ctx, q, core.NextProfile(all, value(row.ProfileID), value(row.OpenSpaceID)))
}

// turnOn replaces the options with the ones of a profile, or with the ones from
// without a profile. The options of now go back where they came from.
func (h *Hub) turnOn(ctx context.Context, q *db.Queries, id string) error {
	row, err := q.LockSettings(ctx, h.ownerID)
	if err != nil || value(row.ProfileID) == id {
		return err
	}
	base := row.BaseOptions
	if row.ProfileID == nil {
		base = row.Options
	} else if err := q.KeepProfileOptions(ctx, db.KeepProfileOptionsParams{OwnerID: h.ownerID, ID: *row.ProfileID, Options: row.Options}); err != nil {
		return err
	}
	next := base
	if id == "" {
		base = nil
	} else {
		p, err := q.GetProfile(ctx, db.GetProfileParams{OwnerID: h.ownerID, ID: id})
		if err != nil {
			return found(err, "profile")
		}
		next = p.Options
	}
	now, err := readOptions(row)
	if err != nil {
		return err
	}
	options, err := readOptions(db.Setting{Options: next})
	if err != nil {
		return err
	}
	keepCommon(now, options)
	text, err := protojson.Marshal(options)
	if err != nil {
		return err
	}
	return q.SwitchProfile(ctx, db.SwitchProfileParams{OwnerID: h.ownerID, ProfileID: optional(id), Options: text, BaseOptions: base})
}

// leaveSpace ends the profile of a space that goes away. If not, the profile
// would stay on in each other space.
func (h *Hub) leaveSpace(ctx context.Context, q *db.Queries, id string) error {
	row, err := q.LockSettings(ctx, h.ownerID)
	if err != nil || value(row.OpenSpaceID) != id {
		return err
	}
	if err := q.SetOpenSpace(ctx, db.SetOpenSpaceParams{OwnerID: h.ownerID}); err != nil {
		return err
	}
	return h.followSpace(ctx, q)
}

// ListProfiles implements the API.
func (h *Hub) ListProfiles(ctx context.Context, _ *tuttiv1.ListProfilesRequest) (*tuttiv1.ListProfilesResponse, error) {
	row, err := h.q.GetSettings(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	profiles, err := h.q.ListProfiles(ctx, h.ownerID)
	res := &tuttiv1.ListProfilesResponse{}
	for _, p := range profiles {
		res.Profiles = append(res.Profiles, &tuttiv1.Profile{Id: p.ID, Name: p.Name, SpaceId: value(p.SpaceID), On: p.ID == value(row.ProfileID)})
	}
	return res, err
}

// SaveProfile implements the API.
func (h *Hub) SaveProfile(ctx context.Context, r *tuttiv1.SaveProfileRequest) (*tuttiv1.SaveProfileResponse, error) {
	name, err := shortName(r.Profile.GetName())
	if err != nil {
		return nil, err
	}
	profiles, err := h.q.ListProfiles(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	id, space := r.Profile.Id, optional(r.Profile.SpaceId)
	if id == "" && len(profiles) >= maxProfiles {
		return nil, precondition("you have %d profiles, which is the maximum", maxProfiles)
	}
	if space != nil {
		if _, err := h.q.GetSpace(ctx, db.GetSpaceParams{OwnerID: h.ownerID, ID: *space}); err != nil {
			return nil, found(err, "space")
		}
		if slices.ContainsFunc(profiles, func(p db.Profile) bool { return p.ID != id && value(p.SpaceID) == *space }) {
			return nil, precondition("this space has a profile: change that one")
		}
	}
	err = h.changeProfile(ctx, func(q *db.Queries) error {
		if id == "" {
			id = newID()
			return q.CreateProfile(ctx, db.CreateProfileParams{OwnerID: h.ownerID, ID: id, Name: name, SpaceID: space})
		}
		n, err := q.ChangeProfile(ctx, db.ChangeProfileParams{OwnerID: h.ownerID, ID: id, Name: name, SpaceID: space})
		return changed(n, err, "profile")
	})
	return &tuttiv1.SaveProfileResponse{Profile: &tuttiv1.Profile{Id: id, Name: name, SpaceId: value(space)}}, err
}

// DeleteProfile implements the API.
func (h *Hub) DeleteProfile(ctx context.Context, r *tuttiv1.DeleteProfileRequest) (*tuttiv1.DeleteProfileResponse, error) {
	return &tuttiv1.DeleteProfileResponse{}, h.changeProfile(ctx, func(q *db.Queries) error {
		row, err := q.LockSettings(ctx, h.ownerID)
		if err != nil {
			return err
		}
		if value(row.ProfileID) == r.ProfileId {
			if err := h.turnOn(ctx, q, ""); err != nil {
				return err
			}
		}
		n, err := q.DeleteProfile(ctx, db.DeleteProfileParams{OwnerID: h.ownerID, ID: r.ProfileId})
		return changed(n, err, "profile")
	})
}

// UseProfile implements the API.
func (h *Hub) UseProfile(ctx context.Context, r *tuttiv1.UseProfileRequest) (*tuttiv1.UseProfileResponse, error) {
	return &tuttiv1.UseProfileResponse{}, h.changeProfile(ctx, func(q *db.Queries) error {
		if r.ProfileId != "" {
			p, err := q.GetProfile(ctx, db.GetProfileParams{OwnerID: h.ownerID, ID: r.ProfileId})
			if err != nil {
				return found(err, "profile")
			}
			if p.SpaceID != nil {
				return precondition("this profile turns on with its space: open the space")
			}
		}
		return h.turnOn(ctx, q, r.ProfileId)
	})
}

// shortName checks the name of a thing that the user makes in the settings.
func shortName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 60 {
		return "", invalid("the name must have 1 to 60 characters")
	}
	return name, nil
}

// changed is an error when a query found no row.
func changed(rows int64, err error, what string) error {
	if err == nil && rows == 0 {
		err = pgx.ErrNoRows
	}
	return found(err, what)
}
