package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/audience"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/segment"
)

type previewFunc func(brief string) ([]audience.Segment, error)

func (f previewFunc) Preview(_ context.Context, brief string) ([]audience.Segment, error) {
	return f(brief)
}

func TestPreviewAudience(t *testing.T) {
	tests := map[string]struct {
		body   string
		err    error
		status int
		want   string
	}{
		"success":          {`{"brief":"Merhaba"}`, nil, http.StatusOK, `"matched":3`},
		"not JSON":         {`brief`, nil, http.StatusBadRequest, "not valid JSON"},
		"body too large":   {`{"brief":"` + strings.Repeat("a", maxBodyBytes) + `"}`, nil, http.StatusBadRequest, "not valid JSON"},
		"invalid brief":    {`{"brief":""}`, audience.ErrInvalidBrief, http.StatusBadRequest, "1 to 2,000"},
		"invalid rule":     {`{"brief":"x"}`, &segment.InvalidError{Reason: "secret detail"}, http.StatusUnprocessableEntity, "more clearly"},
		"model failure":    {`{"brief":"x"}`, fmt.Errorf("%w: secret detail", audience.ErrLLM), http.StatusBadGateway, "not available"},
		"database failure": {`{"brief":"x"}`, errors.New("secret detail"), http.StatusInternalServerError, "went wrong"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mux := http.NewServeMux()
			Register(mux, previewFunc(func(string) ([]audience.Segment, error) {
				return []audience.Segment{{Name: audience.Main, Reach: audience.Reach{Matched: 3}}}, tt.err
			}))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/audience-previews", strings.NewReader(tt.body)))

			if rec.Code != tt.status {
				t.Errorf("status = %d, want %d", rec.Code, tt.status)
			}
			if body := rec.Body.String(); !strings.Contains(body, tt.want) || strings.Contains(body, "secret") {
				t.Errorf("body = %s, want it to contain %q and no internal detail", body, tt.want)
			}
		})
	}
}
