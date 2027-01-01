package hub

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	tuttiv1 "github.com/tomMoulard/tutti/gen/tutti/v1"
	"github.com/tomMoulard/tutti/internal/llm"
	"github.com/tomMoulard/tutti/internal/store/db"
)

// llmSettings returns a model. An empty ID gives the model in use.
func (h *Hub) llmSettings(ctx context.Context, id string) (llm.Settings, error) {
	row, err := h.q.GetModel(ctx, db.GetModelParams{OwnerID: h.ownerID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		if id != "" {
			// A different model is possibly a different company, so Tutti
			// never selects one.
			return llm.Settings{}, precondition("the selected model does not exist now: select a different one")
		}
		return llm.Settings{}, precondition("add a model in the settings of the assistant first")
	}
	if err != nil {
		return llm.Settings{}, err
	}
	s := llm.Settings{Name: row.Name, BaseURL: row.BaseUrl, Model: row.Model, Transport: h.transport}
	if len(row.SealedKey) > 0 {
		if s.APIKey, err = h.secrets.Open(row.SealedKey, h.ownerID); err != nil {
			return s, precondition("%w", err)
		}
	}
	return s, nil
}

func (h *Hub) toolsChanged() {
	h.bus.publish(&tuttiv1.SubscribeResponse{Kind: tuttiv1.ChangeKind_CHANGE_KIND_TOOLS})
}

func protoModel(m db.LlmModel) *tuttiv1.Model {
	return &tuttiv1.Model{
		Id: m.ID, Name: m.Name, BaseUrl: m.BaseUrl, Model: m.Model, HasApiKey: len(m.SealedKey) > 0, KeyEnd: m.KeyEnd, InUse: m.InUse,
	}
}

// ListModels implements the API.
func (h *Hub) ListModels(ctx context.Context, _ *tuttiv1.ListModelsRequest) (*tuttiv1.ListModelsResponse, error) {
	rows, err := h.q.ListModels(ctx, h.ownerID)
	res := &tuttiv1.ListModelsResponse{}
	for _, m := range rows {
		res.Models = append(res.Models, protoModel(m))
	}
	return res, err
}

// ListEndpointModels implements the API.
func (h *Hub) ListEndpointModels(ctx context.Context, r *tuttiv1.ListEndpointModelsRequest) (*tuttiv1.ListEndpointModelsResponse, error) {
	s := llm.Settings{BaseURL: endpointURL(r.BaseUrl), APIKey: strings.TrimSpace(r.ApiKey), Transport: h.transport}
	if err := llm.CheckURL(s.BaseURL); err != nil {
		return nil, invalid("%w", err)
	}
	if s.APIKey == "" && r.ModelId != "" {
		saved, err := h.llmSettings(ctx, r.ModelId)
		if err != nil {
			return nil, err
		}
		if saved.BaseURL == s.BaseURL {
			s.APIKey = saved.APIKey
		}
	}
	models, err := llm.Models(ctx, s)
	if err != nil {
		return nil, connect.NewError(noModels(err), err)
	}
	return &tuttiv1.ListEndpointModelsResponse{Models: models}, nil
}

// noModels tells why an endpoint gives no list: it refuses the key, it has no
// list, or it does not answer. The user can correct each one in a different way.
func noModels(err error) connect.Code {
	var p llm.Problem
	if !errors.As(err, &p) {
		return connect.CodeUnimplemented
	}
	switch p.Status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return connect.CodeFailedPrecondition
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return connect.CodeUnimplemented
	}
	return connect.CodeUnavailable
}

func endpointURL(s string) string { return strings.TrimRight(strings.TrimSpace(s), "/") }

// SaveModel implements the API.
func (h *Hub) SaveModel(ctx context.Context, r *tuttiv1.SaveModelRequest) (*tuttiv1.SaveModelResponse, error) {
	p := db.SaveModelParams{
		ID: r.Model.GetId(), OwnerID: h.ownerID, Name: strings.TrimSpace(r.Model.GetName()), Model: strings.TrimSpace(r.Model.GetModel()),
		BaseUrl: endpointURL(r.Model.GetBaseUrl()), SealedKey: []byte{},
	}
	if err := llm.CheckURL(p.BaseUrl); err != nil {
		return nil, invalid("%w", err)
	}
	if p.Model == "" {
		return nil, invalid("the model name is missing")
	}
	if p.Name == "" {
		p.Name = p.Model
	}
	if p.ID == "" {
		p.ID = newID()
	} else {
		old, err := h.q.GetModel(ctx, db.GetModelParams{OwnerID: h.ownerID, ID: p.ID})
		if err != nil {
			return nil, found(err, "model")
		}
		if old.BaseUrl == p.BaseUrl {
			p.SealedKey, p.KeyEnd = old.SealedKey, old.KeyEnd
		}
	}
	if key := strings.TrimSpace(r.ApiKey); key != "" {
		p.SealedKey, p.KeyEnd = h.secrets.Seal(key, h.ownerID), ""
		if len(key) >= 16 {
			p.KeyEnd = key[len(key)-4:]
		}
	}
	if err := h.q.SaveModel(ctx, p); err != nil {
		return nil, err
	}
	saved, err := h.q.GetModel(ctx, db.GetModelParams{OwnerID: h.ownerID, ID: p.ID})
	h.toolsChanged()
	return &tuttiv1.SaveModelResponse{Model: protoModel(saved)}, err
}

// DeleteModel implements the API. If the model was in use, no model is in use
// after it, because only the user can send messages to a different company.
func (h *Hub) DeleteModel(ctx context.Context, r *tuttiv1.DeleteModelRequest) (*tuttiv1.DeleteModelResponse, error) {
	n, err := h.q.DeleteModel(ctx, db.DeleteModelParams{OwnerID: h.ownerID, ID: r.ModelId})
	if err == nil && n == 0 {
		err = found(pgx.ErrNoRows, "model")
	}
	h.toolsChanged()
	return &tuttiv1.DeleteModelResponse{}, err
}

// UseModel implements the API.
func (h *Hub) UseModel(ctx context.Context, r *tuttiv1.UseModelRequest) (*tuttiv1.UseModelResponse, error) {
	err := h.inTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := q.StopModel(ctx, h.ownerID); err != nil {
			return err
		}
		n, err := q.UseModel(ctx, db.UseModelParams{OwnerID: h.ownerID, ID: r.ModelId})
		if err == nil && n == 0 {
			err = found(pgx.ErrNoRows, "model")
		}
		return err
	})
	h.toolsChanged()
	return &tuttiv1.UseModelResponse{}, err
}

// TestModel implements the API.
func (h *Hub) TestModel(ctx context.Context, r *tuttiv1.TestModelRequest) (*tuttiv1.TestModelResponse, error) {
	if r.ModelId == "" {
		return nil, invalid("select a model")
	}
	settings, err := h.llmSettings(ctx, r.ModelId)
	if err != nil {
		return nil, err
	}
	answer, err := llm.Complete(ctx, settings, "This is a test of the connection.", "Say hello in five words or fewer.")
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	return &tuttiv1.TestModelResponse{Answer: answer}, nil
}
