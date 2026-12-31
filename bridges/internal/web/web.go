// Package web gets the files of a network.
package web

import (
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Get returns the file of a request. It refuses a file above the limit, because
// the start of a file is not the file.
func Get(client *http.Client, r *http.Request, limit int) ([]byte, error) {
	res, err := client.Do(r) //nolint:gosec // The caller checks the address.
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("no file: status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New("the file is too large")
	}
	return data, nil
}
