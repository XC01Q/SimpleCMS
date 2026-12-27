package comments

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/simplecms/simplecms/internal/accounts"
	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/turnstile"
)

// Settings keys owned by the comments module.
const (
	SettingPolicy                  = "comments_policy" // all_registered | verified_only | disabled
	SettingMaxDepth                = "comments_max_depth"
	SettingEditWindowMin           = "comments_edit_window_min"
	SettingMaxLength               = "comments_max_length"
	SettingPremodFirstN            = "comments_premod_first_n"
	SettingAutohideReports         = "comments_autohide_reports"
	SettingMinAccountAgeLinksHours = "comments_min_account_age_links_hours"
	SettingGuestEnabled            = "comments_guest_enabled"
	SettingMaxLinks                = "comments_max_links"
	SettingStopWords               = "comments_stop_words" // #nosec G101 -- database setting key name, not a secret
)

// Config holds parsed runtime settings for comments and anti-spam.
type Config struct {
	Policy                  string
	MaxDepth                int
	EditWindowMin           int
	MaxLength               int
	PremodFirstN            int
	AutohideReports         int
	MinAccountAgeLinksHours int
	GuestEnabled            bool
	MaxLinks                int
	StopWords               []string
}

// DefaultConfig returns safe defaults for comments.
func DefaultConfig() Config {
	return Config{
		Policy:                  domain.CommentPolicyAllRegistered,
		MaxDepth:                3,
		EditWindowMin:           15,
		MaxLength:               domain.MaxCommentBodyLen,
		PremodFirstN:            1,
		AutohideReports:         3,
		MinAccountAgeLinksHours: 24,
		GuestEnabled:            false,
		MaxLinks:                2,
	}
}

// LoadConfig parses settings map into Config.
func LoadConfig(settings map[string]string) Config {
	cfg := DefaultConfig()
	if settings == nil {
		return cfg
	}
	switch strings.ToLower(strings.TrimSpace(settings[SettingPolicy])) {
	case domain.CommentPolicyVerifiedOnly:
		cfg.Policy = domain.CommentPolicyVerifiedOnly
	case domain.CommentPolicyDisabled:
		cfg.Policy = domain.CommentPolicyDisabled
	case domain.CommentPolicyAllRegistered:
		cfg.Policy = domain.CommentPolicyAllRegistered
	}
	if v, err := strconv.Atoi(strings.TrimSpace(settings[SettingMaxDepth])); err == nil && v >= 1 && v <= 8 {
		cfg.MaxDepth = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(settings[SettingEditWindowMin])); err == nil && v >= 0 && v <= 1440 {
		cfg.EditWindowMin = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(settings[SettingMaxLength])); err == nil && v >= 50 && v <= domain.MaxCommentBodyHardLimit {
		cfg.MaxLength = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(settings[SettingPremodFirstN])); err == nil && v >= 0 && v <= 100 {
		cfg.PremodFirstN = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(settings[SettingAutohideReports])); err == nil && v >= 1 && v <= 100 {
		cfg.AutohideReports = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(settings[SettingMinAccountAgeLinksHours])); err == nil && v >= 0 && v <= 8760 {
		cfg.MinAccountAgeLinksHours = v
	}
	if strings.EqualFold(strings.TrimSpace(settings[SettingGuestEnabled]), "true") {
		cfg.GuestEnabled = true
	}
	if v, err := strconv.Atoi(strings.TrimSpace(settings[SettingMaxLinks])); err == nil && v >= 0 && v <= 50 {
		cfg.MaxLinks = v
	}
	if raw := strings.TrimSpace(settings[SettingStopWords]); raw != "" {
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == ';' }) {
			w := strings.ToLower(strings.TrimSpace(part))
			if w != "" {
				cfg.StopWords = append(cfg.StopWords, w)
			}
		}
	}
	return cfg
}

// CreateInput captures parameters to create a comment or reply.
type CreateInput struct {
	TargetType     string
	TargetID       int64
	ParentID       int64
	GuestName      string
	BodyMD         string
	Honeypot       string
	TurnstileToken string
}

