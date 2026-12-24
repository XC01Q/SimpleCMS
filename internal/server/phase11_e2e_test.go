package server_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"html"
	"io"
	"log/slog"
	"math/big"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/oauth"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
	"github.com/simplecms/simplecms/internal/server"
)

const (
	p11AdminUser = "sysop"
	p11AdminPass = "Phase11StrongPass!23"
	p11Secret    = "phase11-e2e-master-secret-0123456789"
)

type phase11Env struct {
	t         *testing.T
	tmpDir    string
	dbPath    string
	backupDir string
	mediaDir  string
	db        *sqlite.DB
	srv       *server.Server
	ts        *httptest.Server
	client    *http.Client
}

func newPhase11Env(t *testing.T, tweak func(*config.Config)) *phase11Env {
	t.Helper()
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "phase11.db")
	backupDir := filepath.Join(tmpDir, "backups")
	mediaDir := filepath.Join(tmpDir, "media")

	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate db: %v", err)
	}

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	cfg := config.Config{
		Addr:      ":0",
		DBPath:    dbPath,
		MediaDir:  mediaDir,
		BackupDir: backupDir,
		BaseURL:   "https://p11.example.com",
		Secret:    p11Secret,
	}
	if tweak != nil {
		tweak(&cfg)
	}

	srv := server.New(cfg, db, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	return &phase11Env{
		t:         t,
		tmpDir:    tmpDir,
		dbPath:    dbPath,
		backupDir: backupDir,
		mediaDir:  mediaDir,
		db:        db,
		srv:       srv,
		ts:        ts,
		client:    client,
	}
}

