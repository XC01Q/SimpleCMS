package auth_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
)

func setupTOTPTestEnv(t *testing.T, withVault bool) (*auth.TOTPService, *domain.User, *sqlite.AuditRepo, *sqlite.SettingsRepo, func(time.Time)) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "totp.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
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

	users := sqlite.NewUserRepo(db)
	pwHash, err := auth.HashPassword("StrongPass123!")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	u := &domain.User{
		Username:     "admin_totp",
		PasswordHash: pwHash,
		Role:         "admin",
	}
	if err := users.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}

	secret := ""
	if withVault {
		secret = "unit-test-master-secret-key-012345"
	}
	vault, err := security.NewVault(secret)
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	settings := sqlite.NewSettingsRepo(db)
	audit := sqlite.NewAuditRepo(db)
	svc := auth.NewTOTPService(sqlite.NewSecurityAuthRepo(db), settings, vault, audit, "SimpleCMS-Test")

	var mu sync.Mutex
	cur := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	svc.SetNowFuncForTest(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return cur
	})
	setNow := func(ts time.Time) {
		mu.Lock()
		defer mu.Unlock()
		cur = ts.UTC()
	}
	return svc, u, audit, settings, setNow
}

func genCode(t *testing.T, secret string, ts time.Time) string {
	t.Helper()
	code, err := totp.GenerateCodeCustom(secret, ts.UTC(), totp.ValidateOpts{
		Period:    30,
		Skew:      0,
		Digits:    otp.DigitsSix,
		Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatalf("GenerateCodeCustom: %v", err)
	}
	return code
}

func TestTOTPVaultDisabledError(t *testing.T) {
	svc, u, _, _, _ := setupTOTPTestEnv(t, false)
	ctx := context.Background()

	if _, err := svc.BeginEnrollment(ctx, u); !errors.Is(err, security.ErrVaultDisabled) {
		t.Fatalf("expected ErrVaultDisabled on BeginEnrollment, got %v", err)
	}
	if _, err := svc.ConfirmEnrollment(ctx, u, "123456"); !errors.Is(err, security.ErrVaultDisabled) {
		t.Fatalf("expected ErrVaultDisabled on ConfirmEnrollment, got %v", err)
	}
	// Default issuer, nil settings, nil audit, invalid user/challenge edge cases.
	defSvc := auth.NewTOTPService(nil, nil, nil, nil, "")
	if defSvc.IsAdmin2FARequired(ctx) {
		t.Fatal("expected IsAdmin2FARequired false when settings repo is nil")
	}
	if _, err := defSvc.VerifyChallenge(ctx, "", "123456"); !errors.Is(err, auth.ErrChallengeExpired) {
		t.Fatalf("expected ErrChallengeExpired on empty challengeID, got %v", err)
	}
	if _, err := defSvc.CreateChallenge(ctx, 0, "password", ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on zero userID CreateChallenge, got %v", err)
	}
	if err := defSvc.ResetUser2FA(ctx, "", 0); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on zero userID ResetUser2FA, got %v", err)
	}
	if err := defSvc.Disable(ctx, nil, "pw", "123456"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on nil user Disable, got %v", err)
	}
	// With vault enabled, nil user / invalid codes / missing user checks.
	svcOn, _, _, _, _ := setupTOTPTestEnv(t, true)
	if _, err := svcOn.BeginEnrollment(ctx, nil); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on nil user BeginEnrollment, got %v", err)
	}
	if _, err := svcOn.ConfirmEnrollment(ctx, nil, "123456"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on nil user ConfirmEnrollment, got %v", err)
	}
	if err := svcOn.VerifyLoginCode(ctx, 99999, "123456"); !errors.Is(err, auth.ErrTOTPNotEnabled) {
		t.Fatalf("expected ErrTOTPNotEnabled on missing user, got %v", err)
	}
	if err := svcOn.ResetUser2FA(ctx, "", 99999); err != nil {
		t.Fatalf("expected ResetUser2FA default actor to succeed, got %v", err)
	}
}

