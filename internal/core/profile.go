package core

// Profile is a full set of options. Space is the space that turns it on, or
// empty when the user does this.
type Profile struct{ ID, Space string }

// NextProfile returns the profile that is on in a space, or an empty text. A
// profile that the user turned on stays on in each space.
func NextProfile(all []Profile, current, space string) string {
	next := ""
	for _, p := range all {
		if p.Space == "" && p.ID == current {
			return current
		}
		if p.Space != "" && p.Space == space {
			next = p.ID
		}
	}
	return next
}
