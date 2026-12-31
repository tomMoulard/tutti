package hub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/connector"
	"github.com/tomMoulard/tutti/internal/contacts"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/photo"
	"github.com/tomMoulard/tutti/internal/store/db"
)

const (
	// photoRound is the time in which one account gives maxRoundPhotos photos.
	// A network can block an account that asks for many at one time.
	photoRound     = 10 * time.Minute
	maxRoundPhotos = 20
	// photoPause is the time between two photos of the real networks.
	photoPause = time.Second
	// photoAge is the time after which the hub looks for a new photo.
	photoAge = 7 * 24 * time.Hour
	// photoRetry is the time before a new try after an error.
	photoRetry   = 6 * time.Hour
	photoTimeout = 30 * time.Second
	// maxContactPhotos is the number of photos of one address book.
	maxContactPhotos = 5000
	// maxPhotosTogether is the number of photos of one request. The client sends 40.
	maxPhotosTogether = 50
	maxPhotoRequest   = 20
)

// photosWanted starts a search for the photos that are missing.
func (h *Hub) photosWanted() {
	select {
	case h.photoWake <- struct{}{}:
	default: // The search starts already.
	}
}

// watchPhotos gets the photos of the persons and the groups until ctx ends.
func (h *Hub) watchPhotos(ctx context.Context) {
	// Many messages can arrive together, for example after a login. A network also
	// needs a short time to load its chats.
	gap := 10 * time.Second
	if h.simulated {
		gap = 50 * time.Millisecond
	}
	round := time.NewTicker(photoRound)
	defer round.Stop()
	used := map[string]int{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-round.C:
			clear(used)
		case <-h.photoWake:
		}
		h.wait(ctx, gap)
		if err := h.getPhotos(ctx, used); err != nil && ctx.Err() == nil {
			slog.Error("get the photos", "error", err)
		}
	}
}

func (h *Hub) wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// getPhotos asks the networks for the photos that are missing or old. used
// counts the photos of each account in this round.
func (h *Hub) getPhotos(ctx context.Context, used map[string]int) error {
	s, err := h.options(ctx)
	if err != nil || s.InitialsOnly {
		return err
	}
	for {
		accounts := []string{}
		for _, x := range h.links.list() {
			state := h.links.status(x).state
			if state == tuttiv1.AccountState_ACCOUNT_STATE_CONNECTED && x.connector.Capabilities().Photos && used[x.accountID] < maxRoundPhotos {
				accounts = append(accounts, x.accountID)
			}
		}
		if len(accounts) == 0 {
			return nil
		}
		rows, err := h.q.ListOldPhotos(ctx, db.ListOldPhotosParams{OwnerID: h.ownerID, Accounts: accounts, Before: time.Now().Add(-photoAge), Most: maxRoundPhotos})
		if err != nil || len(rows) == 0 {
			return err
		}
		changed := false
		for _, r := range rows {
			if used[r.AccountID] >= maxRoundPhotos {
				continue
			}
			used[r.AccountID]++
			isNew, err := h.getPhoto(ctx, r)
			if err != nil {
				return err
			}
			changed = changed || isNew
			if !h.simulated {
				h.wait(ctx, photoPause)
			}
		}
		if changed {
			h.bus.photo()
		}
	}
}

