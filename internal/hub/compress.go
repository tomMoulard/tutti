package hub

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

// smallFiles serves the files of the web client in a smaller form to a browser
// that accepts it. The script of the page has more than one megabyte, and a
// phone on a mobile network gets a third of it. Each file is made smaller one
// time, and again after a new build. The other requests go to next.
type smallFiles struct {
	files fs.FS
	next  http.Handler

	mu    sync.Mutex
	known map[string]smallFile
}

type smallFile struct {
	changed time.Time
	size    int64
	kind    string
	data    []byte
}

// smallKinds are the files that have text or a font. A picture is small already.
var smallKinds = map[string]bool{
	".js": true, ".mjs": true, ".css": true, ".html": true, ".json": true, ".map": true,
	".svg": true, ".txt": true, ".ttf": true, ".wasm": true,
}

func (s *smallFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if r.URL.Path == "/" {
		name = "index.html"
	}
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	// The file server sends the address of an index page to its folder.
	if !get || !smallKinds[path.Ext(name)] || strings.HasSuffix(r.URL.Path, "/index.html") {
		s.next.ServeHTTP(w, r)
		return
	}
	// A proxy must not give the small form to a browser that cannot read it.
	w.Header().Add("Vary", "Accept-Encoding")
	if r.Header.Get("Range") != "" || !acceptsGzip(r.Header.Get("Accept-Encoding")) {
		s.next.ServeHTTP(w, r)
		return
	}
	f, ok := s.small(name)
	if !ok {
		s.next.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Type", f.kind)
	http.ServeContent(w, r, "", f.changed, bytes.NewReader(f.data))
}

// acceptsGzip reads the header of the browser, for example "gzip, deflate, br".
func acceptsGzip(header string) bool {
	for part := range strings.SplitSeq(header, ",") {
		name, options, _ := strings.Cut(strings.TrimSpace(part), ";")
		refused := strings.TrimSpace(options) == "q=0" || strings.HasPrefix(strings.TrimSpace(options), "q=0.0")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") && !refused {
			return true
		}
	}
	return false
}

// small returns the small form of a file. It is false for a file that is not
// there, and the file server then gives the answer.
func (s *smallFiles) small(name string) (smallFile, bool) {
	file, err := s.files.Open(name)
	if err != nil {
		return smallFile{}, false
	}
	defer file.Close() //nolint:errcheck // It only reads.
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		return smallFile{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.known[name]; ok && old.changed.Equal(info.ModTime()) && old.size == info.Size() {
		return old, true
	}
	all, err := io.ReadAll(file)
	if err != nil {
		return smallFile{}, false
	}
	var out bytes.Buffer
	zip, _ := gzip.NewWriterLevel(&out, gzip.BestCompression) // The level is valid.
	_, _ = zip.Write(all)                                     // A buffer takes all.
	_ = zip.Close()
	kind := mime.TypeByExtension(path.Ext(name))
	if kind == "" {
		kind = http.DetectContentType(all)
	}
	f := smallFile{changed: info.ModTime(), size: info.Size(), kind: kind, data: out.Bytes()}
	if s.known == nil {
		s.known = map[string]smallFile{}
	}
	s.known[name] = f
	return f, true
}
