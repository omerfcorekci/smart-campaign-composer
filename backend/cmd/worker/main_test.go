package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database/dbtest"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/mockprovider"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/servertest"
)

func TestWorkerStartsAndStops(t *testing.T) {
	mux := http.NewServeMux()
	mockprovider.New(mockprovider.Random).Register(mux)
	provider := httptest.NewServer(mux)
	defer provider.Close()
	t.Setenv("DATABASE_URL", dbtest.New(t).Config().ConnString())
	t.Setenv("PROVIDER_URL", provider.URL)

	url := servertest.Start(t, run)
	if status, body := servertest.Get(t, url+"/readyz"); status != 200 {
		t.Errorf("got %d %s", status, body)
	}
}

func TestWorkerRefusesARealProvider(t *testing.T) {
	real := httptest.NewServer(http.NotFoundHandler())
	defer real.Close()
	t.Setenv("DATABASE_URL", dbtest.New(t).Config().ConnString())
	for provider, want := range map[string]string{real.URL: "not the mock provider", "": "PROVIDER_URL"} {
		t.Setenv("PROVIDER_URL", provider)
		if err := run(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("provider %q: err = %v, want %q", provider, err, want)
		}
	}
}
