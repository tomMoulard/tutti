// Package meta has the parts that the programs for Instagram and Messenger
// share: the cookies, the connection, the files, and the problems of the
// websites of Meta.
package meta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/methods"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"

	"github.com/tomMoulard/tutti/internal/connector"
)

// maxFile is the largest file that a program downloads.
const maxFile = 100 << 20

// Explain translates the problems that only the user can solve. It leaves out
// the first error, because its address can contain a key.
func Explain(network string, err error) error {
	is := func(targets ...error) bool {
		return slices.ContainsFunc(targets, func(t error) bool { return errors.Is(err, t) })
	}
	switch {
	case is(httpclient.ErrTokenInvalidated):
		return fmt.Errorf("%w: %s closed the session, so give the cookies again", connector.ErrLogin, network)
	case is(httpclient.ErrChallengeRequired, httpclient.ErrCheckpointRequired, httpclient.ErrConsentRequired):
		return fmt.Errorf("%w: %[2]s has a question for you. Open %[2]s in the browser and answer it, then connect again", connector.ErrLogin, network)
	case is(httpclient.ErrAccountSuspended):
		return fmt.Errorf("%w: %[2]s suspended this account. Open %[2]s in the browser to see the reason", connector.ErrLogin, network)
	case is(httpclient.ErrRateLimited):
		return fmt.Errorf("too many requests for %s: wait before you try again", network)
	}
	return err
}

// ErrLost tells that a message can be on the network already. Nobody sends it
// again, except the user.
var ErrLost = errors.New("no answer tells if the message left")

// Lost is ErrLost with the place where the user finds the answer.
func Lost(network string) error {
	return fmt.Errorf("%w: look at %s before you send it again", ErrLost, network)
}

// Unknown separates a message that the network refused from a lost answer.
func Unknown(network string, err error) error {
	var refused *types.ErrorResponse
	if known := Explain(network, err); errors.As(err, &refused) || !errors.Is(known, err) {
		return known
	}
	return fmt.Errorf("%w (%w)", Lost(network), err)
}

// NewID returns the ID that a program gives to its message.
func NewID() string { return strconv.FormatInt(methods.GenerateEpochID(), 10) }

// Transport is a normal connection. The library imitates the encrypted
// connection of Chrome, to hide that it is not a browser. Tutti does not hide,
// so it replaces that part.
func Transport() http.RoundTripper {
	return &http.Transport{Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: 20 * time.Second, IdleConnTimeout: 90 * time.Second, ForceAttemptHTTP2: true}
}

// Files uploads and downloads files.
type Files struct {
	web    *httpclient.HTTPClient
	plain  *http.Client
	reload func(context.Context) error
}

// Use gives the transport to a client of the library, and returns its files.
// reload gets the keys of the page again.
func Use(web *httpclient.HTTPClient, transport http.RoundTripper, reload func(context.Context) error) Files {
	web.SetTransportOverride(transport)
	web.HTTP.Timeout = 5 * time.Minute // A file can be large.
	web.GetWebsocketDialer().HTTPClient.Transport = transport
	return Files{web, &http.Client{Transport: transport, Timeout: 5 * time.Minute}, reload}
}

// Upload stores a file on the website. No person sees it before the message.
func (f Files) Upload(ctx context.Context, thread int64, x connector.File) (int64, error) {
	media := &httpclient.MercuryUploadMedia{Filename: url.PathEscape(x.Name), MimeType: x.MediaType, MediaData: x.Data, IsVoiceClip: x.Voice && x.MediaType == "audio/mp4"}
	res, err := f.web.SendMercuryUploadRequest(ctx, thread, media)
	if errors.Is(err, types.ErrPleaseReloadPage) { // The keys of the page are too old.
		if err := f.reload(ctx); err != nil {
			return 0, err
		}
		res, err = f.web.SendMercuryUploadRequest(ctx, thread, media)
	}
	if err != nil {
		return 0, err
	}
	if data := res.Payload.RealMetadata; data != nil && data.GetFbId() != 0 {
		return data.GetFbId(), nil
	}
	return 0, errors.New("the file did not arrive on the network")
}

// Download gets a file without the cookies, because its address has the key.
func (f Files) Download(ctx context.Context, address string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	res, err := f.plain.Do(r)
	if err != nil {
		return nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxFile+1))
	if err == nil && len(data) > maxFile {
		err = errors.New("the file is too large")
	}
	return data, err
}

// Download gets a file from a safe address.
func Download(ctx context.Context, address string, get func(context.Context, string) ([]byte, error)) ([]byte, error) {
	if u, err := url.Parse(address); err != nil || u.Scheme != "https" {
		return nil, errors.New("this file has no safe address")
	}
	data, err := get(ctx, address)
	if err != nil {
		return nil, fmt.Errorf("the file does not arrive, maybe because its link is too old: %w", err)
	}
	return data, nil
}

// Photo gets a photo when it is not the version that the hub has. The end of
// the address changes with the time, so the start of it is the version.
func Photo(ctx context.Context, address, version string, get func(context.Context, string) ([]byte, error)) (connector.Photo, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" {
		return connector.Photo{}, nil
	}
	p := connector.Photo{Version: u.Path}
	if p.Version != version {
		p.Data, err = Download(ctx, address, get)
	}
	return p, err
}

// ReadCookies reads the cookies of a form. It accepts the values with the
// quotes that a browser shows.
func ReadCookies(platform types.Platform, fields map[string]string, names ...cookies.MetaCookieName) (*cookies.Cookies, error) {
	values := map[cookies.MetaCookieName]string{}
	for _, name := range names {
		value := strings.Trim(strings.TrimSpace(fields[string(name)]), `"`)
		if strings.ContainsAny(value, "; \t\r\n\"") {
			return nil, errors.New("copy only the value of each cookie")
		}
		if value != "" {
			values[name] = value
		}
	}
	jar := &cookies.Cookies{Platform: platform}
	jar.UpdateValues(values)
	return jar, nil
}

// Saver returns a function that saves a login when it changed, because the
// websites change some cookies.
func Saver(login any, last string, save func(json.RawMessage) error) func() error {
	return func() error {
		text, err := json.Marshal(login)
		if err != nil || string(text) == last {
			return err
		}
		if err := save(text); err != nil {
			return err
		}
		last = string(text)
		return nil
	}
}

// Link returns an address of the web, without the redirection of Meta.
func Link(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" {
		return ""
	}
	if u.Host == "l.facebook.com" || u.Host == "l.instagram.com" {
		return Link(u.Query().Get("u"))
	}
	return address
}

// Describe takes the name and the type of a file from its address, because the
// website does not always give them.
func Describe(address, name, mediaType string) connector.File {
	f := connector.File{Name: name, MediaType: mediaType, Remote: address}
	u, err := url.Parse(address)
	if err != nil {
		return f
	}
	base := path.Base(u.Path)
	ext := strings.ToLower(path.Ext(base))
	kind := map[string]string{".mp4": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm"}[ext]
	if kind == "" {
		kind = mime.TypeByExtension(ext)
	}
	if ext == "" || kind == "" {
		return f
	}
	f.Name = base
	if major, _, _ := strings.Cut(mediaType, "/"); strings.HasPrefix(kind, major) {
		f.MediaType = kind // A sound can have the extension of a video.
	}
	return f
}
