package main

import "embed"

// keyFolder has the key of the page of Google Chat after
// scripts/get-googlechat-key.sh. A build without the script has no key.
//
//go:embed all:key
var keyFolder embed.FS

func pageKey() string {
	key, _ := keyFolder.ReadFile("key/key.txt") // Start tells that it is missing.
	return string(key)
}
