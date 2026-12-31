package core

import "strings"

// MaxCSS is the longest style that a user can write.
const MaxCSS = 20_000

// CSSLoads returns the part of a style that can load a file, or an empty text. A
// style that the user copied from a different person could tell a server what is
// on the screen. A backslash could hide such a part.
func CSSLoads(css string) string {
	css = strings.ToLower(css)
	for _, part := range []string{"url(", "src(", "image(", "image-set(", "@import", `\`} {
		if strings.Contains(css, part) {
			return part
		}
	}
	return ""
}
