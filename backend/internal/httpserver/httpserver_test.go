package httpserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func get(t *testing.T, checks map[string]Check, path string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	RegisterHealth(mux, checks)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHealth(t *testing.T) {
	ok := func(context.Context) error { return nil }
	broken := func(context.Context) error { return errors.New("password=secret refused") }

	tests := []struct {
		name   string
		checks map[string]Check
		path   string
		want   int
	}{
		{"alive without dependencies", nil, "/healthz", http.StatusOK},
		{"alive even when a dependency is down", map[string]Check{"database": broken}, "/healthz", http.StatusOK},
		{"ready when every check passes", map[string]Check{"database": ok}, "/readyz", http.StatusOK},
		{"not ready when one check fails", map[string]Check{"cache": ok, "database": broken}, "/readyz", http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := get(t, tt.checks, tt.path).Code; got != tt.want {
				t.Errorf("GET %s = %d, want %d", tt.path, got, tt.want)
			}
		})
	}
}

func TestReadyzHidesTheCause(t *testing.T) {
	broken := func(context.Context) error { return errors.New("password=secret refused") }
	body := get(t, map[string]Check{"database": broken}, "/readyz").Body.String()
	if strings.Contains(body, "secret") {
		t.Errorf("response leaks the error: %s", body)
	}
}
