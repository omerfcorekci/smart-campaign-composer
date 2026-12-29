// Package api holds the HTTP handlers used by the frontend.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/audience"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/httpserver"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/segment"
)

const maxBodyBytes = 64 << 10

// AudiencePreviewer proposes an audience for a brief.
type AudiencePreviewer interface {
	Preview(ctx context.Context, brief string) ([]audience.Segment, error)
}

// Register adds the API routes to mux.
func Register(mux *http.ServeMux, audiences AudiencePreviewer) {
	mux.HandleFunc("POST /audience-previews", previewAudience(audiences))
}

func previewAudience(audiences AudiencePreviewer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Brief string `json:"brief"`
		}
		body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
		if err := json.NewDecoder(body).Decode(&request); err != nil {
			writeError(w, http.StatusBadRequest, "The request is not valid JSON.")
			return
		}

		segments, err := audiences.Preview(r.Context(), request.Brief)
		var invalidRule *segment.InvalidError
		switch {
		case err == nil:
			httpserver.WriteJSON(w, http.StatusOK, map[string]any{"segments": segments})
		case errors.Is(err, audience.ErrInvalidBrief):
			writeError(w, http.StatusBadRequest, "Write a brief of 1 to 2,000 characters.")
		case errors.As(err, &invalidRule):
			// The rule comes from the model, so its details go to the log only.
			slog.WarnContext(r.Context(), "segment rule rejected", "reason", invalidRule.Reason)
			writeError(w, http.StatusUnprocessableEntity, "The brief could not be turned into a valid audience. Describe who should receive the campaign more clearly.")
		case errors.Is(err, audience.ErrLLM):
			slog.ErrorContext(r.Context(), "audience preview failed", "error", err)
			writeError(w, http.StatusBadGateway, "The language model is not available. Try again in a moment.")
		default:
			slog.ErrorContext(r.Context(), "audience preview failed", "error", err)
			writeError(w, http.StatusInternalServerError, "Something went wrong. Try again in a moment.")
		}
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	httpserver.WriteJSON(w, status, map[string]string{"error": message})
}
