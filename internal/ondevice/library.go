// Package ondevice keeps the programs and the language packs with which a device
// writes a voice message as text, and translates a message. The hub gets each
// file one time from its publisher, so a browser asks nobody else than its own
// hub.
package ondevice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// timeout is for one file of 40 MB on a slow connection.
const timeout = 30 * time.Minute

// ErrUnknown means that no file has this name.
var ErrUnknown = errors.New("Tutti has no such language pack") //nolint:staticcheck // The user reads it, and Tutti is a name.

// File is a part of a program, or a pack for some languages.
type File struct {
	Name string
	// Languages are the codes that the program knows. A pack of the translation
	// has two: from the first one into the second one. The parts that each
	// language needs have none.
	Languages []string
	Bytes     int64
	URL       string
	// Sum is the SHA-256 of the content.
	Sum string
}

// Library is a folder with the files that somebody asked for.
type Library struct {
	Speech, Translation []File
	folder              string
	// free lets one download run at a time, so two devices share it.
	free chan struct{}
}

// New returns the library of a folder. Nothing downloads before Open.
func New(folder string, speech, translation []File) *Library {
	return &Library{Speech: speech, Translation: translation, folder: folder, free: make(chan struct{}, 1)}
}

// Open returns a file, and downloads it first when the folder does not have it.
func (l *Library) Open(ctx context.Context, name string) (*os.File, error) {
	files := slices.Concat(l.Speech, l.Translation)
	at := slices.IndexFunc(files, func(f File) bool { return f.Name == name })
	if at < 0 {
		return nil, ErrUnknown
	}
	path := filepath.Join(l.folder, files[at].Name)
	if file, err := os.Open(path); !errors.Is(err, fs.ErrNotExist) { //nolint:gosec // The name is one of the list.
		return file, err
	}
	select {
	case l.free <- struct{}{}:
		defer func() { <-l.free }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// A different device possibly got it during the wait.
	if file, err := os.Open(path); !errors.Is(err, fs.ErrNotExist) { //nolint:gosec // As above.
		return file, err
	}
	if err := download(ctx, files[at], path); err != nil {
		return nil, fmt.Errorf("the hub cannot get the file %s: %w", name, err)
	}
	return os.Open(path) //nolint:gosec // As above.
}

// download writes a file with the correct content, or nothing. It continues
// when the device leaves, because the next one needs the file too.
func download(ctx context.Context, f File, path string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close() //nolint:errcheck // It only reads.
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("the answer is %s", res.Status)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	part := path + ".part"
	defer func() { _ = os.Remove(part) }()
	if err := write(part, io.LimitReader(res.Body, f.Bytes+1), f.Sum); err != nil {
		return err
	}
	return os.Rename(part, path)
}

// write makes a file, and fails when its content has a different sum.
func write(path string, content io.Reader, sum string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) //nolint:gosec // Open made the path.
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(file, hash), content)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if hex.EncodeToString(hash.Sum(nil)) != sum {
		return errors.New("its checksum is wrong")
	}
	return nil
}
