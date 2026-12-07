package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func TestPasswordArgon2idAndStrength(t *testing.T) {
	if err := auth.ValidatePasswordStrength("short"); err == nil {
		t.Fatal("expected short password to fail validation")
	}
	if err := auth.ValidatePasswordStrength("alllowercase123"); err == nil {
		t.Fatal("expected missing uppercase to fail validation")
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
	destroyRec := httptest.NewRecorder()
	if err := mgr.DestroySession(ctx, destroyRec, req); err != nil {
		t.Fatalf("destroy session: %v", err)
	}
	if _, _, err := mgr.Authenticate(req); err == nil {
		t.Fatal("expected destroyed session to be rejected")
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
