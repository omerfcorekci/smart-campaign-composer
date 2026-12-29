// Command api serves the HTTP API used by the frontend.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the image has no time zone files

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/api"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/audience"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/campaign"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/config"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/httpserver"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/tracking"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	url, err := config.Require("DATABASE_URL")
	if err != nil {
		return err
	}
	pool, err := database.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()

	mux := http.NewServeMux()
	httpserver.RegisterHealth(mux, map[string]httpserver.Check{"database": pool.Ping})

	zone, err := time.LoadLocation(config.Getenv("TIME_ZONE", "Europe/Istanbul"))
	if err != nil {
		return err
	}
	client, model := llm.New(os.Getenv("ANTHROPIC_API_KEY"), config.Getenv("ANTHROPIC_MODEL", llm.DefaultModel))
	slog.Info("language model", "name", model)
	audiences := audience.NewService(pool, client)
	// Without queues this client only adds jobs. The worker runs them.
	queue, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		return err
	}
	api.Register(mux, audiences, campaign.NewService(pool, client, audiences, queue, zone))
	mux.HandleFunc("GET /info", func(w http.ResponseWriter, _ *http.Request) {
		httpserver.WriteJSON(w, http.StatusOK, map[string]string{
			"language_model": model,
			"time_zone":      zone.String(),
			// What a clock on the wall shows, for people whose own clock is wrong.
			"local_time": time.Now().In(zone).Format(campaign.SendAtFormat),
		})
	})
	api.RegisterTracking(mux, tracking.NewService(pool), time.Second, ctx.Done())

	return httpserver.Run(ctx, config.Getenv("HTTP_ADDR", ":8080"), mux)
}