func (e *phase11Env) doRequest(method, rawURL string, body io.Reader, contentType string, cookies []*http.Cookie, headers map[string]string) (*http.Response, string) {
	e.t.Helper()
	req, err := http.NewRequest(method, rawURL, body)
	if err != nil {
		e.t.Fatalf("new request %s %s: %v", method, rawURL, err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, rawURL, err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, string(b)
}

func (e *phase11Env) postSetupMultipart(setupCookies []*http.Cookie, fields map[string]string) (*http.Response, string) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	_ = mw.Close()
	return e.doRequest(http.MethodPost, e.ts.URL+"/setup", &buf, mw.FormDataContentType(), setupCookies, nil)
}

func (e *phase11Env) postForm(path string, form url.Values, cookies []*http.Cookie) (*http.Response, string) {
	e.t.Helper()
	return e.doRequest(http.MethodPost, e.ts.URL+path, strings.NewReader(form.Encode()), "application/x-www-form-urlencoded", cookies, nil)
}

func (e *phase11Env) get(path string, cookies []*http.Cookie) (*http.Response, string) {
	e.t.Helper()
	return e.doRequest(http.MethodGet, e.ts.URL+path, nil, "", cookies, nil)
}

func (e *phase11Env) completeStandardSetup(adminPath string, conceal bool, theme string) {
	e.t.Helper()
	res, body := e.get("/setup", nil)
	if res.StatusCode != http.StatusOK {
		e.t.Fatalf("GET /setup: expected 200, got %d", res.StatusCode)
	}
	csrf := extractCSRF(e.t, body)
	fields := map[string]string{
		"_csrf":                  csrf,
		"site_name":              "P11_Node",
		"site_lang":              "en",
		"admin_lang":             "en",
		"default_theme":          theme,
		"owner_name":             "Operator",
		"admin_user":             p11AdminUser,
		"admin_pass":             p11AdminPass,
		"feature_datalogs":       "true",
		"feature_constructs":     "true",
		"feature_cli":            "true",
		"feature_telemetry":      "true",
		"feature_analytics":      "true",
		"backup_schedule_hours":  "24",
		"backup_retention_count": "5",
	}
	if adminPath != "" {
		fields["admin_path"] = adminPath
	}
	if conceal {
		fields["admin_conceal"] = "true"
	}
	postRes, postBody := e.postSetupMultipart(res.Cookies(), fields)
	if postRes.StatusCode != http.StatusSeeOther {
		e.t.Fatalf("POST /setup: expected 303, got %d (body snippet: %.400s)", postRes.StatusCode, postBody)
	}
}

func (e *phase11Env) loginPassword(adminPath, username, password string) (*http.Response, []*http.Cookie) {
	e.t.Helper()
	loginGet, loginBody := e.get(adminPath+"/login", nil)
	if loginGet.StatusCode != http.StatusOK {
		e.t.Fatalf("GET %s/login: expected 200, got %d", adminPath, loginGet.StatusCode)
	}
	csrf := extractCSRF(e.t, loginBody)
	form := url.Values{
		"_csrf":    {csrf},
		"username": {username},
		"password": {password},
	}
	postRes, _ := e.postForm(adminPath+"/login", form, loginGet.Cookies())
	return postRes, postRes.Cookies()
}

func findCookieByName(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func extractManualTOTPKey(t *testing.T, html string) string {
	t.Helper()
	re := regexp.MustCompile(`class="secret-code-box mono">([A-Z2-7 ]+)</code>`)
	m := re.FindStringSubmatch(html)
	if len(m) != 2 {
		t.Fatalf("failed to find manual TOTP key in HTML")
	}
	return strings.ReplaceAll(strings.TrimSpace(m[1]), " ", "")
}

func extractRecoveryCodes(t *testing.T, html string) []string {
	t.Helper()
	re := regexp.MustCompile(`([A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4})`)
	matches := re.FindAllString(html, -1)
	seen := make(map[string]bool)
	var out []string
	for _, code := range matches {
		if !seen[code] {
			seen[code] = true
			out = append(out, code)
		}
	}
	return out
}

func TestPhase11_SetupWizardThemeAndConcealment(t *testing.T) {
	env := newPhase11Env(t, nil)

	// 1. GET /setup renders 4-step wizard, all 5 theme swatch cards, and <details> Advanced Settings.
	setupRes, setupHTML := env.get("/setup", nil)
	if setupRes.StatusCode != http.StatusOK {
		t.Fatalf("GET /setup: expected 200, got %d", setupRes.StatusCode)
	}
	for _, needle := range []string{
		"setup-step-1", "setup-step-2", "setup-step-3", "setup-step-4",
		`data-theme-card="gnome-dark"`,
		`data-theme-card="blueprint-cyan"`,
		`data-theme-card="gits-phosphor"`,
		`data-theme-card="dedsec-crimson"`,
		`data-theme-card="night-city"`,
		"<details",
		`name="admin_path"`,
		`name="admin_conceal"`,
		`name="db_engine"`,
		`data-endpoint="/setup/test-db"`,
	} {
		if !strings.Contains(setupHTML, needle) {
			t.Fatalf("GET /setup missing expected markup %q", needle)
		}
	}

	setupCSRF := extractCSRF(t, setupHTML)
	setupCookies := setupRes.Cookies()

	// 2. POST /setup/test-db without CSRF must be rejected (403).
	noCSRFRes, _ := env.doRequest(http.MethodPost, env.ts.URL+"/setup/test-db",
		strings.NewReader(`{"db_engine":"sqlite"}`), "application/json", setupCookies, nil)
	if noCSRFRes.StatusCode != http.StatusForbidden {
		t.Fatalf("POST /setup/test-db without CSRF: expected 403, got %d", noCSRFRes.StatusCode)
	}

	// 3. POST /setup/test-db validates SQLite temp path.
	tempDB := filepath.Join(env.tmpDir, "probe.db")
	probeBody, _ := json.Marshal(map[string]any{
		"db_engine": "sqlite",
		"db_path":   tempDB,
	})
	probeRes, probeJSON := env.doRequest(http.MethodPost, env.ts.URL+"/setup/test-db",
		bytes.NewReader(probeBody), "application/json", setupCookies, map[string]string{
			"X-CSRF-Token": setupCSRF,
		})
	if probeRes.StatusCode != http.StatusOK {
		t.Fatalf("POST /setup/test-db (sqlite): expected 200, got %d (%s)", probeRes.StatusCode, probeJSON)
	}
	var probeOut map[string]any
	if err := json.Unmarshal([]byte(probeJSON), &probeOut); err != nil || probeOut["ok"] != true {
		t.Fatalf("expected {ok:true} for sqlite probe, got: %s", probeJSON)
	}

	// 3b. POST /setup/test-db rejects file: URIs and paths outside defaultDBPath directory.
	// Use distinct RemoteAddr values so the setup rate limiter burst isn't exhausted before step 7.
	outsideDB := filepath.Join(t.TempDir(), "outside.db")
	for idx, badPath := range []string{"file:/etc/passwd", "file::memory:?cache=shared", outsideDB} {
		badPayload, _ := json.Marshal(map[string]any{
			"db_engine": "sqlite",
			"db_path":   badPath,
		})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/setup/test-db", bytes.NewReader(badPayload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", setupCSRF)
		req.RemoteAddr = "198.51.100." + string(rune('1'+idx)) + "0:12345"
		for _, c := range setupCookies {
			req.AddCookie(c)
		}
		env.srv.Handler().ServeHTTP(rec, req)
		badJSON := rec.Body.String()
		var badOut map[string]any
		if rec.Code != http.StatusOK || json.Unmarshal([]byte(badJSON), &badOut) != nil || badOut["ok"] != false {
			t.Fatalf("expected {ok:false} for sqlite path %q, got status=%d body=%s", badPath, rec.Code, badJSON)
		}
	}

	// 4. POST /setup/test-db rejects invalid Postgres & MySQL configs without leaking passwords.
	for _, tc := range []struct {
		name   string
		engine string
		port   int
		secret string
	}{
		{"postgres", "postgres", 1, "SuperSecretPgPass!99"},
		{"mysql", "mysql", 1, "SuperSecretMyPass!99"},
	} {
		payload, _ := json.Marshal(map[string]any{
			"db_engine":   tc.engine,
			"db_host":     "127.0.0.1",
			"db_port":     tc.port,
			"db_name":     "testdb",
			"db_user":     "tester",
			"db_password": tc.secret,
			"db_tls":      "disable",
		})
		res, body := env.doRequest(http.MethodPost, env.ts.URL+"/setup/test-db",
			bytes.NewReader(payload), "application/json", setupCookies, map[string]string{
				"X-CSRF-Token": setupCSRF,
			})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("test-db %s: expected 200, got %d (%s)", tc.name, res.StatusCode, body)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(body), &out); err != nil || out["ok"] != false {
			t.Fatalf("test-db %s: expected {ok:false}, got %s", tc.name, body)
		}
		if strings.Contains(body, tc.secret) {
			t.Fatalf("test-db %s leaked password in JSON response: %s", tc.name, body)
		}
	}

	// 5. Rejects invalid theme.
	badThemeRes, _ := env.postSetupMultipart(setupCookies, map[string]string{
		"_csrf":         setupCSRF,
		"site_name":     "P11_Node",
		"site_lang":     "en",
		"default_theme": "nonexistent-theme",
		"owner_name":    "Operator",
		"admin_user":    p11AdminUser,
		"admin_pass":    p11AdminPass,
	})
	if badThemeRes.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid theme: expected 422, got %d", badThemeRes.StatusCode)
	}

	// 6. Rejects reserved admin_path values.
	for _, reserved := range []string{"/api", "/login", "/static", "/en"} {
		freshGet, freshBody := env.get("/setup", nil)
		freshCSRF := extractCSRF(t, freshBody)
		res, _ := env.postSetupMultipart(freshGet.Cookies(), map[string]string{
			"_csrf":         freshCSRF,
			"site_name":     "P11_Node",
			"site_lang":     "en",
			"default_theme": "blueprint-cyan",
			"owner_name":    "Operator",
			"admin_user":    p11AdminUser,
			"admin_pass":    p11AdminPass,
			"admin_path":    reserved,
		})
		if res.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("reserved admin_path %q: expected 422, got %d", reserved, res.StatusCode)
		}
	}

	// 7. Complete setup with blueprint-cyan, /ops-gate, admin_conceal=true, backup schedule/retention.
	env.completeStandardSetup("/ops-gate", true, "blueprint-cyan")

	// 8. After setup, BOTH GET /setup and POST /setup/test-db return 404.
	if res, _ := env.get("/setup", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /setup after install: expected 404, got %d", res.StatusCode)
	}
	testDBAfter, _ := env.doRequest(http.MethodPost, env.ts.URL+"/setup/test-db",
		strings.NewReader(`{"db_engine":"sqlite"}`), "application/json", nil, nil)
	if testDBAfter.StatusCode != http.StatusNotFound {
		t.Fatalf("POST /setup/test-db after install: expected 404, got %d", testDBAfter.StatusCode)
	}

	// 9. Public / returns 200 with chosen theme blueprint-cyan and hides concealed admin link.
	homeRes, homeHTML := env.get("/", nil)
	if homeRes.StatusCode != http.StatusOK {
		t.Fatalf("GET /: expected 200, got %d", homeRes.StatusCode)
	}
	if !strings.Contains(homeHTML, `data-theme="blueprint-cyan"`) {
		t.Fatalf("expected chosen theme blueprint-cyan on /")
	}
	if strings.Contains(homeHTML, "/ops-gate") {
		t.Fatalf("public / HTML leaked concealed admin_path /ops-gate")
	}

	// 10. Concealment & moved admin route.
	if res, _ := env.get("/_sysadmin", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("obsolete /_sysadmin: expected 404, got %d", res.StatusCode)
	}
	if res, _ := env.get("/_sysadmin/login", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("obsolete /_sysadmin/login: expected 404, got %d", res.StatusCode)
	}
	if res, _ := env.get("/ops-gate", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("concealed unauth GET /ops-gate: expected 404 (not 302), got %d (loc=%s)", res.StatusCode, res.Header.Get("Location"))
	}
	if res, _ := env.get("/ops-gate/settings", nil); res.StatusCode != http.StatusNotFound {
		t.Fatalf("concealed unauth GET /ops-gate/settings: expected 404 (not 302), got %d (loc=%s)", res.StatusCode, res.Header.Get("Location"))
	}
	// Non-canonical subpath must return 404, never 301 redirecting to mountPath.
	nonCanonRec := httptest.NewRecorder()
	nonCanonReq := httptest.NewRequest(http.MethodGet, "/ops-gate//settings", nil)
	env.srv.Handler().ServeHTTP(nonCanonRec, nonCanonReq)
	if nonCanonRec.Code != http.StatusNotFound {
		t.Fatalf("GET /ops-gate//settings expected 404 (not 301), got %d (loc=%s)", nonCanonRec.Code, nonCanonRec.Header().Get("Location"))
	}

	// robots.txt must NOT leak concealed custom admin_path.
	robotsRes, robotsBody := env.get("/robots.txt", nil)
	if robotsRes.StatusCode != http.StatusOK {
		t.Fatalf("GET /robots.txt: expected 200, got %d", robotsRes.StatusCode)
	}
	if strings.Contains(robotsBody, "/ops-gate") {
		t.Errorf("SECURITY BUG: /robots.txt leaked concealed admin_path /ops-gate:\n%s", robotsBody)
	}

	// 11. Login via /ops-gate/login works; admin settings renders all 5 themes and switches theme immediately.
	loginRes, sessCookies := env.loginPassword("/ops-gate", p11AdminUser, p11AdminPass)
	if loginRes.StatusCode != http.StatusSeeOther || findCookieByName(sessCookies, "simplecms_session") == nil {
		t.Fatalf("login via /ops-gate/login failed: status=%d loc=%s", loginRes.StatusCode, loginRes.Header.Get("Location"))
	}
	setGet, setHTML := env.get("/ops-gate/settings", sessCookies)
	if setRes := setGet.StatusCode; setRes != http.StatusOK {
		t.Fatalf("GET /ops-gate/settings: expected 200, got %d", setRes)
	}
	for _, themeID := range []string{"gnome-dark", "blueprint-cyan", "gits-phosphor", "dedsec-crimson", "night-city"} {
		if !strings.Contains(setHTML, `data-theme-card="`+themeID+`"`) {
			t.Fatalf("admin settings missing theme swatch card %q", themeID)
		}
	}
	setCSRF := extractCSRF(t, setHTML)
	saveRes, _ := env.postForm("/ops-gate/settings", url.Values{
		"_csrf":         {setCSRF},
		"site_name":     {"P11_Node"},
		"site_lang":     {"en"},
		"admin_lang":    {"en"},
		"default_theme": {"gits-phosphor"},
	}, sessCookies)
	if saveRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /ops-gate/settings theme switch: expected 303, got %d", saveRes.StatusCode)
	}
	_, switchedHome := env.get("/", nil)
	if !strings.Contains(switchedHome, `data-theme="gits-phosphor"`) {
		t.Fatalf("expected switched theme gits-phosphor immediately on /")
	}

	// Unknown stored theme falls back gracefully to gnome-dark.
	if err := sqlite.NewSettingsRepo(env.db).Set(context.Background(), "default_theme", "totally-unknown-theme"); err != nil {
		t.Fatalf("set unknown theme: %v", err)
	}
	fallbackRes, fallbackHTML := env.get("/", nil)
	if fallbackRes.StatusCode != http.StatusOK || !strings.Contains(fallbackHTML, `data-theme="gnome-dark"`) {
		t.Fatalf("expected unknown theme fallback to gnome-dark, status=%d", fallbackRes.StatusCode)
	}
}

