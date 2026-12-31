package core

import "strings"

// CommandAgent is the "User-Agent" of the command "tutti".
const CommandAgent = "tutti-command"

// DeviceName tells the program and the computer of a browser, from the text
// that it sends with each request. Another program gets a general name.
func DeviceName(userAgent string) string {
	if userAgent == "" {
		return ""
	}
	first := func(names [][2]string) string {
		for _, n := range names {
			if strings.Contains(userAgent, n[0]) {
				return n[1]
			}
		}
		return ""
	}
	system := first([][2]string{
		{"Android", "Android"}, {"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Macintosh", "Mac"}, {"Windows", "Windows"}, {"CrOS", "Chromebook"}, {"Linux", "Linux"},
	})
	if system == "" {
		return "A program"
	}
	// Many browsers also use the names of others, so the order is important.
	browser := first([][2]string{
		{"; wv)", "Tutti app"},
		{"Edg", "Edge"},
		{"OPR/", "Opera"},
		{"SamsungBrowser/", "Samsung Internet"},
		{"Firefox/", "Firefox"},
		{"FxiOS/", "Firefox"},
		{"CriOS/", "Chrome"},
		{"Chrome/", "Chrome"},
		{"Safari/", "Safari"},
		{"AppleWebKit/", "Tutti app"},
	})
	if browser == "" {
		browser = "A program"
	}
	return browser + " on " + system
}
