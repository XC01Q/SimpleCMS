package domain

import (
	"context"
	"time"
)

// Account status constants.
const (
	UserStatusActive    = "active"
	UserStatusPending   = "pending"
	UserStatusSuspended = "suspended"
	UserStatusBanned    = "banned"
)

// Registration mode constants.
const (
	RegModeClosed = "closed"
	RegModeInvite = "invite"
	RegModeOpen   = "open"
)

// UserSession represents an authenticated non-admin user session (cookie prefix separate from admin).
type UserSession struct {
	ID          string
	UserID      int64
	CSRFToken   string
	DeviceLabel string
	LastSeenAt  *time.Time
	ExpiresAt   time.Time
	CreatedAt   time.Time
}

// Invite represents a single-use registration invite code bound to an initial role.
type Invite struct {
	ID         int64
	CodeHash   string
	CodePrefix string
	RoleName   string
	CreatedBy  int64
	UsedBy     *int64
	UsedAt     *time.Time
	ExpiresAt  time.Time
	CreatedAt  time.Time
}

// RecoveryCode represents a single-use account recovery secret stored hashed.
type RecoveryCode struct {
	ID        int64
	UserID    int64
	CodeHash  string
	UsedAt    *time.Time
	CreatedAt time.Time
}

// AccountExport contains a user's portable GDPR-style JSON export (zero hashes/secrets).
type AccountExport struct {
	ExportedAt    time.Time           `json:"exported_at"`
	Username      string              `json:"username"`
	DisplayName   string              `json:"display_name"`
	Email         string              `json:"email,omitempty"`
	Bio           string              `json:"bio"`
	Lang          string              `json:"lang"`
	Theme         string              `json:"theme"`
	Status        string              `json:"status"`
	PublicProfile bool                `json:"public_profile"`
	LastSeenAt    *time.Time          `json:"last_seen_at,omitempty"`
	CreatedAt     time.Time           `json:"created_at"`
	Roles         []string            `json:"roles"`
	Sessions      []ExportSessionInfo `json:"sessions"`
	Posts         []ExportPostInfo    `json:"posts"`
	RecoveryLeft  int                 `json:"recovery_codes_remaining"`
}

// ExportSessionInfo contains non-secret metadata about an active user session.
type ExportSessionInfo struct {
	ID          string     `json:"id"`
	DeviceLabel string     `json:"device_label"`
	CreatedAt   time.Time  `json:"created_at"`
	LastSeenAt  *time.Time `json:"last_seen_at,omitempty"`
	ExpiresAt   time.Time  `json:"expires_at"`
}

// ExportPostInfo summarizes an authored post included in a user data export.
type ExportPostInfo struct {
	ID        int64      `json:"id"`
	Slug      string     `json:"slug"`
	Title     string     `json:"title"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	Published *time.Time `json:"published_at,omitempty"`
}

// AccountsRepository manages extended user accounts, separate user sessions, invites, and recovery codes.
type AccountsRepository interface {
	CreateAccount(ctx context.Context, user *User) error
	GetUserByID(ctx context.Context, id int64) (*User, error)
	GetUserByUsernameNoCase(ctx context.Context, username string) (*User, error)
	GetUserByEmailHash(ctx context.Context, emailHash string) (*User, error)
	ListUsers(ctx context.Context) ([]User, error)
	UpdateProfile(ctx context.Context, userID int64, displayName, bio, lang, theme, avatarID string) error
	UpdatePrivacy(ctx context.Context, userID int64, publicProfile bool) error
	UpdateStatus(ctx context.Context, userID int64, status string) error
	UpdatePasswordHash(ctx context.Context, userID int64, passwordHash string) error
	TouchLastSeenHour(ctx context.Context, userID int64, roundedHour time.Time) error

	CreateUserSession(ctx context.Context, s *UserSession) error
	GetUserSession(ctx context.Context, id string) (*UserSession, error)
	TouchUserSessionHour(ctx context.Context, id string, roundedHour time.Time) error
	ListUserSessions(ctx context.Context, userID int64) ([]UserSession, error)
	DeleteUserSession(ctx context.Context, userID int64, id string) error
	DeleteOtherUserSessions(ctx context.Context, userID int64, keepID string) error
	DeleteAllUserSessions(ctx context.Context, userID int64) error
	DeleteExpiredUserSessionsAndInvites(ctx context.Context) (int64, error)

	CreateInvite(ctx context.Context, inv *Invite) error
	GetInviteByHash(ctx context.Context, codeHash string) (*Invite, error)
	ListInvites(ctx context.Context) ([]Invite, error)
	DeleteInvite(ctx context.Context, id int64) error
	ConsumeInviteByHash(ctx context.Context, codeHash string, usedByUserID int64) (*Invite, error)

	ReplaceRecoveryCodes(ctx context.Context, userID int64, codeHashes []string) error
	ConsumeRecoveryCode(ctx context.Context, userID int64, codeHash string) (bool, error)
	CountUnusedRecoveryCodes(ctx context.Context, userID int64) (int, error)

	ListPostsByAuthor(ctx context.Context, userID int64) ([]Post, error)
	DeleteAccountCascade(ctx context.Context, userID int64, keepPosts bool) error
}