func TestPhase11_BackupManagerEndToEnd(t *testing.T) {
	env := newPhase11Env(t, nil)
	env.completeStandardSetup("/ops-gate", false, "gnome-dark")

	ctx := context.Background()
	settingsRepo := sqlite.NewSettingsRepo(env.db)
	if err := settingsRepo.Set(ctx, "site_subtitle", "BEFORE_BACKUP_MARKER"); err != nil {
		t.Fatalf("seed site_subtitle: %v", err)
	}

	// Unauthenticated access denied (302 to login or 404).
	unauthList, _ := env.get("/ops-gate/backups", nil)
	if unauthList.StatusCode != http.StatusFound && unauthList.StatusCode != http.StatusNotFound && unauthList.StatusCode != http.StatusSeeOther {
		t.Fatalf("unauth GET /ops-gate/backups: expected 302/303/404, got %d", unauthList.StatusCode)
	}

	loginRes, sessCookies := env.loginPassword("/ops-gate", p11AdminUser, p11AdminPass)
	if loginRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("admin login failed: %d", loginRes.StatusCode)
	}

	// Get backups page & CSRF.
	bakGet, bakHTML := env.get("/ops-gate/backups", sessCookies)
	if bakGet.StatusCode != http.StatusOK {
		t.Fatalf("GET /ops-gate/backups: expected 200, got %d", bakGet.StatusCode)
	}
	csrf := extractCSRF(t, bakHTML)

	// Create backup.
	createRes, createBody := env.postForm("/ops-gate/backups/create", url.Values{"_csrf": {csrf}}, sessCookies)
	if createRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /ops-gate/backups/create: expected 303, got %d (%.300s)", createRes.StatusCode, createBody)
	}

	// Verify DB record & list HTML.
	records, err := env.srv.BackupManager().ListBackups(ctx)
	if err != nil || len(records) != 1 {
		t.Fatalf("expected 1 backup record, got %d err=%v", len(records), err)
	}
	backupID := records[0].ID

	_, listHTML := env.get("/ops-gate/backups", sessCookies)
	if !strings.Contains(listHTML, backupID) {
		t.Fatalf("GET /ops-gate/backups did not render created backup ID %s", backupID)
	}

	// Unauthenticated download denied.
	unauthDL, _ := env.get("/ops-gate/backups/"+backupID+"/download", nil)
	if unauthDL.StatusCode != http.StatusFound && unauthDL.StatusCode != http.StatusNotFound && unauthDL.StatusCode != http.StatusSeeOther {
		t.Fatalf("unauth download: expected 302/303/404, got %d", unauthDL.StatusCode)
	}

	// Path-traversal IDs are denied (404 directly, or ServeMux 307 canonicalizing to a 404 path without leaking files).
	for _, badID := range []string{"../etc/passwd", "..%2F..", "%2e%2e%2fetc%2fpasswd"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/ops-gate/backups/"+badID+"/download", nil)
		for _, c := range sessCookies {
			req.AddCookie(c)
		}
		env.srv.Handler().ServeHTTP(rec, req)
		if rec.Code == http.StatusNotFound {
			continue
		}
		if rec.Code == http.StatusTemporaryRedirect || rec.Code == http.StatusMovedPermanently {
			loc := rec.Header().Get("Location")
			rec2 := httptest.NewRecorder()
			req2 := httptest.NewRequest(http.MethodGet, loc, nil)
			for _, c := range sessCookies {
				req2.AddCookie(c)
			}
			env.srv.Handler().ServeHTTP(rec2, req2)
			if rec2.Code != http.StatusNotFound {
				t.Fatalf("traversal download %q redirected to %q returning %d (expected 404)", badID, loc, rec2.Code)
			}
			continue
		}
		t.Fatalf("traversal download %q: expected 404, got %d", badID, rec.Code)
	}

	// Authorized download returns 200, Cache-Control: no-store, X-Content-Type-Options: nosniff, valid ZIP.
	dlReq, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/ops-gate/backups/"+backupID+"/download", nil)
	for _, c := range sessCookies {
		dlReq.AddCookie(c)
	}
	dlResp, err := env.client.Do(dlReq)
	if err != nil {
		t.Fatalf("GET download: %v", err)
	}
	zipBytes, _ := io.ReadAll(dlResp.Body)
	_ = dlResp.Body.Close()
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("download: expected 200, got %d", dlResp.StatusCode)
	}
	if !strings.Contains(dlResp.Header.Get("Cache-Control"), "no-store") {
		t.Fatalf("download missing Cache-Control: no-store, got %q", dlResp.Header.Get("Cache-Control"))
	}
	if dlResp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("download missing X-Content-Type-Options: nosniff, got %q", dlResp.Header.Get("X-Content-Type-Options"))
	}
	if _, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes))); err != nil {
		t.Fatalf("downloaded backup is not a valid ZIP: %v", err)
	}

	// Mutate DB row and restore round-trip (confirm_restore=true + password).
	if err := settingsRepo.Set(ctx, "site_subtitle", "MUTATED_AFTER_BACKUP"); err != nil {
		t.Fatalf("mutate site_subtitle: %v", err)
	}
	restoreRes, restoreBody := env.postForm("/ops-gate/backups/"+backupID+"/restore", url.Values{
		"_csrf":            {csrf},
		"confirm_restore":  {"true"},
		"confirm_password": {p11AdminPass},
	}, sessCookies)
	if restoreRes.StatusCode != http.StatusSeeOther {
		errRe := regexp.MustCompile(`(?s)class="[^"]*alert[^"]*"[^>]*>(.*?)</`)
		detail := ""
		if m := errRe.FindStringSubmatch(restoreBody); len(m) == 2 {
			detail = strings.TrimSpace(m[1])
		}
		t.Fatalf("POST restore: expected 303, got %d (alert=%q)", restoreRes.StatusCode, detail)
	}
	restoredVal, err := settingsRepo.Get(ctx, "site_subtitle")
	if err != nil || restoredVal != "BEFORE_BACKUP_MARKER" {
		t.Fatalf("expected restored site_subtitle BEFORE_BACKUP_MARKER, got %q (err=%v)", restoredVal, err)
	}

	// Delete removes file and DB row.
	delRes, delBody := env.postForm("/ops-gate/backups/"+backupID+"/delete", url.Values{"_csrf": {csrf}}, sessCookies)
	if delRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST delete: expected 303, got %d (%.300s)", delRes.StatusCode, delBody)
	}
	if _, _, err := env.srv.BackupManager().ResolveDownloadPath(ctx, backupID); err == nil {
		t.Fatalf("expected deleted backup %s to be absent", backupID)
	}
	afterDL, _ := env.get("/ops-gate/backups/"+backupID+"/download", sessCookies)
	if afterDL.StatusCode != http.StatusNotFound {
		t.Fatalf("download deleted backup: expected 404, got %d", afterDL.StatusCode)
	}
}