// Service implements comment creation, threading, edits, soft-deletion, anti-spam, reporting, and admin controls.
type Service struct {
	repo       domain.CommentsRepository
	posts      domain.PostRepository
	constructs domain.ConstructRepository
	modRepo    domain.ModerationRepository
	authz      domain.Authorizer
	settings   domain.SettingsRepository
	audit      domain.AuditRepository
	turnstile  *turnstile.Service
	bus        *eventbus.Bus
	renderer   *CommentRenderer
	limiter    *accounts.AccountLimiter
	enabled    func() bool
	modEnabled func() bool
	conEnabled func() bool
}

// NewService constructs the comments Service.
func NewService(
	repo domain.CommentsRepository,
	posts domain.PostRepository,
	constructs domain.ConstructRepository,
	modRepo domain.ModerationRepository,
	authz domain.Authorizer,
	settings domain.SettingsRepository,
	audit domain.AuditRepository,
	ts *turnstile.Service,
	bus *eventbus.Bus,
	enabledFn func() bool,
	modEnabledFn func() bool,
	conEnabledFn func() bool,
) *Service {
	return &Service{
		repo:       repo,
		posts:      posts,
		constructs: constructs,
		modRepo:    modRepo,
		authz:      authz,
		settings:   settings,
		audit:      audit,
		turnstile:  ts,
		bus:        bus,
		renderer:   NewCommentRenderer(),
		limiter:    accounts.NewAccountLimiter(2*time.Second, 60*time.Second, 6),
		enabled:    enabledFn,
		modEnabled: modEnabledFn,
		conEnabled: conEnabledFn,
	}
}

func (s *Service) isEnabled() bool {
	return s != nil && (s.enabled == nil || s.enabled())
}

func (s *Service) isModerationEnabled() bool {
	return s != nil && s.modEnabled != nil && s.modEnabled()
}

func (s *Service) isConstructsEnabled() bool {
	return s != nil && (s.conEnabled == nil || s.conEnabled())
}

func (s *Service) LoadConfig(ctx context.Context) Config {
	if s.settings == nil {
		return DefaultConfig()
	}
	all, _ := s.settings.GetAll(ctx)
	return LoadConfig(all)
}

func (s *Service) validateTarget(ctx context.Context, targetType string, targetID int64) (ownerID int64, slug, title string, err error) {
	if targetID <= 0 {
		return 0, "", "", domain.ErrValidation
	}
	switch targetType {
	case domain.ModTargetPost:
		if s.posts == nil {
			return 0, "", "", domain.ErrNotFound
		}
		p, err := s.posts.GetByID(ctx, targetID)
		if err != nil || p.Status != domain.PostStatusPublished {
			return 0, "", "", domain.ErrNotFound
		}
		return p.AuthorID, p.Slug, p.Title, nil
	case domain.ModTargetProject:
		if !s.isConstructsEnabled() || s.constructs == nil {
			return 0, "", "", domain.ErrNotFound
		}
		c, err := s.constructs.GetByID(ctx, targetID)
		if err != nil || (c.PublishStatus != "" && c.PublishStatus != domain.PublishStatusPublished) {
			return 0, "", "", domain.ErrNotFound
		}
		return c.AuthorID, c.Slug, c.Name, nil
	default:
		return 0, "", "", fmt.Errorf("%w: invalid comment target type", domain.ErrValidation)
	}
}

