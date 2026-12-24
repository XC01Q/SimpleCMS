package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/oauth"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
)

func newHandlerTestDB(t *testing.T) (*sqlite.DB, string) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "handler_test.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ddl, err := os.ReadFile(filepath.Join("..", "modules", "core", "migrations", "0006_phase11_security.sql"))
	if err != nil {
		t.Fatalf("read phase11 migration: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, string(ddl)); err != nil {
		t.Fatalf("apply phase11 migration: %v", err)
	}
	return db, dbPath
}

type denyAllAuthz struct{}

func (denyAllAuthz) Can(context.Context, *domain.User, string, *domain.Resource) bool {
	return false
}

func TestSEORobotsConcealBehavior(t *testing.T) {
	db, _ := newHandlerTestDB(t)
	ctx := context.Background()
	settings := sqlite.NewSettingsRepo(db)
	seoH := NewSEOHandler(config.Config{BaseURL: "https://example.com"}, settings, nil)
	seoH.SetAdminPath("/secret-gate")

	req := httptest.NewRequest(http.MethodGet, "/robots.txt", nil)
	body, ok := seoH.BuildRobotsBody(req)
	if !ok || !strings.Contains(body, "Disallow: /secret-gate") {
		t.Fatalf("expected Disallow: /secret-gate when not concealed, got:\n%s", body)
	}

	seoH.SetAdminConceal(true)
	bodyConcealed, ok := seoH.BuildRobotsBody(req)
	if !ok || strings.Contains(bodyConcealed, "secret-gate") {
		t.Fatalf("expected secret admin path omitted when concealed via flag, got:\n%s", bodyConcealed)
	}

	seoH.SetAdminConceal(false)
	if err := settings.Set(ctx, "admin_conceal", "true"); err != nil {
		t.Fatalf("set admin_conceal: %v", err)
	}
	bodyDBConcealed, _ := seoH.BuildRobotsBody(req)
	if strings.Contains(bodyDBConcealed, "secret-gate") {
		t.Fatalf("expected secret admin path omitted when concealed via setting, got:\n%s", bodyDBConcealed)
	}
}