func TestPhase11_IPAllowlistAndProxySpoofing(t *testing.T) {
	env := newPhase11Env(t, nil)
	env.completeStandardSetup("/ops-gate", false, "gnome-dark")

	serveWithAddr := func(method, path, remoteAddr string, headers map[string]string, cookies []*http.Cookie) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = remoteAddr
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		env.srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	// Login from allowed test IP 203.0.113.10.
	loginGet := serveWithAddr(http.MethodGet, "/ops-gate/login", "203.0.113.10:12345", nil, nil)
	csrfLogin := extractCSRF(t, loginGet.Body.String())
	loginForm := url.Values{"_csrf": {csrfLogin}, "username": {p11AdminUser}, "password": {p11AdminPass}}
	loginRec := httptest.NewRecorder()
	loginReq := httptest.NewRequest(http.MethodPost, "/ops-gate/login", strings.NewReader(loginForm.Encode()))
	loginReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginReq.RemoteAddr = "203.0.113.10:12345"
	for _, c := range loginGet.Result().Cookies() {
		loginReq.AddCookie(c)
	}
	env.srv.Handler().ServeHTTP(loginRec, loginReq)
	sessCookies := loginRec.Result().Cookies()
	if loginRec.Code != http.StatusSeeOther || findCookieByName(sessCookies, "simplecms_session") == nil {
		t.Fatalf("login failed: %d", loginRec.Code)
	}

	// Lockout prevention: rejecting an allowlist that excludes current IP (203.0.113.10) without confirm_lockout=true.
	secGet := serveWithAddr(http.MethodGet, "/ops-gate/security", "203.0.113.10:12345", nil, sessCookies)
	csrf := extractCSRF(t, secGet.Body.String())
	postIPAllow := func(form url.Values) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/ops-gate/security/ip-allowlist", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "203.0.113.10:12345"
		for _, c := range sessCookies {
			req.AddCookie(c)
		}
		env.srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	// Missing or wrong confirm_password must return 422.
	for _, tc := range []struct {
		name string
		pw   string
	}{
		{"missing", ""},
		{"wrong", "WrongPassword!99"},
	} {
		rec := postIPAllow(url.Values{
			"_csrf":                {csrf},
			"ip_allowlist_enabled": {"true"},
			"ip_allowlist_entries": {"203.0.113.0/24"},
			"confirm_password":     {tc.pw},
		})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("ip allowlist (%s confirm_password): expected 422, got %d", tc.name, rec.Code)
		}
	}

	lockoutRec := postIPAllow(url.Values{
		"_csrf":                {csrf},
		"ip_allowlist_enabled": {"true"},
		"ip_allowlist_entries": {"198.51.100.0/24"},
		"confirm_password":     {p11AdminPass},
	})
	if lockoutRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected lockout prevention 422, got %d", lockoutRec.Code)
	}

	// Save allowlist permitting IPv4 CIDR 203.0.113.0/24 and IPv6 2001:db8::1.
	allowRec := postIPAllow(url.Values{
		"_csrf":                {csrf},
		"ip_allowlist_enabled": {"true"},
		"ip_allowlist_entries": {"203.0.113.0/24, 2001:db8::1"},
		"confirm_password":     {p11AdminPass},
	})
	if allowRec.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 saving allowlist, got %d", allowRec.Code)
	}

	// Allowed IPv4 and IPv6 pass on admin routes.
	for _, addr := range []string{"203.0.113.42:5555", "[2001:db8::1]:5555"} {
		for _, p := range []string{"/ops-gate/login", "/ops-gate", "/ops-gate/backups", "/ops-gate/security"} {
			if rec := serveWithAddr(http.MethodGet, p, addr, nil, sessCookies); rec.Code != http.StatusOK && rec.Code != http.StatusFound {
				t.Fatalf("allowed %s on %s: expected 200/302, got %d", addr, p, rec.Code)
			}
		}
	}

	// Denied IPv4 and IPv6 blocked across all admin routes, even with spoofed forwarding headers!
	spoofHeaders := map[string]string{
		"X-Forwarded-For":  "203.0.113.10",
		"CF-Connecting-IP": "203.0.113.10",
	}
	for _, addr := range []string{"198.51.100.7:5555", "[2001:db8::2]:5555"} {
		for _, p := range []string{"/ops-gate/login", "/ops-gate", "/ops-gate/backups", "/ops-gate/security"} {
			if rec := serveWithAddr(http.MethodGet, p, addr, spoofHeaders, sessCookies); rec.Code != http.StatusForbidden {
				t.Fatalf("denied/spoofed %s on %s: expected 403, got %d", addr, p, rec.Code)
			}
		}
		// IP-blocked /auth/{provider}/login must return 403/404, never 302.
		if rec := serveWithAddr(http.MethodGet, "/auth/oidc/login", addr, spoofHeaders, nil); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
			t.Fatalf("denied/spoofed %s on /auth/oidc/login: expected 403/404, got %d (loc=%s)", addr, rec.Code, rec.Header().Get("Location"))
		}
	}

	// Public / remains 200 OK for denied IP.
	if rec := serveWithAddr(http.MethodGet, "/", "198.51.100.7:5555", nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("public / from denied IP: expected 200, got %d", rec.Code)
	}

	// Audit log contains admin.ip_denied without raw IP or master secret.
	entries, err := sqlite.NewAuditRepo(env.db).ListRecent(context.Background(), 50)
	if err != nil {
		t.Fatalf("ListRecent audit: %v", err)
	}
	foundDenied := false
	for _, e := range entries {
		if e.Action == "admin.ip_denied" {
			foundDenied = true
			if strings.Contains(e.Detail, "198.51.100.7") || strings.Contains(e.Detail, "2001:db8::2") || strings.Contains(e.Detail, p11Secret) {
				t.Fatalf("audit admin.ip_denied leaked raw IP or secret: %q", e.Detail)
			}
		}
	}
	if !foundDenied {
		t.Fatalf("expected admin.ip_denied audit entry")
	}
}

