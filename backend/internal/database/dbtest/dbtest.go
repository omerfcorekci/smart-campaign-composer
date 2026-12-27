// Package dbtest gives each test its own PostgreSQL database.
package dbtest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database"
)

// New creates an empty, migrated database and drops it when the test ends.
//
// It fails, rather than skips, when TEST_DATABASE_URL is missing, so a broken
// setup cannot look like a passing run.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()

	adminURL := os.Getenv("TEST_DATABASE_URL")
	if adminURL == "" {
		t.Fatal("TEST_DATABASE_URL is not set; run the tests with make test")
	}
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect to the test server: %v", err)
	}
	t.Cleanup(func() { admin.Close(ctx) })

	var name string
	if err := admin.QueryRow(ctx, "SELECT 'test_' || replace(gen_random_uuid()::text, '-', '')").Scan(&name); err != nil {
		t.Fatalf("name the test database: %v", err)
	}
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
		t.Fatalf("create the test database: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, fmt.Sprintf("DROP DATABASE %s WITH (FORCE)", quoted)); err != nil {
			t.Errorf("drop the test database: %v", err)
		}
	})

	testURL, err := url.Parse(adminURL)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	testURL.Path = "/" + name
	if err := database.Migrate(ctx, testURL.String()); err != nil {
		t.Fatal(err)
	}
	pool, err := database.Open(ctx, testURL.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
