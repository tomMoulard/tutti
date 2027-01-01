package hub

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"connectrpc.com/connect"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/core"
	"github.com/tomMoulard/tutti/internal/store/db"
)

var errNoLocalModels = connect.NewError(connect.CodePermissionDenied, errors.New("only the first user can download a model, and only when Tutti runs at home"))

// localModelDownload downloads one model at a time. The hub forgets it when it
// stops, and Ollama continues the same files at the next try.
type localModelDownload struct {
	mu    sync.Mutex
	now   *download
	ended bool
	work  sync.WaitGroup
}

type download struct {
	model  core.LocalModel
	done   int64
	err    string
	cancel context.CancelFunc
}

// start runs work in place of the download that runs now.
func (l *localModelDownload) start(m core.LocalModel, work func(context.Context, *download)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ended {
		return
	}
	l.drop()
	ctx, cancel := context.WithCancel(context.Background())
	d := &download{model: m, cancel: cancel}
	l.now = d
	l.work.Go(func() {
		defer cancel()
		work(ctx, d)
	})
}

// stop ends the download, or forgets the one that failed.
func (l *localModelDownload) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.drop()
}

// drop is stop for a caller that holds the lock.
func (l *localModelDownload) drop() {
	if l.now != nil {
		l.now.cancel()
		l.now = nil
	}
}

// forgetProblem forgets a download that failed. One that runs continues.
func (l *localModelDownload) forgetProblem() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.now != nil && l.now.err != "" {
		l.now = nil
	}
}

// end stops the download and waits for it. No other one starts after it.
func (l *localModelDownload) end() {
	l.mu.Lock()
	l.ended = true
	l.drop()
	l.mu.Unlock()
	l.work.Wait()
}

func (l *localModelDownload) proto() *tuttiv1.LocalModelDownload {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.now == nil {
		return nil
	}
	return &tuttiv1.LocalModelDownload{LocalModelId: l.now.model.ID, DoneBytes: l.now.done, Error: l.now.err}
}

// ListLocalModels implements the API.
func (h *Hub) ListLocalModels(ctx context.Context, _ *tuttiv1.ListLocalModelsRequest) (*tuttiv1.ListLocalModelsResponse, error) {
	if h.ollama == nil {
		return &tuttiv1.ListLocalModelsResponse{}, nil
	}
	installed, err := h.ollama.Installed(ctx)
	ready := err == nil
	free, err := h.ollama.Free()
	if err != nil {
		return nil, err
	}
	missing, err := h.missingBytes(ctx)
	if err != nil {
		return nil, err
	}
	res := &tuttiv1.ListLocalModelsResponse{Offered: true, BaseUrl: h.localModelURL(), Ready: ready, FreeBytes: free, Download: h.localModel.proto()}
	for _, m := range core.LocalModels {
		res.Models = append(res.Models, &tuttiv1.LocalModel{
			Id: m.ID, Name: m.Name, Maker: m.Maker, Bytes: m.Bytes,
			Installed: slices.Contains(installed, m.ID), MissingBytes: missing(m), Fits: core.FitsDisk(missing(m), free),
		})
	}
	return res, nil
}

