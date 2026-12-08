package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func TestStealthCustomAdminPathAndOriginLockE2E(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	const masterSecret = "stealth-test-master-secret-at-least-32-chars"
	originAuth := cloudflare.DeriveOriginAuthToken(masterSecret)

	bus := eventbus.New()
	defer bus.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	cfg := config.Config{
		Addr:                     "127.0.0.1:0",
		Secret:                   masterSecret,
		BaseURL:                  "https://example.com",
		MediaDir:                 t.TempDir(),
		MetricsToken:             "metrics-secret-token",
		AdminPath:                config.NormalizeAdminPath("/_opsec-gate"),
		CloudflareMode:           cloudflare.ModeProxy,
		CloudflareOriginLock:     true,
		CloudflareTrustedProxies: "127.0.0.1/32,172.16.0.0/12",
		DisableHealthchecks:      true,
	}
	srv := New(cfg, db, bus, logger)

	if err := srv.SetupService().CompleteSetup(ctx, cms.SetupInput{
		AdminUser:         "sysop",
		AdminPass:         "StrongPassphrase42!",
		SiteName:          "StealthNode",
		SiteDomain:        "https://example.com",
		SiteLang:          "EN",
		DefaultTheme:      "gnome-dark",
		OwnerName:         "Op",
		FeatureDatalogs:   true,
		FeatureConstructs: true,
	}); err != nil {
		t.Fatalf("CompleteSetup: %v", err)
	}

	// 1. /api/health bypasses OriginLock ONLY from loopback and leaks NO fingerprints
	reqLoopHealth := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	reqLoopHealth.RemoteAddr = "127.0.0.1:54321"
	recLoopHealth := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recLoopHealth, reqLoopHealth)
	if recLoopHealth.Code != http.StatusOK {
		t.Fatalf("expected loopback /api/health 200, got %d", recLoopHealth.Code)
	}
	var healthMap map[string]any
	if err := json.Unmarshal(recLoopHealth.Body.Bytes(), &healthMap); err != nil {
		t.Fatalf("decode health JSON: %v", err)
	}
	if len(healthMap) != 1 || healthMap["status"] != "ok" {
		t.Fatalf("health response must contain only {status: ok}, got %+v", healthMap)
	}

	reqExtHealth := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	reqExtHealth.RemoteAddr = "203.0.113.10:12345"
	recExtHealth := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recExtHealth, reqExtHealth)
	if recExtHealth.Code != http.StatusForbidden {
		t.Fatalf("expected non-loopback /api/health to be blocked, got %d", recExtHealth.Code)
	}

	// 2. Spoofed CF-Ray from public IP OR private proxy without X-Origin-Auth must be rejected
	reqPubSpoof := httptest.NewRequest(http.MethodGet, "/", nil)
	reqPubSpoof.RemoteAddr = "203.0.113.10:4444"
	reqPubSpoof.Header.Set("CF-Ray", "fake-ray")
	reqPubSpoof.Header.Set("CF-Connecting-IP", "1.2.3.4")
	reqPubSpoof.Header.Set("X-Origin-Auth", originAuth)
	recPubSpoof := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recPubSpoof, reqPubSpoof)
	if recPubSpoof.Code != http.StatusForbidden {
		t.Fatalf("expected public spoofed request rejected, got %d", recPubSpoof.Code)
	}

	reqProxyNoOriginAuth := httptest.NewRequest(http.MethodGet, "/", nil)
	reqProxyNoOriginAuth.RemoteAddr = "172.18.0.5:443"
	reqProxyNoOriginAuth.Header.Set("CF-Ray", "spoofed-by-caddy-client")
	recProxyNoAuth := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recProxyNoAuth, reqProxyNoOriginAuth)
	if recProxyNoAuth.Code != http.StatusForbidden {
		t.Fatalf("expected private peer without X-Origin-Auth rejected, got %d", recProxyNoAuth.Code)
	}

	// 3. Valid Caddy proxy request (trusted private IP + HKDF X-Origin-Auth) succeeds & omits Server/X-Powered-By & meta generator
	reqValidHome := httptest.NewRequest(http.MethodGet, "/", nil)
	reqValidHome.RemoteAddr = "172.18.0.5:443"
	reqValidHome.Header.Set("X-Origin-Auth", originAuth)
	reqValidHome.Header.Set("CF-Connecting-IP", "203.0.113.77")
	recValidHome := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recValidHome, reqValidHome)
	if recValidHome.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid X-Origin-Auth, got %d", recValidHome.Code)
	}
	if recValidHome.Header().Get("Server") != "" || recValidHome.Header().Get("X-Powered-By") != "" {
		t.Fatalf("expected no Server/X-Powered-By headers, got Server=%q X-Powered-By=%q", recValidHome.Header().Get("Server"), recValidHome.Header().Get("X-Powered-By"))
	}
	if strings.Contains(recValidHome.Body.String(), `<meta name="generator"`) {
		t.Fatal("expected meta generator to be disabled by default")
	}

	// 4. Uniform 404 responses for unknown paths, post-install /setup, old /_sysadmin, and unauthorized /metrics
	makeProxyReq := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = "172.18.0.5:443"
		req.Header.Set("X-Origin-Auth", originAuth)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	recSetup := makeProxyReq(http.MethodGet, "/setup")
	recOldAdmin := makeProxyReq(http.MethodGet, "/_sysadmin")
	recOldLogin := makeProxyReq(http.MethodGet, "/_sysadmin/login")
	recMetricsNoAuth := makeProxyReq(http.MethodGet, "/metrics")
	for name, r := range map[string]*httptest.ResponseRecorder{
		"/setup":           recSetup,
		"/_sysadmin":       recOldAdmin,
		"/_sysadmin/login": recOldLogin,
		"/metrics":         recMetricsNoAuth,
	} {
		if r.Code != http.StatusNotFound {
			t.Errorf("%s expected uniform 404, got %d", name, r.Code)
		}
		if r.Header().Get("WWW-Authenticate") != "" {
			t.Errorf("%s leaked WWW-Authenticate header", name)
		}
	}

	// 5. robots.txt excludes custom admin path and NOT /_sysadmin
	recRobots := makeProxyReq(http.MethodGet, "/robots.txt")
	if recRobots.Code != http.StatusOK || !strings.Contains(recRobots.Body.String(), "Disallow: /_opsec-gate") {
		t.Fatalf("expected Disallow: /_opsec-gate in robots.txt, got:\n%s", recRobots.Body.String())
	}

	// 6. Custom AdminPath login + dashboard end-to-end via httptest.Server
	// Disable origin lock briefly or inject X-Origin-Auth via RoundTripper so httptest loopback works cleanly
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar: jar,
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			clone := r.Clone(r.Context())
			clone.Header.Set("X-Origin-Auth", originAuth)
			return http.DefaultTransport.RoundTrip(clone)
		}),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	loginRes, err := client.Get(ts.URL + "/_opsec-gate/login")
	if err != nil {
		t.Fatalf("GET custom login: %v", err)
	}
	loginBody, _ := io.ReadAll(loginRes.Body)
	loginRes.Body.Close()
	if loginRes.StatusCode != http.StatusOK || !strings.Contains(string(loginBody), `action="/_opsec-gate/login"`) {
		t.Fatalf("unexpected custom login page status=%d", loginRes.StatusCode)
	}
	csrf := extractCSRFFromHTML(t, string(loginBody))

	// Wrong username returns generic error (no user enumeration)
	badUserRes, _ := client.PostForm(ts.URL+"/_opsec-gate/login", url.Values{
		"_csrf":    {csrf},
		"username": {"nonexistent"},
		"password": {"WrongPassword!"},
	})
	badUserBody, _ := io.ReadAll(badUserRes.Body)
	badUserRes.Body.Close()

	badPassRes, _ := client.PostForm(ts.URL+"/_opsec-gate/login", url.Values{
		"_csrf":    {extractCSRFFromHTML(t, string(badUserBody))},
		"username": {"sysop"},
		"password": {"WrongPassword!"},
	})
	badPassBody, _ := io.ReadAll(badPassRes.Body)
	badPassRes.Body.Close()
	if badUserRes.StatusCode != badPassRes.StatusCode || !strings.Contains(string(badUserBody), "Invalid username or password") || !strings.Contains(string(badPassBody), "Invalid username or password") {
		t.Fatalf("login errors must be identical for unknown user vs wrong password")
	}

	// Valid login -> redirects to custom admin path & renders dashboard + cloudflare status
	okLoginRes, _ := client.PostForm(ts.URL+"/_opsec-gate/login", url.Values{
		"_csrf":    {extractCSRFFromHTML(t, string(badPassBody))},
		"username": {"sysop"},
		"password": {"StrongPassphrase42!"},
	})
	okLoginRes.Body.Close()
	if okLoginRes.StatusCode != http.StatusSeeOther || okLoginRes.Header.Get("Location") != "/_opsec-gate" {
		t.Fatalf("expected 303 -> /_opsec-gate, got %d -> %q", okLoginRes.StatusCode, okLoginRes.Header.Get("Location"))
	}

	dashRes, _ := client.Get(ts.URL + "/_opsec-gate")
	dashBytes, _ := io.ReadAll(dashRes.Body)
	dashRes.Body.Close()
	if dashRes.StatusCode != http.StatusOK || dashRes.Header.Get("X-Robots-Tag") != "noindex, nofollow" || !strings.Contains(string(dashBytes), `data-sse-url="/_opsec-gate/sse/logs"`) {
		t.Fatalf("unexpected custom admin dashboard status=%d x-robots=%q", dashRes.StatusCode, dashRes.Header.Get("X-Robots-Tag"))
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}
