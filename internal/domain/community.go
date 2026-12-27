package domain

import (
	"context"
	"time"
)

// Comment lifecycle statuses.
const (
	CommentStatusPublished = "published"
	CommentStatusPending   = "pending"
	CommentStatusHidden    = "hidden"
	CommentStatusDeleted   = "deleted"
)

// Default comment policy modes.
const (
	CommentPolicyAllRegistered = "all_registered"
	CommentPolicyVerifiedOnly  = "verified_only"
	CommentPolicyDisabled      = "disabled"
)

// Comment sort orders.
const (
	CommentSortNewest  = "newest"
	CommentSortOldest  = "oldest"
	CommentSortPopular = "popular"
)

// Built-in reaction kinds.
const (
	ReactionLike    = "like"
	ReactionDislike = "dislike"
	ReactionHeart   = "heart"
	ReactionFire    = "fire"
	ReactionRocket  = "rocket"
	ReactionEyes    = "eyes"
)

// DefaultReactionsSet enumerates safe built-in emoji/label reaction keys.
var DefaultReactionsSet = []string{ReactionLike, ReactionHeart, ReactionFire, ReactionRocket}

// Notification kind constants.
const (
	NotifKindReply      = "reply"
	NotifKindModeration = "moderation"
	NotifKindNewPost    = "new_post"
	NotifKindReaction   = "reaction"
)