// Create validates anti-spam, policy, nesting depth, Markdown sanitization, and creates a comment or reply.
func (s *Service) Create(ctx context.Context, r *http.Request, user *domain.User, in CreateInput) (*domain.Comment, error) {
	if !s.isEnabled() || s.repo == nil {
		return nil, domain.ErrNotFound
	}
	cfg := s.LoadConfig(ctx)
	if cfg.Policy == domain.CommentPolicyDisabled {
		return nil, fmt.Errorf("%w: commenting is disabled on this node", domain.ErrForbidden)
	}

	targetOwnerID, slug, title, err := s.validateTarget(ctx, in.TargetType, in.TargetID)
	if err != nil {
		return nil, err
	}
	if disabled, _ := s.repo.IsTargetDisabled(ctx, in.TargetType, in.TargetID); disabled {
		return nil, fmt.Errorf("%w: comments are disabled on this entry", domain.ErrForbidden)
	}

	// Honeypot & dual salted-IP/actor rate limit
	if strings.TrimSpace(in.Honeypot) != "" {
		return nil, fmt.Errorf("%w: spam trap triggered", domain.ErrValidation)
	}
	actorKey := "guest"
	if user != nil {
		actorKey = user.Username
	}
	if ok, _ := s.limiter.Check(r, actorKey); !ok {
		return nil, domain.ErrRateLimited
	}

	// Policy check: registered user vs guest
	isGuest := user == nil
	var guestName string
	if isGuest {
		if !cfg.GuestEnabled {
			return nil, domain.ErrUnauthorized
		}
		var gErr error
		guestName, gErr = domain.ValidateRequiredText("guest_name", in.GuestName, domain.MaxGuestNameLen)
		if gErr != nil {
			return nil, gErr
		}
		if utf8.RuneCountInString(guestName) < 2 {
			return nil, &domain.FieldValidationError{
				Field:   "guest_name",
				Code:    "invalid",
				Message: fmt.Sprintf("guest display name must be 2-%d characters", domain.MaxGuestNameLen),
			}
		}
		if s.turnstile == nil || !s.turnstile.HasKeys(ctx) {
			return nil, fmt.Errorf("%w: turnstile is required for guest comments", domain.ErrForbidden)
		}
		var reqHost string
		if r != nil {
			reqHost = strings.TrimSpace(r.Host)
			if h, _, splitErr := net.SplitHostPort(reqHost); splitErr == nil {
				reqHost = h
			}
		}
		if err := s.turnstile.Verify(ctx, in.TurnstileToken, auth.ClientIP(r), reqHost, "comment"); err != nil {
			s.limiter.RecordFailure(r, actorKey)
			return nil, domain.ErrForbidden
		}
	} else {
		if user.Status != "" && user.Status != domain.UserStatusActive {
			return nil, domain.ErrForbidden
		}
		if cfg.Policy == domain.CommentPolicyVerifiedOnly && user.EmailHash == "" &&
			(s.authz == nil || !s.authz.Can(ctx, user, rbac.PermCommentModerate, nil)) {
			return nil, fmt.Errorf("%w: verified account required to comment", domain.ErrForbidden)
		}
		if s.isModerationEnabled() && s.modRepo != nil {
			if act, err := s.modRepo.HasActiveMute(ctx, user.ID, time.Now().UTC()); err == nil && act != nil {
				return nil, fmt.Errorf("%w: muted (%s)", domain.ErrForbidden, act.Reason)
			}
		}
	}

	// Validate Markdown body length & anti-spam rules
	maxLen := effectiveCommentMaxLen(cfg.MaxLength)
	bodyMD, err := domain.ValidateRequiredText("body_md", in.BodyMD, maxLen)
	if err != nil {
		return nil, err
	}
	lowBody := strings.ToLower(bodyMD)
	for _, sw := range cfg.StopWords {
		if strings.Contains(lowBody, sw) {
			return nil, fmt.Errorf("%w: comment matches restricted term", domain.ErrValidation)
		}
	}

	linkCount := CountLinks(bodyMD)
	if linkCount > cfg.MaxLinks {
		return nil, fmt.Errorf("%w: too many links in comment (%d > %d)", domain.ErrValidation, linkCount, cfg.MaxLinks)
	}
	if linkCount > 0 && cfg.MinAccountAgeLinksHours > 0 {
		if isGuest {
			return nil, fmt.Errorf("%w: links require an established account", domain.ErrForbidden)
		}
		age := time.Since(user.CreatedAt)
		isMod := s.authz != nil && s.authz.Can(ctx, user, rbac.PermCommentModerate, nil)
		if !isMod && age < time.Duration(cfg.MinAccountAgeLinksHours)*time.Hour {
			return nil, fmt.Errorf("%w: account must be at least %dh old to post links", domain.ErrForbidden, cfg.MinAccountAgeLinksHours)
		}
	}

	bodyHash := NormalizeHash(bodyMD)
	if dup, _ := s.repo.HasDuplicateHash(ctx, in.TargetType, in.TargetID, bodyHash, time.Now().UTC().Add(-24*time.Hour)); dup {
		return nil, fmt.Errorf("%w: duplicate comment text detected", domain.ErrConflict)
	}

	// Thread depth enforcement
	depth := 0
	var parentPtr *int64
	var parentAuthorID int64
	if in.ParentID > 0 {
		parent, err := s.repo.GetByID(ctx, in.ParentID)
		if err != nil || parent.TargetType != in.TargetType || parent.TargetID != in.TargetID ||
			parent.Status == domain.CommentStatusHidden || parent.Status == domain.CommentStatusPending {
			return nil, domain.ErrNotFound
		}
		depth = parent.Depth + 1
		if depth >= cfg.MaxDepth {
			return nil, fmt.Errorf("%w: max reply depth (%d) reached", domain.ErrValidation, cfg.MaxDepth)
		}
		pID := parent.ID
		parentPtr = &pID
		if parent.AuthorID != nil {
			parentAuthorID = *parent.AuthorID
		}
	}

	rendered, err := s.renderer.Render(bodyMD)
	if err != nil {
		return nil, err
	}

	// Premoderation logic: guests always pending; new authors pending until N approved comments unless moderator
	status := domain.CommentStatusPublished
	if isGuest {
		status = domain.CommentStatusPending
	} else if cfg.PremodFirstN > 0 {
		isMod := s.authz != nil && s.authz.Can(ctx, user, rbac.PermCommentModerate, nil)
		if !isMod {
			approved, _ := s.repo.CountApprovedByAuthor(ctx, user.ID)
			if approved < cfg.PremodFirstN {
				status = domain.CommentStatusPending
			}
		}
	}

	c := &domain.Comment{
		TargetType: in.TargetType,
		TargetID:   in.TargetID,
		ParentID:   parentPtr,
		Depth:      depth,
		GuestName:  guestName,
		BodyMD:     bodyMD,
		BodyHTML:   rendered,
		BodyHash:   bodyHash,
		Status:     status,
	}
	var actorID int64
	var actorName string
	if user != nil {
		uid := user.ID
		c.AuthorID = &uid
		c.AuthorUsername = user.Username
		c.AuthorDisplay = user.DisplayName
		actorID = user.ID
		actorName = user.Username
	} else {
		actorName = c.GuestName
	}

	if err := s.repo.Create(ctx, c); err != nil {
		return nil, err
	}
	s.limiter.RecordFailure(r, actorKey) // Count towards burst rate throttle cleanly

	// Broadcast typed EventCommentCreated + SSE live comment stream when published
	if c.Status == domain.CommentStatusPublished && s.bus != nil {
		var postID int64
		if c.TargetType == domain.ModTargetPost {
			postID = c.TargetID
		}
		var parentIDVal int64
		if c.ParentID != nil {
			parentIDVal = *c.ParentID
		}
		excerpt := bodyMD
		if len([]rune(excerpt)) > 140 {
			excerpt = string([]rune(excerpt)[:140]) + "..."
		}
		eventbus.PublishTyped(s.bus, eventbus.EventCommentCreated, eventbus.CommentEventPayload{
			CommentID:      c.ID,
			PostID:         postID,
			TargetType:     c.TargetType,
			TargetID:       c.TargetID,
			ParentID:       parentIDVal,
			ParentAuthorID: parentAuthorID,
			TargetAuthorID: targetOwnerID,
			TargetSlug:     slug,
			TargetTitle:    title,
			AuthorID:       actorID,
			AuthorName:     actorName,
			Status:         c.Status,
			Excerpt:        excerpt,
		})
		s.bus.Publish(eventbus.Event{
			Topic:     fmt.Sprintf("comments:%s:%d", c.TargetType, c.TargetID),
			Type:      "comment",
			Timestamp: c.CreatedAt,
			Payload: map[string]any{
				"id":         c.ID,
				"author":     actorName,
				"parent_id":  parentIDVal,
				"depth":      c.Depth,
				"body_html":  c.BodyHTML,
				"created_at": c.CreatedAt.UTC().Format(time.RFC3339),
			},
		})
	}
	return c, nil
}

