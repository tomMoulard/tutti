package core

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var link = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"` + "`" + `]+`)

// FindLink returns the first web address of a text, or an empty text.
func FindLink(text string) string { return trimLink(link.FindString(text)) }

// HasLink tells if a text contains this complete web address.
func HasLink(text, address string) bool {
	return address != "" && slices.ContainsFunc(link.FindAllString(text, -1), func(found string) bool { return trimLink(found) == address })
}

func trimLink(found string) string {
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
