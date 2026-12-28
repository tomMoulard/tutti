package core

import (
	"net/url"
	"regexp"
	"strings"
)

var link = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"` + "`" + `]+`)

// FindLink returns the first web address of a text, or an empty text.
func FindLink(text string) string {
	found := link.FindString(text)
	for found != "" {
		last := found[len(found)-1]
		if strings.IndexByte(".,;:!?'*_", last) < 0 &&
			(last != ')' || strings.Count(found, "(") >= strings.Count(found, ")")) &&
			(last != ']' || strings.Count(found, "[") >= strings.Count(found, "]")) {
			break
		}
		found = found[:len(found)-1] // The end of the sentence is not in the address.
	}
	u, err := url.Parse(found)
	if err != nil || u.Host == "" || u.User != nil {
		return ""
	}
	return found
}
