package metrics_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func TestPrometheusHandlerAuth(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	col := metrics.NewCollector(db, bus, nil)
	col.RecordHTTP(12 * time.Millisecond)

	// Disabled when token is empty
	recDisabled := httptest.NewRecorder()
	col.PrometheusHandler("").ServeHTTP(recDisabled, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recDisabled.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when token is empty, got %d", recDisabled.Code)
	}

	h := col.PrometheusHandler("secret-metrics-token")

	// Missing / wrong token -> uniform 404 (stealth: does not leak /metrics existence or realm)
	recNoAuth := httptest.NewRecorder()
	h.ServeHTTP(recNoAuth, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recNoAuth.Code != http.StatusNotFound {
		t.Fatalf("expected 404 without Bearer token, got %d", recNoAuth.Code)
	}

	recWrong := httptest.NewRecorder()
	reqWrong := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	reqWrong.Header.Set("Authorization", "Bearer wrong-token")
	h.ServeHTTP(recWrong, reqWrong)
	if recWrong.Code != http.StatusNotFound {
		t.Fatalf("expected 404 with wrong token, got %d", recWrong.Code)
	}

	// Valid token -> 200 Prometheus exposition
	recOK := httptest.NewRecorder()
	reqOK := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	reqOK.Header.Set("Authorization", "Bearer secret-metrics-token")
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d", recOK.Code)
	}
	body := recOK.Body.String()
	for _, metricName := range []string{
		"simplecms_uptime_seconds",
		"simplecms_goroutines",
		"simplecms_memory_alloc_bytes",
		"simplecms_db_size_bytes",
		"simplecms_http_requests_total 1",
	} {
		if !strings.Contains(body, metricName) {
			t.Fatalf("expected metric %q in output:\n%s", metricName, body)
		}
	}
}
