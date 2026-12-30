package hub_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/hub"
	. "github.com/tomMoulard/tutti/internal/hubtest"
	"github.com/tomMoulard/tutti/internal/ollama"
)

const llama, phi = "llama3.2:3b", "phi4-mini:3.8b"

// fakeOllama simulates the program that runs the models. It has the model Phi
// already.
type fakeOllama struct {
	*ollama.Server
	free atomic.Int64
	// next has the lines of the download that runs.
	next chan string
	// ended gets the name of each model whose download lost its client.
	ended chan string
}

// withOllama starts the hub again with a simulated Ollama and 50 GB.
func withOllama(t *testing.T, e *Env) *fakeOllama {
	t.Helper()
	f := &fakeOllama{next: make(chan string), ended: make(chan string, 9)}
	f.free.Store(50e9)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/tags", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"models": [{"name": %q}, {"name": "other:1b"}]}`, phi)
	})
	mux.HandleFunc("POST /api/pull", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Error(err)
		}
		_ = http.NewResponseController(w).Flush()
		for {
			select {
			case line := <-f.next:
				_, _ = fmt.Fprintln(w, line)
				_ = http.NewResponseController(w).Flush()
				if strings.Contains(line, "success") || strings.Contains(line, "error") {
					return
				}
			case <-r.Context().Done():
				f.ended <- in.Model
				return
			}
		}
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	f.Server = &ollama.Server{URL: s.URL, Folders: []string{t.TempDir()}, Free: func() (int64, error) {
		n := f.free.Load()
		if n < 0 {
			return 0, errors.New("the disk does not answer")
		}
		return n, nil
	}}
	e.Ollama = f.Server
	e.Restart()
	return f
}

func localModels(t *testing.T, e *Env) *v1.ListLocalModelsResponse {
	t.Helper()
	return Must(e.ListLocalModels(t.Context(), &v1.ListLocalModelsRequest{}))(t)
}

func startDownload(t *testing.T, e *Env, id string) {
	t.Helper()
	Must(e.DownloadLocalModel(t.Context(), &v1.DownloadLocalModelRequest{LocalModelId: id}))(t)
}

func TestDownloadOfALocalModel(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	f := withOllama(t, e)
	list := localModels(t, e)
	if !list.Offered || !list.Ready || list.FreeBytes != 50e9 || list.Download != nil || len(list.Models) != 7 {
		t.Errorf("list = %v", list)
	}
	if m := list.Models[0]; m.Id != llama || m.Name != "Llama 3.2 3B" || m.Maker != "Meta" || m.Bytes != 2e9 || m.Installed || !m.Fits {
		t.Errorf("the first model = %v", m)
	}
	if !list.Models[1].Installed {
		t.Error("the model that Ollama has is not installed")
	}

	startDownload(t, e, llama)
	f.next <- `{"status": "pulling a", "digest": "a", "total": 2000000000, "completed": 500000000}`
	e.Eventually("the progress", func() bool { return localModels(t, e).Download.GetDoneBytes() == 5e8 })
	if models := Must(e.ListModels(ctx, &v1.ListModelsRequest{}))(t).Models; len(models) != 0 {
		t.Errorf("a model without its files = %v", models)
	}
	f.next <- `{"status": "success"}`
	e.Eventually("the end", func() bool { return localModels(t, e).Download == nil })
	models := Must(e.ListModels(ctx, &v1.ListModelsRequest{}))(t).Models
	if len(models) != 1 || models[0].Name != "Llama 3.2 3B" || models[0].Model != llama || models[0].BaseUrl != f.URL+"/v1" || !models[0].InUse {
		t.Errorf("models = %v", models)
	}

	// A model that is here needs no download, no space, and no second line. The
	// model in use does not change.
	f.free.Store(0)
	startDownload(t, e, phi)
	startDownload(t, e, phi)
	models = Must(e.ListModels(ctx, &v1.ListModelsRequest{}))(t).Models
	if len(models) != 2 || slices.ContainsFunc(models, func(m *v1.Model) bool { return m.InUse != (m.Model == llama) }) {
		t.Errorf("models = %v", models)
	}
}

