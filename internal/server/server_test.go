package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func TestHealthEndpointAndSecurityHeaders(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()

	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	logCh, unsub := bus.Subscribe("logs", 4)
	defer unsub()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(config.Config{Addr: ":0", MediaDir: t.TempDir()}, db, bus, logger)

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
	}

	expectedHeaders := map[string]string{
		"X-Frame-Options":        "DENY",
		"X-Content-Type-Options": "nosniff",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
	}
	for k, want := range expectedHeaders {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("header %s = %q, want %q", k, got, want)
		}
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Error("expected Content-Security-Policy header to be set")
	}
	if rec.Header().Get("Permissions-Policy") == "" {
		t.Error("expected Permissions-Policy header to be set")
	}

	var body healthResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode health JSON: %v", err)
	}
	if body.Status != "ok" {
		t.Fatalf("unexpected health body: %+v", body)
	}
	raw := rec.Body.String()
	for _, leaked := range []string{"version", "uptime", "db"} {
		if json.Valid(rec.Body.Bytes()) && (len(raw) > 0 && strings.Contains(raw, leaked)) {
			t.Errorf("/api/health must not expose %q fingerprint: %s", leaked, raw)
		}
	}

	select {
	case ev := <-logCh:
		if ev.Topic != "logs" || ev.Type != "http" {
			t.Fatalf("unexpected log event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("expected HTTP log event on EventBus")
	}
}

func TestRecovererMiddleware(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := New(config.Config{Addr: ":0", MediaDir: t.TempDir()}, nil, nil, logger)
	srv.Mux().HandleFunc("GET /panic", func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	})

	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 after panic recovery, got %d", rec.Code)
	}
}
