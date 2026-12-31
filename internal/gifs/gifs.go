// Package gifs searches for GIFs with GIPHY. Only the hub speaks to GIPHY, so
// the service sees the words of a search, but not who searches.
package gifs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

const (
	// maxResults fills the panel of the client some times.
	maxResults = 24
	// maxFile is the largest file that the hub takes.
	maxFile = 16 << 20
	timeout = 20 * time.Second
)

// ErrUnknown means that no GIF has this ID.
var ErrUnknown = errors.New("this GIF does not exist")

// GIF is a result of a search.
type GIF struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Library finds GIFs. The zero value is not usable.
type Library struct {
	key string
	// api and media are the addresses of the service. A test replaces them.
	api, media string
	client     *http.Client
}

// New returns the library of GIPHY for a key of the operator.
func New(key string) *Library {
	return &Library{key: key, api: "https://api.giphy.com/v1/gifs", media: "https://i.giphy.com/media", client: &http.Client{Timeout: timeout}}
}

// Find returns the GIFs for some words, or the ones that many people like now.
func (l *Library) Find(ctx context.Context, words string) ([]GIF, error) {
	method, query := "/trending", url.Values{"api_key": {l.key}, "limit": {fmt.Sprint(maxResults)}, "rating": {"pg-13"}}
	if words != "" {
		method = "/search"
		query.Set("q", words)
	}
	data, err := l.get(ctx, l.api+method+"?"+query.Encode())
	if err != nil {
		return nil, err
	}
	var found struct {
		Data []GIF `json:"data"`
	}
	if err := json.Unmarshal(data, &found); err != nil {
		return nil, errors.New("the GIF service gave an answer that Tutti cannot read")
	}
	return found.Data, nil
}

var isID = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

// Get returns the file of a GIF: the one to send, or a small one for the search.
func (l *Library) Get(ctx context.Context, id string, full bool) ([]byte, error) {
	if !isID.MatchString(id) {
		return nil, ErrUnknown
	}
	name := "200w.gif"
	if full {
		name = "giphy-downsized.gif"
	}
	return l.get(ctx, l.media+"/"+id+"/"+name)
}

func (l *Library) get(ctx context.Context, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("the address of the GIF service is not valid")
	}
	res, err := l.client.Do(req)
	if err != nil {
		// The text of the error must not contain the key of the operator.
		var inner *url.Error
		if errors.As(err, &inner) {
			err = inner.Err
		}
		return nil, fmt.Errorf("the GIF service does not answer: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return nil, ErrUnknown
	case res.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("the GIF service answers %q", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxFile+1))
	if err == nil && len(data) > maxFile {
		err = errors.New("this GIF is too large")
	}
	return data, err
}
