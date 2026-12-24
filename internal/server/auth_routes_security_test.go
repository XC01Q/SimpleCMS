package server_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/server"
)

func TestAdminRouteMiddlewareRejectsNonCanonicalSubpaths(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_sysadmin/settings", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mw := server.AdminRouteMiddleware(
		func() server.AdminRouteState {
			return server.AdminRouteState{
				MountPath:  "/_sysadmin",
				ActivePath: "/secret-gate",
				Conceal:    true,
			}
		},
		nil,
		nil,
		nil,
		nil,
	)(mux)

	for _, badPath := range []string{
		"/secret-gate//settings",
		"/secret-gate/./settings",
		"/secret-gate/../secret-gate/settings",
		"/secret-gate/foo/../settings",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, badPath, nil)
		mw.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: expected uniform 404, got %d (Location=%q)", badPath, rec.Code, rec.Header().Get("Location"))
		}
		if strings.Contains(rec.Header().Get("Location"), "_sysadmin") {
			t.Errorf("%s: leaked mountPath in Location header %q", badPath, rec.Header().Get("Location"))
		}
	}
}

func TestConcealedAdminPathHiddenFromPublicLayoutAndRobots(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "conceal.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	srv := server.New(config.Config{
		Addr:      ":0",
		DBPath:    dbPath,
		MediaDir:  filepath.Join(tmpDir, "media"),
		BackupDir: filepath.Join(tmpDir, "backups"),
		BaseURL:   "https://example.com",
		Secret:    "conceal-test-secret-0123456789abcdef",
	}, db, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := srv.SetupService().CompleteSetup(ctx, cms.SetupInput{
		SiteName:     "Conceal Test",
		AdminUser:    "sysop",
		AdminPass:    "VeryStrongPass!123",
		AdminPath:    "/ultra-secret-gate",
		AdminConceal: true,
	}); err != nil {
		t.Fatalf("CompleteSetup: %v", err)
	}
	srv.UpdateAdminRoute("/ultra-secret-gate", true)

	// Public home page must NOT contain the secret admin path.
	homeRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(homeRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if homeRec.Code != http.StatusOK {
		t.Fatalf("GET /: expected 200, got %d", homeRec.Code)
	}
	if strings.Contains(homeRec.Body.String(), "ultra-secret-gate") {
		t.Fatal("public homepage leaked concealed admin_path in HTML")
	}

	// robots.txt must NOT contain the secret admin path.
	robRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(robRec, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	if robRec.Code != http.StatusOK {
		t.Fatalf("GET /robots.txt: expected 200, got %d", robRec.Code)
	}
	if strings.Contains(robRec.Body.String(), "ultra-secret-gate") {
		t.Fatalf("robots.txt leaked concealed admin_path:\n%s", robRec.Body.String())
	}

	// Non-canonical subpath under activePath must return 404 without leaking /_sysadmin.
	ncRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(ncRec, httptest.NewRequest(http.MethodGet, "/ultra-secret-gate//settings", nil))
	if ncRec.Code != http.StatusNotFound || strings.Contains(ncRec.Header().Get("Location"), "_sysadmin") {
		t.Fatalf("non-canonical path expected 404 without leak, got %d Location=%q", ncRec.Code, ncRec.Header().Get("Location"))
	}
}