func TestOAuthHandlerConcealIPAllowlistAndRedirectURI(t *testing.T) {
	db, _ := newHandlerTestDB(t)
	ctx := context.Background()
	settings := sqlite.NewSettingsRepo(db)
	users := sqlite.NewUserRepo(db)
	secRepo := sqlite.NewSecurityAuthRepo(db)
	vault, err := security.NewVault("test-vault-secret-0123456789abcdef")
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	oauthSvc := oauth.NewService(secRepo, vault, nil)
	if err := oauthSvc.SaveProviderConfig(ctx, "sysop", oauth.ProviderInput{
		ID:           oauth.ProviderGoogle,
		DisplayName:  "Google",
		Enabled:      true,
		ClientID:     "client-id",
		ClientSecret: "client-secret",
	}); err != nil {
		t.Fatalf("SaveProviderConfig: %v", err)
	}

	al, err := security.NewIPAllowlist(true, "203.0.113.10")
	if err != nil {
		t.Fatalf("NewIPAllowlist: %v", err)
	}

	h := NewOAuthHandler(oauthSvc, nil, users, settings, nil, "", false)
	h.SetAdminPath("/secret-gate")
	h.SetAccessControl(func() *security.IPAllowlist { return al }, func(r *http.Request) string {
		return strings.Split(r.RemoteAddr, ":")[0]
	})

	// SEC-P11-02: Blocked IP gets 403 when not concealed (for both enabled and unknown providers).
	for _, prov := range []string{"google", "unknown"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/auth/"+prov+"/login", nil)
		req.SetPathValue("provider", prov)
		req.RemoteAddr = "198.51.100.5:1234"
		h.HandleLogin(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("blocked IP (%s, conceal=false): expected 403, got %d", prov, rec.Code)
		}
	}

	// SEC-P11-01 + SEC-P11-02: Blocked IP gets uniform 404 when concealed.
	h.SetAdminConceal(true)
	for _, prov := range []string{"google", "unknown"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/auth/"+prov+"/login", nil)
		req.SetPathValue("provider", prov)
		req.RemoteAddr = "198.51.100.5:1234"
		h.HandleLogin(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("blocked IP (%s, conceal=true): expected 404, got %d", prov, rec.Code)
		}
	}

	// SEC-P11-01: Unauthenticated callback without state cookie returns 404 (no redirect to /secret-gate/login).
	cbRec := httptest.NewRecorder()
	cbReq := httptest.NewRequest(http.MethodGet, "/auth/google/callback?state=x&code=y", nil)
	cbReq.SetPathValue("provider", "google")
	cbReq.RemoteAddr = "203.0.113.10:1234"
	h.HandleCallback(cbRec, cbReq)
	if cbRec.Code != http.StatusNotFound || strings.Contains(cbRec.Header().Get("Location"), "secret-gate") {
		t.Fatalf("concealed callback expected 404 without admin leak, got %d Location=%q", cbRec.Code, cbRec.Header().Get("Location"))
	}

	// SEC-P11-01 + POST-only linking: GET ?purpose=link is rejected (404 when concealed, 405 when visible).
	linkRec := httptest.NewRecorder()
	linkReq := httptest.NewRequest(http.MethodGet, "/auth/google/login?purpose=link", nil)
	linkReq.SetPathValue("provider", "google")
	linkReq.RemoteAddr = "203.0.113.10:1234"
	h.HandleLogin(linkRec, linkReq)
	if linkRec.Code != http.StatusNotFound {
		t.Fatalf("GET /auth/google/login?purpose=link (concealed): expected 404, got %d", linkRec.Code)
	}
	h.SetAdminConceal(false)
	linkRec2 := httptest.NewRecorder()
	linkReq2 := httptest.NewRequest(http.MethodGet, "/auth/google/login?purpose=link", nil)
	linkReq2.SetPathValue("provider", "google")
	linkReq2.RemoteAddr = "203.0.113.10:1234"
	h.HandleLogin(linkRec2, linkReq2)
	if linkRec2.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /auth/google/login?purpose=link (visible): expected 405, got %d", linkRec2.Code)
	}
	h.SetAdminConceal(true)

	// SEC-P11-04: Fail closed in redirectURI when neither site_domain nor baseURL is configured.
	reqNoHostTrust := httptest.NewRequest(http.MethodGet, "/auth/google/login", nil)
	reqNoHostTrust.Host = "evil.example.com"
	if _, err := h.redirectURI(reqNoHostTrust, "google"); err == nil {
		t.Fatal("expected redirectURI to fail closed when baseURL and site_domain are empty")
	}
	if err := settings.Set(ctx, "site_domain", "http://evil.example.com"); err != nil {
		t.Fatalf("set site_domain: %v", err)
	}
	if _, err := h.redirectURI(reqNoHostTrust, "google"); err == nil {
		t.Fatal("expected redirectURI to reject non-HTTPS non-loopback site_domain")
	}
	if err := settings.Set(ctx, "site_domain", "https://cms.example.com"); err != nil {
		t.Fatalf("set site_domain: %v", err)
	}
	gotURI, err := h.redirectURI(reqNoHostTrust, "google")
	if err != nil || gotURI != "https://cms.example.com/auth/google/callback" {
		t.Fatalf("unexpected redirectURI: %q err=%v", gotURI, err)
	}
}

func makeTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 10, G: 200, B: 100, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestSetupHandlerSecurityGuards(t *testing.T) {
	db, dbPath := newHandlerTestDB(t)
	ctx := context.Background()
	settings := sqlite.NewSettingsRepo(db)
	users := sqlite.NewUserRepo(db)
	mediaRepo := sqlite.NewMediaRepo(db)
	mediaDir := filepath.Join(t.TempDir(), "media")
	mediaSvc, err := cms.NewMediaService(mediaRepo, mediaDir)
	if err != nil {
		t.Fatalf("NewMediaService: %v", err)
	}
	setupSvc := cms.NewSetupService(ctx, settings, users)
	csrfMgr := auth.NewCSRFManager(settings, false)
	renderer, err := NewTemplateRenderer()
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}
	h := NewSetupHandler(renderer, setupSvc, mediaSvc, csrfMgr, nil)
	h.SetDefaultDBPath(dbPath)

	tok, err := csrfMgr.GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	cookieRec := httptest.NewRecorder()
	if err := csrfMgr.SetFormCookie(ctx, cookieRec, tok); err != nil {
		t.Fatalf("SetFormCookie: %v", err)
	}
	csrfCookies := cookieRec.Result().Cookies()

	// SEC-P11-05: Reject file: URI, traversal, and path outside defaultDBPath dir.
	outsideDir := t.TempDir()
	for _, badPath := range []string{
		"file:" + dbPath + "?mode=rwc",
		filepath.Join(filepath.Dir(dbPath), "..", "escape.db"),
		filepath.Join(outsideDir, "arbitrary.db"),
	} {
		payload, _ := json.Marshal(map[string]any{"db_engine": "sqlite", "db_path": badPath})
		req := httptest.NewRequest(http.MethodPost, "/setup/test-db", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", tok)
		for _, c := range csrfCookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h.HandleTestDB(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if out["ok"] != false {
			t.Fatalf("expected sqlite probe rejected for %q, got %s", badPath, rec.Body.String())
		}
	}

	// SEC-P11-05: Sibling probe succeeds and cleans up newly created file.
	sibling := filepath.Join(filepath.Dir(dbPath), "probe_tmp.db")
	payload, _ := json.Marshal(map[string]any{"db_engine": "sqlite", "db_path": sibling})
	req := httptest.NewRequest(http.MethodPost, "/setup/test-db", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", tok)
	for _, c := range csrfCookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.HandleTestDB(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["ok"] != true {
		t.Fatalf("expected sibling sqlite probe ok=true, got %s", rec.Body.String())
	}
	if _, statErr := os.Stat(sibling); !os.IsNotExist(statErr) {
		t.Fatalf("expected temporary probe DB %q to be cleaned up", sibling)
	}

	// SEC-P11-05: Non-SQLite errors are sanitized without leaking passwords/driver details.
	pgPayload, _ := json.Marshal(map[string]any{
		"db_engine":   "postgres",
		"db_host":     "http://bad-host/evil",
		"db_name":     "cms",
		"db_user":     "u",
		"db_password": "SuperSecretDBPassword!",
	})
	pgReq := httptest.NewRequest(http.MethodPost, "/setup/test-db", bytes.NewReader(pgPayload))
	pgReq.Header.Set("Content-Type", "application/json")
	pgReq.Header.Set("X-CSRF-Token", tok)
	for _, c := range csrfCookies {
		pgReq.AddCookie(c)
	}
	pgRec := httptest.NewRecorder()
	h.HandleTestDB(pgRec, pgReq)
	if strings.Contains(pgRec.Body.String(), "SuperSecretDBPassword!") || strings.Contains(pgRec.Body.String(), "bad-host") {
		t.Fatalf("expected sanitized error message, got %s", pgRec.Body.String())
	}

	// SEC-P11-11: Invalid setup input must NOT write avatar file to mediaDir.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("_csrf", tok)
	_ = mw.WriteField("site_name", "Test")
	_ = mw.WriteField("admin_user", "ab") // too short
	_ = mw.WriteField("admin_pass", "short")
	fw, _ := mw.CreateFormFile("avatar_file", "avatar.png")
	_, _ = fw.Write(makeTestPNG(t))
	_ = mw.Close()

	postReq := httptest.NewRequest(http.MethodPost, "/setup", &body)
	postReq.Header.Set("Content-Type", mw.FormDataContentType())
	for _, c := range csrfCookies {
		postReq.AddCookie(c)
	}
	postRec := httptest.NewRecorder()
	h.HandlePost(postRec, postReq)
	if postRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on invalid setup, got %d", postRec.Code)
	}
	entries, _ := os.ReadDir(mediaDir)
	if len(entries) != 0 {
		t.Fatalf("expected 0 uploaded media files on invalid setup, got %d", len(entries))
	}

	// Complete setup, then verify HandlePost returns 404 immediately.
	if err := setupSvc.CompleteSetup(ctx, cms.SetupInput{
		SiteName:  "Locked Node",
		AdminUser: "sysop",
		AdminPass: "VeryStrongPass!123",
	}); err != nil {
		t.Fatalf("CompleteSetup: %v", err)
	}
	afterReq := httptest.NewRequest(http.MethodPost, "/setup", strings.NewReader("foo=bar"))
	afterReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	afterRec := httptest.NewRecorder()
	h.HandlePost(afterRec, afterReq)
	if afterRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 post-install on HandlePost, got %d", afterRec.Code)
	}
}

func TestAdminLogin2FARechecksAdminAccess(t *testing.T) {
	db, _ := newHandlerTestDB(t)
	ctx := context.Background()
	settings := sqlite.NewSettingsRepo(db)
	users := sqlite.NewUserRepo(db)
	sessions := sqlite.NewSessionRepo(db)
	secRepo := sqlite.NewSecurityAuthRepo(db)
	vault, _ := security.NewVault("test-vault-secret-0123456789abcdef")
	totpSvc := auth.NewTOTPService(secRepo, settings, vault, nil, "Test")
	authMgr := auth.NewManager(sessions, users, settings, false)
	csrfMgr := auth.NewCSRFManager(settings, false)
	renderer, err := NewTemplateRenderer()
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	pwHash, _ := auth.HashPassword("StrongPass!123")
	u := &domain.User{Username: "revoked_admin", PasswordHash: pwHash, Role: "admin", Status: domain.UserStatusActive}
	if err := users.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	ch, err := totpSvc.CreateChallenge(ctx, u.ID, "admin_login", "")
	if err != nil {
		t.Fatalf("CreateChallenge: %v", err)
	}
	// Replace with an enrolled TOTP secret and valid recovery code via confirm flow is unnecessary
	// if we directly enroll and verify with a recovery code from ConfirmEnrollment.
	admH := NewAdminHandler(renderer, settings, users, authMgr, csrfMgr, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	admH.SetTOTPService(totpSvc, false)
	admH.SetAuthorizer(denyAllAuthz{})

	enroll, err := totpSvc.BeginEnrollment(ctx, u)
	if err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	codes, err := totpSvc.ConfirmEnrollment(ctx, u, mustGenerateTOTP(t, enroll.ManualKey))
	if err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}

	tok, _ := csrfMgr.GenerateToken()
	recSetup := httptest.NewRecorder()
	_ = csrfMgr.SetFormCookie(ctx, recSetup, tok)
	_ = admH.setChallengeCookie(ctx, recSetup, ch.ID)

	form := url.Values{"_csrf": {tok}, "code": {codes[0]}}
	req := httptest.NewRequest(http.MethodPost, "/_sysadmin/login/2fa", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range recSetup.Result().Cookies() {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	admH.HandleLogin2FAPost(rec, req)
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "/login?err=2fa_expired") {
		t.Fatalf("expected revoked admin redirected to login, got %d Location=%q", rec.Code, rec.Header().Get("Location"))
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookieName && c.Value != "" {
			t.Fatal("revoked admin must not receive a session cookie after 2FA")
		}
	}
}

func mustGenerateTOTP(t *testing.T, secret string) string {
	t.Helper()
	code, err := totp.GenerateCode(secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("generate totp: %v", err)
	}
	return code
}

func TestSecurityAdminConfirmPasswordAndQRDataURI(t *testing.T) {
	db, _ := newHandlerTestDB(t)
	ctx := context.Background()
	settings := sqlite.NewSettingsRepo(db)
	users := sqlite.NewUserRepo(db)
	sessions := sqlite.NewSessionRepo(db)
	secRepo := sqlite.NewSecurityAuthRepo(db)
	vault, _ := security.NewVault("test-vault-secret-0123456789abcdef")
	totpSvc := auth.NewTOTPService(secRepo, settings, vault, nil, "Test")
	oauthSvc := oauth.NewService(secRepo, vault, nil)
	renderer, err := NewTemplateRenderer()
	if err != nil {
		t.Fatalf("NewTemplateRenderer: %v", err)
	}

	pwHash, _ := auth.HashPassword("StrongPass!123")
	u := &domain.User{Username: "secadmin", PasswordHash: pwHash, Role: "admin", Status: domain.UserStatusActive}
	if err := users.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	sess := &domain.Session{ID: "sess-1", UserID: u.ID, CSRFToken: "csrf-1"}

	h := NewSecurityAdminHandler(renderer, settings, secRepo, sessions, nil, vault, totpSvc, oauthSvc, SecurityAdminConfig{})

	withSession := func(req *http.Request) *http.Request {
		c := context.WithValue(req.Context(), ctxSessionKey, sess)
		c = context.WithValue(c, ctxUserKey, u)
		return req.WithContext(c)
	}

	// SEC-P11-13: IPAllowlistSave requires confirm_password.
	ipForm := url.Values{
		"ip_allowlist_enabled": {"true"},
		"ip_allowlist_entries": {"203.0.113.10"},
	}
	ipReq := withSession(httptest.NewRequest(http.MethodPost, "/_sysadmin/security/ip-allowlist", strings.NewReader(ipForm.Encode())))
	ipReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	ipRec := httptest.NewRecorder()
	h.HandleIPAllowlistSave(ipRec, ipReq)
	if ipRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("HandleIPAllowlistSave without confirm_password: expected 422, got %d", ipRec.Code)
	}

	// SEC-P11-13: OAuthSave requires confirm_password.
	oaForm := url.Values{
		"provider_id": {"google"},
		"client_id":   {"cid"},
		"enabled":     {"true"},
	}
	oaReq := withSession(httptest.NewRequest(http.MethodPost, "/_sysadmin/security/oauth/save", strings.NewReader(oaForm.Encode())))
	oaReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	oaRec := httptest.NewRecorder()
	h.HandleOAuthSave(oaRec, oaReq)
	if oaRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("HandleOAuthSave without confirm_password: expected 422, got %d", oaRec.Code)
	}

	// BUG-P11-02: Handle2FABegin renders valid data:image/png;base64, URI without #ZgotmplZ.
	qrReq := withSession(httptest.NewRequest(http.MethodPost, "/_sysadmin/security/2fa/begin", nil))
	qrRec := httptest.NewRecorder()
	h.Handle2FABegin(qrRec, qrReq)
	if qrRec.Code != http.StatusOK {
		t.Fatalf("Handle2FABegin: expected 200, got %d", qrRec.Code)
	}
	body := qrRec.Body.String()
	if strings.Contains(body, "#ZgotmplZ") || !strings.Contains(body, `src="data:image/png;base64,`) {
		t.Fatalf("expected valid PNG data URI in QR img tag without #ZgotmplZ")
	}

	// Real ActiveSessionsCount rendering: 2 active + 1 expired => renders 2.
	now := time.Now().UTC()
	for _, s := range []*domain.Session{
		{ID: "sec-act-1", UserID: u.ID, CSRFToken: "c1", ExpiresAt: now.Add(time.Hour)},
		{ID: "sec-act-2", UserID: u.ID, CSRFToken: "c2", ExpiresAt: now.Add(time.Hour)},
		{ID: "sec-exp-1", UserID: u.ID, CSRFToken: "c3", ExpiresAt: now.Add(-time.Hour)},
	} {
		if err := sessions.Create(ctx, s); err != nil {
			t.Fatalf("create session %s: %v", s.ID, err)
		}
	}
	pageReq := withSession(httptest.NewRequest(http.MethodGet, "/_sysadmin/security", nil))
	pageRec := httptest.NewRecorder()
	h.HandlePage(pageRec, pageReq)
	if pageRec.Code != http.StatusOK || !strings.Contains(pageRec.Body.String(), `<span class="kv-val">2</span>`) {
		t.Fatalf("expected ActiveSessionsCount=2 on HandlePage, status=%d", pageRec.Code)
	}

	// POST-only HandleOAuthLinkStart rejects GET and wrong confirm_password.
	getLinkReq := withSession(httptest.NewRequest(http.MethodGet, "/_sysadmin/security/oauth/link/google", nil))
	getLinkReq.SetPathValue("provider", "google")
	getLinkRec := httptest.NewRecorder()
	h.HandleOAuthLinkStart(getLinkRec, getLinkReq)
	if getLinkRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("HandleOAuthLinkStart GET: expected 405, got %d", getLinkRec.Code)
	}
	badPWLinkReq := withSession(httptest.NewRequest(http.MethodPost, "/_sysadmin/security/oauth/link/google", strings.NewReader("confirm_password=wrong")))
	badPWLinkReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	badPWLinkReq.SetPathValue("provider", "google")
	badPWLinkRec := httptest.NewRecorder()
	h.HandleOAuthLinkStart(badPWLinkRec, badPWLinkReq)
	if badPWLinkRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("HandleOAuthLinkStart wrong password: expected 422, got %d", badPWLinkRec.Code)
	}

	// HandleOAuthUnlink hardening: password + TOTP when 2FA enabled + passwordless last-method guard.
	ident := &domain.UserIdentity{
		UserID:        u.ID,
		Provider:      "google",
		Subject:       "sub-hardening-1",
		Email:         "secadmin@example.com",
		EmailVerified: true,
	}
	if err := secRepo.CreateUserIdentity(ctx, ident); err != nil {
		t.Fatalf("CreateUserIdentity: %v", err)
	}
	fakeNow := time.Date(2026, 6, 15, 16, 0, 10, 0, time.UTC)
	totpSvc.SetNowFuncForTest(func() time.Time { return fakeNow })
	enroll, err := totpSvc.BeginEnrollment(ctx, u)
	if err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	enrollCode, err := totp.GenerateCode(enroll.ManualKey, fakeNow)
	if err != nil {
		t.Fatalf("GenerateCode enroll: %v", err)
	}
	if _, err := totpSvc.ConfirmEnrollment(ctx, u, enrollCode); err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}

	postUnlink := func(usr *domain.User, form url.Values) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/_sysadmin/security/oauth/unlink", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		c := context.WithValue(req.Context(), ctxSessionKey, sess)
		c = context.WithValue(c, ctxUserKey, usr)
		rec := httptest.NewRecorder()
		h.HandleOAuthUnlink(rec, req.WithContext(c))
		return rec
	}
	idStr := strconv.FormatInt(ident.ID, 10)
	if rec := postUnlink(u, url.Values{"identity_id": {idStr}}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unlink without password: expected 422, got %d", rec.Code)
	}
	if rec := postUnlink(u, url.Values{"identity_id": {idStr}, "confirm_password": {"StrongPass!123"}, "totp_code": {"000000"}}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unlink with wrong totp: expected 422, got %d", rec.Code)
	}
	passwordless := &domain.User{ID: u.ID, Username: u.Username, Role: "admin", Status: domain.UserStatusActive}
	fakeNow = fakeNow.Add(30 * time.Second)
	nextCode, err := totp.GenerateCode(enroll.ManualKey, fakeNow)
	if err != nil {
		t.Fatalf("GenerateCode next: %v", err)
	}
	if rec := postUnlink(passwordless, url.Values{"identity_id": {idStr}, "totp_code": {nextCode}}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("passwordless last-method unlink: expected 422, got %d", rec.Code)
	}
}
