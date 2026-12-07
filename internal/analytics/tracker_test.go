package analytics_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/analytics"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func TestTrackerPrivacyFilteringAndBatchInsert(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	repo := sqlite.NewAnalyticsRepo(db)
	tracker := analytics.NewTracker(repo, sqlite.NewSettingsRepo(db), 16)

	// Bot request -> ignored
	botReq := httptest.NewRequest(http.MethodGet, "/datalogs/test", nil)
	botReq.Header.Set("User-Agent", "Googlebot/2.1 (+http://www.google.com/bot.html)")
	botReq.RemoteAddr = "203.0.113.5:1234"
	tracker.Track(botReq, false)

	// Admin request -> ignored
	adminReq := httptest.NewRequest(http.MethodGet, "/datalogs/test", nil)
	adminReq.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:125.0) Gecko/20100101 Firefox/125.0")
	adminReq.RemoteAddr = "203.0.113.5:1234"
	tracker.Track(adminReq, true)

	// Excluded path -> ignored
	sysReq := httptest.NewRequest(http.MethodGet, "/_sysadmin/settings", nil)
	sysReq.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:125.0) Gecko/20100101 Firefox/125.0")
	tracker.Track(sysReq, false)

	// Valid public requests (same visitor twice -> 2 views, 1 unique)
	for i := 0; i < 2; i++ {
		pubReq := httptest.NewRequest(http.MethodGet, "/datalogs/hello", nil)
		pubReq.Host = "example.org"
		pubReq.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:125.0) Gecko/20100101 Firefox/125.0")
		pubReq.Header.Set("Referer", "https://github.com/simplecms")
		pubReq.RemoteAddr = "203.0.113.99:4444"
		tracker.Track(pubReq, false)
	}

	if err := tracker.Flush(ctx); err != nil {
		t.Fatalf("flush analytics: %v", err)
	}

	summary, err := repo.GetSummary(ctx, time.Now().UTC().Add(-time.Hour))
	if err != nil {
		t.Fatalf("get summary: %v", err)
	}
	if summary.TotalViews != 2 || summary.UniqueVisitors != 1 {
		t.Fatalf("expected 2 views and 1 unique visitor, got %+v", summary)
	}
	if len(summary.OSStats) == 0 || summary.OSStats[0].Name != "Linux" {
		t.Fatalf("expected Linux OS stat, got %+v", summary.OSStats)
	}
	if len(summary.BrowserStats) == 0 || summary.BrowserStats[0].Name != "Firefox" {
		t.Fatalf("expected Firefox browser stat, got %+v", summary.BrowserStats)
	}
	if tracker.ActiveReaders() != 1 {
		t.Fatalf("expected 1 active reader, got %d", tracker.ActiveReaders())
	}

	// Ensure raw IP is never stored in visitor_hash
	var rawCount int
	if err := db.SQL().QueryRowContext(ctx, "SELECT COUNT(*) FROM analytics_events WHERE visitor_hash LIKE '%203.0.113%'").Scan(&rawCount); err != nil {
		t.Fatalf("query raw ip check: %v", err)
	}
	if rawCount != 0 {
		t.Fatalf("raw IP must never be stored in analytics_events")
	}
}

func TestTrackerNonBlockingDropOnOverflow(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	tracker := analytics.NewTracker(sqlite.NewAnalyticsRepo(db), sqlite.NewSettingsRepo(db), 2)
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/125.0.0.0")
		req.RemoteAddr = "198.51.100.1:9000"
		tracker.Track(req, false)
	}

	if tracker.DroppedCount() != 8 {
		t.Fatalf("expected 8 dropped events on capacity-2 channel, got %d", tracker.DroppedCount())
	}
}
