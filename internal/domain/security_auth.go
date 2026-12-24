package domain

import (
	"context"
	"time"
)

// Note: RecoveryCode is declared in internal/domain/accounts.go.

// UserTOTP holds a user's encrypted TOTP secret and replay-protection state.
type UserTOTP struct {
	UserID       int64
	SecretEnc    string `json:"-"`
	Enabled      bool
	VerifiedAt   *time.Time
	LastUsedStep int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// AuthChallenge represents a short-lived multi-step authentication challenge (e.g. 2FA verification).
type AuthChallenge struct {
	ID        string
	UserID    int64
	Flow      string
	Provider  string
	ExpiresAt time.Time
	Attempts  int
	CreatedAt time.Time
}

// OAuthProviderConfig stores configuration for an external OAuth2/OIDC provider.
type OAuthProviderConfig struct {
	ID              string
	DisplayName     string
	Enabled         bool
	ClientID        string
	ClientSecretEnc string `json:"-"`
	IssuerURL       string
	Scopes          string
	UpdatedAt       time.Time
}

// UserIdentity links an external OAuth2/OIDC subject to a local user account.
type UserIdentity struct {
	ID            int64
	UserID        int64
	Provider      string
	Subject       string
	Email         string
	EmailVerified bool
	CreatedAt     time.Time
}

// OAuthState stores a single-use PKCE/CSRF state entry for an in-flight OAuth2/OIDC flow.
type OAuthState struct {
	State        string
	Provider     string
	Purpose      string
	UserID       int64
	CodeVerifier string `json:"-"`
	Nonce        string `json:"-"`
	ReturnTo     string
	ExpiresAt    time.Time
}

// BackupRecord tracks metadata for a generated backup archive.
type BackupRecord struct {
	ID              string
	Filename        string
	Engine          string
	SizeBytes       int64
	SHA256          string
	Status          string
	ErrorMsg        string
	IncludedSummary string
	CreatedAt       time.Time
}

// SecurityAuthRepository persists TOTP secrets, recovery codes, auth challenges,
// OAuth/OIDC provider configurations, linked identities, and OAuth states.
type SecurityAuthRepository interface {
	GetTOTP(ctx context.Context, userID int64) (*UserTOTP, error)
	UpsertTOTP(ctx context.Context, totp *UserTOTP) error
	DeleteTOTP(ctx context.Context, userID int64) error
	UpdateTOTPLastUsedStep(ctx context.Context, userID int64, step int64) error

	ReplaceRecoveryCodes(ctx context.Context, userID int64, codeHashes []string) error
	ListUnusedRecoveryCodes(ctx context.Context, userID int64) ([]RecoveryCode, error)
	MarkRecoveryCodeUsed(ctx context.Context, userID int64, codeHash string) (bool, error)
	CountUnusedRecoveryCodes(ctx context.Context, userID int64) (int, error)

	CreateAuthChallenge(ctx context.Context, ch *AuthChallenge) error
	GetAuthChallenge(ctx context.Context, id string) (*AuthChallenge, error)
	IncrementAuthChallengeAttempts(ctx context.Context, id string) error
	ReserveAuthChallengeAttempt(ctx context.Context, id string, maxAttempts int, now time.Time) (*AuthChallenge, error)
	DeleteAuthChallenge(ctx context.Context, id string) error
	DeleteExpiredAuthChallenges(ctx context.Context, now time.Time) (int64, error)
	PruneExpiredAuthChallenges(ctx context.Context, now time.Time) (int64, error)

	ListOAuthProviders(ctx context.Context) ([]OAuthProviderConfig, error)
	GetOAuthProvider(ctx context.Context, id string) (*OAuthProviderConfig, error)
	UpsertOAuthProvider(ctx context.Context, p *OAuthProviderConfig) error
	DeleteOAuthProvider(ctx context.Context, id string) error

	ListUserIdentities(ctx context.Context, userID int64) ([]UserIdentity, error)
	GetUserIdentity(ctx context.Context, provider, subject string) (*UserIdentity, error)
	CreateUserIdentity(ctx context.Context, ident *UserIdentity) error
	DeleteUserIdentity(ctx context.Context, id, userID int64) error
	DeleteUserIdentityIfNotLast(ctx context.Context, id, userID int64, allowLastIfPassword bool) error
	CountUserIdentities(ctx context.Context, userID int64) (int, error)

	CreateOAuthState(ctx context.Context, st *OAuthState) error
	ConsumeOAuthState(ctx context.Context, state string, now time.Time) (*OAuthState, error)
	DeleteExpiredOAuthStates(ctx context.Context, now time.Time) (int64, error)
}

// BackupRecordRepository persists metadata records for generated backups.
type BackupRecordRepository interface {
	Create(ctx context.Context, rec *BackupRecord) error
	Get(ctx context.Context, id string) (*BackupRecord, error)
	List(ctx context.Context) ([]BackupRecord, error)
	Delete(ctx context.Context, id string) error
}