// getPhoto asks a network for one photo. A problem of the network keeps the old
// photo. It tells if the photo changed.
func (h *Hub) getPhoto(ctx context.Context, r db.ListOldPhotosRow) (bool, error) {
	x := h.links.get(r.AccountID)
	if x == nil {
		return false, nil // It disconnected just now.
	}
	source, ok := x.connector.(connector.Photographer)
	if !ok {
		return false, nil
	}
	want := connector.PhotoRequest{Address: r.Target, Version: r.Version}
	if r.IdentityID == "" {
		want = connector.PhotoRequest{ConversationID: r.Target, Version: r.Version}
	}
	netCtx, cancel := context.WithTimeout(ctx, photoTimeout)
	defer cancel()
	p, err := source.Photo(netCtx, want)
	checked := time.Now()
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		slog.Warn("no answer about a photo", "network", x.network, "group", r.IdentityID == "", "error", err)
		checked = checked.Add(photoRetry - photoAge)
		p = connector.Photo{Version: r.Version}
	}
	blob, version := optional(r.PhotoID), p.Version
	var data []byte
	switch {
	case len(p.Data) > 0:
		// A picture that Tutti cannot read is the same as no photo.
		if data, err = photo.Small(p.Data); err != nil {
			slog.Warn("a photo is not a good picture", "network", x.network)
		}
		blob = nil
	case err == nil && (p.Version == "" || p.Version != r.Version):
		blob = nil
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if data != nil {
			id := newID()
			if err := q.CreateBlob(ctx, db.CreateBlobParams{ID: id, Data: data}); err != nil {
				return err
			}
			blob = &id
		}
		var err error
		if r.IdentityID != "" {
			err = q.SaveIdentityPhoto(ctx, db.SaveIdentityPhotoParams{OwnerID: h.ownerID, IdentityID: &r.IdentityID, BlobID: blob, Version: version, CheckedAt: checked})
		} else {
			err = q.SaveGroupPhoto(ctx, db.SaveGroupPhotoParams{OwnerID: h.ownerID, ConversationID: &r.ConversationID, BlobID: blob, Version: version, CheckedAt: checked})
		}
		if err != nil || value(blob) == r.PhotoID {
			return err
		}
		return q.DeleteBlobs(ctx, []string{r.PhotoID})
	})
	return value(blob) != r.PhotoID, err
}

// personPhotos returns the sources and the choice of each person, or of one.
func (h *Hub) personPhotos(ctx context.Context, personID string) (map[string][]core.PhotoSource, map[string]*core.PhotoChoice, error) {
	rows, err := h.q.ListPhotoSources(ctx, db.ListPhotoSourcesParams{OwnerID: h.ownerID, PersonID: personID})
	if err != nil {
		return nil, nil, err
	}
	sources := map[string][]core.PhotoSource{}
	for _, r := range rows {
		sources[r.PersonID] = append(sources[r.PersonID], core.PhotoSource{ID: r.Source, Network: r.Network, Photo: r.PhotoID})
	}
	made, err := h.q.ListPhotoChoices(ctx, db.ListPhotoChoicesParams{OwnerID: h.ownerID, PersonID: personID})
	choices := map[string]*core.PhotoChoice{}
	for _, c := range made {
		choices[c.PersonID] = &core.PhotoChoice{Follows: c.Follows, Photo: c.PhotoID}
		if sources[c.PersonID] == nil {
			sources[c.PersonID] = nil // The person has an entry also without a source.
		}
	}
	return sources, choices, err
}

// photoFilter tells which persons and teams can show a photo in this request.
// With a hidden chat, a person needs a direct chat or a group that is not
// hidden. If not, the photo comes from a hidden group, or from one that the
// person left.
func (h *Hub) photoFilter(ctx context.Context) (func(id string) bool, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	if len(hidden) == 0 {
		return func(string) bool { return true }, nil
	}
	dir, err := h.loadTeams(ctx)
	if err != nil {
		return nil, err
	}
	direct, err := h.q.ListDirectPersons(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	shown := map[string]bool{"": true} // A contact without a chat.
	for _, id := range direct {
		shown[id] = true
	}
	for id, team := range dir.teams {
		if hidden[id] {
			continue
		}
		shown[id] = true
		for _, m := range team.Members {
			shown[m.PersonId] = true
		}
	}
	return func(id string) bool { return shown[id] && !hidden[id] }, nil
}

// ListPhotos implements the API.
func (h *Hub) ListPhotos(ctx context.Context, _ *tuttiv1.ListPhotosRequest) (*tuttiv1.ListPhotosResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListPhotosResponse, error) {
		res := &tuttiv1.ListPhotosResponse{}
		s, err := h.options(ctx)
		if err != nil || s.InitialsOnly {
			return res, err
		}
		visible, err := h.photoFilter(ctx)
		if err != nil {
			return nil, err
		}
		sources, choices, err := h.personPhotos(ctx, "")
		if err != nil {
			return nil, err
		}
		for id, list := range sources {
			if !visible(id) {
				continue
			}
			if picked, _, _ := core.PickPhoto(list, choices[id]); picked.Photo != "" {
				res.Photos = append(res.Photos, &tuttiv1.ChatPhoto{Target: &tuttiv1.ChatPhoto_PersonId{PersonId: id}, PhotoId: picked.Photo})
			}
		}
		teams, err := h.q.ListTeamPhotos(ctx, h.ownerID)
		for _, t := range teams {
			if visible(t.TeamID) {
				res.Photos = append(res.Photos, &tuttiv1.ChatPhoto{Target: &tuttiv1.ChatPhoto_TeamId{TeamId: t.TeamID}, PhotoId: t.PhotoID})
			}
		}
		return res, err
	})
}

