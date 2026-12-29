package core

import (
	"cmp"
	"slices"
)

const (
	// ContactsPhoto is the ID of the photo from an address book.
	ContactsPhoto = "contacts"
	// OwnPhoto is the ID of a photo that the owner keeps.
	OwnPhoto = "own"
)

// PhotoSource is a place that has a photo of a person: an identity, an address
// book, or the owner.
type PhotoSource struct {
	ID      string
	Network string // Only for an identity.
	Photo   string
}

// PhotoChoice is what the owner selected for a person. The zero value means the
// initials.
type PhotoChoice struct {
	// Follows is the ID of the source that the photo changes with.
	Follows string
	// Photo is a photo that never changes.
	Photo string
}

// PickPhoto returns the photo of a person, and all the photos that the owner can
// select. Without a choice, the address book comes first, and then the networks
// in their order. An empty source means the initials. follows tells that the
// photo changes when the person changes it.
func PickPhoto(sources []PhotoSource, choice *PhotoChoice) (picked PhotoSource, all []PhotoSource, follows bool) {
	place := func(s PhotoSource) int {
		if s.ID == ContactsPhoto {
			return -1
		}
		return slices.IndexFunc(Networks, func(n NetworkInfo) bool { return n.ID == s.Network })
	}
	all = slices.SortedFunc(slices.Values(sources), func(a, b PhotoSource) int {
		return cmp.Or(cmp.Compare(place(a), place(b)), cmp.Compare(a.ID, b.ID))
	})
	if choice != nil && choice.Follows == "" {
		if choice.Photo == "" {
			return PhotoSource{}, all, false
		}
		if i := slices.IndexFunc(all, func(s PhotoSource) bool { return s.Photo == choice.Photo }); i >= 0 {
			return all[i], all, false
		}
		own := PhotoSource{ID: OwnPhoto, Photo: choice.Photo}
		return own, append(all, own), false
	}
	if choice != nil {
		if i := slices.IndexFunc(all, func(s PhotoSource) bool { return s.ID == choice.Follows }); i >= 0 {
			return all[i], all, true
		}
	}
	if len(all) == 0 {
		return PhotoSource{}, nil, true
	}
	return all[0], all, true
}
