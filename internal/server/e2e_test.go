package server_test

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/server"
)

func extractCSRF(t *testing.T, htmlBody string) string {
	t.Helper()
	re := regexp.MustCompile(`name="_csrf" value="([a-f0-9]+)"`)
	m := re.FindStringSubmatch(htmlBody)
	if len(m) != 2 {
		t.Fatalf("failed to find _csrf hidden field in HTML")
	}
	return m[1]
}

func TestFullE2ELifecycle(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "e2e.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	srv := server.New(config.Config{
		Addr:     ":0",
		DBPath:   dbPath,
		MediaDir: filepath.Join(tmpDir, "media"),
		BaseURL:  "https://e2e.example.org",
	}, db, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	noRedirectClient := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1. First boot -> redirect to /setup
	res, err := noRedirectClient.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/setup" {
		t.Fatalf("expected 302 -> /setup, got %d (%s)", res.StatusCode, res.Header.Get("Location"))
	}

	// 2. Complete /setup
	setupGet, err := noRedirectClient.Get(ts.URL + "/setup")
	if err != nil {
		t.Fatalf("GET /setup: %v", err)
	}
	setupBytes, _ := io.ReadAll(setupGet.Body)
	_ = setupGet.Body.Close()
	setupCSRF := extractCSRF(t, string(setupBytes))

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	_ = mw.WriteField("_csrf", setupCSRF)
	_ = mw.WriteField("site_name", "E2E_Node")
	_ = mw.WriteField("site_lang", "EN")
	_ = mw.WriteField("default_theme", "gnome-dark")
	_ = mw.WriteField("owner_name", "Operator")
	_ = mw.WriteField("admin_user", "sysop")
	_ = mw.WriteField("admin_pass", "E2EPass1234")
	_ = mw.WriteField("feature_datalogs", "true")
	_ = mw.WriteField("feature_constructs", "true")
	_ = mw.WriteField("feature_cli", "true")
	_ = mw.WriteField("feature_telemetry", "true")
	_ = mw.WriteField("feature_analytics", "true")
	_ = mw.Close()

	reqSetup, _ := http.NewRequest(http.MethodPost, ts.URL+"/setup", &mpBuf)
	reqSetup.Header.Set("Content-Type", mw.FormDataContentType())
	for _, c := range setupGet.Cookies() {
		reqSetup.AddCookie(c)
	}
	setupPost, err := noRedirectClient.Do(reqSetup)
	if err != nil {
		t.Fatalf("POST /setup: %v", err)
	}
	_ = setupPost.Body.Close()
	if setupPost.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 after setup, got %d", setupPost.StatusCode)
	}

	// 3. /setup must return 404 permanently
	setupAfter, err := noRedirectClient.Get(ts.URL + "/setup")
	if err != nil {
		t.Fatalf("GET /setup after install: %v", err)
	}
	_ = setupAfter.Body.Close()
	if setupAfter.StatusCode != http.StatusNotFound {
		t.Fatalf("expected /setup 404 after install, got %d", setupAfter.StatusCode)
	}

	// 4. Unauthenticated /_sysadmin redirects to /_sysadmin/login
	adminUnauth, err := noRedirectClient.Get(ts.URL + "/_sysadmin")
	if err != nil {
		t.Fatalf("GET /_sysadmin unauth: %v", err)
	}
	_ = adminUnauth.Body.Close()
	if adminUnauth.StatusCode != http.StatusFound || adminUnauth.Header.Get("Location") != "/_sysadmin/login" {
		t.Fatalf("expected 302 -> /_sysadmin/login, got %d", adminUnauth.StatusCode)
	}

	// 5. Login to /_sysadmin
	loginGet, err := noRedirectClient.Get(ts.URL + "/_sysadmin/login")
	if err != nil {
		t.Fatalf("GET /_sysadmin/login: %v", err)
	}
	loginBytes, _ := io.ReadAll(loginGet.Body)
	_ = loginGet.Body.Close()
	loginCSRF := extractCSRF(t, string(loginBytes))

	loginForm := url.Values{}
	loginForm.Set("_csrf", loginCSRF)
	loginForm.Set("username", "sysop")
	loginForm.Set("password", "E2EPass1234")
	reqLogin, _ := http.NewRequest(http.MethodPost, ts.URL+"/_sysadmin/login", strings.NewReader(loginForm.Encode()))
	reqLogin.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range loginGet.Cookies() {
		reqLogin.AddCookie(c)
	}
	loginPost, err := noRedirectClient.Do(reqLogin)
	if err != nil {
		t.Fatalf("POST /_sysadmin/login: %v", err)
	}
	_ = loginPost.Body.Close()
	if loginPost.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on valid login, got %d", loginPost.StatusCode)
	}
	sessionCookies := loginPost.Cookies()
	if len(sessionCookies) == 0 {
		t.Fatal("expected session cookie after login")
	}

	// Fetch /_sysadmin/posts to read session CSRF token
	reqPostsGet, _ := http.NewRequest(http.MethodGet, ts.URL+"/_sysadmin/posts", nil)
	for _, c := range sessionCookies {
		reqPostsGet.AddCookie(c)
	}
	postsGet, err := noRedirectClient.Do(reqPostsGet)
	if err != nil {
		t.Fatalf("GET /_sysadmin/posts: %v", err)
	}
	postsHTML, _ := io.ReadAll(postsGet.Body)
	_ = postsGet.Body.Close()
	sessCSRF := extractCSRF(t, string(postsHTML))

	// 6. Bad CSRF on post save -> 403 Forbidden
	badForm := url.Values{}
	badForm.Set("_csrf", "invalid-csrf")
	badForm.Set("title", "Blocked")
	reqBadCSRF, _ := http.NewRequest(http.MethodPost, ts.URL+"/_sysadmin/posts/save", strings.NewReader(badForm.Encode()))
	reqBadCSRF.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range sessionCookies {
		reqBadCSRF.AddCookie(c)
	}
	badRes, err := noRedirectClient.Do(reqBadCSRF)
	if err != nil {
		t.Fatalf("POST bad CSRF: %v", err)
	}
	_ = badRes.Body.Close()
	if badRes.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on bad session CSRF, got %d", badRes.StatusCode)
	}

	// 7. Create published post with valid session CSRF
	postForm := url.Values{}
	postForm.Set("_csrf", sessCSRF)
	postForm.Set("title", "E2E Zero Bloat")
	postForm.Set("summary", "Full stack verification")
	postForm.Set("status", "published")
	postForm.Set("tags", "go, e2e")
	postForm.Set("body_md", "## Hello E2E\n\nVerified content.")
	reqSave, _ := http.NewRequest(http.MethodPost, ts.URL+"/_sysadmin/posts/save", strings.NewReader(postForm.Encode()))
	reqSave.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range sessionCookies {
		reqSave.AddCookie(c)
	}
	saveRes, err := noRedirectClient.Do(reqSave)
	if err != nil {
		t.Fatalf("POST save post: %v", err)
	}
	_ = saveRes.Body.Close()
	if saveRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on post save, got %d", saveRes.StatusCode)
	}

	// 8. Public visitor fetches /datalogs/e2e-zero-bloat (with browser UA to trigger analytics)
	reqPub, _ := http.NewRequest(http.MethodGet, ts.URL+"/datalogs/e2e-zero-bloat", nil)
	reqPub.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:126.0) Gecko/20100101 Firefox/126.0")
	pubRes, err := noRedirectClient.Do(reqPub)
	if err != nil {
		t.Fatalf("GET public post: %v", err)
	}
	pubHTML, _ := io.ReadAll(pubRes.Body)
	_ = pubRes.Body.Close()
	if pubRes.StatusCode != http.StatusOK || !strings.Contains(string(pubHTML), "Verified content.") {
		t.Fatalf("expected rendered post 200 OK, got %d", pubRes.StatusCode)
	}

	// 9. Flush analytics and verify dashboard reflects view
	if err := srv.AnalyticsTracker().Flush(ctx); err != nil {
		t.Fatalf("flush analytics: %v", err)
	}
	reqDash, _ := http.NewRequest(http.MethodGet, ts.URL+"/_sysadmin", nil)
	for _, c := range sessionCookies {
		reqDash.AddCookie(c)
	}
	dashRes, err := noRedirectClient.Do(reqDash)
	if err != nil {
		t.Fatalf("GET /_sysadmin: %v", err)
	}
	dashHTML, _ := io.ReadAll(dashRes.Body)
	_ = dashRes.Body.Close()
	if dashRes.StatusCode != http.StatusOK || !strings.Contains(string(dashHTML), "/datalogs/e2e-zero-bloat") {
		t.Fatalf("expected dashboard to display analytics path, status=%d", dashRes.StatusCode)
	}

	// 10. Download and validate .zip backup
	reqZip, _ := http.NewRequest(http.MethodGet, ts.URL+"/_sysadmin/backup.zip", nil)
	for _, c := range sessionCookies {
		reqZip.AddCookie(c)
	}
	zipRes, err := noRedirectClient.Do(reqZip)
	if err != nil {
		t.Fatalf("GET backup.zip: %v", err)
	}
	zipBytes, _ := io.ReadAll(zipRes.Body)
	_ = zipRes.Body.Close()
	if zipRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on backup.zip, got %d", zipRes.StatusCode)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("parse backup zip: %v", err)
	}
	foundDB := false
	for _, f := range zr.File {
		if f.Name == "simplecms.db" && f.UncompressedSize64 > 0 {
			foundDB = true
		}
	}
	if !foundDB {
		t.Fatal("backup.zip missing non-empty simplecms.db")
	}
}