// ListThread returns top-level/threaded ordered public comments and total count for a post/project.
func (s *Service) ListThread(ctx context.Context, targetType string, targetID int64, sortOrder string, limit, offset int) ([]domain.Comment, int, error) {
	return s.ListThreadForViewer(ctx, nil, false, targetType, targetID, sortOrder, limit, offset)
}

// ListThreadForViewer returns visible comments for a viewer: published/deleted comments plus the viewer's
// own pending comments (or all pending comments when includeAllPending is true or viewer has comment.moderate).
// Public total count excludes pending comments.
func (s *Service) ListThreadForViewer(ctx context.Context, viewer *domain.User, includeAllPending bool, targetType string, targetID int64, sortOrder string, limit, offset int) ([]domain.Comment, int, error) {
	if !s.isEnabled() || s.repo == nil {
		return nil, 0, domain.ErrNotFound
	}
	filter := domain.CommentFilter{
		TargetType:        targetType,
		TargetID:          targetID,
		Sort:              sortOrder,
		Limit:             limit,
		Offset:            offset,
		IncludeAllPending: includeAllPending,
	}
	if viewer != nil {
		filter.ViewerAuthorID = viewer.ID
		if !filter.IncludeAllPending && s.authz != nil && s.authz.Can(ctx, viewer, rbac.PermCommentModerate, nil) {
			filter.IncludeAllPending = true
		}
	}
	return s.repo.List(ctx, filter)
}