func TestPhase11_TOTPTwoFactorEndToEnd(t *testing.T) {
	env := newPhase11Env(t, nil)
	env.completeStandardSetup("/ops-gate", false, "gnome-dark")

	// Pin TOTP clock to a deterministic timestamp so step replay tests never flake across 30s boundaries.
	clockMu := sync.Mutex{}
	fakeNow := time.Date(2026, 6, 15, 12, 0, 10, 0, time.UTC)
	env.srv.TOTPService().SetNowFuncForTest(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return fakeNow
	})
	advanceClock := func(d time.Duration) {
		clockMu.Lock()
		fakeNow = fakeNow.Add(d)
		clockMu.Unlock()
	}

	// Admin logs in normally and opens /ops-gate/security.
	_, sessCookies := env.loginPassword("/ops-gate", p11AdminUser, p11AdminPass)
	secRes, secHTML := env.get("/ops-gate/security", sessCookies)
	if secRes.StatusCode != http.StatusOK {
		t.Fatalf("GET /ops-gate/security: expected 200, got %d", secRes.StatusCode)
	}
	csrf := extractCSRF(t, secHTML)

	// Begin 2FA enrollment -> Cache-Control: no-store, QR data URI + manual key, STILL inactive.
	beginRes, beginHTML := env.postForm("/ops-gate/security/2fa/begin", url.Values{"_csrf": {csrf}}, sessCookies)
	if beginRes.StatusCode != http.StatusOK {
		t.Fatalf("POST 2fa/begin: expected 200, got %d", beginRes.StatusCode)
	}
	if !strings.Contains(beginRes.Header.Get("Cache-Control"), "no-store") {
		t.Fatalf("2fa/begin missing Cache-Control: no-store")
	}
	if !strings.Contains(beginHTML, "data:image/png;base64,") {
		if strings.Contains(beginHTML, "#ZgotmplZ") {
			t.Errorf("REAL BUG: 2fa/begin QR data URI sanitized to #ZgotmplZ by html/template (EnrollQRDataURI must be template.URL in internal/handler/security_admin.go:36)")
		} else {
			t.Errorf("2fa/begin missing QR PNG data URI")
		}
	}
	manualKey := extractManualTOTPKey(t, beginHTML)

	adminUser, err := sqlite.NewUserRepo(env.db).GetByUsername(context.Background(), p11AdminUser)
	if err != nil {
		t.Fatalf("GetByUsername: %v", err)
	}
	if env.srv.TOTPService().IsUser2FAEnabled(context.Background(), adminUser.ID) {
		t.Fatalf("2FA must remain INACTIVE before confirm")
	}

	// Confirm enrollment with valid TOTP code -> enables 2FA and returns 10 recovery codes ONCE.
	enrollCode, err := totp.GenerateCode(manualKey, fakeNow)
	if err != nil {
		t.Fatalf("generate enroll TOTP: %v", err)
	}
	confirmRes, confirmHTML := env.postForm("/ops-gate/security/2fa/confirm", url.Values{
		"_csrf":     {csrf},
		"totp_code": {enrollCode},
	}, sessCookies)
	if confirmRes.StatusCode != http.StatusOK {
		t.Fatalf("POST 2fa/confirm: expected 200, got %d", confirmRes.StatusCode)
	}
	if !strings.Contains(confirmRes.Header.Get("Cache-Control"), "no-store") {
		t.Fatalf("2fa/confirm missing Cache-Control: no-store")
	}
	recoveryCodes := extractRecoveryCodes(t, confirmHTML)
	if len(recoveryCodes) != 10 {
		t.Fatalf("expected 10 recovery codes, got %d", len(recoveryCodes))
	}
	if !env.srv.TOTPService().IsUser2FAEnabled(context.Background(), adminUser.ID) {
		t.Fatalf("expected 2FA to be ENABLED after confirm")
	}

	// Password login with 2FA enabled does NOT issue simplecms_session; issues challenge cookie & redirects to /login/2fa.
	pwRes, pwCookies := env.loginPassword("/ops-gate", p11AdminUser, p11AdminPass)
	if pwRes.StatusCode != http.StatusSeeOther || pwRes.Header.Get("Location") != "/ops-gate/login/2fa" {
		t.Fatalf("expected 303 -> /ops-gate/login/2fa, got %d (%s)", pwRes.StatusCode, pwRes.Header.Get("Location"))
	}
	if findCookieByName(pwCookies, "simplecms_session") != nil {
		t.Fatalf("full session cookie MUST NOT be issued before 2FA verification")
	}
	if findCookieByName(pwCookies, handler.TwoFactorChallengeCookieName) == nil {
		t.Fatalf("missing simplecms_2fa_challenge cookie")
	}

	// Exhaust challenge with 5 invalid codes (from a dedicated client IP so the shared login/2fa burst-8
	// limiter does not mask the subsequent replay/next-step/recovery checks) -> redirects to login?err=2fa_expired & clears challenge.
	chGet, chHTML := env.get("/ops-gate/login/2fa", pwCookies)
	if chGet.StatusCode != http.StatusOK {
		t.Fatalf("GET /ops-gate/login/2fa: expected 200, got %d", chGet.StatusCode)
	}
	chCSRF := extractCSRF(t, chHTML)
	chCookies := append(append([]*http.Cookie{}, pwCookies...), chGet.Cookies()...)
	post2FAFromIP := func(ip string, form url.Values, cookies []*http.Cookie) (*http.Response, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/ops-gate/login/2fa", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = ip + ":12345"
		for _, c := range cookies {
			req.AddCookie(c)
		}
		env.srv.Handler().ServeHTTP(rec, req)
		return rec.Result(), rec.Body.String()
	}
	for i := 1; i <= 5; i++ {
		badRes, badBody := post2FAFromIP("198.51.100.20", url.Values{
			"_csrf": {chCSRF},
			"code":  {"000000"},
		}, chCookies)
		if i < 5 {
			if badRes.StatusCode != http.StatusUnauthorized {
				t.Fatalf("invalid 2FA attempt %d: expected 401, got %d", i, badRes.StatusCode)
			}
			if findCookieByName(badRes.Cookies(), "simplecms_session") != nil {
				t.Fatalf("session issued on invalid 2FA code")
			}
			chCSRF = extractCSRF(t, badBody)
			if freshCSRF := findCookieByName(badRes.Cookies(), "simplecms_csrf"); freshCSRF != nil {
				chCookies = append(append([]*http.Cookie{}, pwCookies...), freshCSRF)
			}
		} else {
			if badRes.StatusCode != http.StatusSeeOther || !strings.Contains(badRes.Header.Get("Location"), "err=2fa_expired") {
				t.Fatalf("5th invalid 2FA attempt: expected 303 err=2fa_expired, got %d (%s)", badRes.StatusCode, badRes.Header.Get("Location"))
			}
		}
	}

	// Replaying the SAME TOTP step used at enrollment must be rejected!
	_, pwCookies2 := env.loginPassword("/ops-gate", p11AdminUser, p11AdminPass)
	chGet2, chHTML2 := env.get("/ops-gate/login/2fa", pwCookies2)
	chCSRF2 := extractCSRF(t, chHTML2)
	chCookies2 := append(append([]*http.Cookie{}, pwCookies2...), chGet2.Cookies()...)
	replayRes, replayBody := post2FAFromIP("198.51.100.21", url.Values{
		"_csrf": {chCSRF2},
		"code":  {enrollCode},
	}, chCookies2)
	if replayRes.StatusCode != http.StatusUnauthorized || findCookieByName(replayRes.Cookies(), "simplecms_session") != nil {
		t.Fatalf("replayed TOTP step should be rejected (401, no session), got %d", replayRes.StatusCode)
	}
	chCSRF2 = extractCSRF(t, replayBody)
	if freshCSRF := findCookieByName(replayRes.Cookies(), "simplecms_csrf"); freshCSRF != nil {
		chCookies2 = append(append([]*http.Cookie{}, pwCookies2...), freshCSRF)
	}

	// Advance 30s -> next TOTP code logs in and issues full simplecms_session!
	advanceClock(30 * time.Second)
	nextCode, _ := totp.GenerateCode(manualKey, fakeNow)
	okRes, _ := post2FAFromIP("198.51.100.21", url.Values{
		"_csrf": {chCSRF2},
		"code":  {nextCode},
	}, chCookies2)
	if okRes.StatusCode != http.StatusSeeOther || findCookieByName(okRes.Cookies(), "simplecms_session") == nil {
		t.Fatalf("valid TOTP login failed: status=%d loc=%s", okRes.StatusCode, okRes.Header.Get("Location"))
	}

	// Same nextCode replay on a new login must ALSO be rejected!
	_, pwCookies3 := env.loginPassword("/ops-gate", p11AdminUser, p11AdminPass)
	chGet3, chHTML3 := env.get("/ops-gate/login/2fa", pwCookies3)
	chCSRF3 := extractCSRF(t, chHTML3)
	chCookies3 := append(append([]*http.Cookie{}, pwCookies3...), chGet3.Cookies()...)
	replayRes2, replayBody2 := post2FAFromIP("198.51.100.22", url.Values{
		"_csrf": {chCSRF3},
		"code":  {nextCode},
	}, chCookies3)
	if replayRes2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("second replay of TOTP step should be 401, got %d", replayRes2.StatusCode)
	}
	chCSRF3 = extractCSRF(t, replayBody2)
	if freshCSRF := findCookieByName(replayRes2.Cookies(), "simplecms_csrf"); freshCSRF != nil {
		chCookies3 = append(append([]*http.Cookie{}, pwCookies3...), freshCSRF)
	}

	// Single-use recovery code works ONCE and fails on reuse!
	recCode := recoveryCodes[0]
	recOK, _ := post2FAFromIP("198.51.100.22", url.Values{
		"_csrf": {chCSRF3},
		"code":  {recCode},
	}, chCookies3)
	if recOK.StatusCode != http.StatusSeeOther || findCookieByName(recOK.Cookies(), "simplecms_session") == nil {
		t.Fatalf("single-use recovery code login failed: status=%d", recOK.StatusCode)
	}

	_, pwCookies4 := env.loginPassword("/ops-gate", p11AdminUser, p11AdminPass)
	chGet4, chHTML4 := env.get("/ops-gate/login/2fa", pwCookies4)
	chCSRF4 := extractCSRF(t, chHTML4)
	chCookies4 := append(append([]*http.Cookie{}, pwCookies4...), chGet4.Cookies()...)
	recReuse, _ := post2FAFromIP("198.51.100.23", url.Values{
		"_csrf": {chCSRF4},
		"code":  {recCode},
	}, chCookies4)
	if recReuse.StatusCode != http.StatusUnauthorized || findCookieByName(recReuse.Cookies(), "simplecms_session") != nil {
		t.Fatalf("reused recovery code must fail (401, no session), got %d", recReuse.StatusCode)
	}

	// Normal disable requires BOTH valid password and valid second factor.
	disBadPW, _ := env.postForm("/ops-gate/security/2fa/disable", url.Values{
		"_csrf":            {csrf},
		"confirm_password": {"WrongPassword!"},
		"totp_code":        {recoveryCodes[1]},
	}, sessCookies)
	if disBadPW.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("disable with wrong password: expected 422, got %d", disBadPW.StatusCode)
	}
	disBad2FA, _ := env.postForm("/ops-gate/security/2fa/disable", url.Values{
		"_csrf":            {csrf},
		"confirm_password": {p11AdminPass},
		"totp_code":        {"000000"},
	}, sessCookies)
	if disBad2FA.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("disable with wrong 2FA code: expected 422, got %d", disBad2FA.StatusCode)
	}
	if !env.srv.TOTPService().IsUser2FAEnabled(context.Background(), adminUser.ID) {
		t.Fatalf("2FA should still be enabled after failed disable attempts")
	}

	// ResetUser2FA clears 2FA cleanly.
	if err := env.srv.TOTPService().ResetUser2FA(context.Background(), "cli-operator", adminUser.ID); err != nil {
		t.Fatalf("ResetUser2FA: %v", err)
	}
	if env.srv.TOTPService().IsUser2FAEnabled(context.Background(), adminUser.ID) {
		t.Fatalf("expected 2FA disabled after ResetUser2FA")
	}
}

