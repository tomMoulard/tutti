// Package fonts gets the fonts of Google Fonts. The hub gets each file one time
// and gives it to its devices, so Google does not see who reads a message. The
// list of the fonts is a part of Tutti: scripts/list-fonts.mjs writes it.
package fonts

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	timeout  = time.Minute
	maxBytes = 20 << 20
)

var (
	// ErrUnknown means that no font has this name, or that no cut has.
	ErrUnknown = errors.New("Google Fonts has no such font") //nolint:staticcheck // The user reads it, and Google is a name.
	// ErrNoBold means that the browser draws the bold letters itself.
	ErrNoBold = errors.New("this font has no bold letters")
)

// Font is one line of the list.
type Font struct {
	Name string
	// Kind is sans, serif, mono, hand, or display.
	Kind string
	// weights are the ones without italics, for example 400.
	weights []int
}

//go:embed catalog.txt
var catalog string

// All has each font, the popular ones first.
var All = parse(catalog)

func parse(text string) []Font {
	var all []Font
	for line := range strings.Lines(text) {
		part := strings.Split(strings.TrimSpace(line), "|")
		f := Font{Name: part[0], Kind: part[1]}
		for w := range strings.SplitSeq(part[2], ",") {
			n, _ := strconv.Atoi(w) // The script writes only numbers.
			f.weights = append(f.weights, n)
		}
		all = append(all, f)
	}
	return all
}

// nearest returns the weight that is most similar to the wanted one.
func (f Font) nearest(weight int) int {
	return slices.MinFunc(f.weights, func(a, b int) int {
		return cmp.Compare(max(a-weight, weight-a), max(b-weight, weight-b))
	})
}

// Library is a folder with the files that somebody asked for.
type Library struct {
	folder string
	client *http.Client
}

// New returns the library of a folder. Nothing downloads before File.
func New(folder string) *Library {
	return &Library{folder: folder, client: &http.Client{Timeout: timeout}}
}

// File returns a font, and downloads it first when the folder does not have it.
// The cut is regular, bold, or sample, which has only the letters of the name.
func (l *Library) File(ctx context.Context, name, cut string) ([]byte, error) {
	at := slices.IndexFunc(All, func(f Font) bool { return f.Name == name })
	if at < 0 {
		return nil, ErrUnknown
	}
	f := All[at]
	query := url.Values{}
	switch regular, bold := f.nearest(400), f.nearest(600); {
	case cut == "regular":
		query.Set("family", fmt.Sprintf("%s:%d", name, regular))
	case cut == "bold" && bold == regular:
		return nil, ErrNoBold
	case cut == "bold":
		query.Set("family", fmt.Sprintf("%s:%d", name, bold))
	case cut == "sample":
		query.Set("family", fmt.Sprintf("%s:%d", name, regular))
		query.Set("text", name)
	default:
		return nil, ErrUnknown
	}
	path := filepath.Join(l.folder, strings.ReplaceAll(name, " ", "-")+"."+cut)
	if data, err := os.ReadFile(path); !errors.Is(err, fs.ErrNotExist) { //nolint:gosec // The name is one of the list.
		return data, err
	}
	data, err := l.download(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("the hub cannot get the font %s: %w", name, err)
	}
	return data, l.keep(path, data)
}

// address finds the file in the style sheet of Google.
var address = regexp.MustCompile(`url\((https://fonts\.gstatic\.com/[^)]+)\)`)

func (l *Library) download(ctx context.Context, query url.Values) ([]byte, error) {
	sheet, err := l.get(ctx, "https://fonts.googleapis.com/css?"+query.Encode())
	if err != nil {
		return nil, err
	}
	file := address.FindSubmatch(sheet)
	if file == nil {
		return nil, errors.New("the answer of Google has no font")
	}
	return l.get(ctx, string(file[1]))
}

func (l *Library) get(ctx context.Context, address string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	// A program that Google does not know gets one file with all the letters.
	req.Header.Set("User-Agent", "Tutti")
	res, err := l.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close() //nolint:errcheck // It only reads.
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the answer is %s", res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err == nil && len(data) > maxBytes {
		err = errors.New("the file is too large")
	}
	return data, err
}

// keep writes the file in one step, because two devices can ask at the same time.
func (l *Library) keep(path string, data []byte) error {
	if err := os.MkdirAll(l.folder, 0o700); err != nil {
		return err
	}
	part, err := os.CreateTemp(l.folder, "*.part")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(part.Name()) }()
	_, err = part.Write(data)
	if err := errors.Join(err, part.Close()); err != nil {
		return err
	}
	return os.Rename(part.Name(), path)
}
