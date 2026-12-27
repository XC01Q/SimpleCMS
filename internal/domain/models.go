package domain

import "time"

// Setting represents a dynamic runtime configuration key-value pair.
type Setting struct {
	Key       string
	Value     string
	UpdatedAt time.Time
}

// User represents an administrator, operator, or registered user account.
type User struct {
	ID            int64
	Username      string
	DisplayName   string
	EmailEnc      string
	EmailHash     string
	PasswordHash  string
	Role          string
	AvatarID      string
	Bio           string
	Lang          string
	Theme         string
	Status        string
	PublicProfile bool
	LastSeenAt    *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Session represents an authenticated admin session with a bound CSRF token.
type Session struct {
	ID        string
	UserID    int64
	CSRFToken string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Media represents an uploaded asset and its optional Floyd-Steinberg dithered variant.
type Media struct {
	UploaderID   int64 `json:"-"`
	ID           string
	OriginalName string
	StoredName   string
	DitheredName string
	MimeType     string
	SizeBytes    int64
	Width        int
	Height       int
	CreatedAt    time.Time
}

// PostStatus enumerates publication states for a datalog post.
type PostStatus string

const (
	PostStatusDraft     PostStatus = "draft"
	PostStatusPublished PostStatus = "published"
	PostStatusScheduled PostStatus = "scheduled"
)

// Post represents a datalog entry authored in Markdown.
type Post struct {
	ID             int64
	Slug           string
	Title          string
	Summary        string
	BodyMD         string
	BodyHTML       string
	Status         PostStatus
	Tags           []string
	ReadingTimeMin int
	RevisionSHA    string
	PublishedAt    *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time

	// SEO fields
	SEOTitle         string
	SEODescription   string
	CanonicalURL     string
	OGImageID        string
	CoverImageID     string
	NoIndex          bool
	Lang             string
	TranslationGroup string
	Excerpt          string

	// Accounts & Moderation fields
	AuthorID          int64
	ModerationStatus  string
	ModeratorVerified bool
}

// PostFilter specifies query constraints when listing datalog posts.
type PostFilter struct {
	Status   PostStatus
	Tag      string
	Query    string
	Lang     string
	AuthorID int64
	Limit    int
	Offset   int
}

// PostRevision stores an immutable snapshot of a post edit.
type PostRevision struct {
	ID          int64
	PostID      int64
	RevisionSHA string
	Title       string
	BodyMD      string
	CreatedAt   time.Time
}

// ConstructStatus represents the health state of a tracked project/daemon.
type ConstructStatus string

const (
	ConstructStatusOnline   ConstructStatus = "online"
	ConstructStatusDegraded ConstructStatus = "degraded"
	ConstructStatusOffline  ConstructStatus = "offline"
	ConstructStatusSleeping ConstructStatus = "sleeping"
	ConstructStatusUnknown  ConstructStatus = "unknown"
)

// Construct represents a portfolio project or monitored service/daemon.
type Construct struct {
	ID             int64
	Slug           string
	Name           string
	Description    string
	StackTags      []string
	RepoURL        string
	LiveURL        string
	HealthcheckURL string
	Status         ConstructStatus
	LastLatencyMS  int
	LastCheckedAt  *time.Time
	IconMediaID    *string
	SortOrder      int
	CreatedAt      time.Time
	UpdatedAt      time.Time

	// SEO fields
	SEOTitle         string
	SEODescription   string
	OGImageID        string
	NoIndex          bool
	Lang             string
	TranslationGroup string

	// Accounts & Moderation fields
	AuthorID          int64
	PublishStatus     string
	ModeratorVerified bool
}

// ConstructHealthCheck records a single health probe sample for sparkline rendering.
type ConstructHealthCheck struct {
	ID          int64
	ConstructID int64
	Status      ConstructStatus
	LatencyMS   int
	StatusCode  int
	CheckedAt   time.Time
}

// AnalyticsEvent represents a single privacy-first page view event without raw IP storage.
type AnalyticsEvent struct {
	ID          int64
	Path        string
	VisitorHash string
	Referrer    string
	OS          string
	Browser     string
	IsUnique    bool
	CreatedAt   time.Time
}

// PathStat aggregates views for a specific route path.
type PathStat struct {
	Path   string
	Views  int64
	Unique int64
}

// NameCount represents a label-count pair for referrer, OS, or browser distributions.
type NameCount struct {
	Name  string
	Count int64
}

// DailyPoint represents aggregated traffic for a single UTC day.
type DailyPoint struct {
	Date   string
	Views  int64
	Unique int64
}

// AnalyticsSummary holds aggregated web analytics for a time window.
type AnalyticsSummary struct {
	TotalViews     int64
	UniqueVisitors int64
	TopPaths       []PathStat
	TopReferrers   []NameCount
	OSStats        []NameCount
	BrowserStats   []NameCount
	DailySeries    []DailyPoint
}

// AuditEntry records a security-sensitive administrative or CLI operation without storing secrets.
type AuditEntry struct {
	ID        int64
	Actor     string
	Action    string
	Target    string
	Status    string
	Detail    string
	CreatedAt time.Time
}

// Redirect defines an HTTP 301/302 redirect or 410 Gone rule.
type Redirect struct {
	ID        int64
	FromPath  string
	ToURL     string
	Code      int
	Hits      int64
	CreatedAt time.Time
	LastHitAt *time.Time
}

// NotFoundEntry aggregates 404 hits for broken link discovery without storing IP or User-Agent.
type NotFoundEntry struct {
	Path        string
	Hits        int64
	FirstSeen   time.Time
	LastSeen    time.Time
	RefererHost string
}

// IndexNowLog records a batch submission attempt to api.indexnow.org.
type IndexNowLog struct {
	ID         int64
	URLCount   int
	StatusCode int
	Result     string
	CreatedAt  time.Time
}

// SearchTrafficSummary aggregates organic search engine referrers and top landing paths.
type SearchTrafficSummary struct {
	TotalSearchViews int64
	SearchSharePct   float64
	Engines          []NameCount
	TopLandingPaths  []PathStat
}
