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

func isPart(part, all []string) bool {
	return !slices.ContainsFunc(part, func(p string) bool { return !slices.Contains(all, p) })
}

// SplitName returns the first name and the rest of a name. An address book
// gives only the complete name.
func SplitName(name string) (first, last string) {
	first, last, _ = strings.Cut(strings.TrimSpace(name), " ")
	return first, strings.TrimSpace(last)
}
