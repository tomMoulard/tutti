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
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Server is an Ollama program.
type Server struct {
	// URL is its address, for example "http://localhost:11434".
	URL string
	// Folders are the places where it possibly keeps the models.
	Folders []string
	// Free returns the free space of the disk that holds the models.
	Free func() (int64, error)
}

// serviceFolder has the models when Ollama is a service of Linux with its own
// user, as its standard installation makes it.
const serviceFolder = "/usr/share/ollama/.ollama/models"

// New returns the Ollama program at an address of this computer. The address
// of a different computer is an error, because its disk is not known here.
func New(address string) (*Server, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || (u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback()) {
		return nil, errors.New("the address of Ollama must be on this computer, such as http://localhost:11434")
	}
	s := &Server{URL: strings.TrimRight(address, "/")}
	s.Free = s.free
	if folder := os.Getenv("OLLAMA_MODELS"); folder != "" {
		s.Folders = []string{folder}
	} else {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		s.Folders = []string{filepath.Join(home, ".ollama", "models"), serviceFolder}
	}
	return s, nil
}

// inUse returns the folders that are here, or each possible one before the
// first start of Ollama. A folder that Tutti cannot read is possibly in use.
func (s *Server) inUse() []string {
	here := slices.DeleteFunc(slices.Clone(s.Folders), func(folder string) bool {
		_, err := os.Stat(folder)
		return errors.Is(err, fs.ErrNotExist)
	})
	if len(here) == 0 {
		return s.Folders
	}
	return here
}

// free returns the space of the disk with the least of it, because Ollama does
// not tell which folder it uses.
func (s *Server) free() (int64, error) {
	least := int64(math.MaxInt64)
	for _, folder := range s.inUse() {
		n, err := freeSpace(folder)
		if err != nil {
			return 0, err
		}
		least = min(least, n)
	}
	return least, nil
}

// OnDisk returns the space that some parts of a model use already, also the
// parts that did not arrive completely. For two folders, it is the smaller one.
func (s *Server) OnDisk(digests []string) int64 {
	var least int64
	for i, folder := range s.inUse() {
		var n int64
		for _, digest := range digests {
			file := filepath.Join(folder, "blobs", strings.ReplaceAll(digest, ":", "-"))
			n += usedSpace(file) + usedSpace(file+"-partial")
		}
		if i == 0 || n < least {
			least = n
		}
	}
	return least
}

// usedSpace returns the space of a file on the disk, or 0 without the file. A
// part has its complete size from the start, so its size tells nothing.
func usedSpace(file string) int64 {
	var info syscall.Stat_t
	if syscall.Stat(file, &info) != nil {
		return 0
	}
	return info.Blocks * 512
}

// freeSpace returns the free space of the disk of a folder. When the folder is
// not here yet, or is closed for Tutti, the folder above it answers.
func freeSpace(folder string) (int64, error) {
	var disk syscall.Statfs_t
	err := syscall.Statfs(folder, &disk)
	if above := filepath.Dir(folder); (errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission)) && above != folder {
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
// again and again with the part that arrives now, or an empty text, and the
// bytes that arrived. It stops when progress returns an error. A second call
// continues a download that stopped.
func (s *Server) Pull(ctx context.Context, model string, progress func(digest string, done int64) error) error {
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
		if err := progress(line.Digest, done); err != nil {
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
