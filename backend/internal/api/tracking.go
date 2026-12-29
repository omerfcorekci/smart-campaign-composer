package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/httpserver"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/tracking"
)

// Tracking reports the delivery of approved campaigns.
type Tracking interface {
	List(ctx context.Context) ([]tracking.Campaign, error)
	Status(ctx context.Context, id int64) (tracking.Status, error)
	Metrics(ctx context.Context) (string, error)
}

// RegisterTracking adds the read-only routes for the dashboard and for
// monitoring. Open event streams end when stopping is closed, because a graceful
// shutdown would wait for them otherwise.
func RegisterTracking(mux *http.ServeMux, reports Tracking, interval time.Duration, stopping <-chan struct{}) {
	mux.HandleFunc("GET /campaigns", func(w http.ResponseWriter, r *http.Request) {
		campaigns, err := reports.List(r.Context())
		if err != nil {
			respondError(w, r, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"campaigns": campaigns})
	})
	mux.HandleFunc("GET /campaigns/{id}/events", followCampaign(reports, interval, stopping))
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		metrics, err := reports.Metrics(r.Context())
		if err != nil {
			respondError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = io.WriteString(w, metrics)
	})
}

// followCampaign streams a "status" event with all counts, first at once and
// then whenever they change. It ends when nothing is pending any more.
//
// The workers are other processes, so the API reads the database every interval.
// Every event is complete, so a browser that reconnects misses nothing.
func followCampaign(reports Tracking, interval time.Duration, stopping <-chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := campaignID(w, r)
		if !ok {
			return
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		events := eventStream{w: w}
		var last tracking.Status
		for {
			status, err := reports.Status(r.Context(), id)
			if err != nil && !events.started {
				respondError(w, r, err)
				return
			}
			if err != nil {
				// The browser reconnects by itself and then gets a normal error.
				slog.ErrorContext(r.Context(), "follow campaign", "id", id, "error", err)
				return
			}
			if !events.started || status != last {
				events.send("status", status)
				last = status
			} else {
				events.keepAlive()
			}
			if status.Done() {
				return
			}
			select {
			case <-ticker.C:
			case <-r.Context().Done():
				return
			case <-stopping:
				return
			}
		}
	}
}
