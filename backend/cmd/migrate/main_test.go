package main

import (
	"context"
	"testing"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database/dbtest"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/seed"
)

func TestMigrateSeedsOnce(t *testing.T) {
	pool := dbtest.New(t)
	t.Setenv("DATABASE_URL", pool.Config().ConnString())
	for range 2 { // every start of the app runs this command
		if err := run(context.Background()); err != nil {
			t.Fatal(err)
		}
		var users int
		if err := pool.QueryRow(context.Background(), "SELECT count(*) FROM users").Scan(&users); err != nil {
			t.Fatal(err)
		}
		if users != seed.UserCount {
			t.Errorf("%d users, want %d", users, seed.UserCount)
		}
	}
}

func TestMigrateNeedsADatabase(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	if err := run(context.Background()); err == nil {
		t.Error("no error")
	}
}
