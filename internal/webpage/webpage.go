// Package webpage reads the title and the picture of a web page. The address
// comes from other people, so a request never goes to a private network.
package webpage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// Page is what a preview shows.
type Page struct {
	Title, Description string
	Image              []byte
	ImageType          string
}

const (
	maxHTML  = 1 << 20
	maxImage = 2 << 20
	timeout  = 10 * time.Second
)

// imageTypes are the pictures that a browser shows without a danger. SVG is
// not one of them, because it can contain a script.
var imageTypes = []string{"image/png", "image/jpeg", "image/webp", "image/gif"}

// Reader loads pages.
type Reader struct{ client *http.Client }

// ErrPrivate is the error for an address in a private network.
var ErrPrivate = errors.New("this Tutti server connects to public addresses only")

// Dial opens a connection to a public address only. With local, it also
// connects to this computer, for a test.
func Dial(local bool) func(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		// The check is here and not on the name, because a name can give a
		// different address each time.
		at, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if ip := at.Addr().Unmap(); !public(ip) && (!local || !ip.IsLoopback()) {
			return ErrPrivate
		}
		return nil
	}}
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dialer.DialContext(ctx, network, address)
		if errors.Is(err, ErrPrivate) {
			return nil, ErrPrivate // The error of the dialer tells the address behind a name.
		}
		return conn, err
	}
}

// Transport sends requests with Dial.
func Transport(local bool) *http.Transport {
	// No proxy, because the check must see the address of the page.
	return &http.Transport{DialContext: Dial(local), TLSHandshakeTimeout: 5 * time.Second, DisableKeepAlives: true}
}

// New creates a reader. With local, it also loads pages of this computer.
func New(local bool) *Reader {
	return &Reader{client: &http.Client{
		Timeout: timeout, Transport: Transport(local),
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return checkScheme(r.URL)
		},
	}}
}

var closed = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2001::/32"),
}

func public(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	return !slices.ContainsFunc(closed, func(p netip.Prefix) bool { return p.Contains(ip) })
}

func checkScheme(u *url.URL) error {
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("%q is not a web address", u.Scheme)
	}
	return nil
}

func (r *Reader) get(ctx context.Context, address string, limit int64) (body []byte, mediaType string, final *url.URL, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, "", nil, err
	}
	if err := checkScheme(req.URL); err != nil {
		return nil, "", nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; LinkPreview)")
	req.Header.Set("Accept", "text/html,image/*;q=0.8")
	res, err := r.client.Do(req)
	if err != nil {
		return nil, "", nil, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return nil, "", nil, errors.New(res.Status)
	}
	body, err = io.ReadAll(io.LimitReader(res.Body, limit))
	return body, res.Header.Get("Content-Type"), res.Request.URL, err
}

// File loads a file. A file that is larger than limit is an error.
func (r *Reader) File(ctx context.Context, address string, limit int64) ([]byte, error) {
	data, _, _, err := r.get(ctx, address, limit+1)
	if err == nil && int64(len(data)) > limit {
		return nil, errors.New("the file is too large")
	}
	return data, err
}

// Read loads one page. A page without a title is an error.
func (r *Reader) Read(ctx context.Context, address string) (Page, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body, mediaType, final, err := r.get(ctx, address, maxHTML)
	if err != nil {
		return Page{}, err
	}
	if !strings.Contains(mediaType, "html") {
		return Page{}, fmt.Errorf("%s is not a page", mediaType)
	}
	text, err := charset.NewReader(bytes.NewReader(body), mediaType)
	if err != nil {
		return Page{}, err
	}
	p, image, err := parse(text)
	if err != nil {
		return Page{}, err
	}
	if p.Title == "" {
		return Page{}, errors.New("the page has no title")
	}
	if u, err := final.Parse(image); image != "" && err == nil {
		data, _, _, err := r.get(ctx, u.String(), maxImage+1)
		// The content decides the type, because a server can lie.
		if t := http.DetectContentType(data); err == nil && len(data) <= maxImage && slices.Contains(imageTypes, t) {
			p.Image, p.ImageType = data, t
		}
	}
	return p, nil
}

// parse reads the head of a page.
func parse(r io.Reader) (p Page, image string, err error) {
	doc, err := html.Parse(r)
	if err != nil {
		return p, "", err
	}
	meta, title := map[string]string{}, ""
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "title":
			if title == "" && n.FirstChild != nil {
				title = n.FirstChild.Data
			}
		case "meta":
			var name, content string
			for _, a := range n.Attr {
				switch a.Key {
				case "property", "name":
					name = strings.ToLower(a.Val)
				case "content":
					content = a.Val
				}
			}
			if meta[name] == "" {
				meta[name] = strings.TrimSpace(content)
			}
		}
	}
	first := func(values ...string) string {
		for _, v := range values {
			if v = strings.Join(strings.Fields(v), " "); v != "" {
				return v
			}
		}
		return ""
	}
	p.Title = short(first(meta["og:title"], meta["twitter:title"], title), 200)
	p.Description = short(first(meta["og:description"], meta["twitter:description"], meta["description"]), 300)
	return p, first(meta["og:image:secure_url"], meta["og:image"], meta["twitter:image"]), nil
}

func short(s string, limit int) string {
	s = strings.ToValidUTF8(s, "")
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + "..."
}
