package turnstile_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
	"github.com/simplecms/simplecms/internal/turnstile"
)

const (
	cfTestSiteKeyAlwaysPass = "1x00000000000000000000AA"
	cfTestSecretAlwaysPass  = "1x0000000000000000000000000000000AA"
	cfTestSecretAlwaysFail  = "2x0000000000000000000000000000000AA"
)

func setupTurnstileTest(t *testing.T, siteKey, secret string) (*turnstile.Service, *sqlite.DB) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	vault, _ := security.NewVault("unit-test-master-secret-key-1234")
	svc := turnstile.NewService(config.Config{
		TurnstileSiteKey: siteKey,
		TurnstileSecret:  secret,
	}, sqlite.NewSettingsRepo(db), vault, sqlite.NewAuditRepo(db))
	return svc, db
}

func TestTurnstileVerifySuccessReplayHostnameAndFail(t *testing.T) {
	ctx := context.Background()
	svc, db := setupTurnstileTest(t, cfTestSiteKeyAlwaysPass, cfTestSecretAlwaysPass)
	defer db.Close()

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Secret   string `json:"secret"`
			Response string `json:"response"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Secret == cfTestSecretAlwaysFail || req.Response == "bad-token" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success":     false,
				"error-codes": []string{"invalid-input-response"},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success":  true,
			"hostname": "example.org",
			"action":   "login",
		})
	}))
	defer mock.Close()

	svc.SetVerifyURLForTest(mock.URL)

	// Valid single-use token passes
	if err := svc.Verify(ctx, "tok-pass-1", "203.0.113.10", "example.org", "login"); err != nil {
		t.Fatalf("expected valid token to pass, got %v", err)
	}

	// Replaying the same token must fail
	if err := svc.Verify(ctx, "tok-pass-1", "203.0.113.10", "example.org", "login"); !errors.Is(err, turnstile.ErrInvalidToken) {
		t.Fatalf("expected replay ErrInvalidToken, got %v", err)
	}

	// Wrong hostname fails
	if err := svc.Verify(ctx, "tok-pass-2", "203.0.113.10", "evil.org", "login"); !errors.Is(err, turnstile.ErrInvalidToken) {
		t.Fatalf("expected hostname mismatch ErrInvalidToken, got %v", err)
	}

	// Always-fail token fails
	if err := svc.Verify(ctx, "bad-token", "203.0.113.10", "example.org", "login"); !errors.Is(err, turnstile.ErrInvalidToken) {
		t.Fatalf("expected always-fail ErrInvalidToken, got %v", err)
	}
}

func TestTurnstileFailClosedOnTimeoutAndCLIDisable(t *testing.T) {
	ctx := context.Background()
	svc, db := setupTurnstileTest(t, cfTestSiteKeyAlwaysPass, cfTestSecretAlwaysPass)
	defer db.Close()

	settings := sqlite.NewSettingsRepo(db)
	audit := sqlite.NewAuditRepo(db)
	if err := svc.SaveConfig(ctx, "sysop", turnstile.ModeLogin, turnstile.WidgetManaged, cfTestSiteKeyAlwaysPass, ""); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	// Point to dead/closed port -> fail-closed
	deadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
	}))
	deadURL := deadSrv.URL
	deadSrv.Close()
	svc.SetVerifyURLForTest(deadURL)

	protected := svc.RequireTurnstile("login", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/_sysadmin/login", nil)
	req.Header.Set("X-Turnstile-Token", "tok-1")
	rec := httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected fail-closed 403 when Cloudflare unreachable, got %d", rec.Code)
	}

	// Emergency CLI disable restores access
	if err := turnstile.DisableInDB(ctx, settings, audit); err != nil {
		t.Fatalf("DisableInDB: %v", err)
	}
	recAfter := httptest.NewRecorder()
	protected.ServeHTTP(recAfter, httptest.NewRequest(http.MethodPost, "/_sysadmin/login", nil))
	if recAfter.Code != http.StatusOK {
		t.Fatalf("expected 200 after CLI turnstile disable, got %d", recAfter.Code)
	}
}