// DownloadLocalModel implements the API.
func (h *Hub) DownloadLocalModel(ctx context.Context, r *tuttiv1.DownloadLocalModelRequest) (*tuttiv1.DownloadLocalModelResponse, error) {
	if h.ollama == nil {
		return nil, errNoLocalModels
	}
	m, ok := core.FindLocalModel(r.LocalModelId)
	if !ok {
		return nil, invalid("select a model of the list")
	}
	installed, err := h.ollama.Installed(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if slices.Contains(installed, m.ID) {
		if err := h.addLocalModel(ctx, m); err != nil {
			return nil, err
		}
		h.localModel.forgetProblem()
		h.localModelChanged()
		return &tuttiv1.DownloadLocalModelResponse{}, nil
	}
	free, err := h.ollama.Free()
	if err != nil {
		return nil, err
	}
	missing, err := h.missingBytes(ctx)
	if err != nil {
		return nil, err
	}
	if !core.FitsDisk(missing(m), free) {
		return nil, precondition("the disk of the computer of Tutti has no space for %s", m.Name)
	}
	h.localModel.start(m, h.pullModel)
	h.localModelChanged()
	return &tuttiv1.DownloadLocalModelResponse{}, nil
}

// StopLocalModelDownload implements the API.
func (h *Hub) StopLocalModelDownload(context.Context, *tuttiv1.StopLocalModelDownloadRequest) (*tuttiv1.StopLocalModelDownloadResponse, error) {
	if h.ollama == nil {
		return nil, errNoLocalModels
	}
	h.localModel.stop()
	h.localModelChanged()
	return &tuttiv1.StopLocalModelDownloadResponse{}, nil
}

func (h *Hub) localModelChanged() {
	h.bus.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_LOCAL_MODEL})
}

// missingBytes returns a function that tells how much of a model is not on the
// disk yet. A download that stopped has a part of it there.
func (h *Hub) missingBytes(ctx context.Context) (func(core.LocalModel) int64, error) {
	rows, err := h.q.ListLocalModelParts(ctx, h.ownerID)
	if err != nil {
		return nil, err
	}
	parts := map[string][]string{}
	for _, x := range rows {
		parts[x.LocalModelID] = append(parts[x.LocalModelID], x.Digest)
	}
	return func(m core.LocalModel) int64 { return max(0, m.Bytes-h.ollama.OnDisk(parts[m.ID])) }, nil
}

// pullModel gets the files of a model, then adds it to the models of the user.
func (h *Hub) pullModel(ctx context.Context, d *download) {
	err := h.ollama.Pull(ctx, d.model.ID, h.watchDownload(ctx, d))
	if err == nil {
		err = h.addLocalModel(ctx, d.model)
	}
	l := &h.localModel
	l.mu.Lock()
	if err != nil {
		d.err = err.Error()
	} else if l.now == d {
		l.now = nil
	}
	l.mu.Unlock()
	h.localModelChanged()
}

// watchDownload keeps the names of the parts and the progress, and stops the
// download before the disk is full. Ollama tells its progress many times in
// each second, and the pages need it one time.
func (h *Hub) watchDownload(ctx context.Context, d *download) func(digest string, done int64) error {
	var last time.Time
	var part string
	return func(digest string, done int64) error {
		if digest != "" && digest != part {
			part = digest
			if err := h.q.AddLocalModelPart(ctx, db.AddLocalModelPartParams{OwnerID: h.ownerID, LocalModelID: d.model.ID, Digest: digest}); err != nil {
				return err
			}
		}
		if time.Since(last) < time.Second {
			return nil
		}
		last = time.Now()
		if free, err := h.ollama.Free(); err != nil || core.DiskIsFull(free) {
			return errors.Join(errors.New("the disk is almost full, so Tutti stopped the download"), err)
		}
		h.localModel.mu.Lock()
		d.done = done
		h.localModel.mu.Unlock()
		h.localModelChanged()
		return nil
	}
}

// addLocalModel adds a model of this computer to the models of the user, one
// time. The model in use stays in use, because only the user changes it.
func (h *Hub) addLocalModel(ctx context.Context, m core.LocalModel) error {
	models, err := h.ListModels(ctx, &tuttiv1.ListModelsRequest{})
	if err != nil {
		return err
	}
	for _, x := range models.Models {
		if x.BaseUrl == h.localModelURL() && x.Model == m.ID {
			return nil
		}
	}
	_, err = h.SaveModel(ctx, &tuttiv1.SaveModelRequest{Model: &tuttiv1.Model{Name: m.Name, BaseUrl: h.localModelURL(), Model: m.ID}})
	return err
}

// localModelURL is the address where Ollama speaks the format of OpenAI.
func (h *Hub) localModelURL() string { return h.ollama.URL + "/v1" }