// GetPhotos implements the API. A photo that only a hidden chat has does not
// exist for this request.
func (h *Hub) GetPhotos(ctx context.Context, r *tuttiv1.GetPhotosRequest) (*tuttiv1.GetPhotosResponse, error) {
	if len(r.PhotoIds) == 0 || len(r.PhotoIds) > maxPhotoRequest {
		return nil, invalid("ask for 1 to %d photos", maxPhotoRequest)
	}
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.GetPhotosResponse, error) {
		visible, err := h.photoFilter(ctx)
		if err != nil {
			return nil, err
		}
		rows, err := h.q.GetPhotos(ctx, db.GetPhotosParams{OwnerID: h.ownerID, Photos: r.PhotoIds})
		if err != nil {
			return nil, err
		}
		res, seen := &tuttiv1.GetPhotosResponse{}, map[string]bool{}
		for _, row := range rows {
			if seen[row.PhotoID] || slices.ContainsFunc(row.ChatIds, func(id string) bool { return !visible(id) }) {
				continue
			}
			seen[row.PhotoID] = true
			data, err := h.q.GetBlob(ctx, row.PhotoID)
			if err != nil {
				return nil, err
			}
			res.Photos = append(res.Photos, &tuttiv1.Photo{Id: row.PhotoID, Data: data})
		}
		return res, nil
	})
}

// ListPhotoChoices implements the API.
func (h *Hub) ListPhotoChoices(ctx context.Context, r *tuttiv1.ListPhotoChoicesRequest) (*tuttiv1.ListPhotoChoicesResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListPhotoChoicesResponse, error) {
		picked, all, follows, err := h.choicesOf(ctx, r.PersonId)
		if err != nil {
			return nil, err
		}
		res := &tuttiv1.ListPhotoChoicesResponse{Selected: picked.ID, KeepUpToDate: follows}
		for _, s := range all {
			res.Choices = append(res.Choices, &tuttiv1.PhotoChoice{Id: s.ID, Network: s.Network, PhotoId: s.Photo})
		}
		return res, nil
	})
}

func (h *Hub) choicesOf(ctx context.Context, personID string) (picked core.PhotoSource, all []core.PhotoSource, follows bool, err error) {
	if err := h.guard(ctx, personID); err != nil {
		return picked, nil, false, err
	}
	if _, err := h.q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: personID}); err != nil {
		return picked, nil, false, found(err, "person")
	}
	sources, choices, err := h.personPhotos(ctx, personID)
	if err != nil {
		return picked, nil, false, err
	}
	picked, all, follows = core.PickPhoto(sources[personID], choices[personID])
	return picked, all, follows, nil
}

// SetPhoto implements the API. It changes nothing on a network.
func (h *Hub) SetPhoto(ctx context.Context, r *tuttiv1.SetPhotoRequest) (*tuttiv1.SetPhotoResponse, error) {
	picked, all, _, err := h.choicesOf(ctx, r.PersonId)
	if err != nil {
		return nil, err
	}
	p := db.SavePhotoChoiceParams{OwnerID: h.ownerID, PersonID: &r.PersonId}
	var data []byte
	switch x := r.Photo.(type) {
	case *tuttiv1.SetPhotoRequest_Initials:
	case *tuttiv1.SetPhotoRequest_ChoiceId:
		i := slices.IndexFunc(all, func(s core.PhotoSource) bool { return s.ID == x.ChoiceId })
		switch {
		case i < 0:
			return nil, found(pgx.ErrNoRows, "photo")
		case r.KeepUpToDate && x.ChoiceId != core.OwnPhoto:
			p.Follows = x.ChoiceId
		default:
			p.BlobID = &all[i].Photo
		}
	case *tuttiv1.SetPhotoRequest_Data:
		if data, err = photo.Small(x.Data); err != nil {
			return nil, invalid("%w", err)
		}
	default:
		return nil, invalid("select a photo or the initials")
	}
	err = h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if data != nil {
			id := newID()
			if err := q.CreateBlob(ctx, db.CreateBlobParams{ID: id, Data: data}); err != nil {
				return err
			}
			p.BlobID = &id
		}
		if err := q.SavePhotoChoice(ctx, p); err != nil {
			return err
		}
		// No network and no address book has the last photo of the user.
		return q.DeleteBlobs(ctx, []string{picked.Photo})
	})
	if err != nil {
		return nil, err
	}
	h.bus.photo()
	return &tuttiv1.SetPhotoResponse{}, nil
}

