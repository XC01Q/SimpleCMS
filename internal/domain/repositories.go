package domain

import (
	"context"
	"time"
)

// SettingsRepository persists dynamic site configuration settings.
type SettingsRepository interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string) error
	SetMany(ctx context.Context, values map[string]string) error
	GetAll(ctx context.Context) (map[string]string, error)
	IsInstalled(ctx context.Context) (bool, error)
}

// UserRepository manages administrator accounts.
type UserRepository interface {
	Create(ctx context.Context, user *User) error
	GetByUsername(ctx context.Context, username string) (*User, error)
	GetByID(ctx context.Context, id int64) (*User, error)
	UpdatePassword(ctx context.Context, id int64, passwordHash string) error
	Count(ctx context.Context) (int64, error)
}

// SessionRepository manages authenticated admin sessions.
type SessionRepository interface {
	Create(ctx context.Context, session *Session) error
	Get(ctx context.Context, id string) (*Session, error)
	Delete(ctx context.Context, id string) error
	DeleteByUserID(ctx context.Context, userID int64) error
	DeleteByUserIDExcept(ctx context.Context, userID int64, keepSessionID string) error
	DeleteExpired(ctx context.Context) (int64, error)
	CountActive(ctx context.Context, now time.Time) (int64, error)
	CountActiveByUser(ctx context.Context, userID int64, now time.Time) (int64, error)
}

// PostRepository manages datalog posts and their revision history.
type PostRepository interface {
	Create(ctx context.Context, post *Post) error
	Update(ctx context.Context, post *Post) error
	Delete(ctx context.Context, id int64) error
	GetByID(ctx context.Context, id int64) (*Post, error)
	GetBySlug(ctx context.Context, slug string) (*Post, error)
	List(ctx context.Context, filter PostFilter) ([]Post, error)
	ListByTranslationGroup(ctx context.Context, group string) ([]Post, error)
	ListAllTags(ctx context.Context) ([]NameCount, error)
	PublishScheduled(ctx context.Context, now time.Time) (int64, error)
	AddRevision(ctx context.Context, rev *PostRevision) error
	ListRevisions(ctx context.Context, postID int64) ([]PostRevision, error)
}

// ConstructRepository manages constructs (projects) and their health probe history.
type ConstructRepository interface {
	Create(ctx context.Context, c *Construct) error
	Update(ctx context.Context, c *Construct) error
	Delete(ctx context.Context, id int64) error
	GetByID(ctx context.Context, id int64) (*Construct, error)
	GetBySlug(ctx context.Context, slug string) (*Construct, error)
	List(ctx context.Context) ([]Construct, error)
	ListPublic(ctx context.Context) ([]Construct, error)
	ListByAuthor(ctx context.Context, authorID int64) ([]Construct, error)
	RecordHealthCheck(ctx context.Context, check *ConstructHealthCheck) error
	ListHealthChecks(ctx context.Context, constructID int64, limit int) ([]ConstructHealthCheck, error)
	PruneHealthChecks(ctx context.Context, olderThan time.Time) (int64, error)
}

// MediaRepository manages uploaded media metadata.
type MediaRepository interface {
	Create(ctx context.Context, media *Media) error
	GetByID(ctx context.Context, id string) (*Media, error)
	List(ctx context.Context) ([]Media, error)
	ListByUploader(ctx context.Context, userID int64) ([]Media, error)
	Delete(ctx context.Context, id string) error
	IsMediaReferenced(ctx context.Context, mediaID string) (bool, error)
	IsMediaPubliclyAccessible(ctx context.Context, mediaID string) (bool, error)
}

// AnalyticsRepository persists and aggregates privacy-first page view events.
type AnalyticsRepository interface {
	InsertBatch(ctx context.Context, events []AnalyticsEvent) error
	HasVisitorToday(ctx context.Context, visitorHash string, since time.Time) (bool, error)
	GetSummary(ctx context.Context, since time.Time) (*AnalyticsSummary, error)
	GetSearchTraffic(ctx context.Context, since time.Time) (*SearchTrafficSummary, error)
}

// BackupStore provides consistent SQLite snapshot and size inspection capabilities.
type BackupStore interface {
	VacuumInto(ctx context.Context, destPath string) error
	DBSizeBytes(ctx context.Context) (int64, error)
}

// AuditRepository persists and queries security audit log entries.
type AuditRepository interface {
	Record(ctx context.Context, entry *AuditEntry) error
	ListRecent(ctx context.Context, limit int) ([]AuditEntry, error)
}

// RedirectRepository manages URL redirect and 410 rules.
type RedirectRepository interface {
	Upsert(ctx context.Context, r *Redirect) error
	Delete(ctx context.Context, id int64) error
	List(ctx context.Context) ([]Redirect, error)
	IncrementHit(ctx context.Context, fromPath string) error
}

// NotFoundRepository tracks 404 paths with a bounded row cap and no PII.
type NotFoundRepository interface {
	Record(ctx context.Context, path, refererHost string, maxRows int) error
	ListTop(ctx context.Context, limit int) ([]NotFoundEntry, error)
	DeleteByPath(ctx context.Context, path string) error
}

// IndexNowRepository records IndexNow submission attempts.
type IndexNowRepository interface {
	Record(ctx context.Context, entry *IndexNowLog) error
	ListRecent(ctx context.Context, limit int) ([]IndexNowLog, error)
}
