// Command provider is the mock SMS and email provider. It never contacts a
// real recipient.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/config"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/httpserver"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/mockprovider"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("provider stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	mux := http.NewServeMux()
	httpserver.RegisterHealth(mux, nil)
	mockprovider.New(mockprovider.Random).Register(mux)
	return httpserver.Run(ctx, config.Getenv("HTTP_ADDR", ":8081"), mux)
}