func TestTOTPEnrollmentVerificationReplayAndSkew(t *testing.T) {
	svc, u, audit, settings, setNow := setupTOTPTestEnv(t, true)
	ctx := context.Background()

	// Admin 2FA required flag
	if svc.IsAdmin2FARequired(ctx) {
		t.Fatal("expected admin 2FA not required initially")
	}
	if err := settings.Set(ctx, auth.SettingAdminRequire2FA, "true"); err != nil {
		t.Fatalf("set admin_require_2fa: %v", err)
	}
	if !svc.IsAdmin2FARequired(ctx) {
		t.Fatal("expected admin 2FA required")
	}

	// BeginEnrollment must leave 2FA inactive until confirmed.
	res, err := svc.BeginEnrollment(ctx, u)
	if err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	if !strings.HasPrefix(res.QRDataURI, "data:image/png;base64,") {
		t.Fatalf("expected CSP-safe PNG data URI, got prefix %q", res.QRDataURI[:min(30, len(res.QRDataURI))])
	}
	if res.ManualKey == "" || res.AccountName != u.Username {
		t.Fatalf("unexpected enrollment result: %+v", res)
	}
	if svc.IsUser2FAEnabled(ctx, u.ID) {
		t.Fatal("2FA must remain disabled until verified")
	}
	if err := svc.VerifyLoginCode(ctx, u.ID, "123456"); !errors.Is(err, auth.ErrTOTPNotEnabled) {
		t.Fatalf("expected ErrTOTPNotEnabled before confirm, got %v", err)
	}

	// Invalid code during confirmation fails.
	if _, err := svc.ConfirmEnrollment(ctx, u, "000000"); !errors.Is(err, auth.ErrInvalidTOTPCode) {
		t.Fatalf("expected ErrInvalidTOTPCode, got %v", err)
	}
	if svc.IsUser2FAEnabled(ctx, u.ID) {
		t.Fatal("2FA must remain disabled after failed confirm")
	}

	// Confirm with valid code at t0.
	t0 := time.Date(2026, 5, 1, 12, 0, 15, 0, time.UTC)
	setNow(t0)
	code0 := genCode(t, res.ManualKey, t0)
	codes, err := svc.ConfirmEnrollment(ctx, u, code0)
	if err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}
	if len(codes) != 10 {
		t.Fatalf("expected 10 recovery codes, got %d", len(codes))
	}
	for _, c := range codes {
		if len(c) != 19 || strings.Count(c, "-") != 3 {
			t.Fatalf("unexpected recovery code format: %q", c)
		}
	}
	if !svc.IsUser2FAEnabled(ctx, u.ID) {
		t.Fatal("expected 2FA enabled after confirmation")
	}

	// Replay of the exact same step used in ConfirmEnrollment must fail.
	if err := svc.VerifyLoginCode(ctx, u.ID, code0); !errors.Is(err, auth.ErrTOTPReplay) {
		t.Fatalf("expected ErrTOTPReplay for confirmation code, got %v", err)
	}

	// Older step (-1 skew) must also be rejected as replay once last_used_step is t0.
	codePrev := genCode(t, res.ManualKey, t0.Add(-30*time.Second))
	if err := svc.VerifyLoginCode(ctx, u.ID, codePrev); !errors.Is(err, auth.ErrTOTPReplay) {
		t.Fatalf("expected ErrTOTPReplay for older step, got %v", err)
	}

	// +1 skew (next step) is valid and advances last_used_step.
	codeNext := genCode(t, res.ManualKey, t0.Add(30*time.Second))
	if err := svc.VerifyLoginCode(ctx, u.ID, codeNext); err != nil {
		t.Fatalf("expected +1 skew code to pass, got %v", err)
	}
	// Replaying codeNext must fail.
	if err := svc.VerifyLoginCode(ctx, u.ID, codeNext); !errors.Is(err, auth.ErrTOTPReplay) {
		t.Fatalf("expected ErrTOTPReplay for reused +1 code, got %v", err)
	}

	// Advance clock by 2 minutes and verify fresh code succeeds.
	t1 := t0.Add(2 * time.Minute)
	setNow(t1)
	if err := svc.VerifyLoginCode(ctx, u.ID, genCode(t, res.ManualKey, t1)); err != nil {
		t.Fatalf("expected fresh code at t1 to pass, got %v", err)
	}

	// Secret must never appear in audit logs.
	entries, err := audit.ListRecent(ctx, 20)
	if err != nil {
		t.Fatalf("ListRecent audit: %v", err)
	}
	for _, e := range entries {
		if strings.Contains(e.Detail, res.ManualKey) {
			t.Fatal("TOTP secret leaked into audit log!")
		}
	}
}