// TargetURL returns a safe internal redirect path anchored at the target's comment thread.
func (s *Service) TargetURL(ctx context.Context, targetType string, targetID int64) string {
	switch targetType {
	case domain.ModTargetPost:
		if s.posts != nil && targetID > 0 {
			if p, err := s.posts.GetByID(ctx, targetID); err == nil && p != nil && isSafeCommentSlug(p.Slug) {
				return fmt.Sprintf("/datalogs/%s#comments-thread-post-%d", url.PathEscape(p.Slug), targetID)
			}
		}
		return "/datalogs"
	case domain.ModTargetProject:
		if s.constructs != nil && targetID > 0 {
			if _, err := s.constructs.GetByID(ctx, targetID); err == nil {
				return fmt.Sprintf("/constructs#construct-comments-%d", targetID)
			}
		}
		return "/constructs"
	default:
		return "/me"
	}
}

func effectiveCommentMaxLen(configured int) int {
	if configured <= 0 {
		return domain.MaxCommentBodyLen
	}
	if configured > domain.MaxCommentBodyHardLimit {
		return domain.MaxCommentBodyHardLimit
	}
	return configured
}

func isSafeCommentSlug(slug string) bool {
	if slug == "" || strings.Contains(slug, "..") {
		return false
	}
	for _, r := range slug {
		if r < 0x21 || r == 0x7f || r == '/' || r == '\\' || r == '?' || r == '#' || r == '%' {
			return false
		}
	}
	return true
}

