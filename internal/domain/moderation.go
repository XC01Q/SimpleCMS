package domain

import (
	"context"
	"time"
)

// Moderation target types.
const (
	ModTargetPost    = "post"
	ModTargetProject = "project"
	ModTargetComment = "comment"
	ModTargetUser    = "user"
)

// Moderation submission statuses.
const (
	ModStatusDraft            = "draft"
	ModStatusPending          = "pending"
	ModStatusChangesRequested = "changes_requested"
	ModStatusRejected         = "rejected"
	ModStatusApproved         = "approved"
	ModStatusWithdrawn        = "withdrawn"
)

// Construct publication lifecycle statuses (tracked separately from healthcheck status).
const (
	PublishStatusDraft            = "draft"
	PublishStatusPending          = "pending"
	PublishStatusChangesRequested = "changes_requested"
	PublishStatusRejected         = "rejected"
	PublishStatusPublished        = "published"
	PublishStatusHidden           = "hidden"
)

// Report status constants.
const (
	ReportStatusOpen      = "open"
	ReportStatusResolved  = "resolved"
	ReportStatusDismissed = "dismissed"
)

// Standard report reason codes.
var AllowedReportReasons = []string{
	"spam",
	"abuse",
	"illegal",
	"copyright",
	"misinfo",
	"other",
}

// Moderation action type constants.
const (
	ModActionHide   = "hide"
	ModActionDelete = "delete"
	ModActionWarn   = "warn"
	ModActionMute   = "mute"
	ModActionBan    = "ban"
)

// AutoCheckFlag represents an automated pre-queue check signal displayed to moderators.
type AutoCheckFlag struct {
	Code     string `json:"code"`
	Severity string `json:"severity"` // "warn" | "info"
	Detail   string `json:"detail"`
}

// ModerationSubmission stores a submitted draft or pending edit revision awaiting moderator review.
type ModerationSubmission struct {
	ID              int64
	TargetType      string // "post" | "project"
	TargetID        int64
	AuthorID        int64
	AuthorUsername  string
	Status          string
	IsRevision      bool
	ProposedTitle   string
	ProposedSlug    string
	ProposedSummary string
	ProposedBodyMD  string
	ProposedTags    string
	ProposedMeta    string // JSON metadata (SEO fields, URLs)
	PreviousTitle   string
	PreviousBodyMD  string
	ContentHash     string
	Flags           []AutoCheckFlag
	ReviewerID      int64
	ReviewerName    string
	ReviewComment   string
	SubmittedAt     time.Time
	ReviewedAt      *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ModerationSubmissionFilter constrains submission queue queries.
type ModerationSubmissionFilter struct {
	TargetType  string
	Status      string
	AuthorQuery string
	Limit       int
}

// ModerationReport represents a user-filed complaint or module report event.
type ModerationReport struct {
	ID           int64
	TargetType   string
	TargetID     int64
	TargetLabel  string
	ReporterID   int64
	ReporterName string
	ReasonCode   string
	Details      string
	Status       string
	ResolvedBy   int64
	ResolverName string
	ResolveNote  string
	CreatedAt    time.Time
	ResolvedAt   *time.Time
}

// ModerationReportFilter constrains report queue listings.
type ModerationReportFilter struct {
	TargetType string
	Status     string
	Limit      int
	Offset     int
}

// ModerationAction records a reversible moderation enforcement action and snapshot state.
type ModerationAction struct {
	ID              int64
	ReportID        *int64
	TargetType      string
	TargetID        int64
	ActionType      string // hide | delete | warn | mute | ban
	ActorID         int64
	ActorName       string
	Reason          string
	PreviousState   string // JSON snapshot for revert
	ExpiresAt       *time.Time
	RevertedAt      *time.Time
	RevertedBy      int64
	RevertedByName  string
	RevertReason    string
	CreatedAt       time.Time
}

// DiffLine represents a single line inside a unified before/after diff view.
type DiffLine struct {
	Kind   string // "ctx" | "add" | "del"
	OldNum int
	NewNum int
	Text   string
}

// ModerationRepository persists moderation submissions, reports, reversible actions, and target states.
type ModerationRepository interface {
	CreateSubmission(ctx context.Context, sub *ModerationSubmission) error
	UpdateSubmission(ctx context.Context, sub *ModerationSubmission) error
	GetSubmissionByID(ctx context.Context, id int64) (*ModerationSubmission, error)
	GetActiveSubmissionForTarget(ctx context.Context, targetType string, targetID int64) (*ModerationSubmission, error)
	ListSubmissions(ctx context.Context, filter ModerationSubmissionFilter) ([]ModerationSubmission, error)
	ListSubmissionsByAuthor(ctx context.Context, authorID int64) ([]ModerationSubmission, error)
	CountPendingSubmissions(ctx context.Context) (int, error)
	CountApprovedByAuthor(ctx context.Context, authorID int64) (int, error)
	FindDuplicateHash(ctx context.Context, contentHash, targetType string, excludeTargetID int64) (int64, error)

	CreateReport(ctx context.Context, rep *ModerationReport) error
	GetReportByID(ctx context.Context, id int64) (*ModerationReport, error)
	ListReports(ctx context.Context, filter ModerationReportFilter) ([]ModerationReport, error)
	CountOpenReports(ctx context.Context) (int, error)
	ResolveReport(ctx context.Context, id int64, status string, resolvedBy int64, note string) error

	CreateAction(ctx context.Context, act *ModerationAction) error
	GetActionByID(ctx context.Context, id int64) (*ModerationAction, error)
	ListActions(ctx context.Context, limit int) ([]ModerationAction, error)
	MarkActionReverted(ctx context.Context, id int64, revertedBy int64, reason string) error
	HasActiveMute(ctx context.Context, userID int64, now time.Time) (*ModerationAction, error)
	ListActiveWarningsForUser(ctx context.Context, userID int64) ([]ModerationAction, error)

	SetPostModerationState(ctx context.Context, postID int64, modStatus string, verified bool, reviewerID int64) error
	SetConstructModerationState(ctx context.Context, constructID int64, publishStatus string, verified bool, reviewerID int64) error
	RestoreDeletedPost(ctx context.Context, post *Post) error
	RestoreDeletedConstruct(ctx context.Context, c *Construct) error
}
