package core

import (
	"slices"
	"strings"
)

// Card is a contact with its normalized phone numbers and email addresses.
type Card struct {
	ID, Name string
	Points   []string
	// Made is true for a contact that the user made in Tutti.
	Made bool
}

// Repeated returns the IDs of the contacts that show nothing new: the user
// changed the contact in Tutti, or a different address book has the same name
// with the same addresses or more.
func Repeated(cards []Card) map[string]bool {
	sorted := slices.Clone(cards)
	slices.SortStableFunc(sorted, func(a, b Card) int {
		if a.Made != b.Made {
			if a.Made {
				return -1
			}
			return 1
		}
		return len(b.Points) - len(a.Points)
	})
	out, seen := map[string]bool{}, map[string][]Card{}
	for _, c := range sorted {
		if !c.Made && slices.ContainsFunc(c.Points, func(p string) bool {
			return slices.ContainsFunc(seen[p], func(o Card) bool {
				return o.Made || (strings.EqualFold(o.Name, c.Name) && isPart(c.Points, o.Points))
			})
		}) {
			out[c.ID] = true
			continue
		}
		for _, p := range c.Points {
			seen[p] = append(seen[p], c)
		}
	}
	return out
}

// ContactPerson is a person who has an address of a contact.
type ContactPerson struct{ ContactID, PersonID string }

// OnePerson returns the groups of persons that are one contact. Two persons that
// the user keeps apart are never in one group.
func OnePerson(links []ContactPerson, apart [][2]string) [][]string {
	groupOf := map[string]*[]string{}
	var groups []*[]string
	first := map[string]string{} // The first person of each contact.
	for _, l := range links {
		if groupOf[l.PersonID] == nil {
			g := &[]string{l.PersonID}
			groupOf[l.PersonID], groups = g, append(groups, g)
		}
		if first[l.ContactID] == "" {
			first[l.ContactID] = l.PersonID
		}
		a, b := groupOf[first[l.ContactID]], groupOf[l.PersonID]
		if a == b || slices.ContainsFunc(apart, func(p [2]string) bool {
			return slices.Contains(*a, p[0]) && slices.Contains(*b, p[1]) || slices.Contains(*a, p[1]) && slices.Contains(*b, p[0])
		}) {
			continue
		}
		for _, id := range *b {
			groupOf[id] = a
		}
		*a, *b = append(*a, *b...), nil
	}
	var out [][]string
	for _, g := range groups {
		if len(*g) > 1 {
			out = append(out, *g)
		}
	}
	return out
}

func isPart(part, all []string) bool {
	return !slices.ContainsFunc(part, func(p string) bool { return !slices.Contains(all, p) })
}

// SplitName returns the first name and the rest of a name. An address book
// gives only the complete name.
func SplitName(name string) (first, last string) {
	first, last, _ = strings.Cut(strings.TrimSpace(name), " ")
	return first, strings.TrimSpace(last)
}
