package seo_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/seo"
)

func TestRedirectsValidationLoopsChainsCSVAndMiddleware(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	repo := sqlite.NewRedirectRepo(db)
	svc := seo.NewRedirectService(ctx, repo, "https://example.org")

	// Self-loop rejected
	if err := svc.Upsert(ctx, "/a", "/a", 301); err == nil {
		t.Fatal("expected self-loop redirect to be rejected")
	}

	// Open redirect rejected
	if err := svc.Upsert(ctx, "/a", "https://evil.org/steal", 301); err == nil {
		t.Fatal("expected open redirect to external host to be rejected")
	}

	// Chain of 3 hops (/a -> /b -> /c -> /d) is allowed; 4th hop (/z -> /a) exceeds max length 3 and must be rejected
	if err := svc.Upsert(ctx, "/c", "/d", 301); err != nil {
		t.Fatalf("upsert /c -> /d: %v", err)
	}
	if err := svc.Upsert(ctx, "/b", "/c", 301); err != nil {
		t.Fatalf("upsert /b -> /c: %v", err)
	}
	if err := svc.Upsert(ctx, "/a", "/b", 301); err != nil {
		t.Fatalf("upsert /a -> /b (3 hops): %v", err)
	}
	if err := svc.Upsert(ctx, "/z", "/a", 301); err == nil {
		t.Fatal("expected chain longer than 3 hops to be rejected")
	}

	// Cycle detection: /d -> /c
	if err := svc.Upsert(ctx, "/d", "/c", 301); err == nil {
		t.Fatal("expected cycle /d -> /c to be rejected")
	}

	// 410 Gone rule
	if err := svc.Upsert(ctx, "/old-deleted", "", 410); err != nil {
		t.Fatalf("upsert 410: %v", err)
	}

	// Middleware execution & hit counting
	mw := svc.Middleware(nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	rec301 := httptest.NewRecorder()
	mw.ServeHTTP(rec301, httptest.NewRequest(http.MethodGet, "/b", nil))
	if rec301.Code != http.StatusMovedPermanently || rec301.Header().Get("Location") != "/c" {
		t.Fatalf("expected 301 -> /c, got %d (%s)", rec301.Code, rec301.Header().Get("Location"))
	}

	rec410 := httptest.NewRecorder()
	mw.ServeHTTP(rec410, httptest.NewRequest(http.MethodGet, "/old-deleted", nil))
	if rec410.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone, got %d", rec410.Code)
	}

	list, _ := svc.List(ctx)
	var bHits int64
	for _, r := range list {
		if r.FromPath == "/b" {
			bHits = r.Hits
		}
	}
	if bHits != 1 {
		t.Fatalf("expected /b hits=1, got %d", bHits)
	}

	// CSV export & import roundtrip
	var csvBuf bytes.Buffer
	if err := svc.ExportCSV(ctx, &csvBuf); err != nil {
		t.Fatalf("ExportCSV: %v", err)
	}
	if !strings.Contains(csvBuf.String(), "/b,/c,301") {
		t.Fatalf("unexpected CSV export:\n%s", csvBuf.String())
	}
	imported, err := svc.ImportCSV(ctx, strings.NewReader("from_path,to_url,code\n/legacy,/datalogs/new,302\n"))
	if err != nil || imported != 1 {
		t.Fatalf("ImportCSV failed: count=%d err=%v", imported, err)
	}
}

func TestNotFoundTrackerFiltersBotsAndCapsRows(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	nfRepo := sqlite.NewNotFoundRepo(db)
	tracker := seo.NewNotFoundTracker(nfRepo)

	// Bot scanner paths ignored
	for _, botPath := range []string{"/wp-login.php", "/.env", "/.git/config", "/phpmyadmin/index.php"} {
		tracker.Record(ctx, httptest.NewRequest(http.MethodGet, botPath, nil))
	}

	// Real 404 recorded
	req := httptest.NewRequest(http.MethodGet, "/datalogs/old-post", nil)
	req.Host = "example.org"
	req.Header.Set("Referer", "https://google.com/search?q=old-post")
	tracker.Record(ctx, req)

	entries, err := nfRepo.ListTop(ctx, 10)
	if err != nil || len(entries) != 1 || entries[0].Path != "/datalogs/old-post" || entries[0].RefererHost != "google.com" {
		t.Fatalf("unexpected 404 entries: %+v err=%v", entries, err)
	}
}