// Comment represents a comment or nested reply attached to a post or project.
type Comment struct {
	ID             int64
	TargetType     string // "post" | "project"
	TargetID       int64
	ParentID       *int64
	Depth          int
	AuthorID       *int64
	AuthorUsername string
	AuthorDisplay  string
	GuestName      string
	BodyMD         string
	BodyHTML       string
	BodyHash       string
	Status         string
	ReportCount    int
	LikesCount     int
	EditedAt       *time.Time
	DeletedAt      *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// CommentFilter constrains comment listings.
type CommentFilter struct {
	TargetType        string
	TargetID          int64
	Status            string
	Sort              string
	Limit             int
	Offset            int
	ViewerAuthorID    int64
	IncludeAllPending bool
}

// CommentReport stores a comment complaint when the moderation module is disabled.
type CommentReport struct {
	ID         int64
	CommentID  int64
	ReporterID int64
	ReasonCode string
	Details    string
	Status     string // "open" | "resolved"
	CreatedAt  time.Time
}

// EngagementStat summarizes comments and likes on a post for analytics.
type EngagementStat struct {
	PostID        int64  `json:"post_id"`
	Slug          string `json:"slug"`
	Title         string `json:"title"`
	CommentsCount int    `json:"comments_count"`
	LikesCount    int    `json:"likes_count"`
}

// CommentsRepository persists comments, local reports, and per-target settings.
type CommentsRepository interface {
	Create(ctx context.Context, c *Comment) error
	Update(ctx context.Context, c *Comment) error
	GetByID(ctx context.Context, id int64) (*Comment, error)
	List(ctx context.Context, filter CommentFilter) ([]Comment, int, error)
	CountApprovedByAuthor(ctx context.Context, authorID int64) (int, error)
	HasDuplicateHash(ctx context.Context, targetType string, targetID int64, bodyHash string, since time.Time) (bool, error)
	SoftDelete(ctx context.Context, id int64) error
	IncrementLikesCount(ctx context.Context, id int64, delta int) error
	IncrementReportAndAutoHide(ctx context.Context, id int64, autoHideThreshold int) (int, bool, error)

	CreateLocalReport(ctx context.Context, rep *CommentReport) error
	ListLocalReports(ctx context.Context, limit int) ([]CommentReport, error)
	ResolveLocalReport(ctx context.Context, id int64) error

	SetTargetDisabled(ctx context.Context, targetType string, targetID int64, disabled bool) error
	IsTargetDisabled(ctx context.Context, targetType string, targetID int64) (bool, error)
	ListEngagementStats(ctx context.Context, limit int) ([]EngagementStat, error)
}

// ReactionCount represents an atomic reaction counter for a target.
type ReactionCount struct {
	TargetType string `json:"target_type"`
	TargetID   int64  `json:"target_id"`
	Kind       string `json:"kind"`
	Count      int    `json:"count"`
}

// ReactionSummary summarizes counts per kind plus the active viewer's selected reaction kind.
type ReactionSummary struct {
	TargetType string         `json:"target_type"`
	TargetID   int64          `json:"target_id"`
	Counts     map[string]int `json:"counts"`
	Total      int            `json:"total"`
	UserKind   string         `json:"user_kind,omitempty"`
}

// Bookmark represents a saved post or project in a user's /me collection.
type Bookmark struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"user_id"`
	TargetType string    `json:"target_type"`
	TargetID   int64     `json:"target_id"`
	Title      string    `json:"title,omitempty"`
	Slug       string    `json:"slug,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// Subscription represents a user subscribing to new posts by an author or new comments on a post.
type Subscription struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"user_id"`
	TargetType string    `json:"target_type"` // "author" | "post"
	TargetID   int64     `json:"target_id"`
	Label      string    `json:"label,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// ReactionsRepository persists atomic reactions, bookmarks, and subscriptions.
type ReactionsRepository interface {
	ToggleReaction(ctx context.Context, targetType string, targetID, userID int64, kind string) (summary ReactionSummary, prevKind string, active bool, err error)
	GetSummary(ctx context.Context, targetType string, targetID, viewerID int64) (ReactionSummary, error)
	ListTopReacted(ctx context.Context, limit int) ([]ReactionCount, error)

	ToggleBookmark(ctx context.Context, userID int64, targetType string, targetID int64) (saved bool, err error)
	IsBookmarked(ctx context.Context, userID int64, targetType string, targetID int64) (bool, error)
	ListBookmarks(ctx context.Context, userID int64) ([]Bookmark, error)

	ToggleSubscription(ctx context.Context, userID int64, targetType string, targetID int64) (subscribed bool, err error)
	IsSubscribed(ctx context.Context, userID int64, targetType string, targetID int64) (bool, error)
	ListSubscriptions(ctx context.Context, userID int64) ([]Subscription, error)
	ListSubscribers(ctx context.Context, targetType string, targetID int64) ([]int64, error)
}

// Notification represents a user notification with optional aggregation count ("and N more").
type Notification struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"user_id"`
	Kind       string    `json:"kind"`
	GroupKey   string    `json:"group_key"`
	ActorID    int64     `json:"actor_id"`
	ActorName  string    `json:"actor_name"`
	ExtraCount int       `json:"extra_count"`
	Title      string    `json:"title"`
	Body       string    `json:"body"`
	TargetURL  string    `json:"target_url"`
	IsRead     bool      `json:"is_read"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// NotificationPrefs configures delivery channels and categories per user.
type NotificationPrefs struct {
	UserID           int64 `json:"user_id"`
	InAppEnabled     bool  `json:"in_app_enabled"`
	EmailEnabled     bool  `json:"email_enabled"`
	NotifyReplies    bool  `json:"notify_replies"`
	NotifyModeration bool  `json:"notify_moderation"`
	NotifyNewPosts   bool  `json:"notify_new_posts"`
	NotifyReactions  bool  `json:"notify_reactions"`
}

// NotificationsRepository persists notifications and per-user delivery preferences.
type NotificationsRepository interface {
	CreateOrAggregate(ctx context.Context, n *Notification, maxPerUser int) (aggregated bool, err error)
	ListByUser(ctx context.Context, userID int64, limit int) ([]Notification, error)
	CountUnread(ctx context.Context, userID int64) (int, error)
	MarkRead(ctx context.Context, userID, id int64) error
	MarkAllRead(ctx context.Context, userID int64) error
	GetPrefs(ctx context.Context, userID int64) (NotificationPrefs, error)
	SavePrefs(ctx context.Context, prefs NotificationPrefs) error
}