func TestStopOfADownload(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	f := withOllama(t, e)
	Must(e.StopLocalModelDownload(ctx, &v1.StopLocalModelDownloadRequest{}))(t) // Nothing runs.
	startDownload(t, e, llama)
	startDownload(t, e, "qwen3:8b") // It takes the place of the first one.
	f.next <- `{"status": "pulling manifest"}`
	if d := localModels(t, e).Download; d.GetLocalModelId() != "qwen3:8b" || d.GetError() != "" {
		t.Errorf("download = %v", d)
	}
	Must(e.StopLocalModelDownload(ctx, &v1.StopLocalModelDownloadRequest{}))(t)
	for got := ""; got != "qwen3:8b"; {
		got = <-f.ended
	}
	if d := localModels(t, e).Download; d != nil {
		t.Errorf("after the stop = %v", d)
	}

	// The end of the hub also ends the download, and the hub forgets it.
	startDownload(t, e, "mistral:7b")
	f.next <- `{"status": "pulling manifest"}`
	e.Restart()
	if got := <-f.ended; got != "mistral:7b" {
		t.Errorf("the download that ended = %q", got)
	}
	if d := localModels(t, e).Download; d != nil {
		t.Errorf("after a new start = %v", d)
	}
	if models := Must(e.ListModels(ctx, &v1.ListModelsRequest{}))(t).Models; len(models) != 0 {
		t.Errorf("models = %v", models)
	}
}

func TestDownloadThatFails(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	f := withOllama(t, e)
	failed := func(want string) {
		t.Helper()
		e.Eventually(want, func() bool { return strings.Contains(localModels(t, e).Download.GetError(), want) })
	}
	startDownload(t, e, llama)
	f.next <- `{"error": "no connection"}`
	failed("no connection")

	// Something else fills the disk during the download.
	startDownload(t, e, llama)
	f.free.Store(9e8)
	f.next <- `{"status": "pulling a", "digest": "a", "total": 9, "completed": 1}`
	failed("almost full")

	// A model that is here already takes away the problem of the last download.
	startDownload(t, e, phi)
	if d := localModels(t, e).Download; d != nil {
		t.Errorf("after a different model = %v", d)
	}

	// Tutti starts no download without the space for it, or when it cannot know.
	download := func(id string) error {
		_, err := e.DownloadLocalModel(ctx, &v1.DownloadLocalModelRequest{LocalModelId: id})
		return err
	}
	f.free.Store(4e9)
	if m := localModels(t, e).Models; !m[0].Fits || m[2].Fits {
		t.Errorf("with 4 GB = %v", m)
	}
	wantCode(t, download("gemma3:4b"), connect.CodeFailedPrecondition)
	wantCode(t, download("llama3.1:405b"), connect.CodeInvalidArgument)
	f.free.Store(-1)
	if download(llama) == nil {
		t.Error("a download starts on an unknown disk")
	}
	if _, err := e.ListLocalModels(ctx, &v1.ListLocalModelsRequest{}); err == nil {
		t.Error("an unknown disk gives no error")
	}
	f.free.Store(50e9)
	f.URL = "http://127.0.0.1:1"
	if list := localModels(t, e); !list.Offered || list.Ready {
		t.Errorf("without Ollama = %v", list)
	}
	wantCode(t, download(llama), connect.CodeUnavailable)
}