// Edit updates a comment within edit_window_min (owner only, or moderator anytime) and sets edited_at.
func (s *Service) Edit(ctx context.Context, user *domain.User, commentID int64, newBodyMD string) (*domain.Comment, error) {
	if !s.isEnabled() || s.repo == nil {
		return nil, domain.ErrNotFound
	}
	if user == nil {
		return nil, domain.ErrUnauthorized
	}
	c, err := s.repo.GetByID(ctx, commentID)
	if err != nil {
		return nil, err
	}
	isMod := s.authz != nil && s.authz.Can(ctx, user, rbac.PermCommentModerate, nil)
	isOwner := c.AuthorID != nil && *c.AuthorID == user.ID
	if !isOwner && !isMod {
		return nil, domain.ErrNotFound
	}
	if c.Status == domain.CommentStatusDeleted {
		return nil, domain.ErrValidation
	}
	if !isMod {
		if user.Status != "" && user.Status != domain.UserStatusActive {
			return nil, domain.ErrForbidden
		}
		if s.isModerationEnabled() && s.modRepo != nil {
			if act, mErr := s.modRepo.HasActiveMute(ctx, user.ID, time.Now().UTC()); mErr == nil && act != nil {
				return nil, fmt.Errorf("%w: muted (%s)", domain.ErrForbidden, act.Reason)
			}
		}
		if disabled, _ := s.repo.IsTargetDisabled(ctx, c.TargetType, c.TargetID); disabled {
			return nil, fmt.Errorf("%w: comments are disabled on this entry", domain.ErrForbidden)
		}
	}
	cfg := s.LoadConfig(ctx)
	if !isMod && time.Since(c.CreatedAt) > time.Duration(cfg.EditWindowMin)*time.Minute {
		return nil, fmt.Errorf("%w: comment edit window (%dm) expired", domain.ErrForbidden, cfg.EditWindowMin)
	}

	maxLen := effectiveCommentMaxLen(cfg.MaxLength)
	bodyMD, err := domain.ValidateRequiredText("body_md", newBodyMD, maxLen)
	if err != nil {
		return nil, err
	}
	lowBody := strings.ToLower(bodyMD)
	for _, sw := range cfg.StopWords {
		if strings.Contains(lowBody, sw) {
			return nil, fmt.Errorf("%w: comment matches restricted term", domain.ErrValidation)
		}
	}
	linkCount := CountLinks(bodyMD)
	if linkCount > cfg.MaxLinks {
		return nil, fmt.Errorf("%w: too many links", domain.ErrValidation)
	}
	if linkCount > 0 && cfg.MinAccountAgeLinksHours > 0 && !isMod {
		if time.Since(user.CreatedAt) < time.Duration(cfg.MinAccountAgeLinksHours)*time.Hour {
			return nil, fmt.Errorf("%w: account must be at least %dh old to post links", domain.ErrForbidden, cfg.MinAccountAgeLinksHours)
		}
	}
	rendered, err := s.renderer.Render(bodyMD)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	c.BodyMD = bodyMD
	c.BodyHTML = rendered
	c.BodyHash = NormalizeHash(bodyMD)
	c.EditedAt = &now
	if err := s.repo.Update(ctx, c); err != nil {
		return nil, err
	}
	if c.Status == domain.CommentStatusPublished {
		s.refreshThread(c)
	}
	s.recordAudit(ctx, user.Username, "comments.edit", fmt.Sprintf("comment:%d", c.ID), "ok", "")
	return c, nil
}

// Refresh the visible thread without sending comment text or repeating notifications.
func (s *Service) refreshThread(c *domain.Comment) {
	if s.bus == nil {
		return
	}
	s.bus.Publish(eventbus.Event{Topic: fmt.Sprintf("comments:%s:%d", c.TargetType, c.TargetID), Type: "comment", Timestamp: time.Now().UTC(), Payload: map[string]any{"id": c.ID}})
}

// SoftDelete soft-deletes a comment (owner or moderator).
func (s *Service) SoftDelete(ctx context.Context, user *domain.User, commentID int64) error {
	if !s.isEnabled() || s.repo == nil {
		return domain.ErrNotFound
	}
	if user == nil {
		return domain.ErrUnauthorized
	}
	c, err := s.repo.GetByID(ctx, commentID)
	if err != nil {
		return err
	}
	isMod := s.authz != nil && s.authz.Can(ctx, user, rbac.PermCommentModerate, nil)
	isOwner := c.AuthorID != nil && *c.AuthorID == user.ID
	if !isOwner && !isMod {
		return domain.ErrNotFound
	}
	if err := s.repo.SoftDelete(ctx, commentID); err != nil {
		return err
	}
	if c.Status == domain.CommentStatusPublished {
		s.refreshThread(c)
	}
	s.recordAudit(ctx, user.Username, "comments.delete", fmt.Sprintf("comment:%d", commentID), "ok", "")
	return nil
}