// bookPhotos replaces the photos of an address book. A photo that did not change
// keeps its ID, so the devices do not load it again.
type bookPhotos struct {
	contacts, versions []string
	// data has the source of each version.
	data map[string][]byte
}

// add remembers the photo of a contact. It ignores the ones over the limit.
func (b *bookPhotos) add(contactID string, c contacts.Contact) {
	version := c.PhotoVersion
	if len(c.Photo) > 0 {
		sum := sha256.Sum256(c.Photo)
		version = hex.EncodeToString(sum[:])
	}
	if version == "" || len(b.contacts) >= maxContactPhotos {
		return
	}
	b.contacts, b.versions = append(b.contacts, contactID), append(b.versions, version)
	if b.data == nil {
		b.data = map[string][]byte{}
	}
	b.data[version] = c.Photo
}

// keep stores the photos after the contacts. old has the photos from before. It
// returns the versions of the photos that the device must give.
func (b *bookPhotos) keep(ctx context.Context, q *db.Queries, ownerID string, old []db.ListContactPhotosRow) (missing []string, err error) {
	ids := map[string]string{}
	var gone []string
	for _, o := range old {
		if o.PhotoID != "" {
			ids[o.Version], gone = o.PhotoID, append(gone, o.PhotoID)
		}
	}
	p := db.CreateContactPhotosParams{OwnerID: ownerID}
	for i, version := range b.versions {
		if _, ok := ids[version]; !ok {
			if ids[version], err = createPhoto(ctx, q, b.data[version]); err != nil {
				return nil, err
			}
			if len(b.data[version]) == 0 {
				missing = append(missing, version)
			}
		}
		p.Contacts, p.Photos, p.Versions = append(p.Contacts, b.contacts[i]), append(p.Photos, ids[version]), append(p.Versions, version)
	}
	if err := q.CreateContactPhotos(ctx, p); err != nil {
		return nil, err
	}
	return missing, q.DeleteBlobs(ctx, gone)
}

// createPhoto stores a small copy of a photo. It returns an empty ID for a photo
// that Tutti cannot read: the contact is then without a photo.
func createPhoto(ctx context.Context, q *db.Queries, data []byte) (string, error) {
	small, err := photo.Small(data)
	if err != nil {
		return "", nil //nolint:nilerr // The comment above tells why.
	}
	id := newID()
	return id, q.CreateBlob(ctx, db.CreateBlobParams{ID: id, Data: small})
}

// ImportContactPhotos implements the API.
func (h *Hub) ImportContactPhotos(ctx context.Context, r *tuttiv1.ImportContactPhotosRequest) (*tuttiv1.ImportContactPhotosResponse, error) {
	if len(r.Photos) > maxPhotosTogether {
		return nil, invalid("Tutti accepts %d photos at a time", maxPhotosTogether)
	}
	h.bookMu.Lock()
	defer h.bookMu.Unlock()
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		for _, p := range r.Photos {
			if err := h.fillPhoto(ctx, q, p); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.ImportContactPhotosResponse{}, nil
}

// fillPhoto gives a photo to the contacts that wait for it.
func (h *Hub) fillPhoto(ctx context.Context, q *db.Queries, p *tuttiv1.ContactPhoto) error {
	id, err := createPhoto(ctx, q, p.Data)
	if err != nil || id == "" {
		return err
	}
	filled, err := q.FillContactPhotos(ctx, db.FillContactPhotosParams{PhotoID: id, OwnerID: h.ownerID, Version: p.Version})
	if err == nil && filled == 0 {
		return q.DeleteBlobs(ctx, []string{id})
	}
	return err
}
