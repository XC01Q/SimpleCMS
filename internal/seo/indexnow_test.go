package seo_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/seo"
)

func TestIndexNowSubmissionDedupAndLogging(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	settings := sqlite.NewSettingsRepo(db)
	logRepo := sqlite.NewIndexNowRepo(db)
	_ = settings.SetMany(ctx, map[string]string{
		"site_domain":      "https://example.org",
		"seo_index_site":   "true",
		"seo_indexnow_key": "abcdef1234567890abcdef1234567890",
	})

	var attempts atomic.Int32
	var receivedCount int
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		var body struct {
			Host        string   `json:"host"`
			Key         string   `json:"key"`
			KeyLocation string   `json:"keyLocation"`
			URLList     []string `json:"urlList"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		receivedCount = len(body.URLList)
		w.WriteHeader(http.StatusOK)
	}))
	defer mock.Close()

	svc := seo.NewIndexNowService(settings, logRepo, "https://example.org")
	svc.SetEndpointForTest(mock.URL)

	code, err := svc.SubmitNow(ctx, []string{
		"https://example.org/datalogs/post-1",
		"/datalogs/post-1", // duplicate after normalization
		"https://evil.org/ignored",
		"/datalogs/post-2",
	})
	if err != nil || code != http.StatusOK {
		t.Fatalf("SubmitNow failed: code=%d err=%v", code, err)
	}
	if receivedCount != 2 {
		t.Fatalf("expected 2 deduplicated same-host URLs, got %d", receivedCount)
	}

	logs, err := logRepo.ListRecent(ctx, 5)
	if err != nil || len(logs) != 1 || logs[0].URLCount != 2 || logs[0].StatusCode != http.StatusOK {
		t.Fatalf("unexpected IndexNow logs: %+v err=%v", logs, err)
	}
}
