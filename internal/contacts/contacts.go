// Package contacts reads the address book of this computer.
package contacts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// ErrDenied is the error when the user or the system refused the permission.
var ErrDenied = errors.New("Tutti has no permission to read your contacts: allow it in System Settings > Privacy & Security > Contacts") //nolint:revive,staticcheck // Tutti is a name.

// Contact is one card of the address book.
type Contact struct {
	Name   string   `json:"name"`
	Phones []string `json:"phones"`
	Emails []string `json:"emails"`
	// Photo is a picture file. It is empty when the card has none.
	Photo []byte `json:"photo,omitempty"`
	// PhotoVersion names a photo that the device gives later.
	PhotoVersion string `json:"-"`
}

// Book is the content of an address book. Region is the country of the user,
// for example "FR". It completes the phone numbers without a country code.
type Book struct {
	Region   string    `json:"region"`
	Contacts []Contact `json:"contacts"`
}

// Reader reads an address book. With asks, it can show the question about the
// permission.
type Reader func(ctx context.Context, asks bool) (Book, error)

// Mac returns the reader for the helper app at this path. It returns nil when
// the app does not exist, for example on another system.
func Mac(app string) Reader {
	path, err := filepath.Abs(app)
	if err != nil {
		return nil
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return nil
	}
	return func(ctx context.Context, asks bool) (Book, error) { return readMac(ctx, path, asks) }
}

// opener is variable, so that the tests also run on a computer without macOS.
var opener = "/usr/bin/open"

func readMac(ctx context.Context, app string, asks bool) (Book, error) {
	// The user needs time to read the question.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp("", "tutti-contacts-") // Only this user can open it.
	if err != nil {
		return Book{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	file := filepath.Join(dir, "contacts.json")
	// "open" starts the app as its own program. Thus macOS asks for Tutti, and
	// not for the terminal that started the hub.
	args := []string{"-W", "-n", "-a", app, "--args", file}
	if !asks {
		// "-g" keeps the program of the user in front.
		args = append(append([]string{"-g"}, args...), "quiet")
	}
	out, startErr := exec.CommandContext(ctx, opener, args...).CombinedOutput() //nolint:gosec // The operator selects the path.
	if ctx.Err() != nil {
		return Book{}, errors.New("nobody answered the question about the contacts")
	}
	// When the helper ends before "open" waits for it, "open" fails. The answer
	// is complete then, so it is more important than the error.
	raw, err := os.ReadFile(file) //nolint:gosec // The path is ours.
	switch {
	case err != nil && startErr != nil:
		return Book{}, fmt.Errorf("cannot start the contacts helper: %w: %s", startErr, out)
	case err != nil:
		return Book{}, errors.New("the contacts helper gave no answer")
	}
	var answer struct {
		Book
		Denied bool   `json:"denied"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return Book{}, fmt.Errorf("contacts helper: %w", err)
	}
	switch {
	case answer.Denied:
		return Book{}, ErrDenied
	case answer.Error != "":
		return Book{}, errors.New(answer.Error)
	}
	return answer.Book, nil
}

// Simulated is a small address book for the simulated networks.
func Simulated(context.Context, bool) (Book, error) {
	return Book{Region: "FR", Contacts: []Contact{
		{Name: "Robert Chen", Phones: []string{"06 00 00 00 03"}, Emails: []string{"Bob@chen.example"}},
		{Name: "Emma Rossi", Emails: []string{"emma@example.com"}},
	}}, nil
}
