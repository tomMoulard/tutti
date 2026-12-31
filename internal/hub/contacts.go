package hub

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/types/known/timestamppb"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/contacts"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// GetContacts implements the API. It returns no names, because a contact can
// belong to a hidden chat.
func (h *Hub) GetContacts(ctx context.Context, _ *tuttiv1.GetContactsRequest) (*tuttiv1.GetContactsResponse, error) {
	imports, err := h.q.ListImports(ctx, h.ownerID)
	res := &tuttiv1.GetContactsResponse{Available: h.contacts != nil}
	for _, i := range imports {
		source := tuttiv1.ContactSource(slices.Index(contactSources, i.Source)) //nolint:gosec // The list is short.
		res.Count += int32(i.Count)                                             //nolint:gosec // An address book is small.
		res.ImportedAt = timestamppb.New(i.ImportedAt)
		res.Imports = append(res.Imports, &tuttiv1.ContactImport{Source: source, At: res.ImportedAt, Device: i.Device})
	}
	return res, err
}

const (
	madeHere = "tutti" // The source of a contact that the user made.
	// maxContacts and maxAddresses are more than an address book has.
	maxContacts  = 50_000
	maxAddresses = 100
	maxDevice    = 100 // The characters of the name of a device.
)

// contactSources has the name of each ContactSource, in the order of its numbers.
var contactSources = []string{"computer", "phone", "mac", "added"}

// ImportContacts implements the API. A device gives its own address book, and
// without a source this computer reads the one that it has.
func (h *Hub) ImportContacts(ctx context.Context, r *tuttiv1.ImportContactsRequest) (*tuttiv1.ImportContactsResponse, error) {
	if r.Source < 0 || int(r.Source) >= len(contactSources) {
		return nil, invalid("unknown source of contacts")
	}
	if len(r.Contacts) > maxContacts {
		return nil, invalid("Tutti accepts %d contacts at most", maxContacts)
	}
	if len(r.Device) > maxDevice {
		return nil, invalid("the name of the device is too long")
	}
	book := contacts.Book{Region: r.Region}
	for _, c := range r.Contacts {
		book.Contacts = append(book.Contacts, contacts.Contact{Name: c.Name, Phones: c.Phones, Emails: c.Emails, Photo: c.Photo, PhotoVersion: c.PhotoVersion})
	}
	if r.Source == tuttiv1.ContactSource_CONTACT_SOURCE_UNSPECIFIED {
		var err error
		if book, err = h.readComputer(ctx, !r.Automatic); err != nil {
			return nil, err
		}
	}
	source := contactSources[r.Source]
	res, err := h.keepContacts(ctx, source, clean(r.Device), book)
	if err != nil {
		return nil, err
	}
	slog.Info("Tutti has new contacts", "source", source, "count", res.Count, "left out", res.LeftOut)
	h.bus.directory()
	return res, nil
}

// readComputer asks the system of this computer for its address book. Without
// asks, it shows no question about the permission.
func (h *Hub) readComputer(ctx context.Context, asks bool) (contacts.Book, error) {
	var none contacts.Book
	if h.contacts == nil {
		return none, precondition("Tutti cannot read the contacts of this computer")
	}
	if !h.contactsMu.TryLock() {
		return none, precondition("Tutti waits for your answer to the question about the contacts")
	}
	defer h.contactsMu.Unlock()
	book, err := h.contacts(ctx, asks)
	if errors.Is(err, contacts.ErrDenied) {
		return none, precondition("%w", err)
	}
	if err != nil {
		return none, connect.NewError(connect.CodeUnavailable, err)
	}
	return book, nil
}