type mockP11OIDC struct {
	server *httptest.Server
	key    *rsa.PrivateKey
	kid    string

	mu       sync.Mutex
	audience string
	subject  string
	email    string
	nonce    string
}

func newMockP11OIDC(t *testing.T) *mockP11OIDC {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	m := &mockP11OIDC{
		key:     key,
		kid:     "p11-test-kid",
		subject: "oidc-sub-001",
		email:   "admin@example.com",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                 m.server.URL,
			"authorization_endpoint": m.server.URL + "/authorize",
			"token_endpoint":         m.server.URL + "/token",
			"jwks_uri":               m.server.URL + "/jwks",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kty": "RSA",
				"kid": m.kid,
				"use": "sig",
				"alg": "RS256",
				"n":   base64.RawURLEncoding.EncodeToString(m.key.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(m.key.E)).Bytes()),
			}},
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		m.mu.Lock()
		aud, sub, email, nonce := m.audience, m.subject, m.email, m.nonce
		m.mu.Unlock()

		hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": m.kid})
		claims, _ := json.Marshal(map[string]any{
			"iss":            m.server.URL,
			"aud":            aud,
			"sub":            sub,
			"email":          email,
			"email_verified": true,
			"nonce":          nonce,
			"iat":            time.Now().UTC().Add(-time.Minute).Unix(),
			"exp":            time.Now().UTC().Add(5 * time.Minute).Unix(),
		})
		si := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(claims)
		sum := sha256.Sum256([]byte(si))
		sig, err := rsa.SignPKCS1v15(rand.Reader, m.key, crypto.SHA256, sum[:])
		if err != nil {
			http.Error(w, "sign error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "mock-tok",
			"token_type":   "Bearer",
			"id_token":     si + "." + base64.RawURLEncoding.EncodeToString(sig),
		})
	})
	m.server = httptest.NewServer(mux)
	t.Cleanup(m.server.Close)
	return m
}

