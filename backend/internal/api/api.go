// Package api holds the HTTP handlers used by the frontend.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/audience"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/campaign"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/delivery"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/httpserver"
)

const maxBodyBytes = 64 << 10

// Audiences proposes audience segments for a brief.
type Audiences interface {
	Preview(ctx context.Context, brief string) ([]audience.Segment, error)
}

// Campaigns creates campaigns, changes their text, and approves them.
type Campaigns interface {
	Create(ctx context.Context, brief string, rawRule []byte) (campaign.Campaign, error)
	WriteContent(ctx context.Context, id int64, version campaign.Version, onDraft func(content.Content)) (content.Content, error)
	SaveContent(ctx context.Context, id int64, version campaign.Version, text content.Content) error
	Approve(ctx context.Context, id int64, request campaign.ApprovalRequest) (campaign.Approval, error)
	Cancel(ctx context.Context, id int64) (delivery.Canceled, error)
}

// Register adds the API routes to mux.
func Register(mux *http.ServeMux, audiences Audiences, campaigns Campaigns) {
	mux.HandleFunc("POST /audience-previews", previewAudience(audiences))
	mux.HandleFunc("POST /campaigns", createCampaign(campaigns))
	mux.HandleFunc("POST /campaigns/{id}/texts/{language}/{variant}", writeContent(campaigns))
	mux.HandleFunc("PUT /campaigns/{id}/texts/{language}/{variant}", saveContent(campaigns))
	mux.HandleFunc("POST /campaigns/{id}/approval", approveCampaign(campaigns))
	mux.HandleFunc("POST /campaigns/{id}/cancellation", cancelCampaign(campaigns))
}

func previewAudience(audiences Audiences) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Brief string `json:"brief"`
		}
		if !readJSON(w, r, &request) {
			return
		}
		segments, err := audiences.Preview(r.Context(), request.Brief)
		if err != nil {
			respondError(w, r, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"segments": segments})
	}
}

func createCampaign(campaigns Campaigns) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Brief string          `json:"brief"`
			Rule  json.RawMessage `json:"rule"`
		}
		if !readJSON(w, r, &request) {
			return
		}
		created, err := campaigns.Create(r.Context(), request.Brief, request.Rule)
		if err != nil {
			respondError(w, r, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusCreated, created)
	}
}

// writeContent streams the text while the model writes it:
//
//	draft    the text so far
//	done     the final text, which is valid and stored
//	rejected the final text with its problems; nothing is stored
//	error    the model or the server failed
func writeContent(campaigns Campaigns) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := campaignID(w, r)
		if !ok {
			return
		}
		events := eventStream{w: w}
		text, err := campaigns.WriteContent(r.Context(), id, version(r), func(draft content.Content) {
			events.send("draft", draft)
		})

		var invalid *content.InvalidError
		switch {
		case err == nil:
			events.send("done", text)
		case errors.As(err, &invalid):
			events.send("rejected", map[string]any{"content": text, "problems": invalid.Problems})
		case !events.started:
			respondError(w, r, err)
		default:
			_, body := describeError(r, err)
			events.send("error", body)
		}
	}
}

func saveContent(campaigns Campaigns) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := campaignID(w, r)
		if !ok {
			return
		}
		var text content.Content
		if !readJSON(w, r, &text) {
			return
		}
		if err := campaigns.SaveContent(r.Context(), id, version(r), text); err != nil {
			respondError(w, r, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, text)
	}
}

func approveCampaign(campaigns Campaigns) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := campaignID(w, r)
		if !ok {
			return
		}
		var request campaign.ApprovalRequest
		if !readJSON(w, r, &request) {
			return
		}
		approval, err := campaigns.Approve(r.Context(), id, request)
		if err != nil {
			respondError(w, r, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, approval)
	}
}

func cancelCampaign(campaigns Campaigns) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := campaignID(w, r)
		if !ok {
			return
		}
		canceled, err := campaigns.Cancel(r.Context(), id)
		if err != nil {
			respondError(w, r, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, canceled)
	}
}

// version reads which text a request is about. The service refuses unknown ones.
func version(r *http.Request) campaign.Version {
	return campaign.Version{Language: r.PathValue("language"), Variant: r.PathValue("variant")}
}

func campaignID(w http.ResponseWriter, r *http.Request) (id int64, ok bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		respondError(w, r, campaign.ErrNotFound)
		return 0, false
	}
	return id, true
}

func readJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(body).Decode(target); err != nil {
		httpserver.WriteJSON(w, http.StatusBadRequest, errorBody{Error: "The request is not valid JSON."})
		return false
	}
	return true
}