// Report files a complaint on a comment, forwards to moderation via report.created if enabled, and auto-hides on threshold.
func (s *Service) Report(ctx context.Context, user *domain.User, commentID int64, reasonCode, details string) (autoHidden bool, err error) {
	if !s.isEnabled() || s.repo == nil {
		return false, domain.ErrNotFound
	}
	if user == nil {
		return false, domain.ErrUnauthorized
	}
	c, err := s.repo.GetByID(ctx, commentID)
	if err != nil {
		return false, err
	}
	cfg := s.LoadConfig(ctx)
	reason := strings.ToLower(strings.TrimSpace(reasonCode))
	if reason == "" {
		reason = "other"
	}
	det, err := domain.ValidateOptionalText("details", details, domain.MaxReportDetailsLen)
	if err != nil {
		return false, err
	}

	if s.isModerationEnabled() && s.bus != nil {
		// Record local dedup row first (unique index on (comment_id, reporter_id)) to block repeat report floods.
		if err := s.repo.CreateLocalReport(ctx, &domain.CommentReport{
			CommentID:  c.ID,
			ReporterID: user.ID,
			ReasonCode: reason,
			Details:    det,
		}); err != nil {
			return false, err
		}
		_, hidden, err := s.repo.IncrementReportAndAutoHide(ctx, commentID, cfg.AutohideReports)
		if err != nil {
			return false, err
		}
		eventbus.PublishTyped(s.bus, eventbus.EventReportCreated, eventbus.ReportEventPayload{
			TargetType:  domain.ModTargetComment,
			TargetID:    c.ID,
			TargetLabel: fmt.Sprintf("comment #%d by @%s", c.ID, c.AuthorUsername),
			ReporterID:  user.ID,
			ReasonCode:  reason,
			Details:     det,
		})
		s.recordAudit(ctx, user.Username, "comments.report", fmt.Sprintf("comment:%d", c.ID), "ok", reason)
		return hidden, nil
	}

	if err := s.repo.CreateLocalReport(ctx, &domain.CommentReport{
		CommentID:  c.ID,
		ReporterID: user.ID,
		ReasonCode: reason,
		Details:    det,
	}); err != nil {
		return false, err
	}
	_, hidden, err := s.repo.IncrementReportAndAutoHide(ctx, commentID, cfg.AutohideReports)
	if err != nil {
		return false, err
	}
	s.recordAudit(ctx, user.Username, "comments.report", fmt.Sprintf("comment:%d", c.ID), "ok", reason)
	return hidden, nil
}

// AdminList returns all comments (including pending/hidden) for moderator/admin control center.
func (s *Service) AdminList(ctx context.Context, actor *domain.User, status string, limit int) ([]domain.Comment, error) {
	if !s.isEnabled() || s.repo == nil {
		return nil, domain.ErrNotFound
	}
	if s.authz != nil && !s.authz.Can(ctx, actor, rbac.PermCommentModerate, nil) {
		return nil, domain.ErrForbidden
	}
	if status == "" {
		// Fetch published + pending + hidden
		var all []domain.Comment
		for _, st := range []string{domain.CommentStatusPending, domain.CommentStatusPublished, domain.CommentStatusHidden} {
			part, _, _ := s.repo.List(ctx, domain.CommentFilter{Status: st, Limit: limit})
			all = append(all, part...)
		}
		return all, nil
	}
	list, _, err := s.repo.List(ctx, domain.CommentFilter{Status: status, Limit: limit})
	return list, err
}

