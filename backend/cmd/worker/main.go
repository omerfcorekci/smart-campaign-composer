// Command worker sends approved messages to the provider. Several copies can run
// at the same time.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/config"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/delivery"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/httpserver"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	databaseURL, err := config.Require("DATABASE_URL")
	if err != nil {
		return err
	}
	providerURL, err := config.Require("PROVIDER_URL")
	if err != nil {
		return err
	}
	pool, err := database.Open(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	provider, err := delivery.NewClient(ctx, providerURL)
	if err != nil {
		return err
	}
	queue, err := delivery.NewQueue(pool, provider)
	if err != nil {
		return err
	}
	// Cancelling ctx lets running sends finish before Stopped closes.
	if err := queue.Start(ctx); err != nil {
		return fmt.Errorf("start queue: %w", err)
	}
	defer func() { <-queue.Stopped() }()

	mux := http.NewServeMux()
	httpserver.RegisterHealth(mux, map[string]httpserver.Check{"database": pool.Ping})
	return httpserver.Run(ctx, config.Getenv("HTTP_ADDR", ":8080"), mux)
}
