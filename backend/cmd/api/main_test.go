package main

import (
	"context"
	"strings"
	"testing"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database/dbtest"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/servertest"
)

func TestAPIRunsWithoutAKey(t *testing.T) {
	t.Setenv("DATABASE_URL", dbtest.New(t).Config().ConnString())
	t.Setenv("ANTHROPIC_API_KEY", "")
	url := servertest.Start(t, run)
	for path, want := range map[string]string{
		"/readyz":    `"database":"ok"`,
		"/info":      `"language_model":"mock"`,
		"/campaigns": `"campaigns":[]`,
		"/metrics":   "campaign_messages",
	} {
		if status, body := servertest.Get(t, url+path); status != 200 || !strings.Contains(body, want) {
			t.Errorf("%s: got %d %s, want %s", path, status, body, want)
		}
	}
}

func TestAPIRefusesABadSetup(t *testing.T) {
	database := dbtest.New(t).Config().ConnString()
	tests := map[string]struct{ database, zone, want string }{
		"no database address":     {"", "", "DATABASE_URL"},
		"database does not exist": {database + "_gone", "", "database"},
		"unknown time zone":       {database, "Europe/Atlantis", "Atlantis"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", tt.database)
			t.Setenv("TIME_ZONE", tt.zone)
			if err := run(context.Background()); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want one about %s", err, tt.want)
			}
		})
	}
}