func TestTOTPRecoveryCodesConcurrentRegenerateDisableAndReset(t *testing.T) {
	svc, u, audit, _, setNow := setupTOTPTestEnv(t, true)
	ctx := context.Background()

	t0 := time.Date(2026, 5, 1, 12, 0, 10, 0, time.UTC)
	setNow(t0)
	res, err := svc.BeginEnrollment(ctx, u)
	if err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	codes, err := svc.ConfirmEnrollment(ctx, u, genCode(t, res.ManualKey, t0))
	if err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}

	// Concurrent reuse of a single recovery code must allow exactly 1 winner.
	const workers = 10
	start := make(chan struct{})
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if err := svc.VerifyLoginCode(ctx, u.ID, strings.ToLower(codes[0])); err == nil {
				wins.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("expected exactly 1 recovery code win, got %d", wins.Load())
	}
	if left, _ := svc.CountUnusedRecoveryCodes(ctx, u.ID); left != 9 {
		t.Fatalf("expected 9 codes remaining, got %d", left)
	}

	// Regenerate requires correct password + valid second factor; wrong password must NOT burn recovery code.
	if _, err := svc.RegenerateRecoveryCodes(ctx, u, "WrongPassword!", codes[1]); !errors.Is(err, auth.ErrInvalidPassword) {
		t.Fatalf("expected ErrInvalidPassword, got %v", err)
	}
	if left, _ := svc.CountUnusedRecoveryCodes(ctx, u.ID); left != 9 {
		t.Fatalf("wrong password must not consume recovery code, left=%d", left)
	}
	newCodes, err := svc.RegenerateRecoveryCodes(ctx, u, "StrongPass123!", codes[1])
	if err != nil {
		t.Fatalf("RegenerateRecoveryCodes: %v", err)
	}
	if len(newCodes) != 10 {
		t.Fatalf("expected 10 regenerated codes, got %d", len(newCodes))
	}
	// Old unused code must now be invalid.
	if err := svc.VerifyLoginCode(ctx, u.ID, codes[2]); !errors.Is(err, auth.ErrInvalidTOTPCode) {
		t.Fatalf("expected old recovery code invalidated, got %v", err)
	}

	// Disable requires password + valid second factor.
	if err := svc.Disable(ctx, u, "WrongPassword!", newCodes[0]); !errors.Is(err, auth.ErrInvalidPassword) {
		t.Fatalf("expected ErrInvalidPassword on Disable, got %v", err)
	}
	if err := svc.Disable(ctx, u, "StrongPass123!", "BAD-CODE-HERE-0000"); !errors.Is(err, auth.ErrInvalidTOTPCode) {
		t.Fatalf("expected ErrInvalidTOTPCode on Disable, got %v", err)
	}
	if !svc.IsUser2FAEnabled(ctx, u.ID) {
		t.Fatal("2FA must still be enabled after failed disable attempts")
	}
	if err := svc.Disable(ctx, u, "StrongPass123!", newCodes[0]); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if svc.IsUser2FAEnabled(ctx, u.ID) {
		t.Fatal("expected 2FA disabled")
	}
	if left, _ := svc.CountUnusedRecoveryCodes(ctx, u.ID); left != 0 {
		t.Fatalf("expected 0 recovery codes after disable, got %d", left)
	}

	// Re-enroll and test emergency ResetUser2FA.
	t1 := t0.Add(time.Minute)
	setNow(t1)
	res2, err := svc.BeginEnrollment(ctx, u)
	if err != nil {
		t.Fatalf("BeginEnrollment2: %v", err)
	}
	if _, err := svc.ConfirmEnrollment(ctx, u, genCode(t, res2.ManualKey, t1)); err != nil {
		t.Fatalf("ConfirmEnrollment2: %v", err)
	}
	if err := svc.ResetUser2FA(ctx, "cli", u.ID); err != nil {
		t.Fatalf("ResetUser2FA: %v", err)
	}
	if svc.IsUser2FAEnabled(ctx, u.ID) {
		t.Fatal("expected 2FA disabled after ResetUser2FA")
	}
	if left, _ := svc.CountUnusedRecoveryCodes(ctx, u.ID); left != 0 {
		t.Fatalf("expected 0 recovery codes after ResetUser2FA, got %d", left)
	}

	entries, err := audit.ListRecent(ctx, 20)
	if err != nil {
		t.Fatalf("audit ListRecent: %v", err)
	}
	foundReset := false
	for _, e := range entries {
		if e.Action == "2fa_reset" && e.Actor == "cli" {
			foundReset = true
		}
	}
	if !foundReset {
		t.Fatalf("expected 2fa_reset audit entry, got %+v", entries)
	}
}

