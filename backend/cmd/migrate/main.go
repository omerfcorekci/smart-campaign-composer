// Command migrate prepares the database: it applies the migrations, adds the
// seed data, and exits.
package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/config"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/seed"
)

func main() {
	if err := run(context.Background()); err != nil {
		slog.Error("migrate failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	url, err := config.Require("DATABASE_URL")
	if err != nil {
		return err
	}
	if err := database.Migrate(ctx, url); err != nil {
		return err
	}
	pool, err := database.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()

	users, err := seed.Users(ctx, pool)
	if err != nil {
		return err
	}
	events, err := seed.Events(ctx, pool, time.Now())
	if err != nil {
		return err
	}
	slog.Info("database is ready", "users_created", users, "events_created", events)
	return nil
}
