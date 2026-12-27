package accounts

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/security"
)

const (
	// UserSessionCookieName isolates end-user cookies completely from admin sessions.
	UserSessionCookieName = "simplecms_user_session"
	userSessionDuration   = 7 * 24 * time.Hour
	userSessionSecretKey  = "user_session_secret"

	// Setting keys owned by accounts module.
	SettingRegistrationMode = "registration_mode"
	SettingSMTPEnabled      = "smtp_enabled"
	SettingSMTPHost         = "smtp_host"
	SettingSMTPPort         = "smtp_port"
	SettingSMTPUser         = "smtp_user"
	SettingSMTPPassEnc      = "smtp_pass_enc" // #nosec G101 -- database setting key name, not a secret
	SettingSMTPFrom         = "smtp_from"
)

var (
	// ErrInvalidCredentials is returned uniformly on unknown username, bad password, or suspended/banned login.
	ErrInvalidCredentials = errors.New("invalid username or password")
	// ErrRegistrationClosed indicates self-registration is currently disabled.
	ErrRegistrationClosed = errors.New("registration is currently closed")
	// ErrInvalidInvite indicates the supplied invite code is missing, already used, or expired.
	ErrInvalidInvite = errors.New("invalid or expired invite code")
	// ErrInvalidRecoveryCode indicates a recovery code is wrong or already consumed.
	ErrInvalidRecoveryCode = errors.New("invalid or used recovery code")

	usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{2,31}$`)
	dummyUserHash   string
)

func init() {
	if h, err := auth.HashPassword("simplecms-user-timing-equalizer-password"); err == nil {
		dummyUserHash = h
	}
}

// RegisterInput contains inputs submitted for account creation.
type RegisterInput struct {
	Username    string
	DisplayName string
	Email       string
	Password    string
	InviteCode  string
	Honeypot    string
	Lang        string
	Theme       string
}

// Service implements account registration, authentication, separate user sessions, recovery codes, and GDPR export/deletion.
type Service struct {
	repo          domain.AccountsRepository
	adminSessions domain.SessionRepository
	rbacSvc       *rbac.Service
	settings      domain.SettingsRepository
	vault         *security.Vault
	audit         domain.AuditRepository
	bus           *eventbus.Bus
	limiter       *AccountLimiter
	secureCookies bool
	enabled       func() bool

	secretMu sync.RWMutex
	secret   []byte
}

// SetAdminSessionRepo attaches the admin session store so bans/password resets revoke admin sessions too.
func (s *Service) SetAdminSessionRepo(repo domain.SessionRepository) {
	s.adminSessions = repo
}

// NewService constructs the accounts Service.
func NewService(
	repo domain.AccountsRepository,
	rbacSvc *rbac.Service,
	settings domain.SettingsRepository,
	vault *security.Vault,
	audit domain.AuditRepository,
	bus *eventbus.Bus,
	limiter *AccountLimiter,
	secureCookies bool,
	enabledFn func() bool,
) *Service {
	if limiter == nil {
		limiter = NewAccountLimiter(1*time.Second, 60*time.Second, 3)
	}
	return &Service{
		repo:          repo,
		rbacSvc:       rbacSvc,
		settings:      settings,
		vault:         vault,
		audit:         audit,
		bus:           bus,
		limiter:       limiter,
		secureCookies: secureCookies,
		enabled:       enabledFn,
	}
}

func (s *Service) isEnabled() bool {
	return s != nil && (s.enabled == nil || s.enabled())
}

// RegistrationMode returns the active registration policy ("closed", "invite", or "open").
func (s *Service) RegistrationMode(ctx context.Context) string {
	if s.settings != nil {
		if v, err := s.settings.Get(ctx, SettingRegistrationMode); err == nil {
			switch strings.ToLower(strings.TrimSpace(v)) {
			case domain.RegModeInvite:
				return domain.RegModeInvite
			case domain.RegModeOpen:
				return domain.RegModeOpen
			}
		}
	}
	return domain.RegModeClosed
}

// CheckRateLimit verifies whether r/username is currently allowed without a cooldown penalty.
func (s *Service) CheckRateLimit(r *http.Request, username string) (bool, time.Duration) {
	return s.limiter.Check(r, username)
}

// Register creates a new account under the active registration policy and returns the created user plus single-display recovery codes.
func (s *Service) Register(ctx context.Context, r *http.Request, input RegisterInput) (*domain.User, []string, error) {
	if !s.isEnabled() {
		return nil, nil, ErrRegistrationClosed
	}
	if ok, _ := s.limiter.Check(r, input.Username); !ok {
		return nil, nil, domain.ErrRateLimited
	}

	if strings.TrimSpace(input.Honeypot) != "" {
		s.limiter.RecordFailure(r, input.Username)
		return nil, nil, fmt.Errorf("%w: invalid submission", domain.ErrValidation)
	}

	mode := s.RegistrationMode(ctx)
	if mode == domain.RegModeClosed {
		return nil, nil, ErrRegistrationClosed
	}

	username := strings.TrimSpace(input.Username)
	if !usernamePattern.MatchString(username) {
		return nil, nil, fmt.Errorf("%w: username must be 3-32 characters matching [a-zA-Z0-9_-]", domain.ErrValidation)
	}
	if err := auth.ValidatePasswordStrength(input.Password); err != nil {
		return nil, nil, err
	}

	assignedRole := rbac.RoleReader
	var inviteHash string
	if mode == domain.RegModeInvite {
		code := normalizeCode(input.InviteCode)
		if code == "" {
			s.limiter.RecordFailure(r, username)
			return nil, nil, ErrInvalidInvite
		}
		inviteHash = hashCodeSHA256(code)
		inv, err := s.repo.GetInviteByHash(ctx, inviteHash)
		if err != nil || inv.UsedAt != nil || time.Now().UTC().After(inv.ExpiresAt) {
			s.limiter.RecordFailure(r, username)
			return nil, nil, ErrInvalidInvite
		}
		if inv.RoleName != "" {
			assignedRole = inv.RoleName
		}
	}

	var emailEnc, emailHash string
	if rawEmail := strings.ToLower(strings.TrimSpace(input.Email)); rawEmail != "" {
		if !strings.Contains(rawEmail, "@") || len(rawEmail) > 254 {
			return nil, nil, fmt.Errorf("%w: invalid email format", domain.ErrValidation)
		}
		if s.vault == nil || !s.vault.Enabled() {
			return nil, nil, fmt.Errorf("%w: email storage requires SIMPLECMS_SECRET vault encryption", security.ErrVaultDisabled)
		}
		enc, err := s.vault.Encrypt(rawEmail)
		if err != nil {
			return nil, nil, err
		}
		emailEnc = enc
		emailHash = hashCodeSHA256("email:" + rawEmail)
		if existing, err := s.repo.GetUserByEmailHash(ctx, emailHash); err == nil && existing != nil {
			return nil, nil, domain.ErrConflict
		}
	}

	if existing, err := s.repo.GetUserByUsernameNoCase(ctx, username); err == nil && existing != nil {
		return nil, nil, domain.ErrConflict
	}

	pwHash, err := auth.HashPassword(input.Password)
	if err != nil {
		return nil, nil, err
	}

	displayName, err := domain.ValidateOptionalText("display_name", input.DisplayName, domain.MaxUserDisplayNameLen)
	if err != nil {
		return nil, nil, err
	}
	if displayName == "" {
		displayName = username
	}
	lang := strings.TrimSpace(input.Lang)
	if lang == "" {
		lang = "en"
	}

	user := &domain.User{
		Username:     username,
		DisplayName:  displayName,
		EmailEnc:     emailEnc,
		EmailHash:    emailHash,
		PasswordHash: pwHash,
		Role:         assignedRole,
		Lang:         lang,
		Theme:        strings.TrimSpace(input.Theme),
		Status:       domain.UserStatusActive,
	}
	if err := s.repo.CreateAccount(ctx, user); err != nil {
		return nil, nil, err
	}

	if inviteHash != "" {
		if _, err := s.repo.ConsumeInviteByHash(ctx, inviteHash, user.ID); err != nil {
			_ = s.repo.DeleteAccountCascade(ctx, user.ID, true)
			return nil, nil, ErrInvalidInvite
		}
	}

	if s.rbacSvc != nil {
		_ = s.rbacSvc.AssignRole(ctx, "system", user.ID, assignedRole)
	}

	plainCodes, hashedCodes, err := generateRecoveryBatch(8)
	if err != nil {
		return nil, nil, err
	}
	if err := s.repo.ReplaceRecoveryCodes(ctx, user.ID, hashedCodes); err != nil {
		return nil, nil, err
	}

	s.recordAudit(ctx, user.Username, "accounts.register", user.Username, "ok", "role="+assignedRole)
	if s.bus != nil {
		eventbus.PublishTyped(s.bus, eventbus.EventUserRegistered, eventbus.UserEventPayload{
			UserID:   user.ID,
			Username: user.Username,
			Role:     assignedRole,
		})
	}
	return user, plainCodes, nil
}

// Login authenticates an account with timing-equalized Argon2id checks and creates a separate user session cookie.
func (s *Service) Login(ctx context.Context, w http.ResponseWriter, r *http.Request, username, password string) (*domain.UserSession, *domain.User, error) {
	if !s.isEnabled() {
		return nil, nil, domain.ErrNotFound
	}
	normUser := strings.TrimSpace(username)
	if ok, _ := s.limiter.Check(r, normUser); !ok {
		return nil, nil, domain.ErrRateLimited
	}

	user, err := s.repo.GetUserByUsernameNoCase(ctx, normUser)
	if err != nil {
		_, _ = auth.VerifyPassword(password, dummyUserHash)
		s.limiter.RecordFailure(r, normUser)
		return nil, nil, ErrInvalidCredentials
	}

	ok, vErr := auth.VerifyPassword(password, user.PasswordHash)
	if vErr != nil || !ok || user.Status != domain.UserStatusActive {
		s.limiter.RecordFailure(r, normUser)
		return nil, nil, ErrInvalidCredentials
	}

	s.limiter.RecordSuccess(normUser)
	sess, err := s.CreateSession(ctx, w, user.ID, sanitizeDeviceLabel(r))
	if err != nil {
		return nil, nil, err
	}
	_ = s.repo.TouchLastSeenHour(ctx, user.ID, time.Now().UTC().Truncate(time.Hour))
	return sess, user, nil
}

// CreateSession generates a separate SameSite=Lax user session cookie (`simplecms_user_session`).
func (s *Service) CreateSession(ctx context.Context, w http.ResponseWriter, userID int64, deviceLabel string) (*domain.UserSession, error) {
	secret, err := s.getSecret(ctx)
	if err != nil {
		return nil, err
	}
	sid, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	csrfTok, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	hour := now.Truncate(time.Hour)
	sess := &domain.UserSession{
		ID:          sid,
		UserID:      userID,
		CSRFToken:   csrfTok,
		DeviceLabel: deviceLabel,
		LastSeenAt:  &hour,
		ExpiresAt:   now.Add(userSessionDuration),
		CreatedAt:   now,
	}
	if err := s.repo.CreateUserSession(ctx, sess); err != nil {
		return nil, err
	}
	s.setSessionCookie(w, secret, sess)
	return sess, nil
}

// Authenticate validates the user session cookie (`simplecms_user_session`) without trusting admin cookies.
func (s *Service) Authenticate(r *http.Request) (*domain.UserSession, *domain.User, error) {
	if !s.isEnabled() {
		return nil, nil, domain.ErrUnauthorized
	}
	cookie, err := r.Cookie(UserSessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil, nil, domain.ErrUnauthorized
	}
	parts := strings.SplitN(cookie.Value, ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, nil, domain.ErrUnauthorized
	}
	secret, err := s.getSecret(r.Context())
	if err != nil {
		return nil, nil, err
	}
	if !verifySignature(secret, parts[0], parts[1]) {
		return nil, nil, domain.ErrUnauthorized
	}
	sess, err := s.repo.GetUserSession(r.Context(), parts[0])
	if err != nil {
		return nil, nil, domain.ErrUnauthorized
	}
	now := time.Now().UTC()
	if now.After(sess.ExpiresAt) {
		_ = s.repo.DeleteUserSession(r.Context(), sess.UserID, sess.ID)
		return nil, nil, domain.ErrUnauthorized
	}
	user, err := s.repo.GetUserByID(r.Context(), sess.UserID)
	if err != nil || user.Status != domain.UserStatusActive {
		return nil, nil, domain.ErrUnauthorized
	}

	curHour := now.Truncate(time.Hour)
	if sess.LastSeenAt == nil || sess.LastSeenAt.Before(curHour) {
		_ = s.repo.TouchUserSessionHour(r.Context(), sess.ID, curHour)
		_ = s.repo.TouchLastSeenHour(r.Context(), user.ID, curHour)
	}
	return sess, user, nil
}

// Logout terminates the current user session and clears the user cookie.
func (s *Service) Logout(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(UserSessionCookieName); err == nil && c.Value != "" {
		if parts := strings.SplitN(c.Value, ".", 2); len(parts) == 2 && parts[0] != "" {
			if sess, gErr := s.repo.GetUserSession(ctx, parts[0]); gErr == nil {
				_ = s.repo.DeleteUserSession(ctx, sess.UserID, sess.ID)
			}
		}
	}
	s.clearSessionCookie(w)
	return nil
}

// LogoutAll revokes all active user sessions for userID and clears the cookie.
func (s *Service) LogoutAll(ctx context.Context, w http.ResponseWriter, userID int64) error {
	if s.adminSessions != nil {
		if err := s.adminSessions.DeleteByUserID(ctx, userID); err != nil {
			return err
		}
	}
	if err := s.repo.DeleteAllUserSessions(ctx, userID); err != nil {
		return err
	}
	s.clearSessionCookie(w)
	return nil
}

// ChangePassword verifies currentPassword, updates the Argon2id hash, revokes other sessions, and rotates the current session.
func (s *Service) ChangePassword(ctx context.Context, w http.ResponseWriter, r *http.Request, user *domain.User, currentSessionID, currentPass, newPass string) (*domain.UserSession, error) {
	ok, err := auth.VerifyPassword(currentPass, user.PasswordHash)
	if err != nil || !ok {
		return nil, ErrInvalidCredentials
	}
	if err := auth.ValidatePasswordStrength(newPass); err != nil {
		return nil, err
	}
	newHash, err := auth.HashPassword(newPass)
	if err != nil {
		return nil, err
	}
	if err := s.repo.UpdatePasswordHash(ctx, user.ID, newHash); err != nil {
		return nil, err
	}
	if err := s.repo.DeleteAllUserSessions(ctx, user.ID); err != nil {
		return nil, err
	}
	if s.adminSessions != nil {
		_ = s.adminSessions.DeleteByUserID(ctx, user.ID)
	}
	_ = currentSessionID
	newSess, err := s.CreateSession(ctx, w, user.ID, sanitizeDeviceLabel(r))
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, user.Username, "accounts.password_change", user.Username, "ok", "all prior sessions revoked")
	return newSess, nil
}

// ResetWithRecoveryCode resets password using a single-use recovery code and revokes all active sessions.
func (s *Service) ResetWithRecoveryCode(ctx context.Context, r *http.Request, username, rawCode, newPass string) error {
	if !s.isEnabled() {
		return ErrInvalidRecoveryCode
	}
	normUser := strings.TrimSpace(username)
	if ok, _ := s.limiter.Check(r, normUser); !ok {
		return domain.ErrRateLimited
	}
	if err := auth.ValidatePasswordStrength(newPass); err != nil {
		return err
	}
	user, err := s.repo.GetUserByUsernameNoCase(ctx, normUser)
	if err != nil || user.Status != domain.UserStatusActive {
		s.limiter.RecordFailure(r, normUser)
		return ErrInvalidRecoveryCode
	}

	consumed, err := s.repo.ConsumeRecoveryCode(ctx, user.ID, hashCodeSHA256(normalizeCode(rawCode)))
	if err != nil || !consumed {
		s.limiter.RecordFailure(r, normUser)
		return ErrInvalidRecoveryCode
	}

	newHash, err := auth.HashPassword(newPass)
	if err != nil {
		return err
	}
	if err := s.repo.UpdatePasswordHash(ctx, user.ID, newHash); err != nil {
		return err
	}
	if err := s.repo.DeleteAllUserSessions(ctx, user.ID); err != nil {
		return err
	}
	if s.adminSessions != nil {
		_ = s.adminSessions.DeleteByUserID(ctx, user.ID)
	}
	s.limiter.RecordSuccess(normUser)
	s.recordAudit(ctx, user.Username, "accounts.recovery_reset", user.Username, "ok", "sessions revoked")
	return nil
}

// RegenerateRecoveryCodes verifies password and replaces recovery codes, returning new plaintext codes ONCE.
func (s *Service) RegenerateRecoveryCodes(ctx context.Context, user *domain.User, password string) ([]string, error) {
	ok, err := auth.VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		return nil, ErrInvalidCredentials
	}
	plain, hashed, err := generateRecoveryBatch(8)
	if err != nil {
		return nil, err
	}
	if err := s.repo.ReplaceRecoveryCodes(ctx, user.ID, hashed); err != nil {
		return nil, err
	}
	s.recordAudit(ctx, user.Username, "accounts.recovery_regenerate", user.Username, "ok", "")
	return plain, nil
}

// UpdateProfile updates user display name, bio, language, theme, and optional avatar media ID.
func (s *Service) UpdateProfile(ctx context.Context, userID int64, displayName, bio, lang, theme, avatarID string) error {
	cleanDisplayName, err := domain.ValidateOptionalText("display_name", displayName, domain.MaxUserDisplayNameLen)
	if err != nil {
		return err
	}
	cleanBio, err := domain.ValidateOptionalText("bio", bio, domain.MaxUserBioLen)
	if err != nil {
		return err
	}
	return s.repo.UpdateProfile(ctx, userID, cleanDisplayName, cleanBio, strings.TrimSpace(lang), strings.TrimSpace(theme), strings.TrimSpace(avatarID))
}

// UpdatePrivacy updates whether userID appears publicly on /u/{username}.
func (s *Service) UpdatePrivacy(ctx context.Context, userID int64, publicProfile bool) error {
	return s.repo.UpdatePrivacy(ctx, userID, publicProfile)
}

// ListSessions returns active sessions for userID.
func (s *Service) ListSessions(ctx context.Context, userID int64) ([]domain.UserSession, error) {
	return s.repo.ListUserSessions(ctx, userID)
}

// RevokeSession revokes a single session strictly owned by userID (IDOR-safe).
func (s *Service) RevokeSession(ctx context.Context, userID int64, sessionID string) error {
	return s.repo.DeleteUserSession(ctx, userID, sessionID)
}

// CountUnusedRecoveryCodes returns how many unconsumed recovery codes remain for userID.
func (s *Service) CountUnusedRecoveryCodes(ctx context.Context, userID int64) (int, error) {
	return s.repo.CountUnusedRecoveryCodes(ctx, userID)
}

// ExportUserData builds a portable JSON export for userID containing zero secrets or password hashes.
func (s *Service) ExportUserData(ctx context.Context, userID int64) (*domain.AccountExport, error) {
	user, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	var email string
	if user.EmailEnc != "" && s.vault != nil && s.vault.Enabled() {
		if dec, dErr := s.vault.Decrypt(user.EmailEnc); dErr == nil {
			email = dec
		}
	}
	var roles []string
	if s.rbacSvc != nil {
		roles, _ = s.rbacSvc.GetUserRoles(ctx, user.ID)
	}
	sessions, _ := s.repo.ListUserSessions(ctx, user.ID)
	exportSessions := make([]domain.ExportSessionInfo, 0, len(sessions))
	for _, sess := range sessions {
		exportSessions = append(exportSessions, domain.ExportSessionInfo{
			ID:          sess.ID[:minInt(len(sess.ID), 8)] + "...",
			DeviceLabel: sess.DeviceLabel,
			CreatedAt:   sess.CreatedAt,
			LastSeenAt:  sess.LastSeenAt,
			ExpiresAt:   sess.ExpiresAt,
		})
	}
	posts, _ := s.repo.ListPostsByAuthor(ctx, user.ID)
	exportPosts := make([]domain.ExportPostInfo, 0, len(posts))
	for _, p := range posts {
		exportPosts = append(exportPosts, domain.ExportPostInfo{
			ID:        p.ID,
			Slug:      p.Slug,
			Title:     p.Title,
			Status:    string(p.Status),
			CreatedAt: p.CreatedAt,
			UpdatedAt: p.UpdatedAt,
			Published: p.PublishedAt,
		})
	}
	recLeft, _ := s.repo.CountUnusedRecoveryCodes(ctx, user.ID)

	return &domain.AccountExport{
		ExportedAt:    time.Now().UTC(),
		Username:      user.Username,
		DisplayName:   user.DisplayName,
		Email:         email,
		Bio:           user.Bio,
		Lang:          user.Lang,
		Theme:         user.Theme,
		Status:        user.Status,
		PublicProfile: user.PublicProfile,
		LastSeenAt:    user.LastSeenAt,
		CreatedAt:     user.CreatedAt,
		Roles:         roles,
		Sessions:      exportSessions,
		Posts:         exportPosts,
		RecoveryLeft:  recLeft,
	}, nil
}

// DeleteAccount verifies password, prevents removing the last RBAC role.manage holder, deletes/anonymizes user data, and emits user.deleted.
func (s *Service) DeleteAccount(ctx context.Context, w http.ResponseWriter, user *domain.User, password string, keepPosts bool) error {
	ok, err := auth.VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		return ErrInvalidCredentials
	}
	if s.rbacSvc != nil {
		if err := s.rbacSvc.CheckUserDeletionSafe(ctx, user.ID); err != nil {
			return err
		}
	}
	if err := s.repo.DeleteAccountCascade(ctx, user.ID, keepPosts); err != nil {
		return err
	}
	if w != nil {
		s.clearSessionCookie(w)
	}
	s.recordAudit(ctx, user.Username, "accounts.delete", user.Username, "ok", fmt.Sprintf("keep_posts=%v", keepPosts))
	if s.bus != nil {
		eventbus.PublishTyped(s.bus, eventbus.EventUserDeleted, eventbus.UserEventPayload{
			UserID:   user.ID,
			Username: user.Username,
		})
	}
	return nil
}

// CreateInvite creates a single-use invite token valid for ttlHours returning the raw invite code ONCE.
func (s *Service) CreateInvite(ctx context.Context, actor string, actorID int64, roleName string, ttlHours int) (string, *domain.Invite, error) {
	if ttlHours <= 0 {
		ttlHours = 72
	}
	if ttlHours > 720 {
		ttlHours = 720
	}
	roleName = strings.ToLower(strings.TrimSpace(roleName))
	if roleName == "" {
		roleName = rbac.RoleReader
	}
	rawBytes, err := randomHex(10)
	if err != nil {
		return "", nil, err
	}
	rawCode := strings.ToUpper(rawBytes[:5] + "-" + rawBytes[5:10] + "-" + rawBytes[10:15])
	inv := &domain.Invite{
		CodeHash:   hashCodeSHA256(normalizeCode(rawCode)),
		CodePrefix: rawCode[:5],
		RoleName:   roleName,
		CreatedBy:  actorID,
		ExpiresAt:  time.Now().UTC().Add(time.Duration(ttlHours) * time.Hour),
	}
	if err := s.repo.CreateInvite(ctx, inv); err != nil {
		return "", nil, err
	}
	s.recordAudit(ctx, actor, "accounts.invite_create", inv.CodePrefix, "ok", "role="+roleName)
	return rawCode, inv, nil
}

// ListInvites lists recent invites.
func (s *Service) ListInvites(ctx context.Context) ([]domain.Invite, error) {
	return s.repo.ListInvites(ctx)
}

// RevokeInvite deletes an invite code by ID.
func (s *Service) RevokeInvite(ctx context.Context, actor string, id int64) error {
	if err := s.repo.DeleteInvite(ctx, id); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "accounts.invite_revoke", fmt.Sprintf("invite:%d", id), "ok", "")
	return nil
}

// UpdateUserStatus updates a user's status (active, pending, suspended, banned), protecting against locking out the last admin.
func (s *Service) UpdateUserStatus(ctx context.Context, actor string, targetUserID int64, newStatus string) error {
	switch newStatus {
	case domain.UserStatusActive, domain.UserStatusPending, domain.UserStatusSuspended, domain.UserStatusBanned:
	default:
		return fmt.Errorf("%w: invalid status", domain.ErrValidation)
	}
	if newStatus != domain.UserStatusActive && s.rbacSvc != nil {
		if err := s.rbacSvc.CheckUserDeletionSafe(ctx, targetUserID); err != nil {
			return err
		}
	}
	if err := s.repo.UpdateStatus(ctx, targetUserID, newStatus); err != nil {
		return err
	}
	if newStatus != domain.UserStatusActive {
		_ = s.repo.DeleteAllUserSessions(ctx, targetUserID)
		if s.adminSessions != nil {
			_ = s.adminSessions.DeleteByUserID(ctx, targetUserID)
		}
	}
	s.recordAudit(ctx, actor, "accounts.status_update", fmt.Sprintf("user:%d", targetUserID), "ok", "status="+newStatus)
	return nil
}

// CleanupExpired purges expired user sessions and expired unused invites.
func (s *Service) CleanupExpired(ctx context.Context) (int64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	return s.repo.DeleteExpiredUserSessionsAndInvites(ctx)
}

// PublicProfile looks up a user profile only if active and PublicProfile == true.
func (s *Service) PublicProfile(ctx context.Context, username string) (*domain.User, []string, error) {
	u, err := s.repo.GetUserByUsernameNoCase(ctx, username)
	if err != nil || u.Status != domain.UserStatusActive || !u.PublicProfile {
		return nil, nil, domain.ErrNotFound
	}
	var roles []string
	if s.rbacSvc != nil {
		roles, _ = s.rbacSvc.GetUserRoles(ctx, u.ID)
	}
	u.PasswordHash = ""
	u.EmailEnc = ""
	u.EmailHash = ""
	return u, roles, nil
}

// ListUsers returns all users for admin control table (clearing password hashes).
func (s *Service) ListUsers(ctx context.Context) ([]domain.User, error) {
	users, err := s.repo.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	for i := range users {
		users[i].PasswordHash = ""
		users[i].EmailEnc = ""
		users[i].EmailHash = ""
	}
	return users, nil
}

// GetUserByID returns a single account cleanly.
func (s *Service) GetUserByID(ctx context.Context, id int64) (*domain.User, error) {
	return s.repo.GetUserByID(ctx, id)
}

func (s *Service) getSecret(ctx context.Context) ([]byte, error) {
	s.secretMu.RLock()
	if len(s.secret) >= 32 {
		sec := s.secret
		s.secretMu.RUnlock()
		return sec, nil
	}
	s.secretMu.RUnlock()

	s.secretMu.Lock()
	defer s.secretMu.Unlock()
	if len(s.secret) >= 32 {
		return s.secret, nil
	}
	raw, err := s.settings.Get(ctx, userSessionSecretKey)
	if err == nil && len(raw) >= 64 {
		if decoded, decErr := hex.DecodeString(raw); decErr == nil && len(decoded) >= 32 {
			s.secret = decoded
			return s.secret, nil
		}
	} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	if err := s.settings.Set(ctx, userSessionSecretKey, hex.EncodeToString(buf)); err != nil {
		return nil, err
	}
	s.secret = buf
	return s.secret, nil
}

func (s *Service) setSessionCookie(w http.ResponseWriter, secret []byte, sess *domain.UserSession) {
	sig := signValue(secret, sess.ID)
	// #nosec G124 -- Secure flag is configurable via SIMPLECMS_SECURE_COOKIES
	http.SetCookie(w, &http.Cookie{
		Name:     UserSessionCookieName,
		Value:    sess.ID + "." + sig,
		Path:     "/",
		Expires:  sess.ExpiresAt,
		MaxAge:   int(userSessionDuration.Seconds()),
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Service) clearSessionCookie(w http.ResponseWriter) {
	// #nosec G124 -- Secure flag is configurable via SIMPLECMS_SECURE_COOKIES
	http.SetCookie(w, &http.Cookie{
		Name:     UserSessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Service) recordAudit(ctx context.Context, actor, action, target, status, detail string) {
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

func randomHex(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func generateRecoveryBatch(n int) (plain []string, hashed []string, err error) {
	plain = make([]string, 0, n)
	hashed = make([]string, 0, n)
	for i := 0; i < n; i++ {
		raw, gErr := randomHex(8)
		if gErr != nil {
			return nil, nil, gErr
		}
		code := strings.ToUpper(raw[:4] + "-" + raw[4:8] + "-" + raw[8:12] + "-" + raw[12:16])
		plain = append(plain, code)
		hashed = append(hashed, hashCodeSHA256(normalizeCode(code)))
	}
	return plain, hashed, nil
}

func normalizeCode(raw string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), "-", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	return strings.ToUpper(cleaned)
}

func hashCodeSHA256(norm string) string {
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

func signValue(secret []byte, value string) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifySignature(secret []byte, value, sigHex string) bool {
	expected := signValue(secret, value)
	gotBytes, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	expBytes, err := hex.DecodeString(expected)
	if err != nil {
		return false
	}
	return hmac.Equal(gotBytes, expBytes)
}

func sanitizeDeviceLabel(r *http.Request) string {
	if r == nil {
		return "Web Browser"
	}
	ua := strings.TrimSpace(r.UserAgent())
	if ua == "" {
		return "Web Client"
	}
	if len(ua) > 64 {
		ua = ua[:64]
	}
	return strings.Map(func(ch rune) rune {
		if ch < 32 || ch == 127 {
			return ' '
		}
		return ch
	}, ua)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