func TestPhase11_OAuthOIDCEndToEnd(t *testing.T) {
	env := newPhase11Env(t, nil)
	env.completeStandardSetup("/ops-gate", false, "gnome-dark")

	ctx := context.Background()
	idp := newMockP11OIDC(t)
	env.srv.OAuthService().SetAllowLoopbackForTest(true)

	// Enable accounts module so users.email_enc/email_hash columns exist, then set a matching email
	// to prove email-match does NOT auto-link without a prior explicit user_identities link!
	if _, err := env.srv.Registry().Enable(ctx, "accounts"); err != nil {
		t.Fatalf("enable accounts module: %v", err)
	}
	if err := env.srv.RBACService().EnsureBootstrapAdminRoles(ctx); err != nil {
		t.Fatalf("EnsureBootstrapAdminRoles: %v", err)
	}
	if err := env.srv.RBACService().SyncModulePermissions(ctx, env.srv.Registry().AllPermissions()); err != nil {
		t.Fatalf("SyncModulePermissions: %v", err)
	}
	userRepo := sqlite.NewUserRepo(env.db)
	adminUser, err := userRepo.GetByUsername(ctx, p11AdminUser)
	if err != nil {
		t.Fatalf("GetByUsername: %v", err)
	}
	vault, err := security.NewVault(p11Secret)
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	emailEnc, err := vault.Encrypt("admin@example.com")
	if err != nil {
		t.Fatalf("encrypt email: %v", err)
	}
	emailHashSum := sha256.Sum256([]byte("admin@example.com"))
	if _, err := env.db.SQL().ExecContext(ctx, `UPDATE users SET email_enc = ?, email_hash = ? WHERE id = ?`, emailEnc, hex.EncodeToString(emailHashSum[:]), adminUser.ID); err != nil {
		t.Fatalf("set admin email_enc/email_hash: %v", err)
	}

	const clientID = "p11-oidc-client"
	idp.mu.Lock()
	idp.audience = clientID
	idp.mu.Unlock()

	if err := env.srv.OAuthService().SaveProviderConfig(ctx, p11AdminUser, oauth.ProviderInput{
		ID:           oauth.ProviderOIDC,
		DisplayName:  "Mock OIDC",
		Enabled:      true,
		ClientID:     clientID,
		ClientSecret: "p11-oidc-secret",
		IssuerURL:    idp.server.URL,
	}); err != nil {
		t.Fatalf("SaveProviderConfig: %v", err)
	}

	// 1. GET /auth/oidc/login sets HttpOnly state cookie & redirects with PKCE S256 & nonce.
	startRes, _ := env.get("/auth/oidc/login", nil)
	if startRes.StatusCode != http.StatusFound {
		t.Fatalf("GET /auth/oidc/login: expected 302, got %d", startRes.StatusCode)
	}
	stateCookie := findCookieByName(startRes.Cookies(), handler.OAuthStateCookieName)
	if stateCookie == nil || !stateCookie.HttpOnly {
		t.Fatalf("missing HttpOnly OAuth state cookie")
	}
	authURL, err := url.Parse(startRes.Header.Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect authURL: %v", err)
	}
	state := authURL.Query().Get("state")
	nonce := authURL.Query().Get("nonce")
	if state == "" || state != stateCookie.Value || authURL.Query().Get("code_challenge_method") != "S256" || nonce == "" {
		t.Fatalf("invalid OIDC authURL params: %s", authURL.String())
	}

	// 2. Callback rejects missing/mismatched state cookie.
	badCB1, _ := env.get("/auth/oidc/callback?code=abc&state="+url.QueryEscape(state), nil)
	if badCB1.StatusCode != http.StatusSeeOther || !strings.Contains(badCB1.Header.Get("Location"), "err=oauth_failed") {
		t.Fatalf("missing state cookie callback: expected err=oauth_failed, got %d (%s)", badCB1.StatusCode, badCB1.Header.Get("Location"))
	}
	badCB2, _ := env.get("/auth/oidc/callback?code=abc&state=wrong-state", []*http.Cookie{stateCookie})
	if badCB2.StatusCode != http.StatusSeeOther || !strings.Contains(badCB2.Header.Get("Location"), "err=oauth_failed") {
		t.Fatalf("mismatched state cookie callback: expected err=oauth_failed, got %d (%s)", badCB2.StatusCode, badCB2.Header.Get("Location"))
	}

	// 3. Valid callback with matching email (but NO prior link) MUST NOT auto-link or create session!
	idp.mu.Lock()
	idp.nonce = nonce
	idp.mu.Unlock()
	unlinkedCB, _ := env.get("/auth/oidc/callback?code=abc&state="+url.QueryEscape(state), []*http.Cookie{stateCookie})
	if unlinkedCB.StatusCode != http.StatusSeeOther || !strings.Contains(unlinkedCB.Header.Get("Location"), "err=oauth_unlinked") {
		t.Fatalf("unlinked email-match callback: expected err=oauth_unlinked, got %d (%s)", unlinkedCB.StatusCode, unlinkedCB.Header.Get("Location"))
	}
	if findCookieByName(unlinkedCB.Cookies(), "simplecms_session") != nil {
		t.Fatalf("MUST NOT issue session on unlinked email match")
	}

	// 4. POST-only authenticated linking succeeds (user_identities row created).
	_, sessCookies := env.loginPassword("/ops-gate", p11AdminUser, p11AdminPass)

	// Verify real ActiveSessionsCount rendering (seed a second active session + one expired session).
	sessRepo := sqlite.NewSessionRepo(env.db)
	nowUTC := time.Now().UTC()
	if err := sessRepo.Create(ctx, &domain.Session{
		ID:        "p11-extra-active-sess",
		UserID:    adminUser.ID,
		CSRFToken: "extra-csrf",
		ExpiresAt: nowUTC.Add(time.Hour),
		CreatedAt: nowUTC,
	}); err != nil {
		t.Fatalf("create extra active session: %v", err)
	}
	if err := sessRepo.Create(ctx, &domain.Session{
		ID:        "p11-expired-sess",
		UserID:    adminUser.ID,
		CSRFToken: "exp-csrf",
		ExpiresAt: nowUTC.Add(-time.Hour),
		CreatedAt: nowUTC.Add(-2 * time.Hour),
	}); err != nil {
		t.Fatalf("create expired session: %v", err)
	}
	secPageRes, secPageHTML := env.get("/ops-gate/security", sessCookies)
	if secPageRes.StatusCode != http.StatusOK {
		t.Fatalf("GET /ops-gate/security: expected 200, got %d", secPageRes.StatusCode)
	}
	if !strings.Contains(secPageHTML, `<span class="kv-val">2</span>`) {
		t.Fatalf("expected ActiveSessionsCount=2 rendered on /ops-gate/security")
	}
	secCSRF := extractCSRF(t, secPageHTML)

	// Reject GET /auth/oidc/login?purpose=link and GET /ops-gate/security/oauth/link/oidc.
	getPurposeLink, _ := env.get("/auth/oidc/login?purpose=link", sessCookies)
	if getPurposeLink.StatusCode != http.StatusMethodNotAllowed && getPurposeLink.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /auth/oidc/login?purpose=link: expected 405/404, got %d", getPurposeLink.StatusCode)
	}
	getAdminLink, _ := env.get("/ops-gate/security/oauth/link/oidc", sessCookies)
	if getAdminLink.StatusCode != http.StatusMethodNotAllowed && getAdminLink.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /ops-gate/security/oauth/link/oidc: expected 405/404, got %d", getAdminLink.StatusCode)
	}

	// Reject POST link without CSRF or with wrong confirm_password.
	noCSRFLink, _ := env.postForm("/ops-gate/security/oauth/link/oidc", url.Values{
		"confirm_password": {p11AdminPass},
	}, sessCookies)
	if noCSRFLink.StatusCode != http.StatusForbidden {
		t.Fatalf("POST link without CSRF: expected 403, got %d", noCSRFLink.StatusCode)
	}
	badPWLink, _ := env.postForm("/ops-gate/security/oauth/link/oidc", url.Values{
		"_csrf":            {secCSRF},
		"confirm_password": {"WrongPassword!99"},
	}, sessCookies)
	if badPWLink.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("POST link with wrong confirm_password: expected 422, got %d", badPWLink.StatusCode)
	}

	linkStart, linkStartBody := env.postForm("/ops-gate/security/oauth/link/oidc", url.Values{
		"_csrf":            {secCSRF},
		"confirm_password": {p11AdminPass},
	}, sessCookies)
	if linkStart.StatusCode != http.StatusOK {
		t.Fatalf("POST link start: expected 200 CSP-safe trampoline, got %d", linkStart.StatusCode)
	}
	if !strings.Contains(linkStart.Header.Get("Cache-Control"), "no-store") {
		t.Fatalf("POST link start missing Cache-Control: no-store")
	}
	if !strings.Contains(linkStartBody, `http-equiv="refresh"`) {
		t.Fatalf("POST link start missing meta-refresh trampoline: %s", linkStartBody)
	}
	linkStateCookie := findCookieByName(linkStart.Cookies(), handler.OAuthStateCookieName)
	if linkStateCookie == nil || !linkStateCookie.HttpOnly {
		t.Fatalf("missing HttpOnly OAuth state cookie on POST link start")
	}
	hrefRe := regexp.MustCompile(`<a href="([^"]+)"`)
	hrefMatch := hrefRe.FindStringSubmatch(linkStartBody)
	if len(hrefMatch) != 2 {
		t.Fatalf("missing provider continue link in trampoline body: %s", linkStartBody)
	}
	rawLinkURL := html.UnescapeString(hrefMatch[1])
	linkAuthURL, _ := url.Parse(rawLinkURL)
	idp.mu.Lock()
	idp.nonce = linkAuthURL.Query().Get("nonce")
	idp.mu.Unlock()
	linkCB, _ := env.get("/auth/oidc/callback?code=linkcode&state="+url.QueryEscape(linkAuthURL.Query().Get("state")),
		append(append([]*http.Cookie{}, sessCookies...), linkStateCookie))
	if linkCB.StatusCode != http.StatusSeeOther || !strings.Contains(linkCB.Header.Get("Location"), "ok=oauth_linked") {
		t.Fatalf("link callback failed: status=%d loc=%s (trampoline=%s)", linkCB.StatusCode, linkCB.Header.Get("Location"), linkStartBody)
	}
	_, linkedPageHTML := env.get("/ops-gate/security?ok=oauth_linked", sessCookies)
	if !strings.Contains(linkedPageHTML, "External account linked successfully.") || strings.Contains(linkedPageHTML, "admin.security.msg_oauth_linked") {
		t.Fatalf("expected localized oauth_linked banner instead of raw key")
	}

	// Cancelled/failed callback while authenticated redirects back to security center with err=oauth_failed.
	cancelCB, _ := env.get("/auth/oidc/callback?error=access_denied&state=invalid", sessCookies)
	if cancelCB.StatusCode != http.StatusSeeOther || !strings.Contains(cancelCB.Header.Get("Location"), "/ops-gate/security?err=oauth_failed") {
		t.Fatalf("cancelled callback while authenticated: expected /ops-gate/security?err=oauth_failed, got %d loc=%s", cancelCB.StatusCode, cancelCB.Header.Get("Location"))
	}

	secRepo := sqlite.NewSecurityAuthRepo(env.db)
	idents, err := secRepo.ListUserIdentities(ctx, adminUser.ID)
	if err != nil || len(idents) != 1 {
		t.Fatalf("expected 1 linked identity, got %d err=%v", len(idents), err)
	}

	// 5. Enable local 2FA for admin; linked OAuth login MUST enforce local 2FA challenge!
	// Pin TOTP clock so enrollment and subsequent unlink step never collide across 30s boundaries.
	clockMu := sync.Mutex{}
	fakeNow := time.Date(2026, 6, 15, 14, 0, 10, 0, time.UTC)
	env.srv.TOTPService().SetNowFuncForTest(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return fakeNow
	})

	enroll, err := env.srv.TOTPService().BeginEnrollment(ctx, adminUser)
	if err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	totpCode, _ := totp.GenerateCode(enroll.ManualKey, fakeNow)
	if _, err := env.srv.TOTPService().ConfirmEnrollment(ctx, adminUser, totpCode); err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}

	login2Start, _ := env.get("/auth/oidc/login", nil)
	login2State := findCookieByName(login2Start.Cookies(), handler.OAuthStateCookieName)
	login2URL, _ := url.Parse(login2Start.Header.Get("Location"))
	idp.mu.Lock()
	idp.nonce = login2URL.Query().Get("nonce")
	idp.mu.Unlock()
	login2CB, _ := env.get("/auth/oidc/callback?code=logincode&state="+url.QueryEscape(login2URL.Query().Get("state")), []*http.Cookie{login2State})
	if login2CB.StatusCode != http.StatusSeeOther || login2CB.Header.Get("Location") != "/ops-gate/login/2fa" {
		t.Fatalf("linked OAuth with 2FA enabled MUST redirect to /ops-gate/login/2fa, got %d (%s)", login2CB.StatusCode, login2CB.Header.Get("Location"))
	}
	if findCookieByName(login2CB.Cookies(), "simplecms_session") != nil {
		t.Fatalf("linked OAuth MUST NOT issue session before local 2FA verification")
	}
	if findCookieByName(login2CB.Cookies(), handler.TwoFactorChallengeCookieName) == nil {
		t.Fatalf("missing simplecms_2fa_challenge cookie after linked OAuth login")
	}

	// 6. Unlinking last login method is rejected when user has no password.
	passwordless := &domain.User{ID: adminUser.ID, Username: adminUser.Username}
	if err := env.srv.OAuthService().UnlinkIdentity(ctx, passwordless, idents[0].ID, false); err == nil {
		t.Fatalf("expected error unlinking last login method without password")
	}

	// 7. Unlink hardening via HTTP: requires confirm_password AND valid totp_code when 2FA is enabled.
	idStr := url.Values{"identity_id": {stringFromInt64(idents[0].ID)}, "_csrf": {secCSRF}}
	unlinkNoPW, _ := env.postForm("/ops-gate/security/oauth/unlink", idStr, sessCookies)
	if unlinkNoPW.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unlink without confirm_password: expected 422, got %d", unlinkNoPW.StatusCode)
	}
	unlinkBadTOTP, _ := env.postForm("/ops-gate/security/oauth/unlink", url.Values{
		"_csrf":            {secCSRF},
		"identity_id":      {stringFromInt64(idents[0].ID)},
		"confirm_password": {p11AdminPass},
		"totp_code":        {"000000"},
	}, sessCookies)
	if unlinkBadTOTP.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unlink with invalid totp_code: expected 422, got %d", unlinkBadTOTP.StatusCode)
	}
	clockMu.Lock()
	fakeNow = fakeNow.Add(30 * time.Second)
	nextTOTP, _ := totp.GenerateCode(enroll.ManualKey, fakeNow)
	clockMu.Unlock()
	unlinkOK, _ := env.postForm("/ops-gate/security/oauth/unlink", url.Values{
		"_csrf":            {secCSRF},
		"identity_id":      {stringFromInt64(idents[0].ID)},
		"confirm_password": {p11AdminPass},
		"totp_code":        {nextTOTP},
	}, sessCookies)
	if unlinkOK.StatusCode != http.StatusSeeOther || !strings.Contains(unlinkOK.Header.Get("Location"), "ok=oauth_unlinked") {
		t.Fatalf("valid unlink failed: status=%d loc=%s", unlinkOK.StatusCode, unlinkOK.Header.Get("Location"))
	}
	remaining, err := secRepo.ListUserIdentities(ctx, adminUser.ID)
	if err != nil || len(remaining) != 0 {
		t.Fatalf("expected 0 linked identities after unlink, got %d err=%v", len(remaining), err)
	}
}

func stringFromInt64(v int64) string {
	return big.NewInt(v).String()
}
