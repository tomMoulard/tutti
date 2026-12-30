// Package ollama downloads models with the Ollama program of this computer.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Server is an Ollama program.
type Server struct {
	// URL is its address, for example "http://localhost:11434".
	URL string
	// Free returns the free space of the disk that holds the models.
	Free func() (int64, error)
}

// New returns the Ollama program at an address of this computer. The address
// of a different computer is an error, because its disk is not known here.
func New(address string) (*Server, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || (u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback()) {
		return nil, errors.New("the address of Ollama must be on this computer, such as http://localhost:11434")
	}
	folder := os.Getenv("OLLAMA_MODELS")
	if folder == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		folder = filepath.Join(home, ".ollama", "models")
	}
	return &Server{URL: strings.TrimRight(address, "/"), Free: func() (int64, error) { return freeSpace(folder) }}, nil
}

// freeSpace returns the free space of the disk of a folder. Ollama makes the
// folder at its first download, so the folder above it can answer.
func freeSpace(folder string) (int64, error) {
	var disk syscall.Statfs_t
	err := syscall.Statfs(folder, &disk)
	if above := filepath.Dir(folder); errors.Is(err, fs.ErrNotExist) && above != folder {
		return freeSpace(above)
	}
	if err != nil {
		return 0, fmt.Errorf("the free space of the disk: %w", err)
	}
	return int64(disk.Bavail) * int64(disk.Bsize), nil //nolint:gosec,unconvert // The types are different on Linux and on a Mac.
}

// Installed returns the names of the models that are on this computer.
func (s *Server) Installed(ctx context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	body, err := s.call(ctx, http.MethodGet, "/api/tags", nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	var out struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&out); err != nil {
		return nil, fmt.Errorf("the answer of Ollama is not valid: %w", err)
	}
	names := make([]string, 0, len(out.Models))
	for _, m := range out.Models {
		names = append(names, m.Name)
	}
	return names, nil
}

// Pull downloads a model until its end, or until ctx ends. It calls progress
// again and again with the bytes that arrived, and stops when progress returns
// an error. A second call continues a download that stopped.
func (s *Server) Pull(ctx context.Context, model string, progress func(done int64) error) error {
	in, err := json.Marshal(map[string]string{"model": model})
	if err != nil {
		return err
	}
	body, err := s.call(ctx, http.MethodPost, "/api/pull", in)
	if err != nil {
		return err
	}
	defer func() { _ = body.Close() }()
	// A model has several parts, and each line is about one of them.
	parts := map[string]int64{}
	var done int64
	for lines := json.NewDecoder(body); ; {
		var line struct {
			Status, Error, Digest string
			Completed             int64
		}
		if err := lines.Decode(&line); err != nil {
			return fmt.Errorf("Ollama stopped the download: %w", err) //nolint:revive,staticcheck // It is a name.
		}
		switch {
		case line.Error != "":
			return errors.New(line.Error)
		case line.Status == "success":
			return nil
		}
		done += line.Completed - parts[line.Digest]
		parts[line.Digest] = line.Completed
		if err := progress(done); err != nil {
			return err
		}
	}
}

// call sends one request and returns the body of a good answer.
func (s *Server) call(ctx context.Context, method, path string, in []byte) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.URL+path, bytes.NewReader(in))
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req) //nolint:gosec // The operator of the hub sets the address.
	if err != nil {
		return nil, fmt.Errorf("Ollama does not answer: %w", err) //nolint:revive,staticcheck // It is a name.
	}
	if res.StatusCode != http.StatusOK {
		defer func() { _ = res.Body.Close() }()
		text, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return nil, fmt.Errorf("Ollama returned %s: %s", res.Status, text) //nolint:revive,staticcheck // It is a name.
	}
	return res.Body, nil
}
