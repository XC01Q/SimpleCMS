package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/security"
)

const (
	// SettingAdminRequire2FA enforces 2FA enrollment/verification for admin accounts.
	SettingAdminRequire2FA = "admin_require_2fa"

	totpPeriodSeconds       int64 = 30
	totpChallengeTTL              = 5 * time.Minute
	totpMaxChallengeAttempt       = 5
	totpRecoveryCodeCount         = 10
	totpRecoveryAlphabet          = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
)

var (
	// ErrTOTPNotEnabled indicates the user does not have active TOTP 2FA.
	ErrTOTPNotEnabled = errors.New("two-factor authentication is not enabled")
	// ErrInvalidTOTPCode indicates the supplied TOTP or recovery code is invalid.
	ErrInvalidTOTPCode = errors.New("invalid verification code")
	// ErrTOTPReplay indicates a valid TOTP code for the same or earlier time step was already used.
	ErrTOTPReplay = errors.New("verification code already used")
	// ErrChallengeExpired indicates the 2FA challenge does not exist or has expired.
	ErrChallengeExpired = errors.New("authentication challenge expired or not found")
	// ErrChallengeLocked indicates the 2FA challenge exceeded the maximum allowed attempts.
	ErrChallengeLocked = errors.New("too many failed verification attempts")
	// ErrInvalidPassword indicates password re-authentication failed.
	ErrInvalidPassword = errors.New("invalid password")
)

// EnrollmentResult contains CSP-safe QR image data and manual setup key for TOTP enrollment.
type EnrollmentResult struct {
	QRDataURI   string
	ManualKey   string
	AccountName string
}

// TOTPService manages encrypted TOTP 2FA secrets, single-use recovery codes, and login challenges.
type TOTPService struct {
	repo     domain.SecurityAuthRepository
	settings domain.SettingsRepository
	vault    *security.Vault
	audit    domain.AuditRepository
	issuer      string
	nowFunc     func() time.Time
	challengeMu sync.Mutex
}

// NewTOTPService constructs a TOTPService. If issuer is empty, "SimpleCMS" is used.
func NewTOTPService(
	repo domain.SecurityAuthRepository,
	settings domain.SettingsRepository,
	vault *security.Vault,
	audit domain.AuditRepository,
	issuer string,
) *TOTPService {
	issuer = strings.TrimSpace(issuer)
	if issuer == "" {
		issuer = "SimpleCMS"
	}
	return &TOTPService{
		repo:     repo,
		settings: settings,
		vault:    vault,
		audit:    audit,
		issuer:   issuer,
		nowFunc:  func() time.Time { return time.Now().UTC() },
	}
}

// SetNowFuncForTest overrides the clock used for TOTP validation and challenge expiry in tests.
func (s *TOTPService) SetNowFuncForTest(fn func() time.Time) {
	if fn != nil {
		s.nowFunc = fn
	}
}

func (s *TOTPService) now() time.Time {
	return s.nowFunc().UTC()
}

func (s *TOTPService) requireVault() error {
	if s.vault == nil || !s.vault.Enabled() {
		return security.ErrVaultDisabled
	}
	return nil
}

// BeginEnrollment generates a new TOTP secret, stores it encrypted and unverified, and returns QR PNG data URI + manual key.
func (s *TOTPService) BeginEnrollment(ctx context.Context, user *domain.User) (*EnrollmentResult, error) {
	if err := s.requireVault(); err != nil {
		return nil, err
	}
	if user == nil || user.ID <= 0 {
		return nil, fmt.Errorf("%w: valid user required", domain.ErrValidation)
	}

	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      s.issuer,
		AccountName: user.Username,
		Period:      uint(totpPeriodSeconds),
		Digits:      otp.DigitsSix,
		Algorithm:   otp.AlgorithmSHA1,
	})
	if err != nil {
		return nil, fmt.Errorf("generate TOTP secret: %w", err)
	}

	enc, err := s.vault.Encrypt(key.Secret())
	if err != nil {
		return nil, err
	}

	now := s.now()
	if err := s.repo.UpsertTOTP(ctx, &domain.UserTOTP{
		UserID:       user.ID,
		SecretEnc:    enc,
		Enabled:      false,
		VerifiedAt:   nil,
		LastUsedStep: 0,
		CreatedAt:    now,
		UpdatedAt:    now,
	}); err != nil {
		return nil, err
	}

	png, err := qrcode.Encode(key.URL(), qrcode.Medium, 256)
	if err != nil {
		return nil, fmt.Errorf("encode TOTP QR code: %w", err)
	}

	return &EnrollmentResult{
		QRDataURI:   "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
		ManualKey:   key.Secret(),
		AccountName: user.Username,
	}, nil
}

