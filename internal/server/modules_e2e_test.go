package server_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/server"
)

func TestModulesPresetsDisabled404AndAuditE2E(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate db: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	srv := server.New(config.Config{
		Addr:     ":0",
		MediaDir: t.TempDir(),
		BaseURL:  "https://mod.example.org",
		Secret:   "module-e2e-secret-0123456789abcdef",
	}, db, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1. Setup choosing "minimal" preset (only core, datalogs, seo active).
	setupGet, err := client.Get(ts.URL + "/setup")
	if err != nil {
		t.Fatalf("GET /setup: %v", err)
	}
	setupHTML, _ := io.ReadAll(setupGet.Body)
	setupGet.Body.Close()
	setupCSRF := extractCSRF(t, string(setupHTML))

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range map[string]string{
		"_csrf":         setupCSRF,
		"site_name":     "ModularNode",
		"site_lang":     "en",
		"admin_lang":    "en",
		"default_theme": "gnome-dark",
		"owner_name":    "Sysop",
		"admin_user":    "sysop",
		"admin_pass":    "StrongPass2026!",
		"preset":        "minimal",
	} {
		_ = mw.WriteField(k, v)
	}
	_ = mw.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/setup", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	setupPost, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST /setup: %v", err)
	}
	setupPost.Body.Close()
	if setupPost.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /setup status=%d want 303", setupPost.StatusCode)
	}

	// 2. Verify minimal preset enables datalogs & seo, disables constructs, i18n, background, cloudflare.
	homeRes, err := client.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	homeBytes, _ := io.ReadAll(homeRes.Body)
	homeRes.Body.Close()
	homeBody := string(homeBytes)
	if !strings.Contains(homeBody, `href="/datalogs"`) {
		t.Errorf("minimal preset must keep datalogs nav link")
	}
	if strings.Contains(homeBody, `href="/constructs"`) || strings.Contains(homeBody, `id="lang-switcher"`) || strings.Contains(homeBody, `id="bg-toggle"`) || strings.Contains(homeBody, `/static/js/background.js`) {
		t.Errorf("minimal preset must hide constructs nav, lang-switcher, and background controls")
	}
	for _, disabledPath := range []string{"/constructs", "/de/", "/static/js/background.js", "/_sysadmin/cloudflare", "/_sysadmin/constructs"} {
		res, err := client.Get(ts.URL + disabledPath)
		if err != nil {
			t.Fatalf("GET %s: %v", disabledPath, err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("disabled module path %s returned %d want 404", disabledPath, res.StatusCode)
		}
	}

	// 3. Unauthenticated /_sysadmin/modules must redirect to login.
	unauthRes, _ := client.Get(ts.URL + "/_sysadmin/modules")
	unauthRes.Body.Close()
	if unauthRes.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 unauthenticated on /_sysadmin/modules, got %d", unauthRes.StatusCode)
	}

	// Sign in as admin.
	loginPage, _ := client.Get(ts.URL + "/_sysadmin/login")
	loginHTML, _ := io.ReadAll(loginPage.Body)
	loginPage.Body.Close()
	loginCSRF := extractCSRF(t, string(loginHTML))

	loginPost, _ := client.PostForm(ts.URL+"/_sysadmin/login", url.Values{
		"_csrf":    {loginCSRF},
		"username": {"sysop"},
		"password": {"StrongPass2026!"},
	})
	loginPost.Body.Close()
	if loginPost.StatusCode != http.StatusSeeOther {
		t.Fatalf("admin login status=%d want 303", loginPost.StatusCode)
	}

	modPage, _ := client.Get(ts.URL + "/_sysadmin/modules")
	modHTMLBytes, _ := io.ReadAll(modPage.Body)
	modPage.Body.Close()
	modHTML := string(modHTMLBytes)
	if modPage.StatusCode != http.StatusOK || !strings.Contains(modHTML, "minimal") {
		t.Fatalf("GET /_sysadmin/modules status=%d body=%s", modPage.StatusCode, modHTML)
	}
	adminCSRF := extractCSRF(t, modHTML)

	// CSRF protection enforced on /_sysadmin/modules/preset.
	badCSRF, _ := client.PostForm(ts.URL+"/_sysadmin/modules/preset", url.Values{
		"_csrf":  {"bad-csrf"},
		"preset": {"full"},
	})
	badCSRF.Body.Close()
	if badCSRF.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for invalid CSRF on modules/preset, got %d", badCSRF.StatusCode)
	}

	// 4. Create a published post in datalogs, disable datalogs, confirm 404, re-enable and verify post survives.
	if err := srv.PostService().Create(ctx, &domain.Post{
		Title:  "Persistent Modular Post",
		BodyMD: "Hello modular CMS",
		Status: domain.PostStatusPublished,
		Lang:   "en",
	}); err != nil {
		t.Fatalf("create post: %v", err)
	}

	disRes, _ := client.PostForm(ts.URL+"/_sysadmin/modules/toggle", url.Values{
		"_csrf":     {adminCSRF},
		"module_id": {"datalogs"},
		"action":    {"disable"},
	})
	disRes.Body.Close()
	if disRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("disable datalogs status=%d want 303", disRes.StatusCode)
	}
	dlOff, _ := client.Get(ts.URL + "/datalogs")
	dlOff.Body.Close()
	if dlOff.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on /datalogs when disabled, got %d", dlOff.StatusCode)
	}

	// Apply "full" preset -> unlocks constructs, cloudflare, i18n, background (generative), datalogs, seo.
	fullRes, _ := client.PostForm(ts.URL+"/_sysadmin/modules/preset", url.Values{
		"_csrf":  {adminCSRF},
		"preset": {"full"},
	})
	fullRes.Body.Close()
	if fullRes.StatusCode != http.StatusSeeOther || !strings.Contains(fullRes.Header.Get("Location"), "saved=preset") {
		t.Fatalf("apply full preset status=%d loc=%q", fullRes.StatusCode, fullRes.Header.Get("Location"))
	}

	dlBack, _ := client.Get(ts.URL + "/datalogs/persistent-modular-post")
	dlBackBytes, _ := io.ReadAll(dlBack.Body)
	dlBack.Body.Close()
	if dlBack.StatusCode != http.StatusOK || !strings.Contains(string(dlBackBytes), "Persistent Modular Post") {
		t.Fatalf("expected post data preserved after re-enable; status=%d body=%s", dlBack.StatusCode, string(dlBackBytes))
	}

	for _, enabledPath := range []string{"/constructs", "/de/", "/static/js/background.js", "/_sysadmin/cloudflare"} {
		r, err := client.Get(ts.URL + enabledPath)
		if err != nil {
			t.Fatalf("GET %s: %v", enabledPath, err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Errorf("full preset path %s returned %d want 200", enabledPath, r.StatusCode)
		}
	}

	// Verify audit_log recorded module actions.
	audits, err := sqlite.NewAuditRepo(db).ListRecent(ctx, 20)
	if err != nil || len(audits) < 2 {
		t.Fatalf("expected audit_log entries for module operations, got %+v err=%v", audits, err)
	}
	foundToggle, foundPreset := false, false
	for _, a := range audits {
		if a.Action == "module.disable" && a.Target == "datalogs" {
			foundToggle = true
		}
		if a.Action == "module.preset" && a.Target == "full" {
			foundPreset = true
		}
	}
	if !foundToggle || !foundPreset {
		t.Fatalf("missing expected module audit entries: %+v", audits)
	}
}
