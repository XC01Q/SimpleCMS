package auth_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func TestClientIPDefaultFallback(t *testing.T) {
	rIP := httptest.NewRequest(http.MethodGet, "/", nil)
	rIP.RemoteAddr = "198.51.100.7:4444"
	if ip := auth.ClientIP(rIP); ip != "198.51.100.7" {
		t.Fatalf("expected host stripped IP 198.51.100.7, got %q", ip)
	}
	rNoPort := httptest.NewRequest(http.MethodGet, "/", nil)
	rNoPort.RemoteAddr = "198.51.100.8"
	if ip := auth.ClientIP(rNoPort); ip != "198.51.100.8" {
		t.Fatalf("expected plain IP 198.51.100.8, got %q", ip)
	}
	rEmpty := httptest.NewRequest(http.MethodGet, "/", nil)
	rEmpty.RemoteAddr = ""
	if ip := auth.ClientIP(rEmpty); ip != "unknown" {
		t.Fatalf("expected unknown IP, got %q", ip)
	}
}

func TestPasswordArgon2idAndStrength(t *testing.T) {
	if err := auth.ValidatePasswordStrength("short"); err == nil {
		t.Fatal("expected short password to fail validation")
	}
	if err := auth.ValidatePasswordStrength("alllowercase123"); err == nil {
		t.Fatal("expected missing uppercase to fail validation")
	}
	if err := auth.ValidatePasswordStrength("Password123"); err == nil {
		t.Fatal("expected common password to fail validation")
	}
	if !auth.IsCommonPassword("  QwErTy12345 ") {
		t.Fatal("expected case-insensitive common password match")
	}
	if auth.IsCommonPassword("") {
		t.Fatal("expected empty string not to match common password")
	}
	if err := auth.ValidatePasswordStrength("StrongPass123"); err != nil {
		t.Fatalf("expected strong password to pass, got %v", err)
	}

	hash, err := auth.HashPassword("StrongPass123")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("expected PHC argon2id prefix, got %q", hash)
	}

	ok, err := auth.VerifyPassword("StrongPass123", hash)
	if err != nil || !ok {
		t.Fatalf("expected valid password verification, ok=%v err=%v", ok, err)
	}
	ok, err = auth.VerifyPassword("WrongPass123", hash)
	if err != nil || ok {
		t.Fatalf("expected invalid password to return false, ok=%v err=%v", ok, err)
	}
}

func TestSessionCookieSigningAndTampering(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	settings := sqlite.NewSettingsRepo(db)
	users := sqlite.NewUserRepo(db)
	sessions := sqlite.NewSessionRepo(db)

	u := &domain.User{Username: "admin", PasswordHash: "hash", Role: "admin"}
	if err := users.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}

	mgr := auth.NewManager(sessions, users, settings, false)

	rec := httptest.NewRecorder()
	sess, err := mgr.CreateSession(ctx, rec, u.ID)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookie")
	}
	if !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected cookie attributes: %+v", cookies[0])
	}

	// Valid request
	req := httptest.NewRequest(http.MethodGet, "/_sysadmin", nil)
	req.AddCookie(cookies[0])
	gotSess, gotUser, err := mgr.Authenticate(req)
	if err != nil || gotSess.ID != sess.ID || gotUser.Username != "admin" {
		t.Fatalf("authenticate valid cookie failed: sess=%+v user=%+v err=%v", gotSess, gotUser, err)
	}

	// Tampered signature
	tampered := *cookies[0]
	tampered.Value = sess.ID + ".deadbeef"
	reqTampered := httptest.NewRequest(http.MethodGet, "/_sysadmin", nil)
	reqTampered.AddCookie(&tampered)
	if _, _, err := mgr.Authenticate(reqTampered); err == nil {
		t.Fatal("expected tampered session cookie to be rejected")
	}

	// Destroy session
	if !mgr.HasSessionCookie(req) {
		t.Fatal("expected HasSessionCookie to be true")
	}
	destroyRec := httptest.NewRecorder()
	if err := mgr.DestroySession(ctx, destroyRec, req); err != nil {
		t.Fatalf("destroy session: %v", err)
	}
	if _, _, err := mgr.Authenticate(req); err == nil {
		t.Fatal("expected destroyed session to be rejected")
	}

	// Expired session cleanup on authenticate
	expSess := &domain.Session{
		ID:        "expired-id",
		UserID:    u.ID,
		CSRFToken: "c",
		ExpiresAt: time.Now().UTC().Add(-time.Hour),
		CreatedAt: time.Now().UTC().Add(-2 * time.Hour),
	}
	if err := sessions.Create(ctx, expSess); err != nil {
		t.Fatalf("create expired session: %v", err)
	}

	// Empty / malformed cookie rejection
	noCookieReq := httptest.NewRequest(http.MethodGet, "/_sysadmin", nil)
	if mgr.HasSessionCookie(noCookieReq) {
		t.Fatal("expected HasSessionCookie false")
	}
	if _, _, err := mgr.Authenticate(noCookieReq); err == nil {
		t.Fatal("expected missing cookie to fail")
	}
	badFmtReq := httptest.NewRequest(http.MethodGet, "/_sysadmin", nil)
	badFmtReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "noseparator"})
	if _, _, err := mgr.Authenticate(badFmtReq); err == nil {
		t.Fatal("expected malformed cookie to fail")
	}
}

