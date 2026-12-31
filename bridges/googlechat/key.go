package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
)

// keySource is the public file of the library that has the key of the page of
// Google Chat. The key is the same for everybody, but it has the form of a
// secret, so it is not in this repository.
const keySource = "https://raw.githubusercontent.com/Deniel9204/mautrix-googlechat/v0.2609.2/pkg/gchatmeow/api.go"

var keyLine = regexp.MustCompile(`apiKey = "([\w-]+)"`)

func pageKey(ctx context.Context, web http.RoundTripper) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, keySource, http.NoBody)
	if err != nil {
		return "", err
	}
	res, err := web.RoundTrip(req)
	if err != nil {
		return "", fmt.Errorf("the key of the page of Google Chat is not available: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	text, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", err
	}
	found := keyLine.FindSubmatch(text)
	if found == nil {
		return "", errors.New("the key of the page of Google Chat is not available: try again later")
	}
	return string(found[1]), nil
}
