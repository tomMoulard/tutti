package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	pb "github.com/Deniel9204/mautrix-googlechat/pkg/gchatmeow/proto"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/tomMoulard/tutti/internal/connector"
)

const (
	host    = "chat.google.com"
	site    = "https://" + host
	account = site + "/u/0/"
	maxFile = 200 << 20 // The limit of Google Chat.
	// frame is the state of the page that asks for a token. Google gives no
	// token without it.
	frame = `["h_hs",null,null,[1,0],null,null,"gmail.pinto-server_20230730.06_p0",1,null,[15,38,36,35,26,30,41,18,24,11,21,14,6],null,null,"3Mu86PSulM4.en..es5",0,null,null,[0]]`
)

// header tells the version of the page that Tutti speaks for.
var header = &pb.RequestHeader{
	ClientType: pb.RequestHeader_WEB.Enum(), ClientVersion: proto.Int64(2440378181258),
	ClientFeatureCapabilities: &pb.ClientFeatureCapabilities{SpamRoomInvitesLevel: pb.ClientFeatureCapabilities_FULLY_SUPPORTED.Enum()},
}

// jar puts the session in each request to Google, and keeps the new values of
// the cookies. Google ends a session that continues with the old ones.
type jar struct {
	next http.RoundTripper
	save func(session) error

	mu  sync.Mutex
	now session
}

// tokenHeader has the token of the page. Only a host that gets the cookies gets
// it.
const tokenHeader = "X-Framework-Xsrf-Token" //nolint:gosec // This is a name, not a secret.

func within(name, domain string) bool { return name == domain || strings.HasSuffix(name, "."+domain) }

// RoundTrip implements http.RoundTripper. The client of the library changes the
// case of the names of the cookies, and Google then does not know them.
func (j *jar) RoundTrip(r *http.Request) (*http.Response, error) {
	name := r.URL.Hostname()
	r = r.Clone(r.Context())
	switch {
	case r.URL.Scheme == "https" && within(name, "googleusercontent.com"):
		r.Header.Del(tokenHeader)
		return j.next.RoundTrip(r) // The address has its own key.
	case r.URL.Scheme != "https" || !within(name, "google.com"):
		return nil, fmt.Errorf("%q is not a safe address of Google", name)
	}
	now := j.session()
	r.Header.Set("Cookie", now.header())
	r.Header.Set("User-Agent", now.Browser)
	res, err := j.next.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if err := j.keep(name, res.Cookies()); err != nil {
		_ = res.Body.Close()
		return nil, err
	}
	return res, nil
}

// keep takes the new cookies. Google removes a cookie when it refuses a
// request, but the session can continue, so Tutti keeps the old value.
func (j *jar) keep(from string, fresh []*http.Cookie) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	changed := false
	for _, k := range fresh {
		mine := from == host || strings.TrimPrefix(k.Domain, ".") == "google.com"
		gone := k.Value == "" || k.MaxAge < 0 || !k.Expires.IsZero() && k.Expires.Before(time.Now())
		if mine && !gone && j.now.Cookies[k.Name] != k.Value {
			j.now.Cookies[k.Name], changed = k.Value, true
		}
	}
	if !changed {
		return nil
	}
	return j.save(j.now.clone())
}

func (j *jar) session() session {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.now.clone()
}

// client speaks the protocol of the page of Google Chat. The client of the
// library repeats a message after a lost answer, so Tutti has its own.
type client struct {
	*jar

	web    *http.Client
	stream *http.Client // Without a limit of time.
	count  atomic.Int64
	token  atomic.Value // The token of the page, for each request.
}

func newClient(now session, save func(session) error, next http.RoundTripper) *client {
	j := &jar{next: next, save: save, now: now.clone()}
	c := &client{jar: j, web: &http.Client{Transport: j, Timeout: 5 * time.Minute}, stream: &http.Client{Transport: j}}
	c.token.Store("")
	return c
}

// refused is an answer of Google with a problem.
type refused struct {
	what   string
	status int
}

func (e *refused) Error() string {
	return fmt.Sprintf("Google Chat answers %d to %s", e.status, e.what)
}

// is tells if Google refused a request with this status.
func is(err error, status int) bool {
	var r *refused
	return errors.As(err, &r) && r.status == status
}

// do sends a request one time, and gives the start of the answer.
func do(ctx context.Context, web *http.Client, method, address string, h map[string]string, body []byte) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range h {
		r.Header.Set(k, v)
	}
	res, err := web.Do(r)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		return nil, &refused{r.URL.Path, res.StatusCode}
	}
	return res, nil
}

// fetch sends a request one time, and gives the complete answer.
func (c *client) fetch(ctx context.Context, method, address string, h map[string]string, body []byte) ([]byte, http.Header, error) {
	res, err := do(ctx, c.web, method, address, h, body)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxFile+1))
	if err == nil && len(data) > maxFile {
		err = errors.New("the file is too large")
	}
	return data, res.Header, err
}

