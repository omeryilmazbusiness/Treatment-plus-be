package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/treatment-plus/treatment-plus-be/internal/platform/config"
)

type stubReady struct {
	name string
	err  error
}

func (s stubReady) Name() string { return s.name }

func (s stubReady) Ready(context.Context) error { return s.err }

func TestHealthzOK(t *testing.T) {
	rec := httptest.NewRecorder()
	handleHealthz(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestReadyzFailsWhenDependencyDown(t *testing.T) {
	h := handleReadyz([]Readiness{
		stubReady{name: "postgres"},
		stubReady{name: "redis", err: errors.New("down")},
	})
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", rec.Code)
	}
	var body healthResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "not_ready" {
		t.Fatalf("status %s", body.Status)
	}
}

func TestReadyzOK(t *testing.T) {
	h := handleReadyz([]Readiness{stubReady{name: "postgres"}, stubReady{name: "redis"}})
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
}

func TestRewriteURLEncodedTokenDoesNotRecurse(t *testing.T) {
	srv := NewServer(Options{
		Config: config.Config{},
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/p/foo%20bar", nil)
	srv.Router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unmatched rewritten route, got %d", rec.Code)
	}
}
