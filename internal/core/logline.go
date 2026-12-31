package core

import "regexp"

// private are the parts of a line of the log that can come from a message or
// tell who a person is: a text in quotes, the address of an email, and a long
// number, which can be a phone number.
var private = regexp.MustCompile("\"[^\"]*\"|`[^`]*`|“[^”]*”|[^\\s\"<>=:,]+@[^\\s\"<>=:,]+|\\+?\\d(?:[ .()-]{0,2}\\d){6,}")

// SafeLine hides the private parts of a line of the log.
func SafeLine(line string) string { return private.ReplaceAllString(line, "…") }