// Ollama keeps the files of a download that stopped, so the next one needs less
// space, also after a new start of the hub.
func TestDownloadThatStoppedNeedsLessSpace(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	f := withOllama(t, e)
	startDownload(t, e, llama)
	f.next <- `{"status": "pulling manifest"}`
	f.next <- `{"status": "pulling a", "digest": "sha256:a", "total": 2000000000, "completed": 10000000}`
	f.next <- `{"status": "pulling a", "digest": "sha256:a", "total": 2000000000, "completed": 10000000}`
	blobs := filepath.Join(f.Folders[0], "blobs")
	if err := os.Mkdir(blobs, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blobs, "sha256-a-partial"), make([]byte, 10e6), 0o600); err != nil {
		t.Fatal(err)
	}
	e.Eventually("the name of the part", func() bool { return localModels(t, e).Models[0].MissingBytes < 2e9 })
	Must(e.StopLocalModelDownload(ctx, &v1.StopLocalModelDownloadRequest{}))(t)
	<-f.ended
	e.Restart()

	f.free.Store(4e9 - 9e6)
	if m := localModels(t, e).Models; !m[0].Fits || m[0].MissingBytes > 2e9-9e6 || m[2].MissingBytes != m[2].Bytes {
		t.Errorf("models = %v", m)
	}
	startDownload(t, e, llama)
	f.free.Store(4e9 - 20e6)
	if m := localModels(t, e).Models[0]; m.Fits {
		t.Errorf("without the space for the other bytes = %v", m)
	}

	// Without the name of a part, its files are lost for the next download.
	if _, err := e.Pool.Exec(ctx, "ALTER TABLE local_model_part RENAME COLUMN digest TO other"); err != nil {
		t.Fatal(err)
	}
	f.next <- `{"status": "pulling b", "digest": "sha256:b", "total": 9, "completed": 1}`
	<-f.ended
	if _, err := e.Pool.Exec(ctx, "ALTER TABLE local_model_part RENAME COLUMN other TO digest"); err != nil {
		t.Fatal(err)
	}
	e.Eventually("the problem of the database", func() bool { return localModels(t, e).Download.GetError() != "" })
}

// The disk belongs to the first user, and a server on the internet has no
// Ollama that a user can fill.
func TestOnlyTheFirstUserAtHomeDownloadsAModel(t *testing.T) {
	t.Parallel()
	e, ctx := Start(t), t.Context()
	refused := func(name string, e *Env) {
		t.Helper()
		if list := localModels(t, e); list.Offered || len(list.Models) > 0 {
			t.Errorf("%s: list = %v", name, list)
		}
		_, err := e.DownloadLocalModel(ctx, &v1.DownloadLocalModelRequest{LocalModelId: phi})
		wantCode(t, err, connect.CodePermissionDenied)
		_, err = e.StopLocalModelDownload(ctx, &v1.StopLocalModelDownloadRequest{})
		wantCode(t, err, connect.CodePermissionDenied)
	}
	refused("no Ollama", e)
	withOllama(t, e)
	if _, err := e.Pool.Exec(ctx, "INSERT INTO owner (id, name) VALUES ('ana', 'Ana')"); err != nil {
		t.Fatal(err)
	}
	refused("a second user", e.As("ana"))
	e.Site = Must(hub.ParseSite("https://app.example.com", "https://api.example.com"))(t)
	e.Restart()
	h := e.Hub
	if list := Must(h.ListLocalModels(ctx, &v1.ListLocalModelsRequest{}))(t); list.Offered {
		t.Errorf("on the internet: list = %v", list)
	}
}

func TestDownloadTellsADatabaseProblem(t *testing.T) {
	t.Parallel()
	e := Start(t)
	withOllama(t, e)
	EachFault(t, func() func(context.Context) error {
		if _, err := e.Pool.Exec(t.Context(), "DELETE FROM llm_model"); err != nil {
			t.Fatal(err)
		}
		return run1(e.Hub.DownloadLocalModel, &v1.DownloadLocalModelRequest{LocalModelId: phi})
	})
	for _, call := range []func(context.Context) error{
		run1(e.Hub.ListLocalModels, &v1.ListLocalModelsRequest{}),
		run1(e.Hub.DownloadLocalModel, &v1.DownloadLocalModelRequest{LocalModelId: llama}),
	} {
		EachFault(t, func() func(context.Context) error { return call })
	}
}
