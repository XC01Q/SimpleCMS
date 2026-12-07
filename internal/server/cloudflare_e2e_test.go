package server_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/cfapi"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/server"
	"github.com/simplecms/simplecms/internal/turnstile"
)

func TestCloudflareAdminTurnstileCSPAndApplyE2E(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "cf_e2e.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Mock Turnstile siteverify
	tsMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Secret   string `json:"secret"`
			Response string `json:"response"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Response == "valid-pass-token" {
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "action": "login"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error-codes": []string{"invalid-input-response"}})
	}))
	defer tsMock.Close()

	// Mock Cloudflare API v4
	cfMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tokens/verify":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "tok1", "status": "active"}})
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []map[string]any{{
					"id": "z1", "name": "example.org", "status": "active",
					"account": map[string]any{"id": "a1", "name": "Main"},
				}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "z1"}})
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/dns_records":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/zones/z1/dns_records":
			proxied := true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  cfapi.DNSRecord{ID: "dns1", Type: "CNAME", Name: "example.org", Content: "tun1.cfargotunnel.com", Proxied: &proxied},
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/zones/z1/settings/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "ssl", "value": "full"}})
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/zones/z1/settings/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/a1/cfd_tunnel":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/accounts/a1/cfd_tunnel":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": cfapi.Tunnel{ID: "tun1", Name: "simplecms-example-org", Token: "one-time-tun-token"}})
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/a1/cfd_tunnel/tun1/configurations":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/a1/challenges/widgets":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/accounts/a1/challenges/widgets":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": cfapi.TurnstileWidget{SiteKey: "1x00000000000000000000AA", Secret: "1x0000000000000000000000000000000AA", Mode: "managed"}})
		case r.Method == http.MethodGet && r.URL.Path == "/certificates":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/rulesets/phases/http_request_firewall_custom/entrypoint":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"rules": []any{}}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cfMock.Close()

	bus := eventbus.New()
	defer bus.Close()

	cfg := config.Config{
		Addr:             ":0",
		DBPath:           dbPath,
		MediaDir:         filepath.Join(tmpDir, "media"),
		BaseURL:          "https://example.org",
		Secret:           "e2e-master-secret-key-0123456789",
		TurnstileSiteKey: "1x00000000000000000000AA",
		TurnstileSecret:  "1x0000000000000000000000000000000AA",
		AutoSetup:        true,
		AutoAdminUser:    "sysop",
		AutoAdminPass:    "StrongPass1234",
		AutoSiteName:     "CF_Node",
	}

	srv := server.New(cfg, db, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := srv.SetupService().RunHeadlessAutoSetup(ctx, cfg); err != nil {
		t.Fatalf("headless setup: %v", err)
	}
	srv.TurnstileService().SetVerifyURLForTest(tsMock.URL)
	srv.CloudflareHandler().SetAPIBaseURLForTest(cfMock.URL)

	h := srv.Handler()

	// 1. With Turnstile OFF, CSP must NOT include challenges.cloudflare.com
	recOff := httptest.NewRecorder()
	h.ServeHTTP(recOff, httptest.NewRequest(http.MethodGet, "/_sysadmin/login", nil))
	if strings.Contains(recOff.Header().Get("Content-Security-Policy"), "challenges.cloudflare.com") {
		t.Fatalf("CSP must not contain challenges.cloudflare.com when Turnstile is off")
	}

	// 2. Unauthenticated /_sysadmin/cloudflare must redirect
	recCFUnauth := httptest.NewRecorder()
	h.ServeHTTP(recCFUnauth, httptest.NewRequest(http.MethodGet, "/_sysadmin/cloudflare", nil))
	if recCFUnauth.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect on unauthenticated /_sysadmin/cloudflare, got %d", recCFUnauth.Code)
	}

	// 3. Enable Turnstile login mode and verify dynamic CSP + fail-closed login
	if err := srv.TurnstileService().SaveConfig(ctx, "test", turnstile.ModeLogin, turnstile.WidgetManaged, cfg.TurnstileSiteKey, ""); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	recLoginPage := httptest.NewRecorder()
	h.ServeHTTP(recLoginPage, httptest.NewRequest(http.MethodGet, "/_sysadmin/login", nil))
	cspOn := recLoginPage.Header().Get("Content-Security-Policy")
	if !strings.Contains(cspOn, "https://challenges.cloudflare.com") || strings.Contains(cspOn, "unsafe-inline' https://challenges") {
		t.Fatalf("expected Turnstile CSP without script unsafe-inline, got: %s", cspOn)
	}
	loginCSRF := extractCSRF(t, recLoginPage.Body.String())
	loginCookies := recLoginPage.Result().Cookies()

	// Login without Turnstile token -> 403
	formNoTS := url.Values{}
	formNoTS.Set("_csrf", loginCSRF)
	formNoTS.Set("username", "sysop")
	formNoTS.Set("password", "StrongPass1234")
	reqNoTS := httptest.NewRequest(http.MethodPost, "/_sysadmin/login", strings.NewReader(formNoTS.Encode()))
	reqNoTS.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range loginCookies {
		reqNoTS.AddCookie(c)
	}
	recNoTS := httptest.NewRecorder()
	h.ServeHTTP(recNoTS, reqNoTS)
	if recNoTS.Code != http.StatusForbidden {
		t.Fatalf("expected 403 login without Turnstile token, got %d", recNoTS.Code)
	}

	// Login with valid Turnstile token -> 303 + session cookie
	formWithTS := url.Values{}
	formWithTS.Set("_csrf", loginCSRF)
	formWithTS.Set("username", "sysop")
	formWithTS.Set("password", "StrongPass1234")
	formWithTS.Set("cf-turnstile-response", "valid-pass-token")
	reqWithTS := httptest.NewRequest(http.MethodPost, "/_sysadmin/login", strings.NewReader(formWithTS.Encode()))
	reqWithTS.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range loginCookies {
		reqWithTS.AddCookie(c)
	}
	recWithTS := httptest.NewRecorder()
	h.ServeHTTP(recWithTS, reqWithTS)
	if recWithTS.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 login with valid Turnstile token, got %d (%s)", recWithTS.Code, recWithTS.Body.String())
	}
	sessCookies := recWithTS.Result().Cookies()

	// 4. Open /_sysadmin/cloudflare and verify CSRF enforcement
	reqCFPage := httptest.NewRequest(http.MethodGet, "/_sysadmin/cloudflare", nil)
	for _, c := range sessCookies {
		reqCFPage.AddCookie(c)
	}
	recCFPage := httptest.NewRecorder()
	h.ServeHTTP(recCFPage, reqCFPage)
	if recCFPage.Code != http.StatusOK {
		t.Fatalf("expected 200 on /_sysadmin/cloudflare, got %d", recCFPage.Code)
	}
	sessCSRF := extractCSRF(t, recCFPage.Body.String())

	// POST without CSRF -> 403
	reqBadCSRF := httptest.NewRequest(http.MethodPost, "/_sysadmin/cloudflare/connect", strings.NewReader("api_token=abc"))
	reqBadCSRF.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range sessCookies {
		reqBadCSRF.AddCookie(c)
	}
	recBadCSRF := httptest.NewRecorder()
	h.ServeHTTP(recBadCSRF, reqBadCSRF)
	if recBadCSRF.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF on /_sysadmin/cloudflare/connect, got %d", recBadCSRF.Code)
	}

	// 5. Connect token (with admin password) -> Verify -> Plan -> Apply
	const apiTok = "cf_live_test_token_1234567890"
	connForm := url.Values{}
	connForm.Set("_csrf", sessCSRF)
	connForm.Set("api_token", apiTok)
	connForm.Set("admin_password", "StrongPass1234")
	reqConn := httptest.NewRequest(http.MethodPost, "/_sysadmin/cloudflare/connect", strings.NewReader(connForm.Encode()))
	reqConn.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range sessCookies {
		reqConn.AddCookie(c)
	}
	recConn := httptest.NewRecorder()
	h.ServeHTTP(recConn, reqConn)
	if recConn.Code != http.StatusOK || strings.Contains(recConn.Body.String(), apiTok) {
		t.Fatalf("connect failed or leaked raw token, code=%d", recConn.Code)
	}

	// Verify stored token in DB is NOT plaintext
	var rawStored string
	_ = db.SQL().QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'cf_api_token_enc'").Scan(&rawStored)
	if rawStored == "" || strings.Contains(rawStored, apiTok) {
		t.Fatalf("expected encrypted token in SQLite, got %q", rawStored)
	}

	// Apply Tunnel + SSL + Turnstile
	applyForm := url.Values{}
	applyForm.Set("_csrf", sessCSRF)
	applyForm.Set("domain", "https://example.org")
	applyForm.Set("mode", "tunnel")
	applyForm.Set("apply_mode", "true")
	applyForm.Set("apply_ssl", "true")
	applyForm.Set("apply_turnstile", "true")
	applyForm.Set("admin_password", "StrongPass1234")
	reqApply := httptest.NewRequest(http.MethodPost, "/_sysadmin/cloudflare/apply", strings.NewReader(applyForm.Encode()))
	reqApply.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range sessCookies {
		reqApply.AddCookie(c)
	}
	recApply := httptest.NewRecorder()
	h.ServeHTTP(recApply, reqApply)
	if recApply.Code != http.StatusOK || !strings.Contains(recApply.Body.String(), "one-time-tun-token") {
		t.Fatalf("expected Apply success with one-time tunnel token, code=%d", recApply.Code)
	}
}