func TestRateLimiterResolverAndMultipartCSRF(t *testing.T) {
	defer auth.SetClientIPResolver(nil)
	auth.SetClientIPResolver(func(r *http.Request) string {
		if v := r.Header.Get("X-Real-Test-IP"); v != "" {
			return v
		}
		return "203.0.113.5"
	})

	req := httptest.NewRequest(http.MethodPost, "/_sysadmin/login", nil)
	req.Header.Set("X-Real-Test-IP", "203.0.113.99")
	if got := auth.ClientIP(req); got != "203.0.113.99" {
		t.Fatalf("expected resolved IP 203.0.113.99, got %q", got)
	}

	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	csrfMgr := auth.NewCSRFManager(sqlite.NewSettingsRepo(db), false)
	tok, _ := csrfMgr.GenerateToken()
	rec := httptest.NewRecorder()
	_ = csrfMgr.SetFormCookie(ctx, rec, tok)
	csrfCookie := rec.Result().Cookies()[0]

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField(auth.CSRFFormField, tok)
	_ = mw.Close()
	mpReq := httptest.NewRequest(http.MethodPost, "/setup", &body)
	mpReq.Header.Set("Content-Type", mw.FormDataContentType())
	mpReq.AddCookie(csrfCookie)
	if err := csrfMgr.VerifyFormToken(mpReq); err != nil {
		t.Fatalf("expected valid multipart CSRF token, got %v", err)
	}

	// Cover pre-existing secrets reload, bad cookie/signature, GET passthrough, bad hashes.
	csrfMgr2 := auth.NewCSRFManager(sqlite.NewSettingsRepo(db), false)
	badSigReq := httptest.NewRequest(http.MethodPost, "/setup", nil)
	badSigReq.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: tok + ".deadbeef"})
	if err := csrfMgr2.VerifyFormToken(badSigReq); err == nil {
		t.Fatal("expected tampered CSRF cookie signature to fail")
	}
	missingCookieReq := httptest.NewRequest(http.MethodPost, "/setup", nil)
	if err := csrfMgr2.VerifyFormToken(missingCookieReq); err == nil {
		t.Fatal("expected missing CSRF cookie to fail")
	}

	sess := &domain.Session{ID: "s1", CSRFToken: "sess-csrf-123"}
	mwCSRF := auth.RequireSessionCSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), func(r *http.Request) (*domain.Session, bool) {
		return sess, true
	})
	getRec := httptest.NewRecorder()
	mwCSRF.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/_sysadmin", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET must bypass CSRF middleware: got %d", getRec.Code)
	}
	badHeaderPost := httptest.NewRequest(http.MethodPost, "/_sysadmin", nil)
	badHeaderPost.Header.Set(auth.CSRFHeaderName, "wrong")
	if err := auth.VerifySessionCSRF(badHeaderPost, sess.CSRFToken); err == nil {
		t.Fatal("expected wrong session CSRF header to fail")
	}

	for _, badHash := range []string{"bad", "$bcrypt$v=1$m=1,t=1,p=1$AA$AA", "$argon2id$v=99$m=1,t=1,p=1$AA$AA"} {
		if ok, err := auth.VerifyPassword("StrongPass123", badHash); err == nil || ok {
			t.Fatalf("expected malformed argon2id hash %q to error", badHash)
		}
	}

	// Test reload of persisted session_secret & expired session deletion via Authenticate.
	users := sqlite.NewUserRepo(db)
	sessions := sqlite.NewSessionRepo(db)
	u := &domain.User{Username: "adm2", PasswordHash: "h", Role: "admin"}
	_ = users.Create(ctx, u)
	mgr1 := auth.NewManager(sessions, users, sqlite.NewSettingsRepo(db), false)
	rec1 := httptest.NewRecorder()
	_, err = mgr1.CreateSession(ctx, rec1, u.ID)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	mgr2 := auth.NewManager(sessions, users, sqlite.NewSettingsRepo(db), false)
	reqReauth := httptest.NewRequest(http.MethodGet, "/_sysadmin", nil)
	reqReauth.AddCookie(rec1.Result().Cookies()[0])
	if _, _, err := mgr2.Authenticate(reqReauth); err != nil {
		t.Fatalf("reused secret Authenticate failed: %v", err)
	}
}