var state = regexp.MustCompile(`>window\.WIZ_global_data = (\{.+?\});</script>`)

// signIn gets a new token. Google gives a login page to a session that ended.
func (c *client) signIn(ctx context.Context) error {
	q := url.Values{"origin": {"https://mail.google.com"}, "shell": {"9"}, "hl": {"en"}, "wfi": {"gtn-roster-iframe-id"}, "hs": {frame}}
	text, _, err := c.fetch(ctx, http.MethodGet, account+"mole/world?"+q.Encode(), map[string]string{"Referer": "https://mail.google.com/"}, nil)
	if err != nil {
		return err
	}
	var x struct {
		App   string `json:"qwAQke"`
		Token string `json:"SMqcke"`
	}
	if found := state.FindSubmatch(text); found == nil || json.Unmarshal(found[1], &x) != nil || x.App == "" {
		return errors.New("the page of Google Chat changed, so Tutti cannot read it")
	}
	if x.App == "AccountsSignInUi" || x.Token == "" {
		return fmt.Errorf("%w: Google ended the session, so copy the request again", connector.ErrLogin)
	}
	c.token.Store(x.Token)
	return nil
}

func (c *client) xsrf() string { return c.token.Load().(string) } //nolint:forcetypeassert // It always has a text.

// call asks the API. It repeats a request only when Google refused the token,
// because Google did nothing then.
func (c *client) call(ctx context.Context, what string, in, out proto.Message) error {
	m := in.ProtoReflect()
	m.Set(m.Descriptor().Fields().ByName("request_header"), protoreflect.ValueOfMessage(header.ProtoReflect()))
	body, err := proto.Marshal(in)
	if err != nil {
		return err
	}
	ask := func() ([]byte, error) {
		q := url.Values{"c": {strconv.FormatInt(c.count.Add(1), 10)}, "rt": {"b"}, "alt": {"proto"}, "key": {c.session().Key}}
		data, _, err := c.fetch(ctx, http.MethodPost, account+"api/"+what+"?"+q.Encode(), map[string]string{
			"Content-Type": "application/x-protobuf", "X-Goog-Encode-Response-If-Executable": "base64", tokenHeader: c.xsrf(),
		}, body)
		return data, err
	}
	data, err := ask()
	if is(err, http.StatusUnauthorized) {
		if err := c.signIn(ctx); err != nil {
			return err
		}
		data, err = ask()
	}
	if err != nil {
		return err
	}
	return decode(data, out)
}

// decode reads an answer. Google writes some of them as base64.
func decode(data []byte, out proto.Message) error {
	err := proto.Unmarshal(data, out)
	if err == nil {
		return nil
	}
	plain, wrong := base64.StdEncoding.DecodeString(string(bytes.Join(bytes.Fields(data), nil)))
	if wrong != nil {
		return err
	}
	proto.Reset(out)
	return proto.Unmarshal(plain, out)
}

// upload stores a file for a chat. No person sees it before the message.
func (c *client) upload(ctx context.Context, group string, f connector.File) (*pb.UploadMetadata, error) {
	_, h, err := c.fetch(ctx, http.MethodPost, site+"/uploads?"+url.Values{"group_id": {group}}.Encode(), map[string]string{
		"X-Goog-Upload-Protocol": "resumable", "X-Goog-Upload-Command": "start", "X-Goog-Upload-Content-Length": strconv.Itoa(len(f.Data)),
		"X-Goog-Upload-Content-Type": cmp.Or(f.MediaType, "application/octet-stream"), "X-Goog-Upload-File-Name": f.Name, tokenHeader: c.xsrf(),
	}, nil)
	if err != nil {
		return nil, err
	}
	data, _, err := c.fetch(ctx, http.MethodPut, h.Get("X-Goog-Upload-Url"), map[string]string{
		"X-Goog-Upload-Protocol": "resumable", "X-Goog-Upload-Command": "upload, finalize", "X-Goog-Upload-Offset": "0", tokenHeader: c.xsrf(),
	}, f.Data)
	if err != nil {
		return nil, err
	}
	out := &pb.UploadMetadata{}
	if err := decode(data, out); err != nil || out.GetAttachmentToken() == "" {
		return nil, errors.New("the server of Google Chat did not take the file")
	}
	return out, nil
}

// fileAddress returns the address of a file. Google opens it only for the
// session.
func fileAddress(u *pb.UploadMetadata) string {
	q := url.Values{"attachment_token": {u.GetAttachmentToken()}, "url_type": {"DOWNLOAD_URL"}}
	if kind := u.GetContentType(); strings.HasPrefix(kind, "image/") {
		q = url.Values{"attachment_token": {u.GetAttachmentToken()}, "url_type": {"FIFE_URL"}, "sz": {"w10000-h10000"}, "content_type": {kind}}
	}
	return site + "/api/get_attachment_url?" + q.Encode()
}

func (c *client) download(ctx context.Context, address string) ([]byte, error) {
	data, _, err := c.fetch(ctx, http.MethodGet, address, nil, nil)
	return data, err
}