// ConfirmEnrollment validates the user's first TOTP code, activates 2FA, records last_used_step,
// and returns 10 single-use recovery codes in plaintext ONCE.
func (s *TOTPService) ConfirmEnrollment(ctx context.Context, user *domain.User, code string) ([]string, error) {
	if err := s.requireVault(); err != nil {
		return nil, err
	}
	if user == nil || user.ID <= 0 {
		return nil, fmt.Errorf("%w: valid user required", domain.ErrValidation)
	}

	rec, err := s.repo.GetTOTP(ctx, user.ID)
	if err != nil {
		return nil, err
	}

	secret, err := s.vault.Decrypt(rec.SecretEnc)
	if err != nil {
		return nil, err
	}

	now := s.now()
	step, ok := matchTOTPStep(secret, code, now)
	if !ok {
		return nil, ErrInvalidTOTPCode
	}

	rec.Enabled = true
	rec.VerifiedAt = &now
	rec.LastUsedStep = step
	rec.UpdatedAt = now
	if err := s.repo.UpsertTOTP(ctx, rec); err != nil {
		return nil, err
	}

	plainCodes, hashes, err := generateRecoveryCodes(totpRecoveryCodeCount)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReplaceRecoveryCodes(ctx, user.ID, hashes); err != nil {
		return nil, err
	}

	s.recordAudit(ctx, user.Username, "2fa_enable", fmt.Sprintf("user:%d", user.ID), "ok", "TOTP 2FA enabled")
	return plainCodes, nil
}

// VerifyLoginCode verifies either a TOTP code (with strict step replay protection)
// or an atomic single-use recovery code.
func (s *TOTPService) VerifyLoginCode(ctx context.Context, userID int64, code string) error {
	rec, err := s.repo.GetTOTP(ctx, userID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return ErrTOTPNotEnabled
		}
		return err
	}
	if !rec.Enabled {
		return ErrTOTPNotEnabled
	}

	trimmed := strings.TrimSpace(code)
	if isSixDigitCode(trimmed) {
		if err := s.requireVault(); err != nil {
			return err
		}
		secret, err := s.vault.Decrypt(rec.SecretEnc)
		if err != nil {
			return err
		}
		step, ok := matchTOTPStep(secret, trimmed, s.now())
		if !ok {
			return ErrInvalidTOTPCode
		}
		if step <= rec.LastUsedStep {
			return ErrTOTPReplay
		}
		if err := s.repo.UpdateTOTPLastUsedStep(ctx, userID, step); err != nil {
			if errors.Is(err, domain.ErrConflict) {
				return ErrTOTPReplay
			}
			return err
		}
		return nil
	}

	normalized := normalizeRecoveryCode(trimmed)
	if normalized == "" {
		return ErrInvalidTOTPCode
	}
	used, err := s.repo.MarkRecoveryCodeUsed(ctx, userID, hashRecoveryCode(normalized))
	if err != nil {
		return err
	}
	if !used {
		return ErrInvalidTOTPCode
	}
	s.recordAudit(ctx, fmt.Sprintf("user:%d", userID), "2fa_recovery_used", fmt.Sprintf("user:%d", userID), "ok", "single-use recovery code consumed")
	return nil
}

// RegenerateRecoveryCodes requires password and valid second factor, atomically replacing all existing recovery codes.
func (s *TOTPService) RegenerateRecoveryCodes(ctx context.Context, user *domain.User, password, secondFactor string) ([]string, error) {
	if err := s.verifyPasswordAndSecondFactor(ctx, user, password, secondFactor); err != nil {
		return nil, err
	}

	plainCodes, hashes, err := generateRecoveryCodes(totpRecoveryCodeCount)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReplaceRecoveryCodes(ctx, user.ID, hashes); err != nil {
		return nil, err
	}
	s.recordAudit(ctx, user.Username, "2fa_recovery_regenerate", fmt.Sprintf("user:%d", user.ID), "ok", "recovery codes replaced")
	return plainCodes, nil
}