func TestTOTPChallengeExpiryAndMaxAttempts(t *testing.T) {
	svc, u, _, _, setNow := setupTOTPTestEnv(t, true)
	ctx := context.Background()

	t0 := time.Date(2026, 5, 1, 12, 0, 10, 0, time.UTC)
	setNow(t0)
	res, err := svc.BeginEnrollment(ctx, u)
	if err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	if _, err := svc.ConfirmEnrollment(ctx, u, genCode(t, res.ManualKey, t0)); err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}

	// Success deletes challenge immediately (single-use).
	ch, err := svc.CreateChallenge(ctx, u.ID, "oauth", "google")
	if err != nil {
		t.Fatalf("CreateChallenge: %v", err)
	}
	t1 := t0.Add(time.Minute)
	setNow(t1)
	gotCh, err := svc.VerifyChallenge(ctx, ch.ID, genCode(t, res.ManualKey, t1))
	if err != nil || gotCh.UserID != u.ID || gotCh.Provider != "google" {
		t.Fatalf("VerifyChallenge success failed: %+v err=%v", gotCh, err)
	}
	if _, err := svc.VerifyChallenge(ctx, ch.ID, genCode(t, res.ManualKey, t1.Add(time.Minute))); !errors.Is(err, auth.ErrChallengeExpired) {
		t.Fatalf("expected reused challenge to return ErrChallengeExpired, got %v", err)
	}

	// Expiry check (5 min TTL)
	chExp, err := svc.CreateChallenge(ctx, u.ID, "password", "")
	if err != nil {
		t.Fatalf("CreateChallenge exp: %v", err)
	}
	setNow(t1.Add(5 * time.Minute))
	if _, err := svc.VerifyChallenge(ctx, chExp.ID, genCode(t, res.ManualKey, t1.Add(5*time.Minute))); !errors.Is(err, auth.ErrChallengeExpired) {
		t.Fatalf("expected ErrChallengeExpired after 5m, got %v", err)
	}

	// Max 5 failed attempts locks out and deletes challenge.
	chLock, err := svc.CreateChallenge(ctx, u.ID, "password", "")
	if err != nil {
		t.Fatalf("CreateChallenge lock: %v", err)
	}
	for i := 0; i < 4; i++ {
		if _, err := svc.VerifyChallenge(ctx, chLock.ID, "INVALID"); !errors.Is(err, auth.ErrInvalidTOTPCode) {
			t.Fatalf("attempt %d: expected ErrInvalidTOTPCode, got %v", i+1, err)
		}
	}
	if _, err := svc.VerifyChallenge(ctx, chLock.ID, "INVALID"); !errors.Is(err, auth.ErrChallengeLocked) {
		t.Fatalf("attempt 5: expected ErrChallengeLocked, got %v", err)
	}
	// Deleted after lockout
	if _, err := svc.VerifyChallenge(ctx, chLock.ID, "INVALID"); !errors.Is(err, auth.ErrChallengeExpired) {
		t.Fatalf("attempt 6: expected ErrChallengeExpired after deletion, got %v", err)
	}
}

