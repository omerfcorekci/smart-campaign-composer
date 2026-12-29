package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/audience"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/campaign"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/httpserver"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/segment"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/tracking"
)

type errorBody struct {
	Error    string            `json:"error"`
	Problems []content.Problem `json:"problems,omitempty"`
}

func respondError(w http.ResponseWriter, r *http.Request, err error) {
	status, body := describeError(r, err)
	httpserver.WriteJSON(w, status, body)
}

// describeError turns err into a message for the marketer. Causes that could
// contain internal details go to the log only.
func describeError(r *http.Request, err error) (int, errorBody) {
	var invalidRule *segment.InvalidError
	var invalidContent *content.InvalidError
	var missingText *campaign.MissingTextError
	switch {
	case errors.Is(err, audience.ErrInvalidBrief):
		return http.StatusBadRequest, errorBody{Error: "Write a brief of 1 to 2,000 characters."}
	case errors.Is(err, campaign.ErrNotFound), errors.Is(err, tracking.ErrNotFound):
		return http.StatusNotFound, errorBody{Error: "This campaign does not exist."}
	case errors.Is(err, campaign.ErrApproved):
		return http.StatusConflict, errorBody{Error: "This campaign is already approved, so its text cannot change."}
	case errors.Is(err, campaign.ErrContentChanged):
		return http.StatusConflict, errorBody{Error: "The stored text is not the one you approved, so nothing was sent. Save your text and approve it again."}
	case errors.As(err, &missingText):
		return http.StatusUnprocessableEntity, errorBody{Error: "Some people in this audience would get no message. Write and save the text for: " + strings.TrimPrefix(missingText.Error(), "no text for: ") + "."}
	case errors.Is(err, campaign.ErrSendTime):
		return http.StatusUnprocessableEntity, errorBody{Error: "Choose a send time in the future, at most 90 days from now."}
	case errors.Is(err, campaign.ErrNotApproved):
		return http.StatusConflict, errorBody{Error: "This campaign is not approved, so there is nothing to cancel."}
	case errors.Is(err, campaign.ErrNoRecipients):
		return http.StatusUnprocessableEntity, errorBody{Error: "Nobody in this audience allows SMS or email, so there is nothing to send."}
	case errors.As(err, &invalidRule):
		slog.WarnContext(r.Context(), "segment rule rejected", "reason", invalidRule.Reason)
		return http.StatusUnprocessableEntity, errorBody{Error: "The brief could not be turned into a valid audience. Describe who should receive the campaign more clearly."}
	case errors.As(err, &invalidContent):
		return http.StatusUnprocessableEntity, errorBody{Error: "The text cannot be saved yet.", Problems: invalidContent.Problems}
	case errors.Is(err, context.Canceled):
		// The browser is gone, so nobody reads this answer.
		return http.StatusServiceUnavailable, errorBody{Error: "The request was cancelled."}
	case errors.Is(err, llm.ErrRefused):
		slog.WarnContext(r.Context(), "language model refused", "path", r.URL.Path)
		return http.StatusUnprocessableEntity, errorBody{Error: "The language model declined to work on this brief. Change the brief and try again."}
	case errors.Is(err, audience.ErrLLM):
		slog.ErrorContext(r.Context(), "language model failed", "path", r.URL.Path, "error", err)
		return http.StatusBadGateway, errorBody{Error: "The language model is not available. Try again in a moment."}
	default:
		slog.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
		return http.StatusInternalServerError, errorBody{Error: "Something went wrong. Try again in a moment."}
	}
}