// Disable requires password and valid second factor, then deletes the user's TOTP secret and recovery codes.
func (s *TOTPService) Disable(ctx context.Context, user *domain.User, password, secondFactor string) error {
	if err := s.verifyPasswordAndSecondFactor(ctx, user, password, secondFactor); err != nil {
		return err
	}

	if err := s.repo.DeleteTOTP(ctx, user.ID); err != nil {
		return err
	}
	if err := s.repo.ReplaceRecoveryCodes(ctx, user.ID, nil); err != nil {
		return err
	}
	s.recordAudit(ctx, user.Username, "2fa_disable", fmt.Sprintf("user:%d", user.ID), "ok", "TOTP 2FA disabled")
	return nil
}

// ResetUser2FA performs an emergency admin/CLI reset of a user's TOTP secret and recovery codes with audit logging.
func (s *TOTPService) ResetUser2FA(ctx context.Context, actor string, userID int64) error {
	if userID <= 0 {
		return fmt.Errorf("%w: valid user ID required", domain.ErrValidation)
	}
	if actor == "" {
		actor = "cli"
	}
	if err := s.repo.DeleteTOTP(ctx, userID); err != nil {
		return err
	}
	if err := s.repo.ReplaceRecoveryCodes(ctx, userID, nil); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "2fa_reset", fmt.Sprintf("user:%d", userID), "ok", "emergency 2FA reset")
	return nil
}

// CreateChallenge creates a short-lived (5m) 2FA login challenge bound to userID, flow, and optional provider.
func (s *TOTPService) CreateChallenge(ctx context.Context, userID int64, flow, provider string) (*domain.AuthChallenge, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("%w: valid user ID required", domain.ErrValidation)
	}
	id, err := randomHex(32)
	if err != nil {
		return nil, fmt.Errorf("generate challenge id: %w", err)
	}
	now := s.now()
	ch := &domain.AuthChallenge{
		ID:        id,
		UserID:    userID,
		Flow:      flow,
		Provider:  provider,
		ExpiresAt: now.Add(totpChallengeTTL),
		Attempts:  0,
		CreatedAt: now,
	}
	if err := s.repo.CreateAuthChallenge(ctx, ch); err != nil {
		return nil, err
	}
	return ch, nil
}

// VerifyChallenge validates a 2FA code against an active challenge, enforcing TTL and max 5 attempts.
// Attempts are atomically incremented before verifying the code so concurrent guesses cannot exceed the limit.
// On success or lockout/expiry, the challenge is deleted so it cannot be reused.
func (s *TOTPService) VerifyChallenge(ctx context.Context, challengeID, code string) (*domain.AuthChallenge, error) {
	if challengeID == "" {
		return nil, ErrChallengeExpired
	}
	s.challengeMu.Lock()
	defer s.challengeMu.Unlock()

	ch, err := s.repo.GetAuthChallenge(ctx, challengeID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, ErrChallengeExpired
		}
		return nil, err
	}

	now := s.now()
	if !now.Before(ch.ExpiresAt) {
		_ = s.repo.DeleteAuthChallenge(ctx, ch.ID)
		return nil, ErrChallengeExpired
	}
	if ch.Attempts >= totpMaxChallengeAttempt {
		_ = s.repo.DeleteAuthChallenge(ctx, ch.ID)
		return nil, ErrChallengeLocked
	}

	// Reserve an attempt atomically BEFORE checking the code (prevents parallel brute-force race).
	if err := s.repo.IncrementAuthChallengeAttempts(ctx, ch.ID); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, ErrChallengeExpired
		}
		return nil, err
	}
	updated, err := s.repo.GetAuthChallenge(ctx, ch.ID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, ErrChallengeExpired
		}
		return nil, err
	}
	if updated.Attempts > totpMaxChallengeAttempt {
		_ = s.repo.DeleteAuthChallenge(ctx, ch.ID)
		return nil, ErrChallengeLocked
	}

	if err := s.VerifyLoginCode(ctx, updated.UserID, code); err != nil {
		if errors.Is(err, ErrInvalidTOTPCode) || errors.Is(err, ErrTOTPReplay) {
			if updated.Attempts >= totpMaxChallengeAttempt {
				_ = s.repo.DeleteAuthChallenge(ctx, ch.ID)
				return nil, ErrChallengeLocked
			}
		}
		return nil, err
	}

	_ = s.repo.DeleteAuthChallenge(ctx, ch.ID)
	return updated, nil
}

