package server_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/server"
)

func TestMultilingual7LanguagesSEORoutesAndBotSafety(t *testing.T) {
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

	// 1. Setup page renders on all 7 languages via Accept-Language or ?lang=
	for _, opt := range i18n.SupportedLanguages {
		req := httptest.NewRequest(http.MethodGet, "/setup?lang="+opt.Code, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /setup?lang=%s status=%d", opt.Code, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `<html lang="`+opt.Code+`"`) {
			t.Fatalf("GET /setup?lang=%s missing <html lang=%q>", opt.Code, opt.Code)
		}
	}

	// Complete setup with English default public & admin language.
	if err := srv.SetupService().CompleteSetup(ctx, cms.SetupInput{
		AdminUser:         "admin",
		AdminPass:         "StrongPass!2026",
		SiteName:          "PolyNode",
		SiteDomain:        "https://node.example.org",
		SiteLang:          "en",
		AdminLang:         "en",
		DefaultTheme:      "gnome-dark",
		FeatureDatalogs:   true,
		FeatureConstructs: true,
		FeatureCLI:        true,
		FeatureTelemetry:  true,
		FeatureAnalytics:  true,
	}); err != nil {
		t.Fatalf("CompleteSetup: %v", err)
	}

	// Seed linked translations (en + ja + de) and an untranslated post (ru only).
	enPost := &domain.Post{
		Title:            "Node Architecture",
		Slug:             "node-architecture-en",
		BodyMD:           "# Architecture\n\nFast Go + SQLite node.",
		Status:           domain.PostStatusPublished,
		Lang:             "en",
		TranslationGroup: "arch-group",
	}
	jaPost := &domain.Post{
		Title:            "ノード設計",
		Slug:             "node-architecture-ja",
		BodyMD:           "# 設計\n\n高速で安全なCMS。",
		Status:           domain.PostStatusPublished,
		Lang:             "ja",
		TranslationGroup: "arch-group",
	}
	ruOnly := &domain.Post{
		Title:  "Только на русском",
		Slug:   "russian-only-post",
		BodyMD: "# Заметка\n\nСтатья без перевода.",
		Status: domain.PostStatusPublished,
		Lang:   "ru",
	}
	for _, p := range []*domain.Post{enPost, jaPost, ruOnly} {
		if err := srv.PostService().Create(ctx, p); err != nil {
			t.Fatalf("create post %s: %v", p.Slug, err)
		}
	}
	if err := srv.ConstructService().Create(ctx, &domain.Construct{
		Name:        "CORE_DAEMON",
		Description: "Monitor",
		Status:      domain.ConstructStatusOnline,
	}); err != nil {
		t.Fatalf("create construct: %v", err)
	}

	// 2. Render key public pages across all 7 languages: 200 OK, <html lang>, hreflang, canonical, og:locale.
	for _, opt := range i18n.SupportedLanguages {
		prefix := "/" + opt.Code
		for _, sub := range []string{"/", "/datalogs", "/constructs"} {
			target := sub
			if opt.Code != "en" {
				if sub == "/" {
					target = prefix + "/"
				} else {
					target = prefix + sub
				}
			}
			req := httptest.NewRequest(http.MethodGet, target, nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status=%d want 200", target, rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, `<html lang="`+opt.Code+`"`) {
				t.Fatalf("GET %s missing <html lang=%q>", target, opt.Code)
			}
			if !strings.Contains(body, `rel="alternate" hreflang="x-default"`) {
				t.Fatalf("GET %s missing hreflang x-default", target)
			}
			if !strings.Contains(body, `property="og:locale" content="`+opt.OGLocale+`"`) {
				t.Fatalf("GET %s missing og:locale %q", target, opt.OGLocale)
			}
			wantCanon := `<link rel="canonical" href="https://node.example.org` + target + `">`
			if !strings.Contains(body, wantCanon) {
				t.Fatalf("GET %s missing self canonical %q", target, wantCanon)
			}
		}
	}

	// 3. Bot requests with Accept-Language: ja do NOT get redirected on GET /.
	botReq := httptest.NewRequest(http.MethodGet, "/", nil)
	botReq.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)")
	botReq.Header.Set("Accept-Language", "ja,en;q=0.5")
	botRec := httptest.NewRecorder()
	h.ServeHTTP(botRec, botReq)
	if botRec.Code != http.StatusOK {
		t.Fatalf("bot GET / expected 200 without redirect, got %d", botRec.Code)
	}

	// Regular browser first visit without lang cookie redirects 302 to /ja/.
	humanReq := httptest.NewRequest(http.MethodGet, "/", nil)
	humanReq.Header.Set("User-Agent", "Mozilla/5.0 Firefox/132.0")
	humanReq.Header.Set("Accept-Language", "ja,en;q=0.5")
	humanRec := httptest.NewRecorder()
	h.ServeHTTP(humanRec, humanReq)
	if humanRec.Code != http.StatusFound || humanRec.Header().Get("Location") != "/ja/" {
		t.Fatalf("first-visit human GET / expected 302 -> /ja/, got %d loc=%q", humanRec.Code, humanRec.Header().Get("Location"))
	}

	// 4. Language switcher sets lang cookie and redirects cleanly.
	swReq := httptest.NewRequest(http.MethodGet, "/lang/uk?next=/datalogs", nil)
	swRec := httptest.NewRecorder()
	h.ServeHTTP(swRec, swReq)
	if swRec.Code != http.StatusSeeOther || swRec.Header().Get("Location") != "/uk/datalogs" {
		t.Fatalf("/lang/uk redirect=%d loc=%q", swRec.Code, swRec.Header().Get("Location"))
	}

	// 5. Article translation switcher & missing-translation original fallback (no 404).
	artReq := httptest.NewRequest(http.MethodGet, "/datalogs/node-architecture-en", nil)
	artRec := httptest.NewRecorder()
	h.ServeHTTP(artRec, artReq)
	if artRec.Code != http.StatusOK || !strings.Contains(artRec.Body.String(), "/ja/datalogs/node-architecture-ja") {
		t.Fatalf("article page missing sibling translation link to /ja/datalogs/node-architecture-ja")
	}

	missReq := httptest.NewRequest(http.MethodGet, "/de/datalogs/russian-only-post", nil)
	missRec := httptest.NewRecorder()
	h.ServeHTTP(missRec, missReq)
	if missRec.Code != http.StatusOK || !strings.Contains(missRec.Body.String(), "/ru/datalogs/russian-only-post") {
		t.Fatalf("untranslated article under /de/ should show 200 with link to original /ru/datalogs/russian-only-post, got %d", missRec.Code)
	}

	// 6. Sitemap contains xhtml:link alternates.
	smReq := httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	smRec := httptest.NewRecorder()
	h.ServeHTTP(smRec, smReq)
	if smRec.Code != http.StatusOK || !strings.Contains(smRec.Body.String(), `xhtml:link rel="alternate" hreflang="ja"`) {
		t.Fatalf("sitemap.xml missing xhtml:link hreflang=ja alternates")
	}

	// 7. CLI lang command works.
	cliReq := httptest.NewRequest(http.MethodPost, "/api/cli", strings.NewReader(`{"command":"lang de"}`))
	cliReq.Header.Set("Content-Type", "application/json")
	cliRec := httptest.NewRecorder()
	h.ServeHTTP(cliRec, cliReq)
	var cliOut struct {
		Lang     string `json:"lang"`
		Navigate string `json:"navigate"`
	}
	if err := json.Unmarshal(cliRec.Body.Bytes(), &cliOut); err != nil {
		t.Fatalf("cli lang decode: %v", err)
	}
	if cliOut.Lang != "de" || cliOut.Navigate != "/lang/de?next=/" {
		t.Fatalf("cli lang out = %+v", cliOut)
	}

	// 8. Admin login & dashboard render cleanly on all 7 languages.
	loginGet := httptest.NewRequest(http.MethodGet, "/_sysadmin/login?lang=ja", nil)
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, loginGet)
	if loginRec.Code != http.StatusOK || !strings.Contains(loginRec.Body.String(), `<html lang="ja"`) {
		t.Fatalf("admin login ?lang=ja status=%d", loginRec.Code)
	}
	csrf := extractCSRF(t, loginRec.Body.String())
	loginForm := url.Values{"_csrf": {csrf}, "username": {"admin"}, "password": {"StrongPass!2026"}}
	loginPost := httptest.NewRequest(http.MethodPost, "/_sysadmin/login", strings.NewReader(loginForm.Encode()))
	loginPost.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range loginRec.Result().Cookies() {
		loginPost.AddCookie(c)
	}
	postRec := httptest.NewRecorder()
	h.ServeHTTP(postRec, loginPost)
	adminCookies := postRec.Result().Cookies()

	for _, opt := range i18n.SupportedLanguages {
		dashReq := httptest.NewRequest(http.MethodGet, "/_sysadmin?lang="+opt.Code, nil)
		for _, c := range adminCookies {
			dashReq.AddCookie(c)
		}
		dashRec := httptest.NewRecorder()
		h.ServeHTTP(dashRec, dashReq)
		if dashRec.Code != http.StatusOK || !strings.Contains(dashRec.Body.String(), `<html lang="`+opt.Code+`"`) {
			t.Fatalf("admin dashboard ?lang=%s failed: status=%d", opt.Code, dashRec.Code)
		}
	}
}