func TestTOTPVerifyChallengeConcurrentMaxAttempts(t *testing.T) {
	svc, u, _, _, setNow := setupTOTPTestEnv(t, true)
	ctx := context.Background()

	t0 := time.Date(2026, 5, 1, 12, 0, 10, 0, time.UTC)
	setNow(t0)
	res, err := svc.BeginEnrollment(ctx, u)
	if err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	if _, err := svc.ConfirmEnrollment(ctx, u, genCode(t, res.ManualKey, t0)); err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}

	ch, err := svc.CreateChallenge(ctx, u.ID, "password", "")
	if err != nil {
		t.Fatalf("CreateChallenge: %v", err)
	}

	const workers = 20
	start := make(chan struct{})
	var invalidCount, lockedCount, expiredCount, successCount atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, vErr := svc.VerifyChallenge(ctx, ch.ID, "000000")
			switch {
			case vErr == nil:
				successCount.Add(1)
			case errors.Is(vErr, auth.ErrInvalidTOTPCode):
				invalidCount.Add(1)
			case errors.Is(vErr, auth.ErrChallengeLocked):
				lockedCount.Add(1)
			case errors.Is(vErr, auth.ErrChallengeExpired):
				expiredCount.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if successCount.Load() != 0 {
		t.Fatalf("expected 0 successes, got %d", successCount.Load())
	}
	if invalidCount.Load() != 4 {
		t.Fatalf("expected exactly 4 ErrInvalidTOTPCode before 5th attempt locks out, got %d (locked=%d expired=%d)",
			invalidCount.Load(), lockedCount.Load(), expiredCount.Load())
	}
	if lockedCount.Load() < 1 {
		t.Fatalf("expected at least 1 ErrChallengeLocked on lockout, got %d", lockedCount.Load())
	}
	if invalidCount.Load()+lockedCount.Load()+expiredCount.Load() != workers {
		t.Fatalf("expected all %d attempts accounted for, got invalid=%d locked=%d expired=%d",
			workers, invalidCount.Load(), lockedCount.Load(), expiredCount.Load())
	}
}

type spySecurityAuthRepo struct {
	domain.SecurityAuthRepository
	verifyCalls atomic.Int32
	pruneCalls  atomic.Int32
}

func (s *spySecurityAuthRepo) GetTOTP(ctx context.Context, userID int64) (*domain.UserTOTP, error) {
	s.verifyCalls.Add(1)
	return s.SecurityAuthRepository.GetTOTP(ctx, userID)
}

func (s *spySecurityAuthRepo) PruneExpiredAuthChallenges(ctx context.Context, now time.Time) (int64, error) {
	s.pruneCalls.Add(1)
	return s.SecurityAuthRepository.PruneExpiredAuthChallenges(ctx, now)
}