// IsAdmin2FARequired reports whether 2FA is mandated for administrator accounts.
func (s *TOTPService) IsAdmin2FARequired(ctx context.Context) bool {
	if s.settings == nil {
		return false
	}
	v, err := s.settings.Get(ctx, SettingAdminRequire2FA)
	return err == nil && strings.EqualFold(strings.TrimSpace(v), "true")
}

// IsUser2FAEnabled reports whether userID has active, confirmed TOTP 2FA.
func (s *TOTPService) IsUser2FAEnabled(ctx context.Context, userID int64) bool {
	rec, err := s.repo.GetTOTP(ctx, userID)
	return err == nil && rec != nil && rec.Enabled
}

// CountUnusedRecoveryCodes returns the number of remaining unused recovery codes for userID.
func (s *TOTPService) CountUnusedRecoveryCodes(ctx context.Context, userID int64) (int, error) {
	return s.repo.CountUnusedRecoveryCodes(ctx, userID)
}

func (s *TOTPService) verifyPasswordAndSecondFactor(ctx context.Context, user *domain.User, password, secondFactor string) error {
	if user == nil || user.ID <= 0 {
		return fmt.Errorf("%w: valid user required", domain.ErrValidation)
	}
	ok, err := VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		return ErrInvalidPassword
	}
	return s.VerifyLoginCode(ctx, user.ID, secondFactor)
}

func (s *TOTPService) recordAudit(ctx context.Context, actor, action, target, status, detail string) {
	if s.audit == nil {
		return
	}
	_ = s.audit.Record(ctx, &domain.AuditEntry{
		Actor:  actor,
		Action: action,
		Target: target,
		Status: status,
		Detail: detail,
	})
}

func matchTOTPStep(secret, code string, now time.Time) (int64, bool) {
	clean := strings.TrimSpace(code)
	if !isSixDigitCode(clean) {
		return 0, false
	}
	opts := totp.ValidateOpts{
		Period:    uint(totpPeriodSeconds),
		Skew:      0,
		Digits:    otp.DigitsSix,
		Algorithm: otp.AlgorithmSHA1,
	}
	baseStep := now.Unix() / totpPeriodSeconds
	// Check -1, 0, +1 time steps and match in constant time.
	for _, delta := range []int64{-1, 0, 1} {
		step := baseStep + delta
		if step < 0 {
			continue
		}
		candidate, err := totp.GenerateCodeCustom(secret, time.Unix(step*totpPeriodSeconds, 0).UTC(), opts)
		if err != nil {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(clean), []byte(candidate)) == 1 {
			return step, true
		}
	}
	return 0, false
}

func isSixDigitCode(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := 0; i < 6; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func generateRecoveryCodes(count int) (plain []string, hashes []string, err error) {
	plain = make([]string, count)
	hashes = make([]string, count)
	buf := make([]byte, 16)
	for i := 0; i < count; i++ {
		if _, err := rand.Read(buf); err != nil {
			return nil, nil, fmt.Errorf("generate recovery code: %w", err)
		}
		var raw [16]byte
		for j := 0; j < 16; j++ {
			// totpRecoveryAlphabet has length 32 (power of 2), so masking with 0x1f is unbiased.
			raw[j] = totpRecoveryAlphabet[buf[j]&0x1f]
		}
		formatted := fmt.Sprintf("%s-%s-%s-%s",
			string(raw[0:4]),
			string(raw[4:8]),
			string(raw[8:12]),
			string(raw[12:16]),
		)
		plain[i] = formatted
		hashes[i] = hashRecoveryCode(string(raw[:]))
	}
	return plain, hashes, nil
}

func normalizeRecoveryCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, " ", "")
	return s
}

func hashRecoveryCode(normalized string) string {
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}