// keepContacts stores the contacts of one source in place of the old ones. The
// contacts of a file replace only the old ones with the same addresses. A book
// without an address changes nothing: the device maybe hides the contacts.
func (h *Hub) keepContacts(ctx context.Context, source, device string, book contacts.Book) (*tuttiv1.ImportContactsResponse, error) {
	regions := h.bookRegions(source, book.Region)
	points := []string{} // Not nil, because nil means all the contacts of the source.
	var ids, names, owners []string
	var photos bookPhotos
	for _, c := range book.Contacts {
		var values []string
		for _, p := range c.Phones {
			values = append(values, core.FullPhone(p, regions...))
		}
		for _, e := range c.Emails {
			values = append(values, core.NormalizeEmail(e))
		}
		slices.Sort(values)
		values = slices.DeleteFunc(slices.Compact(values), func(v string) bool { return v == "" || strings.Contains(v, "\x00") })
		if len(values) == 0 {
			continue // It cannot link anything, so Tutti does not keep it.
		}
		id := newID()
		ids, names = append(ids, id), append(names, clean(c.Name))
		photos.add(id, c)
		for _, v := range values {
			owners, points = append(owners, id), append(points, v)
		}
	}
	if len(ids) == 0 {
		return nil, precondition("Tutti found no phone number and no email address, so it changed nothing")
	}
	res := &tuttiv1.ImportContactsResponse{Count: int32(len(ids)), LeftOut: int32(len(book.Contacts) - len(ids))} //nolint:gosec // An address book is small.
	old := db.DeleteContactsOfParams{OwnerID: h.ownerID, Source: source}
	if source == "added" {
		old.Points = points
	}
	h.bookMu.Lock()
	defer h.bookMu.Unlock()
	err := h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		before, err := q.ListContactPhotos(ctx, db.ListContactPhotosParams{OwnerID: h.ownerID, Source: source})
		if err != nil {
			return err
		}
		if err := q.DeleteContactsOf(ctx, old); err != nil {
			return err
		}
		if err := q.CreateContacts(ctx, db.CreateContactsParams{Ids: ids, OwnerID: h.ownerID, Source: source, Device: device, Names: names}); err != nil {
			return err
		}
		if err := q.CreateContactPoints(ctx, db.CreateContactPointsParams{ContactIds: owners, PointValues: points}); err != nil {
			return err
		}
		if res.MissingPhotos, err = photos.keep(ctx, q, h.ownerID, before); err != nil {
			return err
		}
		return h.useContacts(onTx(ctx, tx), q)
	})
	return res, err
}

// bookRegions returns the countries for the local numbers of an address book.
// The user writes them for the country of the phone or of the computer, and this
// country comes first. A file only has the language of the browser.
func (h *Hub) bookRegions(source, device string) []string {
	if source == "added" {
		return h.regions(device)
	}
	return append([]string{device}, h.regions(device)...)
}

// useContacts gives the names of the contacts to the persons without a name, and
// makes one chat of each contact.
func (h *Hub) useContacts(ctx context.Context, q *db.Queries) error {
	if err := q.NameFromContacts(ctx, db.NameFromContactsParams{OwnerID: h.ownerID, NoNames: noNames}); err != nil {
		return err
	}
	return h.mergeContacts(ctx, q)
}

func clean(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\x00", "")) }

// DeleteContacts implements the API.
func (h *Hub) DeleteContacts(ctx context.Context, _ *tuttiv1.DeleteContactsRequest) (*tuttiv1.DeleteContactsResponse, error) {
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		photos, err := q.ListContactPhotos(ctx, db.ListContactPhotosParams{OwnerID: h.ownerID})
		if err != nil {
			return err
		}
		if err := q.DeleteContacts(ctx, h.ownerID); err != nil {
			return err
		}
		blobs := make([]string, len(photos))
		for i, p := range photos {
			blobs[i] = p.PhotoID
		}
		return q.DeleteBlobs(ctx, blobs)
	})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.DeleteContactsResponse{}, nil
}

// addressBook is all the contacts of the user, with the hidden ones.
type addressBook struct {
	contacts []*tuttiv1.Contact // In the order of the names, without repetitions.
	repeated map[string]bool
	// linked is the person that the user selected for a contact.
	linked map[string]string
	// persons gives the persons of an address.
	persons map[string][]string
	hidden  map[string]bool
}