// AdminSetStatus updates comment status ("published", "hidden", "pending").
func (s *Service) AdminSetStatus(ctx context.Context, actor *domain.User, commentID int64, status string) error {
	if !s.isEnabled() || s.repo == nil {
		return domain.ErrNotFound
	}
	if s.authz != nil && !s.authz.Can(ctx, actor, rbac.PermCommentModerate, nil) {
		return domain.ErrForbidden
	}
	switch status {
	case domain.CommentStatusPublished, domain.CommentStatusHidden, domain.CommentStatusPending:
	default:
		return domain.ErrValidation
	}
	c, err := s.repo.GetByID(ctx, commentID)
	if err != nil {
		return err
	}
	if c.Status == domain.CommentStatusDeleted {
		return domain.ErrValidation
	}
	wasPublic := c.Status == domain.CommentStatusPublished
	c.Status = status
	if err := s.repo.Update(ctx, c); err != nil {
		return err
	}
	if wasPublic != (status == domain.CommentStatusPublished) {
		s.refreshThread(c)
	}
	var actorName string
	if actor != nil {
		actorName = actor.Username
	}
	s.recordAudit(ctx, actorName, "comments.status_"+status, fmt.Sprintf("comment:%d", commentID), "ok", "")
	return nil
}

// ListLocalReports lists local fallback reports for admins/moderators when moderation module is disabled.
func (s *Service) ListLocalReports(ctx context.Context, actor *domain.User) ([]domain.CommentReport, error) {
	if !s.isEnabled() || s.repo == nil {
		return nil, domain.ErrNotFound
	}
	if s.authz != nil && !s.authz.Can(ctx, actor, rbac.PermCommentModerate, nil) {
		return nil, domain.ErrForbidden
	}
	return s.repo.ListLocalReports(ctx, 50)
}

// ResolveLocalReport marks a local fallback comment report resolved.
func (s *Service) ResolveLocalReport(ctx context.Context, actor *domain.User, id int64) error {
	if !s.isEnabled() || s.repo == nil {
		return domain.ErrNotFound
	}
	if s.authz != nil && !s.authz.Can(ctx, actor, rbac.PermCommentModerate, nil) {
		return domain.ErrForbidden
	}
	return s.repo.ResolveLocalReport(ctx, id)
}

// SetTargetDisabled toggles comments on/off for a specific post or project.
func (s *Service) SetTargetDisabled(ctx context.Context, actor *domain.User, targetType string, targetID int64, disabled bool) error {
	if !s.isEnabled() || s.repo == nil {
		return domain.ErrNotFound
	}
	if s.authz != nil && !s.authz.Can(ctx, actor, rbac.PermCommentModerate, nil) {
		return domain.ErrForbidden
	}
	return s.repo.SetTargetDisabled(ctx, targetType, targetID, disabled)
}

// IsTargetDisabled reports whether comments are locked on targetType/targetID.
func (s *Service) IsTargetDisabled(ctx context.Context, targetType string, targetID int64) bool {
	if !s.isEnabled() || s.repo == nil {
		return true
	}
	dis, _ := s.repo.IsTargetDisabled(ctx, targetType, targetID)
	return dis
}

// HandleReactionDelta syncs comments.likes_count when a comment receives a non-dislike reaction.
func (s *Service) HandleReactionDelta(ctx context.Context, ev eventbus.ReactionEventPayload) {
	if !s.isEnabled() || s.repo == nil || ev.TargetType != domain.ModTargetComment || ev.Kind == domain.ReactionDislike || ev.Delta == 0 {
		return
	}
	_ = s.repo.IncrementLikesCount(ctx, ev.TargetID, ev.Delta)
}

// EngagementStats returns top commented/liked posts for analytics.
func (s *Service) EngagementStats(ctx context.Context, limit int) ([]domain.EngagementStat, error) {
	if !s.isEnabled() || s.repo == nil {
		return nil, nil
	}
	return s.repo.ListEngagementStats(ctx, limit)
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

var _ = errors.Is
