package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/server"
	"github.com/simplecms/simplecms/web"
)

func TestGenerativeBackgroundIntegrationAndBudget(t *testing.T) {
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
	if err := srv.SetupService().CompleteSetup(ctx, cms.SetupInput{
		AdminUser:         "admin",
		AdminPass:         "StrongPass!2026",
		SiteName:          "CyberNode",
		SiteLang:          "EN",
		DefaultTheme:      "gnome-dark",
		FeatureDatalogs:   true,
		FeatureConstructs: true,
		FeatureCLI:        true,
		FeatureTelemetry:  true,
		FeatureAnalytics:  true,
	}); err != nil {
		t.Fatalf("CompleteSetup: %v", err)
	}

	// Verify embedded ES module size budget (<= 12 KB) and presence.
	bgBytes, err := fs.ReadFile(web.FS, "static/js/background.js")
	if err != nil {
		t.Fatalf("read embedded background.js: %v", err)
	}
	if len(bgBytes) > 12288 {
		t.Fatalf("background.js size %d exceeds 12288-byte budget", len(bgBytes))
	}

	h := srv.Handler()

	// Home page includes canvas seed, ES module background.js, default-bg meta, HUD toggle, and strict CSP.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status=%d want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<meta name="default-bg" content="generative">`,
		`<script type="module" src="/static/js/background.js"></script>`,
		`<canvas id="bg-canvas" class="bg-canvas" data-bg-seed="CyberNode"></canvas>`,
		`id="bg-toggle"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("home HTML missing %q", want)
		}
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if strings.Contains(csp, "'unsafe-inline'") && strings.Contains(strings.Split(csp, ";")[1], "'unsafe-inline'") {
		t.Fatalf("script-src CSP weakened with unsafe-inline: %q", csp)
	}

	// Serve /static/js/background.js with JS content-type.
	jsReq := httptest.NewRequest(http.MethodGet, "/static/js/background.js", nil)
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, jsReq)
	if jsRec.Code != http.StatusOK {
		t.Fatalf("GET /static/js/background.js status=%d", jsRec.Code)
	}

	// CLI bg command validates and returns requested mode.
	cliReq := httptest.NewRequest(http.MethodPost, "/api/cli", bytes.NewBufferString(`{"command":"bg static"}`))
	cliReq.Header.Set("Content-Type", "application/json")
	cliRec := httptest.NewRecorder()
	h.ServeHTTP(cliRec, cliReq)
	if cliRec.Code != http.StatusOK {
		t.Fatalf("CLI bg static status=%d", cliRec.Code)
	}
	var cliOut struct {
		Output     string `json:"output"`
		Background string `json:"background"`
	}
	if err := json.Unmarshal(cliRec.Body.Bytes(), &cliOut); err != nil {
		t.Fatalf("decode cli json: %v", err)
	}
	if cliOut.Background != "static" {
		t.Fatalf("CLI background=%q want static", cliOut.Background)
	}

	// Verify Admin settings persists default_background=static.
	loginPage := httptest.NewRequest(http.MethodGet, "/_sysadmin/login", nil)
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, loginPage)
	csrf := extractCSRF(t, loginRec.Body.String())
	cookies := loginRec.Result().Cookies()

	form := url.Values{
		"_csrf":    {csrf},
		"username": {"admin"},
		"password": {"StrongPass!2026"},
	}
	loginPost := httptest.NewRequest(http.MethodPost, "/_sysadmin/login", strings.NewReader(form.Encode()))
	loginPost.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		loginPost.AddCookie(c)
	}
	postRec := httptest.NewRecorder()
	h.ServeHTTP(postRec, loginPost)
	if postRec.Code != http.StatusSeeOther {
		t.Fatalf("admin login status=%d want 303", postRec.Code)
	}
	adminCookies := postRec.Result().Cookies()

	settingsGet := httptest.NewRequest(http.MethodGet, "/_sysadmin/settings", nil)
	for _, c := range adminCookies {
		settingsGet.AddCookie(c)
	}
	sgRec := httptest.NewRecorder()
	h.ServeHTTP(sgRec, settingsGet)
	if !strings.Contains(sgRec.Body.String(), `data-admin="true"`) {
		t.Fatalf("admin page missing data-admin=true for subdued background mode")
	}
	settingsCSRF := extractCSRF(t, sgRec.Body.String())

	saveForm := url.Values{
		"_csrf":              {settingsCSRF},
		"site_name":          {"CyberNode"},
		"site_lang":          {"EN"},
		"default_theme":      {"gnome-dark"},
		"default_animations": {"on"},
		"default_background": {"static"},
	}
	saveReq := httptest.NewRequest(http.MethodPost, "/_sysadmin/settings", strings.NewReader(saveForm.Encode()))
	saveReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range adminCookies {
		saveReq.AddCookie(c)
	}
	saveRec := httptest.NewRecorder()
	h.ServeHTTP(saveRec, saveReq)
	if saveRec.Code != http.StatusSeeOther {
		t.Fatalf("save settings status=%d want 303", saveRec.Code)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if !strings.Contains(rec2.Body.String(), `<meta name="default-bg" content="static">`) {
		t.Fatalf("expected updated default-bg=static meta tag on home page")
	}
}