func (h *Hub) readContacts(ctx context.Context) (*addressBook, error) {
	hidden, err := h.hiddenNow(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListContacts(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	points, err := h.q.ListPersonPoints(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	merged, err := h.q.ListMergedPersons(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	b := &addressBook{linked: map[string]string{}, persons: map[string][]string{}, hidden: hidden}
	for _, p := range points {
		b.persons[p.Value] = append(b.persons[p.Value], p.PersonID)
	}
	now := intoLast(merged)
	cards := make([]core.Card, len(rows))
	for i, r := range rows {
		cards[i] = core.Card{ID: r.ID, Name: r.Name, Points: r.Points, Made: r.Source == madeHere}
		c := &tuttiv1.Contact{Id: r.ID, FirstName: r.FirstName, LastName: r.LastName, Note: r.Note, MadeHere: r.Source == madeHere, PhotoId: r.PhotoID}
		if !c.MadeHere {
			c.FirstName, c.LastName = core.SplitName(r.Name)
		}
		person := now(r.PersonID)
		if person != "" {
			b.linked[r.ID] = person
			c.PersonIds = append(c.PersonIds, person)
		}
		for _, p := range r.Points {
			if strings.Contains(p, "@") {
				c.Emails = append(c.Emails, p)
			} else {
				c.Phones = append(c.Phones, p)
			}
			for _, id := range b.persons[p] {
				if !slices.Contains(c.PersonIds, id) {
					c.PersonIds = append(c.PersonIds, id)
				}
			}
		}
		b.contacts = append(b.contacts, c)
	}
	b.repeated = core.Repeated(cards)
	// A contact that the user made takes the place of the one in an address book,
	// so it takes the photo too.
	photos := map[string]string{}
	for i, r := range rows {
		for _, p := range r.Points {
			if c := b.contacts[i]; c.MadeHere {
				c.PhotoId = cmp.Or(c.PhotoId, photos[p])
			} else {
				photos[p] = cmp.Or(photos[p], r.PhotoID)
			}
		}
	}
	return b, nil
}

// isHidden tells if a contact belongs to a hidden chat.
func (b *addressBook) isHidden(c *tuttiv1.Contact) bool {
	return anyIn(b.hidden, c.PersonIds)
}

func anyIn(chats map[string]bool, ids []string) bool {
	return slices.ContainsFunc(ids, func(id string) bool { return chats[id] })
}

// findContact returns the contact with this ID, but not the one of a hidden chat.
func (h *Hub) findContact(ctx context.Context, b *addressBook, id string) (*tuttiv1.Contact, error) {
	i := slices.IndexFunc(b.contacts, func(c *tuttiv1.Contact) bool { return c.Id == id })
	if i < 0 {
		return nil, found(pgx.ErrNoRows, "contact")
	}
	return b.contacts[i], h.guard(ctx, b.contacts[i].PersonIds...)
}

// ListContacts implements the API.
func (h *Hub) ListContacts(ctx context.Context, r *tuttiv1.ListContactsRequest) (*tuttiv1.ListContactsResponse, error) {
	return snapshot(ctx, h, func(ctx context.Context) (*tuttiv1.ListContactsResponse, error) {
		if err := h.guard(ctx, r.PersonId); err != nil {
			return nil, err
		}
		b, err := h.readContacts(ctx)
		if err != nil {
			return nil, err
		}
		res := &tuttiv1.ListContactsResponse{}
		for _, c := range b.contacts {
			if !b.repeated[c.Id] && !b.isHidden(c) && (r.PersonId == "" || slices.Contains(c.PersonIds, r.PersonId)) {
				res.Contacts = append(res.Contacts, c)
			}
		}
		return res, nil
	})
}

// checkContact reads the form of a contact. It returns the complete name and
// the normalized addresses.
func (h *Hub) checkContact(c *tuttiv1.Contact, region string) (p db.SaveContactParams, points []string, err error) {
	p = db.SaveContactParams{OwnerID: h.ownerID, FirstName: clean(c.GetFirstName()), LastName: clean(c.GetLastName()), Note: clean(c.GetNote())}
	p.Name = strings.TrimSpace(p.FirstName + " " + p.LastName)
	switch {
	case p.Name == "":
		return p, nil, invalid("write a first name or a last name")
	case len(p.FirstName) > 200 || len(p.LastName) > 200:
		return p, nil, invalid("the name is too long")
	case len(p.Note) > 10_000:
		return p, nil, invalid("the note is too long")
	case len(c.Phones)+len(c.Emails) > maxAddresses:
		return p, nil, invalid("a contact can have %d addresses at most", maxAddresses)
	}
	for _, s := range c.Phones {
		phone := h.fullPhone(s, region)
		if phone == "" {
			return p, nil, invalid("%q is not a complete phone number: write it with the country code, for example +33 6 12 34 56 78", s)
		}
		points = append(points, phone)
	}
	for _, s := range c.Emails {
		email := core.FullEmail(s)
		if email == "" {
			return p, nil, invalid("%q is not a complete email address", s)
		}
		points = append(points, email)
	}
	slices.Sort(points)
	return p, slices.Compact(points), nil
}

// newContactID gives the same ID to each request with the same key, so a device
// that lost the answer can ask again.
func (h *Hub) newContactID(key []byte) string {
	if len(key) == 0 {
		return newID()
	}
	return uuid.NewSHA1(uuid.NameSpaceOID, append([]byte(h.ownerID), key...)).String()
}

// SaveContact implements the API.
func (h *Hub) SaveContact(ctx context.Context, r *tuttiv1.SaveContactRequest) (*tuttiv1.SaveContactResponse, error) {
	p, points, err := h.checkContact(r.Contact, r.Region)
	if err != nil {
		return nil, err
	}
	b, err := h.readContacts(ctx)
	if err != nil {
		return nil, err
	}
	person := r.PersonId
	p.ID = h.newContactID(r.Key)
	if id := r.Contact.GetId(); id != "" {
		old, err := h.findContact(ctx, b, id)
		if err != nil {
			return nil, err
		}
		if old.MadeHere {
			p.ID = id
		}
		person = cmp.Or(person, b.linked[id])
	}
	var persons []string
	for _, v := range points {
		persons = append(persons, b.persons[v]...)
	}
	slices.Sort(persons)
	persons = slices.Compact(persons)
	// The new name must not tell that a hidden chat has this address.
	if err := h.guard(ctx, append(persons, person)...); err != nil {
		return nil, err
	}
	// A number of a family can belong to a person who has a contact already.
	if person == "" && len(persons) == 1 && !slices.ContainsFunc(b.contacts, func(c *tuttiv1.Contact) bool {
		return c.MadeHere && c.Id != p.ID && slices.Contains(c.PersonIds, persons[0])
	}) {
		person = persons[0]
	}
	if person == "" && len(points) == 0 {
		return nil, invalid("a contact needs a phone number or an email address")
	}
	p.PersonID = optional(person)
	err = h.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if person != "" {
			if _, err := q.GetPerson(ctx, db.GetPersonParams{OwnerID: h.ownerID, ID: person}); err != nil {
				return found(err, "person")
			}
			if err := q.RenamePerson(ctx, db.RenamePersonParams{OwnerID: h.ownerID, ID: person, Name: p.Name}); err != nil {
				return err
			}
		}
		if err := q.SaveContact(ctx, p); err != nil {
			return err
		}
		if err := q.DeleteContactPoints(ctx, db.DeleteContactPointsParams{OwnerID: h.ownerID, ID: p.ID}); err != nil {
			return err
		}
		if err := q.CreateContactPoints(ctx, db.CreateContactPointsParams{ContactIds: slices.Repeat([]string{p.ID}, len(points)), PointValues: points}); err != nil {
			return err
		}
		return h.useContacts(onTx(ctx, tx), q)
	})
	if err != nil {
		return nil, err
	}
	h.bus.directory()
	if b, err = h.readContacts(ctx); err != nil {
		return nil, err
	}
	c, err := h.findContact(ctx, b, p.ID)
	if err != nil {
		return nil, err
	}
	hidden, err := h.allHidden(ctx)
	return &tuttiv1.SaveContactResponse{Contact: c, Hidden: anyIn(hidden, c.PersonIds)}, err
}

// DeleteContact implements the API. The person keeps the name and the chat.
func (h *Hub) DeleteContact(ctx context.Context, r *tuttiv1.DeleteContactRequest) (*tuttiv1.DeleteContactResponse, error) {
	b, err := h.readContacts(ctx)
	if err != nil {
		return nil, err
	}
	c, err := h.findContact(ctx, b, r.ContactId)
	if err != nil {
		return nil, err
	}
	if !c.MadeHere {
		return nil, precondition("this contact comes from an address book: delete it there, then update the contacts")
	}
	if err := h.q.DeleteContact(ctx, db.DeleteContactParams{OwnerID: h.ownerID, ID: c.Id}); err != nil {
		return nil, err
	}
	h.bus.directory()
	return &tuttiv1.DeleteContactResponse{}, nil
}