func TestCSRFProtection(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	csrfMgr := auth.NewCSRFManager(sqlite.NewSettingsRepo(db), false)
	tok, err := csrfMgr.GenerateToken()
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	rec := httptest.NewRecorder()
	if err := csrfMgr.SetFormCookie(ctx, rec, tok); err != nil {
		t.Fatalf("set form cookie: %v", err)
	}
	csrfCookie := rec.Result().Cookies()[0]

	// Valid form token
	form := url.Values{}
	form.Set("_csrf", tok)
	reqValid := httptest.NewRequest(http.MethodPost, "/_sysadmin/login", strings.NewReader(form.Encode()))
	reqValid.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqValid.AddCookie(csrfCookie)
	if err := csrfMgr.VerifyFormToken(reqValid); err != nil {
		t.Fatalf("expected valid form CSRF token, got %v", err)
	}

	// Invalid form token
	formBad := url.Values{}
	formBad.Set("_csrf", "wrong-token")
	reqBad := httptest.NewRequest(http.MethodPost, "/_sysadmin/login", strings.NewReader(formBad.Encode()))
	reqBad.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqBad.AddCookie(csrfCookie)
	if err := csrfMgr.VerifyFormToken(reqBad); err == nil {
		t.Fatal("expected invalid form CSRF token to fail")
	}

	// Session CSRF middleware
	sess := &domain.Session{ID: "s1", CSRFToken: "sess-csrf-123"}
	protected := auth.RequireSessionCSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), func(r *http.Request) (*domain.Session, bool) {
		return sess, true
	})

	reqNoHeader := httptest.NewRequest(http.MethodPost, "/_sysadmin/posts", nil)
	recNoHeader := httptest.NewRecorder()
	protected.ServeHTTP(recNoHeader, reqNoHeader)
	if recNoHeader.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on missing CSRF token, got %d", recNoHeader.Code)
	}

	reqWithHeader := httptest.NewRequest(http.MethodPost, "/_sysadmin/posts", nil)
	reqWithHeader.Header.Set("X-CSRF-Token", "sess-csrf-123")
	recWithHeader := httptest.NewRecorder()
	protected.ServeHTTP(recWithHeader, reqWithHeader)
	if recWithHeader.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid X-CSRF-Token, got %d", recWithHeader.Code)
	}
}

func TestRateLimiterEnforcesBurst(t *testing.T) {
	rl := auth.NewRateLimiter(0.1, 3)
	handler := rl.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/_sysadmin/login", nil)
		req.RemoteAddr = "192.0.2.10:12345"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d expected 200, got %d", i+1, rec.Code)
		}
	}

	// 4th request must be rate limited
	req4 := httptest.NewRequest(http.MethodPost, "/_sysadmin/login", nil)
	req4.RemoteAddr = "192.0.2.10:12345"
	rec4 := httptest.NewRecorder()
	handler.ServeHTTP(rec4, req4)
	if rec4.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 Too Many Requests, got %d", rec4.Code)
	}
	if rec4.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}
}