func TestTOTPVerifyChallengeDistributedTwoInstances(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "totp_dist.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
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

	users := sqlite.NewUserRepo(db)
	pwHash, err := auth.HashPassword("StrongPass123!")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}
	u := &domain.User{
		Username:     "dist_admin",
		PasswordHash: pwHash,
		Role:         "admin",
	}
	if err := users.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}

	vault, err := security.NewVault("unit-test-master-secret-key-012345")
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	settings := sqlite.NewSettingsRepo(db)
	audit := sqlite.NewAuditRepo(db)
	sessions := sqlite.NewSessionRepo(db)
	baseRepo := sqlite.NewSecurityAuthRepo(db)
	spyRepo := &spySecurityAuthRepo{SecurityAuthRepository: baseRepo}

	t0 := time.Date(2026, 5, 1, 12, 0, 10, 0, time.UTC)
	fixedNow := func() time.Time { return t0 }

	svcA := auth.NewTOTPService(spyRepo, settings, vault, audit, "SimpleCMS-NodeA")
	svcB := auth.NewTOTPService(spyRepo, settings, vault, audit, "SimpleCMS-NodeB")
	svcA.SetNowFuncForTest(fixedNow)
	svcB.SetNowFuncForTest(fixedNow)
	svcA.SetSessionRepo(sessions)

	res, err := svcA.BeginEnrollment(ctx, u)
	if err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	if _, err := svcA.ConfirmEnrollment(ctx, u, genCode(t, res.ManualKey, t0)); err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}

	// Seed an already-expired challenge and confirm CreateChallenge prunes it.
	if err := baseRepo.CreateAuthChallenge(ctx, &domain.AuthChallenge{
		ID:        "expired-stale-challenge",
		UserID:    u.ID,
		Flow:      "password",
		ExpiresAt: t0.Add(-time.Minute),
		Attempts:  0,
		CreatedAt: t0.Add(-6 * time.Minute),
	}); err != nil {
		t.Fatalf("seed expired challenge: %v", err)
	}
	ch, err := svcA.CreateChallenge(ctx, u.ID, "password", "")
	if err != nil {
		t.Fatalf("CreateChallenge: %v", err)
	}
	if spyRepo.pruneCalls.Load() < 1 {
		t.Fatal("expected CreateChallenge to call PruneExpiredAuthChallenges")
	}
	if _, err := baseRepo.GetAuthChallenge(ctx, "expired-stale-challenge"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected stale expired challenge to be pruned, got err=%v", err)
	}

	// Reset verification call counter after enrollment.
	spyRepo.verifyCalls.Store(0)

	// Fire concurrent invalid guesses across BOTH independent TOTPService instances.
	const perInstance = 15
	start := make(chan struct{})
	var invalidCount, lockedCount, expiredCount, successCount atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < perInstance*2; i++ {
		svc := svcA
		if i%2 == 1 {
			svc = svcB
		}
		wg.Add(1)
		go func(s *auth.TOTPService) {
			defer wg.Done()
			<-start
			_, vErr := s.VerifyChallenge(ctx, ch.ID, "000000")
			switch {
			case vErr == nil:
				successCount.Add(1)
			case errors.Is(vErr, auth.ErrInvalidTOTPCode):
				invalidCount.Add(1)
			case errors.Is(vErr, auth.ErrChallengeLocked):
				lockedCount.Add(1)
			case errors.Is(vErr, auth.ErrChallengeExpired):
				expiredCount.Add(1)
			}
		}(svc)
	}
	close(start)
	wg.Wait()

	if successCount.Load() != 0 {
		t.Fatalf("expected 0 successes, got %d", successCount.Load())
	}
	if got := spyRepo.verifyCalls.Load(); got > 5 {
		t.Fatalf("total accepted verification attempts across two instances exceeded 5: got %d", got)
	}
	if invalidCount.Load() != 4 {
		t.Fatalf("expected 4 ErrInvalidTOTPCode, got %d (locked=%d expired=%d verifyCalls=%d)",
			invalidCount.Load(), lockedCount.Load(), expiredCount.Load(), spyRepo.verifyCalls.Load())
	}
	if lockedCount.Load() < 1 {
		t.Fatalf("expected at least 1 ErrChallengeLocked across two instances, got %d", lockedCount.Load())
	}
	if _, err := svcB.VerifyChallenge(ctx, ch.ID, genCode(t, res.ManualKey, t0)); !errors.Is(err, auth.ErrChallengeExpired) {
		t.Fatalf("expected locked challenge deleted and returning ErrChallengeExpired, got %v", err)
	}

	// Emergency ResetUser2FA must also revoke active sessions when SessionRepo is attached.
	if err := sessions.Create(ctx, &domain.Session{
		ID:        "dist-sess-1",
		UserID:    u.ID,
		CSRFToken: "csrf",
		ExpiresAt: t0.Add(time.Hour),
		CreatedAt: t0,
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if err := svcA.ResetUser2FA(ctx, "cli", u.ID); err != nil {
		t.Fatalf("ResetUser2FA: %v", err)
	}
	if cnt, err := sessions.CountActiveByUser(ctx, u.ID, t0); err != nil || cnt != 0 {
		t.Fatalf("expected 0 active sessions after ResetUser2FA, got cnt=%d err=%v", cnt, err)
	}
}
