package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/server"
)

func TestSetupPublicPagesCLISeoAndEmbeddedStatic(t *testing.T) {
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

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := server.New(config.Config{
		Addr:     ":0",
		MediaDir: t.TempDir(),
		BaseURL:  "https://node.example.org",
	}, db, bus, logger)

	h := srv.Handler()

	// 1. Before setup: / redirects to /setup
	recHomePre := httptest.NewRecorder()
	h.ServeHTTP(recHomePre, httptest.NewRequest(http.MethodGet, "/", nil))
	if recHomePre.Code != http.StatusFound || recHomePre.Header().Get("Location") != "/setup" {
		t.Fatalf("expected 302 -> /setup before install, got %d (%s)", recHomePre.Code, recHomePre.Header().Get("Location"))
	}

	// 2. Embedded static assets & favicon accessible before setup (must not redirect to /setup and overwrite CSRF)
	recCSS := httptest.NewRecorder()
	h.ServeHTTP(recCSS, httptest.NewRequest(http.MethodGet, "/static/css/themes.css", nil))
	if recCSS.Code != http.StatusOK || !strings.Contains(recCSS.Body.String(), "gnome-dark") {
		t.Fatalf("expected embedded themes.css 200 OK, got %d", recCSS.Code)
	}
	recFav := httptest.NewRecorder()
	h.ServeHTTP(recFav, httptest.NewRequest(http.MethodGet, "/favicon.ico", nil))
	if recFav.Code != http.StatusOK {
		t.Fatalf("expected /favicon.ico 200 OK before setup, got %d", recFav.Code)
	}

	// 3. GET /setup returns form + CSRF token & cookie
	recSetupGet := httptest.NewRecorder()
	h.ServeHTTP(recSetupGet, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if recSetupGet.Code != http.StatusOK {
		t.Fatalf("expected GET /setup 200, got %d", recSetupGet.Code)
	}
	csrfRe := regexp.MustCompile(`name="_csrf" value="([a-f0-9]+)"`)
	match := csrfRe.FindStringSubmatch(recSetupGet.Body.String())
	if len(match) != 2 {
		t.Fatalf("expected _csrf token in setup form")
	}
	csrfToken := match[1]
	setupCookies := recSetupGet.Result().Cookies()

	// 4. POST /setup completes setup and redirects to /
	var bodyBuf bytes.Buffer
	mw := multipart.NewWriter(&bodyBuf)
	_ = mw.WriteField("_csrf", csrfToken)
	_ = mw.WriteField("site_name", "CyberNode")
	_ = mw.WriteField("site_lang", "RU")
	_ = mw.WriteField("default_theme", "gnome-dark")
	_ = mw.WriteField("owner_name", "SysOp")
	_ = mw.WriteField("admin_user", "sysop")
	_ = mw.WriteField("admin_pass", "StrongPass123")
	_ = mw.WriteField("feature_datalogs", "true")
	_ = mw.WriteField("feature_constructs", "true")
	_ = mw.WriteField("feature_cli", "true")
	_ = mw.WriteField("feature_telemetry", "true")
	_ = mw.WriteField("feature_analytics", "true")
	_ = mw.Close()

	reqSetupPost := httptest.NewRequest(http.MethodPost, "/setup", &bodyBuf)
	reqSetupPost.Header.Set("Content-Type", mw.FormDataContentType())
	reqSetupPost.RemoteAddr = "127.0.0.1:4321"
	for _, c := range setupCookies {
		reqSetupPost.AddCookie(c)
	}
	recSetupPost := httptest.NewRecorder()
	h.ServeHTTP(recSetupPost, reqSetupPost)
	if recSetupPost.Code != http.StatusSeeOther || recSetupPost.Header().Get("Location") != "/" {
		t.Fatalf("expected 303 -> / after setup, got %d body=%s", recSetupPost.Code, recSetupPost.Body.String())
	}

	// 5. /setup is now permanently locked (404)
	recSetupLocked := httptest.NewRecorder()
	h.ServeHTTP(recSetupLocked, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if recSetupLocked.Code != http.StatusNotFound {
		t.Fatalf("expected /setup 404 after install, got %d", recSetupLocked.Code)
	}

	// Seed a published post & construct
	if err := srv.PostService().Create(ctx, &domain.Post{
		Title:   "Почему Go для CMS",
		Summary: "Быстрый старт",
		BodyMD:  "# Заголовок\n\nТекст статьи.",
		Status:  domain.PostStatusPublished,
		Tags:    []string{"go", "htmx"},
	}); err != nil {
		t.Fatalf("create post: %v", err)
	}
	if err := srv.ConstructService().Create(ctx, &domain.Construct{
		Name:        "GHOST_CMS",
		Description: "Embedded CMS",
		StackTags:   []string{"Go", "SQLite"},
		Status:      domain.ConstructStatusOnline,
	}); err != nil {
		t.Fatalf("create construct: %v", err)
	}

	// 6. Public pages render 200 OK
	for _, path := range []string{"/", "/datalogs", "/datalogs/pochemu-go-dlya-cms", "/constructs"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s expected 200, got %d", path, rec.Code)
		}
	}

	// 7. HTMX partial request on /datalogs
	reqHTMX := httptest.NewRequest(http.MethodGet, "/datalogs?tag=go", nil)
	reqHTMX.Header.Set("HX-Request", "true")
	reqHTMX.Header.Set("HX-Target", "datalog-list-container")
	recHTMX := httptest.NewRecorder()
	h.ServeHTTP(recHTMX, reqHTMX)
	if recHTMX.Code != http.StatusOK || strings.Contains(recHTMX.Body.String(), "<!DOCTYPE html>") {
		t.Fatalf("expected HTMX partial without layout wrapper, code=%d", recHTMX.Code)
	}

	// 8. CLI commands: help, theme blueprint-cyan (blocked admin-only), ls logs
	for _, tc := range []struct {
		cmd            string
		wantSub        string
		wantTheme      string
		wantEmptyTheme bool
	}{
		{cmd: "help", wantSub: "whoami"},
		{cmd: "theme blueprint-cyan", wantSub: i18n.T("ru", "cli.theme_admin_only"), wantEmptyTheme: true},
		{cmd: "ls logs", wantSub: "pochemu-go-dlya-cms.md"},
	} {
		reqCLI := httptest.NewRequest(http.MethodPost, "/api/cli", strings.NewReader(`{"command":"`+tc.cmd+`"}`))
		reqCLI.Header.Set("Content-Type", "application/json")
		reqCLI.RemoteAddr = "127.0.0.1:4321"
		recCLI := httptest.NewRecorder()
		h.ServeHTTP(recCLI, reqCLI)
		if recCLI.Code != http.StatusOK {
			t.Fatalf("CLI %q expected 200, got %d", tc.cmd, recCLI.Code)
		}
		var resp struct {
			Output string `json:"output"`
			Theme  string `json:"theme"`
		}
		if err := json.Unmarshal(recCLI.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode CLI json: %v", err)
		}
		if !strings.Contains(resp.Output, tc.wantSub) {
			t.Errorf("CLI %q output %q missing %q", tc.cmd, resp.Output, tc.wantSub)
		}
		if tc.wantTheme != "" && resp.Theme != tc.wantTheme {
			t.Errorf("CLI %q theme = %q, want %q", tc.cmd, resp.Theme, tc.wantTheme)
		}
		if tc.wantEmptyTheme && resp.Theme != "" {
			t.Errorf("CLI %q theme = %q, want empty", tc.cmd, resp.Theme)
		}
	}

	// 9. SEO feeds
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/rss.xml", "<rss version=\"2.0\""},
		{"/sitemap.xml", "/datalogs/pochemu-go-dlya-cms"},
		{"/robots.txt", "Disallow: /_sysadmin"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("GET %s expected %q, code=%d body=%s", tc.path, tc.want, rec.Code, rec.Body.String())
		}
	}
}
