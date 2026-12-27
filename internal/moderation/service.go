package moderation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/rbac"
)

// ErrMuted indicates an account has an active moderation mute preventing new submissions or reports.
var ErrMuted = errors.New("account is temporarily muted from submitting content")

// Uploaded filenames use the media UUID, optionally followed by _dither.
var localMediaRef = regexp.MustCompile(`(?i)/media/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})(?:_dither)?[.](?:jpg|png|gif)`)

func (s *Service) checkAuthorMedia(ctx context.Context, userID int64, id, previous string) error {
	id = strings.TrimSpace(id)
	if id == "" || id == previous {
		return nil
	}
	if s.media == nil || userID <= 0 {
		return domain.ErrForbidden
	}
	m, err := s.media.GetByID(ctx, id)
	if err != nil {
		return domain.ErrForbidden
	}
	if m.UploaderID == userID {
		return nil
	}
	public, err := s.media.IsMediaPubliclyAccessible(ctx, id)
	if err != nil || !public {
		return domain.ErrForbidden
	}
	return nil
}

func (s *Service) checkPostMedia(ctx context.Context, userID int64, in AuthorPostInput, previous domain.Post) error {
	if err := s.checkAuthorMedia(ctx, userID, in.OGImageID, previous.OGImageID); err != nil {
		return err
	}
	if err := s.checkAuthorMedia(ctx, userID, in.CoverImageID, previous.CoverImageID); err != nil {
		return err
	}
	seen := make(map[string]bool)
	for _, ref := range localMediaRef.FindAllStringSubmatch(previous.BodyMD, -1) {
		seen[strings.ToLower(ref[1])] = true
	}
	for _, ref := range localMediaRef.FindAllStringSubmatch(in.BodyMD, -1) {
		id := strings.ToLower(ref[1])
		if !seen[id] {
			if err := s.checkAuthorMedia(ctx, userID, id, ""); err != nil {
				return err
			}
			seen[id] = true
		}
	}
	return nil
}

// AuthorPostInput contains fields editable by an author in the /me portal.
type AuthorPostInput struct {
	ID             int64
	Slug           string
	Title          string
	Summary        string
	BodyMD         string
	Tags           []string
	SEOTitle       string
	SEODescription string
	OGImageID      string
	CoverImageID   string
	PublishDirect  bool
}

// AuthorProjectInput contains construct fields editable by an author in the /me portal.
type AuthorProjectInput struct {
	ID             int64
	Slug           string
	Name           string
	Description    string
	StackTags      []string
	RepoURL        string
	LiveURL        string
	SEOTitle       string
	SEODescription string
	OGImageID      string
	PublishDirect  bool
}

type submissionMeta struct {
	RepoURL        string `json:"repo_url,omitempty"`
	LiveURL        string `json:"live_url,omitempty"`
	SEOTitle       string `json:"seo_title,omitempty"`
	SEODescription string `json:"seo_description,omitempty"`
	OGImageID      string `json:"og_image_id,omitempty"`
	CoverImageID   string `json:"cover_image_id,omitempty"`
}

type actionUserSnapshot struct {
	PrevStatus string `json:"prev_status"`
}

type actionPostSnapshot struct {
	Deleted bool        `json:"deleted,omitempty"`
	Post    domain.Post `json:"post"`
}

type actionConstructSnapshot struct {
	Deleted   bool             `json:"deleted,omitempty"`
	Construct domain.Construct `json:"construct"`
}

// Service implements moderation lifecycle, queue review, auto-trust promotion, reports, and reversible actions.
type Service struct {
	repo          domain.ModerationRepository
	posts         *cms.PostService
	constructs    *cms.ConstructService
	media         *cms.MediaService
	mdRenderer    *cms.MarkdownRenderer
	accounts      domain.AccountsRepository
	adminSessions domain.SessionRepository
	rbacSvc       *rbac.Service
	authz         domain.Authorizer
	settings      domain.SettingsRepository
	audit         domain.AuditRepository
	bus           *eventbus.Bus
	enabled       func() bool
	onPublish     func(context.Context, *domain.Post)
}

// SetAdminSessionRepo attaches the admin session store so banning a user revokes active admin sessions.
func (s *Service) SetAdminSessionRepo(repo domain.SessionRepository) {
	s.adminSessions = repo
}

// NewService constructs the moderation Service.
func NewService(
	repo domain.ModerationRepository,
	posts *cms.PostService,
	constructs *cms.ConstructService,
	media *cms.MediaService,
	accountsRepo domain.AccountsRepository,
	rbacSvc *rbac.Service,
	authz domain.Authorizer,
	settings domain.SettingsRepository,
	audit domain.AuditRepository,
	bus *eventbus.Bus,
	enabledFn func() bool,
) *Service {
	return &Service{
		repo:       repo,
		posts:      posts,
		constructs: constructs,
		media:      media,
		mdRenderer: cms.NewMarkdownRenderer(),
		accounts:   accountsRepo,
		rbacSvc:    rbacSvc,
		authz:      authz,
		settings:   settings,
		audit:      audit,
		bus:        bus,
		enabled:    enabledFn,
	}
}

// SetOnPublish registers an optional hook invoked when a post is approved and published.
func (s *Service) SetOnPublish(fn func(context.Context, *domain.Post)) {
	s.onPublish = fn
}

func (s *Service) isEnabled() bool {
	return s != nil && (s.enabled == nil || s.enabled())
}

func (s *Service) can(ctx context.Context, user *domain.User, perm string, res *domain.Resource) bool {
	if s.authz != nil {
		return s.authz.Can(ctx, user, perm, res)
	}
	if s.rbacSvc != nil {
		return s.rbacSvc.Can(ctx, user, perm, res)
	}
	return false
}

func (s *Service) checkNotMuted(ctx context.Context, user *domain.User) error {
	if user == nil || s.repo == nil {
		return nil
	}
	if act, err := s.repo.HasActiveMute(ctx, user.ID, time.Now().UTC()); err == nil && act != nil {
		return fmt.Errorf("%w: %s", ErrMuted, act.Reason)
	}
	return nil
}

func (s *Service) loadConfig(ctx context.Context) AutoCheckConfig {
	if s.settings == nil {
		return DefaultAutoCheckConfig()
	}
	all, _ := s.settings.GetAll(ctx)
	return LoadAutoCheckConfig(all)
}

func (s *Service) mediaDir() string {
	if s.media == nil {
		return ""
	}
	return s.media.MediaDir()
}

// CountPending returns pending submission count + open reports count (0 when module disabled).
func (s *Service) CountPending(ctx context.Context) int {
	if !s.isEnabled() || s.repo == nil {
		return 0
	}
	subs, _ := s.repo.CountPendingSubmissions(ctx)
	reps, _ := s.repo.CountOpenReports(ctx)
	return subs + reps
}

// CountOpenReports returns the total number of open moderation reports (0 when module disabled).
func (s *Service) CountOpenReports(ctx context.Context) (int, error) {
	if !s.isEnabled() || s.repo == nil {
		return 0, nil
	}
	return s.repo.CountOpenReports(ctx)
}

// ListMyPosts returns all posts authored by user.
func (s *Service) ListMyPosts(ctx context.Context, user *domain.User) ([]domain.Post, error) {
	if !s.isEnabled() || user == nil || s.posts == nil {
		return nil, nil
	}
	return s.posts.List(ctx, domain.PostFilter{AuthorID: user.ID, Limit: 200})
}

// ListMyProjects returns all constructs authored by user.
func (s *Service) ListMyProjects(ctx context.Context, user *domain.User) ([]domain.Construct, error) {
	if !s.isEnabled() || user == nil || s.constructs == nil {
		return nil, nil
	}
	return s.constructs.ListByAuthor(ctx, user.ID)
}

// ListMySubmissions returns submission history with moderator feedback for user.
func (s *Service) ListMySubmissions(ctx context.Context, user *domain.User) ([]domain.ModerationSubmission, error) {
	if !s.isEnabled() || user == nil || s.repo == nil {
		return nil, nil
	}
	return s.repo.ListSubmissionsByAuthor(ctx, user.ID)
}

// ListActiveWarningsForUser returns active warnings/mutes shown inside /me.
func (s *Service) ListActiveWarningsForUser(ctx context.Context, userID int64) ([]domain.ModerationAction, error) {
	if !s.isEnabled() || userID <= 0 || s.repo == nil {
		return nil, nil
	}
	return s.repo.ListActiveWarningsForUser(ctx, userID)
}

// SaveAuthorPost creates or updates an author's post. Editing a published post without post.publish_direct stages a pending revision while keeping the live article unchanged.
func (s *Service) SaveAuthorPost(ctx context.Context, user *domain.User, in AuthorPostInput) (*domain.Post, *domain.ModerationSubmission, error) {
	if !s.isEnabled() {
		return nil, nil, domain.ErrNotFound
	}
	if user == nil || !s.can(ctx, user, rbac.PermPostSubmit, nil) {
		return nil, nil, domain.ErrForbidden
	}
	if err := s.checkNotMuted(ctx, user); err != nil {
		return nil, nil, err
	}
	if in.PublishDirect && !s.can(ctx, user, rbac.PermPostPublishDirect, nil) {
		return nil, nil, domain.ErrForbidden
	}

	title, err := domain.ValidateRequiredText("title", in.Title, domain.MaxPostTitleLen)
	if err != nil {
		return nil, nil, err
	}
	slug, err := domain.ValidateOptionalText("slug", in.Slug, domain.MaxPostSlugLen)
	if err != nil {
		return nil, nil, err
	}
	if slug != "" {
		slug, err = domain.ValidateRequiredText("slug", cms.Slugify(slug), domain.MaxPostSlugLen)
		if err != nil {
			return nil, nil, err
		}
	}
	summary, err := domain.ValidateOptionalText("summary", in.Summary, domain.MaxPostSummaryLen)
	if err != nil {
		return nil, nil, err
	}
	bodyMD, err := domain.ValidateOptionalText("body_md", in.BodyMD, domain.MaxPostBodyLen)
	if err != nil {
		return nil, nil, err
	}
	var cleanTags []string
	if len(in.Tags) > 0 {
		cleanTags = make([]string, 0, len(in.Tags))
		for _, rawTag := range in.Tags {
			tag, tErr := domain.ValidateOptionalText("tag", rawTag, domain.MaxPostTagLen)
			if tErr != nil {
				return nil, nil, tErr
			}
			if tag == "" {
				continue
			}
			cleanTags = append(cleanTags, tag)
		}
		if len(cleanTags) > domain.MaxPostTagsCount {
			return nil, nil, &domain.FieldValidationError{
				Field:  "tags",
				Code:   "too_many",
				Max:    domain.MaxPostTagsCount,
				Actual: len(cleanTags),
			}
		}
	}
	seoTitle, err := domain.ValidateOptionalText("seo_title", in.SEOTitle, domain.MaxSEOTitleLen)
	if err != nil {
		return nil, nil, err
	}
	seoDesc, err := domain.ValidateOptionalText("seo_description", in.SEODescription, domain.MaxSEODescriptionLen)
	if err != nil {
		return nil, nil, err
	}
	in.Title = title
	in.Slug = slug
	in.Summary = summary
	in.BodyMD = bodyMD
	in.Tags = cleanTags
	in.SEOTitle = seoTitle
	in.SEODescription = seoDesc

	if in.ID > 0 {
		existing, err := s.posts.GetByID(ctx, in.ID)
		if err != nil {
			return nil, nil, err
		}
		if existing.AuthorID != user.ID && !s.can(ctx, user, rbac.PermPostPublishDirect, &domain.Resource{Type: domain.ModTargetPost, ID: existing.ID, OwnerID: existing.AuthorID}) {
			return nil, nil, domain.ErrNotFound
		}

		if err := s.checkPostMedia(ctx, user.ID, in, *existing); err != nil {
			return nil, nil, err
		}
		// Live published post edited by an ordinary author -> keep live post intact and stage revision.
		if existing.Status == domain.PostStatusPublished && !s.can(ctx, user, rbac.PermPostPublishDirect, nil) {
			return s.stagePostRevision(ctx, user, existing, in)
		}

		existing.Title = title
		if strings.TrimSpace(in.Slug) != "" {
			existing.Slug = in.Slug
		}
		existing.Summary = in.Summary
		existing.BodyMD = in.BodyMD
		existing.Tags = in.Tags
		existing.SEOTitle = strings.TrimSpace(in.SEOTitle)
		existing.SEODescription = strings.TrimSpace(in.SEODescription)
		existing.OGImageID = strings.TrimSpace(in.OGImageID)
		existing.CoverImageID = strings.TrimSpace(in.CoverImageID)
		if in.PublishDirect {
			existing.Status = domain.PostStatusPublished
			existing.ModerationStatus = domain.ModStatusApproved
		} else {
			existing.Status = domain.PostStatusDraft
			if existing.ModerationStatus == "" || existing.ModerationStatus == domain.ModStatusChangesRequested || existing.ModerationStatus == domain.ModStatusRejected {
				existing.ModerationStatus = domain.ModStatusDraft
			}
		}
		if err := s.posts.Update(ctx, existing); err != nil {
			return nil, nil, err
		}
		if existing.Status == domain.PostStatusPublished && s.onPublish != nil {
			s.onPublish(ctx, existing)
		}
		return existing, nil, nil
	}

	if err := s.checkPostMedia(ctx, user.ID, in, domain.Post{}); err != nil {
		return nil, nil, err
	}
	post := &domain.Post{
		Slug:             in.Slug,
		Title:            title,
		Summary:          in.Summary,
		BodyMD:           in.BodyMD,
		Tags:             in.Tags,
		SEOTitle:         strings.TrimSpace(in.SEOTitle),
		SEODescription:   strings.TrimSpace(in.SEODescription),
		OGImageID:        strings.TrimSpace(in.OGImageID),
		CoverImageID:     strings.TrimSpace(in.CoverImageID),
		AuthorID:         user.ID,
		Status:           domain.PostStatusDraft,
		ModerationStatus: domain.ModStatusDraft,
	}
	if in.PublishDirect {
		post.Status = domain.PostStatusPublished
		post.ModerationStatus = domain.ModStatusApproved
	}
	if err := s.posts.Create(ctx, post); err != nil {
		return nil, nil, err
	}
	if post.Status == domain.PostStatusPublished && s.onPublish != nil {
		s.onPublish(ctx, post)
	}
	return post, nil, nil
}

func (s *Service) stagePostRevision(ctx context.Context, user *domain.User, existing *domain.Post, in AuthorPostInput) (*domain.Post, *domain.ModerationSubmission, error) {
	cfg := s.loadConfig(ctx)
	flags := RunAutoChecks(ctx, cfg, s.mdRenderer, s.mediaDir(), s.media, s.repo, AutoCheckInput{
		TargetType: domain.ModTargetPost,
		TargetID:   existing.ID,
		Title:      in.Title,
		Summary:    in.Summary,
		BodyMD:     in.BodyMD,
		OGImageID:  in.OGImageID,
	})
	metaBytes, _ := json.Marshal(submissionMeta{
		SEOTitle:       strings.TrimSpace(in.SEOTitle),
		SEODescription: strings.TrimSpace(in.SEODescription),
		OGImageID:      strings.TrimSpace(in.OGImageID),
		CoverImageID:   strings.TrimSpace(in.CoverImageID),
	})
	slug := existing.Slug
	if sTrim := strings.TrimSpace(in.Slug); sTrim != "" {
		slug = cms.Slugify(sTrim)
	}

	sub := &domain.ModerationSubmission{
		TargetType:      domain.ModTargetPost,
		TargetID:        existing.ID,
		AuthorID:        user.ID,
		Status:          domain.ModStatusPending,
		IsRevision:      true,
		ProposedTitle:   strings.TrimSpace(in.Title),
		ProposedSlug:    slug,
		ProposedSummary: strings.TrimSpace(in.Summary),
		ProposedBodyMD:  in.BodyMD,
		ProposedTags:    strings.Join(in.Tags, ", "),
		ProposedMeta:    string(metaBytes),
		PreviousTitle:   existing.Title,
		PreviousBodyMD:  existing.BodyMD,
		ContentHash:     NormalizeContentHash(in.Title, in.BodyMD),
		Flags:           flags,
		SubmittedAt:     time.Now().UTC(),
	}
	if err := s.upsertSubmission(ctx, sub); err != nil {
		return nil, nil, err
	}
	s.recordAudit(ctx, user.Username, "moderation.revision_submitted", fmt.Sprintf("post:%d", existing.ID), "ok", "")
	s.publishModEvent(eventbus.EventPostSubmitted, sub, "")
	return existing, sub, nil
}

// SubmitPostForReview moves an author's unpublished post draft into the pending moderation queue.
func (s *Service) SubmitPostForReview(ctx context.Context, user *domain.User, postID int64) (*domain.ModerationSubmission, error) {
	if !s.isEnabled() {
		return nil, domain.ErrNotFound
	}
	if user == nil || !s.can(ctx, user, rbac.PermPostSubmit, nil) {
		return nil, domain.ErrForbidden
	}
	if err := s.checkNotMuted(ctx, user); err != nil {
		return nil, err
	}

	post, err := s.posts.GetByID(ctx, postID)
	if err != nil {
		return nil, err
	}
	if post.AuthorID != user.ID {
		return nil, domain.ErrNotFound
	}

	cfg := s.loadConfig(ctx)
	flags := RunAutoChecks(ctx, cfg, s.mdRenderer, s.mediaDir(), s.media, s.repo, AutoCheckInput{
		TargetType: domain.ModTargetPost,
		TargetID:   post.ID,
		Title:      post.Title,
		Summary:    post.Summary,
		BodyMD:     post.BodyMD,
		OGImageID:  post.OGImageID,
	})
	metaBytes, _ := json.Marshal(submissionMeta{
		SEOTitle:       post.SEOTitle,
		SEODescription: post.SEODescription,
		OGImageID:      post.OGImageID,
		CoverImageID:   post.CoverImageID,
	})

	sub := &domain.ModerationSubmission{
		TargetType:      domain.ModTargetPost,
		TargetID:        post.ID,
		AuthorID:        user.ID,
		Status:          domain.ModStatusPending,
		IsRevision:      post.Status == domain.PostStatusPublished,
		ProposedTitle:   post.Title,
		ProposedSlug:    post.Slug,
		ProposedSummary: post.Summary,
		ProposedBodyMD:  post.BodyMD,
		ProposedTags:    strings.Join(post.Tags, ", "),
		ProposedMeta:    string(metaBytes),
		PreviousTitle:   post.Title,
		PreviousBodyMD:  post.BodyMD,
		ContentHash:     NormalizeContentHash(post.Title, post.BodyMD),
		Flags:           flags,
		SubmittedAt:     time.Now().UTC(),
	}
	if err := s.upsertSubmission(ctx, sub); err != nil {
		return nil, err
	}
	if post.Status != domain.PostStatusPublished {
		_ = s.repo.SetPostModerationState(ctx, post.ID, domain.ModStatusPending, false, 0)
	}
	s.recordAudit(ctx, user.Username, "moderation.post_submitted", fmt.Sprintf("post:%d", post.ID), "ok", "")
	s.publishModEvent(eventbus.EventPostSubmitted, sub, "")
	return sub, nil
}

// WithdrawPost withdraws an author's active pending post submission back to draft.
func (s *Service) WithdrawPost(ctx context.Context, user *domain.User, postID int64) error {
	if !s.isEnabled() {
		return domain.ErrNotFound
	}
	if user == nil || !s.can(ctx, user, rbac.PermPostSubmit, nil) {
		return domain.ErrForbidden
	}
	post, err := s.posts.GetByID(ctx, postID)
	if err != nil {
		return err
	}
	if post.AuthorID != user.ID {
		return domain.ErrNotFound
	}
	active, err := s.repo.GetActiveSubmissionForTarget(ctx, domain.ModTargetPost, postID)
	if err == nil && active != nil {
		active.Status = domain.ModStatusWithdrawn
		if uErr := s.repo.UpdateSubmission(ctx, active); uErr != nil {
			return uErr
		}
	}
	if post.Status != domain.PostStatusPublished {
		_ = s.repo.SetPostModerationState(ctx, post.ID, domain.ModStatusDraft, post.ModeratorVerified, 0)
	}
	s.recordAudit(ctx, user.Username, "moderation.post_withdrawn", fmt.Sprintf("post:%d", post.ID), "ok", "")
	return nil
}

// SaveAuthorProject creates or updates an author's project/construct submission.
func (s *Service) SaveAuthorProject(ctx context.Context, user *domain.User, in AuthorProjectInput) (*domain.Construct, *domain.ModerationSubmission, error) {
	if !s.isEnabled() || s.constructs == nil {
		return nil, nil, domain.ErrNotFound
	}
	if user == nil || !s.can(ctx, user, rbac.PermProjectSubmit, nil) {
		return nil, nil, domain.ErrForbidden
	}
	if err := s.checkNotMuted(ctx, user); err != nil {
		return nil, nil, err
	}
	if in.PublishDirect && !s.can(ctx, user, rbac.PermProjectPublishDirect, nil) {
		return nil, nil, domain.ErrForbidden
	}

	name, err := domain.ValidateRequiredText("name", in.Name, domain.MaxConstructNameLen)
	if err != nil {
		return nil, nil, err
	}
	slug, err := domain.ValidateOptionalText("slug", in.Slug, domain.MaxConstructSlugLen)
	if err != nil {
		return nil, nil, err
	}
	if slug != "" {
		slug, err = domain.ValidateRequiredText("slug", cms.Slugify(slug), domain.MaxConstructSlugLen)
		if err != nil {
			return nil, nil, err
		}
	}
	desc, err := domain.ValidateOptionalText("description", in.Description, domain.MaxConstructDescLen)
	if err != nil {
		return nil, nil, err
	}
	repoURL, err := domain.ValidateOptionalText("repo_url", in.RepoURL, domain.MaxConstructURLLen)
	if err != nil {
		return nil, nil, err
	}
	liveURL, err := domain.ValidateOptionalText("live_url", in.LiveURL, domain.MaxConstructURLLen)
	if err != nil {
		return nil, nil, err
	}
	seoTitle, err := domain.ValidateOptionalText("seo_title", in.SEOTitle, domain.MaxSEOTitleLen)
	if err != nil {
		return nil, nil, err
	}
	seoDesc, err := domain.ValidateOptionalText("seo_description", in.SEODescription, domain.MaxSEODescriptionLen)
	if err != nil {
		return nil, nil, err
	}
	in.Name = name
	in.Slug = slug
	in.Description = desc
	in.RepoURL = repoURL
	in.LiveURL = liveURL
	in.SEOTitle = seoTitle
	in.SEODescription = seoDesc

	if in.ID > 0 {
		existing, err := s.constructs.GetByID(ctx, in.ID)
		if err != nil {
			return nil, nil, err
		}
		if existing.AuthorID != user.ID && !s.can(ctx, user, rbac.PermProjectPublishDirect, &domain.Resource{Type: domain.ModTargetProject, ID: existing.ID, OwnerID: existing.AuthorID}) {
			return nil, nil, domain.ErrNotFound
		}
		if err := s.checkAuthorMedia(ctx, user.ID, in.OGImageID, existing.OGImageID); err != nil {
			return nil, nil, err
		}
		if existing.PublishStatus == domain.PublishStatusPublished && !s.can(ctx, user, rbac.PermProjectPublishDirect, nil) {
			return s.stageProjectRevision(ctx, user, existing, in)
		}

		existing.Name = name
		if strings.TrimSpace(in.Slug) != "" {
			existing.Slug = in.Slug
		}
		existing.Description = in.Description
		existing.StackTags = in.StackTags
		existing.RepoURL = strings.TrimSpace(in.RepoURL)
		existing.LiveURL = strings.TrimSpace(in.LiveURL)
		existing.SEOTitle = strings.TrimSpace(in.SEOTitle)
		existing.SEODescription = strings.TrimSpace(in.SEODescription)
		existing.OGImageID = strings.TrimSpace(in.OGImageID)
		if in.PublishDirect {
			existing.PublishStatus = domain.PublishStatusPublished
		} else {
			existing.PublishStatus = domain.PublishStatusDraft
		}
		if err := s.constructs.Update(ctx, existing); err != nil {
			return nil, nil, err
		}
		return existing, nil, nil
	}

	if err := s.checkAuthorMedia(ctx, user.ID, in.OGImageID, ""); err != nil {
		return nil, nil, err
	}
	c := &domain.Construct{
		Slug:           in.Slug,
		Name:           name,
		Description:    in.Description,
		StackTags:      in.StackTags,
		RepoURL:        strings.TrimSpace(in.RepoURL),
		LiveURL:        strings.TrimSpace(in.LiveURL),
		Status:         domain.ConstructStatusSleeping,
		SEOTitle:       strings.TrimSpace(in.SEOTitle),
		SEODescription: strings.TrimSpace(in.SEODescription),
		OGImageID:      strings.TrimSpace(in.OGImageID),
		AuthorID:       user.ID,
		PublishStatus:  domain.PublishStatusDraft,
	}
	if in.PublishDirect {
		c.PublishStatus = domain.PublishStatusPublished
	}
	if err := s.constructs.Create(ctx, c); err != nil {
		return nil, nil, err
	}
	return c, nil, nil
}

func (s *Service) stageProjectRevision(ctx context.Context, user *domain.User, existing *domain.Construct, in AuthorProjectInput) (*domain.Construct, *domain.ModerationSubmission, error) {
	cfg := s.loadConfig(ctx)
	flags := RunAutoChecks(ctx, cfg, s.mdRenderer, s.mediaDir(), s.media, s.repo, AutoCheckInput{
		TargetType: domain.ModTargetProject,
		TargetID:   existing.ID,
		Title:      in.Name,
		BodyMD:     in.Description,
		OGImageID:  in.OGImageID,
		ExtraURLs:  []string{in.RepoURL, in.LiveURL},
	})
	metaBytes, _ := json.Marshal(submissionMeta{
		RepoURL:        strings.TrimSpace(in.RepoURL),
		LiveURL:        strings.TrimSpace(in.LiveURL),
		SEOTitle:       strings.TrimSpace(in.SEOTitle),
		SEODescription: strings.TrimSpace(in.SEODescription),
		OGImageID:      strings.TrimSpace(in.OGImageID),
	})
	slug := existing.Slug
	if sTrim := strings.TrimSpace(in.Slug); sTrim != "" {
		slug = cms.Slugify(sTrim)
	}
	sub := &domain.ModerationSubmission{
		TargetType:     domain.ModTargetProject,
		TargetID:       existing.ID,
		AuthorID:       user.ID,
		Status:         domain.ModStatusPending,
		IsRevision:     true,
		ProposedTitle:  strings.TrimSpace(in.Name),
		ProposedSlug:   slug,
		ProposedBodyMD: strings.TrimSpace(in.Description),
		ProposedTags:   strings.Join(in.StackTags, ", "),
		ProposedMeta:   string(metaBytes),
		PreviousTitle:  existing.Name,
		PreviousBodyMD: existing.Description,
		ContentHash:    NormalizeContentHash(in.Name, in.Description),
		Flags:          flags,
		SubmittedAt:    time.Now().UTC(),
	}
	if err := s.upsertSubmission(ctx, sub); err != nil {
		return nil, nil, err
	}
	s.recordAudit(ctx, user.Username, "moderation.project_revision_submitted", fmt.Sprintf("project:%d", existing.ID), "ok", "")
	s.publishModEvent(eventbus.EventProjectSubmitted, sub, "")
	return existing, sub, nil
}

// SubmitProjectForReview submits an unpublished project draft for moderation.
func (s *Service) SubmitProjectForReview(ctx context.Context, user *domain.User, projectID int64) (*domain.ModerationSubmission, error) {
	if !s.isEnabled() || s.constructs == nil {
		return nil, domain.ErrNotFound
	}
	if user == nil || !s.can(ctx, user, rbac.PermProjectSubmit, nil) {
		return nil, domain.ErrForbidden
	}
	if err := s.checkNotMuted(ctx, user); err != nil {
		return nil, err
	}

	c, err := s.constructs.GetByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if c.AuthorID != user.ID {
		return nil, domain.ErrNotFound
	}

	cfg := s.loadConfig(ctx)
	flags := RunAutoChecks(ctx, cfg, s.mdRenderer, s.mediaDir(), s.media, s.repo, AutoCheckInput{
		TargetType: domain.ModTargetProject,
		TargetID:   c.ID,
		Title:      c.Name,
		BodyMD:     c.Description,
		OGImageID:  c.OGImageID,
		ExtraURLs:  []string{c.RepoURL, c.LiveURL},
	})
	metaBytes, _ := json.Marshal(submissionMeta{
		RepoURL:        c.RepoURL,
		LiveURL:        c.LiveURL,
		SEOTitle:       c.SEOTitle,
		SEODescription: c.SEODescription,
		OGImageID:      c.OGImageID,
	})
	sub := &domain.ModerationSubmission{
		TargetType:     domain.ModTargetProject,
		TargetID:       c.ID,
		AuthorID:       user.ID,
		Status:         domain.ModStatusPending,
		IsRevision:     c.PublishStatus == domain.PublishStatusPublished,
		ProposedTitle:  c.Name,
		ProposedSlug:   c.Slug,
		ProposedBodyMD: c.Description,
		ProposedTags:   strings.Join(c.StackTags, ", "),
		ProposedMeta:   string(metaBytes),
		PreviousTitle:  c.Name,
		PreviousBodyMD: c.Description,
		ContentHash:    NormalizeContentHash(c.Name, c.Description),
		Flags:          flags,
		SubmittedAt:    time.Now().UTC(),
	}
	if err := s.upsertSubmission(ctx, sub); err != nil {
		return nil, err
	}
	if c.PublishStatus != domain.PublishStatusPublished {
		_ = s.repo.SetConstructModerationState(ctx, c.ID, domain.PublishStatusPending, false, 0)
	}
	s.recordAudit(ctx, user.Username, "moderation.project_submitted", fmt.Sprintf("project:%d", c.ID), "ok", "")
	s.publishModEvent(eventbus.EventProjectSubmitted, sub, "")
	return sub, nil
}

// WithdrawProject withdraws an active pending project submission back to draft.
func (s *Service) WithdrawProject(ctx context.Context, user *domain.User, projectID int64) error {
	if !s.isEnabled() || s.constructs == nil {
		return domain.ErrNotFound
	}
	if user == nil || !s.can(ctx, user, rbac.PermProjectSubmit, nil) {
		return domain.ErrForbidden
	}
	c, err := s.constructs.GetByID(ctx, projectID)
	if err != nil {
		return err
	}
	if c.AuthorID != user.ID {
		return domain.ErrNotFound
	}
	active, err := s.repo.GetActiveSubmissionForTarget(ctx, domain.ModTargetProject, projectID)
	if err == nil && active != nil {
		active.Status = domain.ModStatusWithdrawn
		if uErr := s.repo.UpdateSubmission(ctx, active); uErr != nil {
			return uErr
		}
	}
	if c.PublishStatus != domain.PublishStatusPublished {
		_ = s.repo.SetConstructModerationState(ctx, c.ID, domain.PublishStatusDraft, c.ModeratorVerified, 0)
	}
	s.recordAudit(ctx, user.Username, "moderation.project_withdrawn", fmt.Sprintf("project:%d", c.ID), "ok", "")
	return nil
}

func (s *Service) upsertSubmission(ctx context.Context, sub *domain.ModerationSubmission) error {
	existing, err := s.repo.GetActiveSubmissionForTarget(ctx, sub.TargetType, sub.TargetID)
	if err == nil && existing != nil && (existing.Status == domain.ModStatusPending || existing.Status == domain.ModStatusChangesRequested || existing.Status == domain.ModStatusRejected) {
		existing.Status = domain.ModStatusPending
		existing.IsRevision = sub.IsRevision
		existing.ProposedTitle = sub.ProposedTitle
		existing.ProposedSlug = sub.ProposedSlug
		existing.ProposedSummary = sub.ProposedSummary
		existing.ProposedBodyMD = sub.ProposedBodyMD
		existing.ProposedTags = sub.ProposedTags
		existing.ProposedMeta = sub.ProposedMeta
		existing.PreviousTitle = sub.PreviousTitle
		existing.PreviousBodyMD = sub.PreviousBodyMD
		existing.ContentHash = sub.ContentHash
		existing.Flags = sub.Flags
		existing.SubmittedAt = time.Now().UTC()
		existing.ReviewComment = ""
		existing.ReviewerID = 0
		existing.ReviewedAt = nil
		if uErr := s.repo.UpdateSubmission(ctx, existing); uErr != nil {
			return uErr
		}
		sub.ID = existing.ID
		return nil
	}
	return s.repo.CreateSubmission(ctx, sub)
}

// GetSubmission retrieves a single submission with author/reviewer names.
func (s *Service) GetSubmission(ctx context.Context, id int64) (*domain.ModerationSubmission, error) {
	if !s.isEnabled() || s.repo == nil {
		return nil, domain.ErrNotFound
	}
	return s.repo.GetSubmissionByID(ctx, id)
}

// ListSubmissions lists queue submissions matching filters (moderation.review required).
func (s *Service) ListSubmissions(ctx context.Context, reviewer *domain.User, filter domain.ModerationSubmissionFilter) ([]domain.ModerationSubmission, error) {
	if !s.isEnabled() {
		return nil, domain.ErrNotFound
	}
	if !s.can(ctx, reviewer, rbac.PermModerationReview, nil) {
		return nil, domain.ErrForbidden
	}
	return s.repo.ListSubmissions(ctx, filter)
}

// BuildSubmissionPreview renders safe HTML preview + line diff for a submission.
func (s *Service) BuildSubmissionPreview(sub *domain.ModerationSubmission) (string, []domain.DiffLine) {
	if sub == nil {
		return "", nil
	}
	rendered, _ := s.mdRenderer.Render(sub.ProposedBodyMD)
	diff := ComputeDiff(sub.PreviousBodyMD, sub.ProposedBodyMD)
	return rendered, diff
}

// ApproveSubmission approves and publishes a submission (or merges revision onto live item) and evaluates auto-trust promotion.
func (s *Service) ApproveSubmission(ctx context.Context, reviewer *domain.User, submissionID int64, comment string) error {
	if !s.isEnabled() {
		return domain.ErrNotFound
	}
	if reviewer == nil || !s.can(ctx, reviewer, rbac.PermModerationReview, nil) {
		return domain.ErrForbidden
	}
	sub, err := s.repo.GetSubmissionByID(ctx, submissionID)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	var meta submissionMeta
	if sub.ProposedMeta != "" {
		_ = json.Unmarshal([]byte(sub.ProposedMeta), &meta)
	}

	switch sub.TargetType {
	case domain.ModTargetPost:
		post, pErr := s.posts.GetByID(ctx, sub.TargetID)
		if pErr != nil {
			return pErr
		}
		if sub.IsRevision {
			if sub.ProposedTitle != "" {
				post.Title = sub.ProposedTitle
			}
			if sub.ProposedSlug != "" {
				post.Slug = sub.ProposedSlug
			}
			post.Summary = sub.ProposedSummary
			post.BodyMD = sub.ProposedBodyMD
			post.Tags = splitCSV(sub.ProposedTags)
			post.SEOTitle = meta.SEOTitle
			post.SEODescription = meta.SEODescription
			post.OGImageID = meta.OGImageID
			post.CoverImageID = meta.CoverImageID
		}
		post.Status = domain.PostStatusPublished
		if post.PublishedAt == nil {
			post.PublishedAt = &now
		}
		post.ModerationStatus = domain.ModStatusApproved
		post.ModeratorVerified = true
		if uErr := s.posts.Update(ctx, post); uErr != nil {
			return uErr
		}
		if rErr := s.repo.SetPostModerationState(ctx, post.ID, domain.ModStatusApproved, true, reviewer.ID); rErr != nil {
			return rErr
		}
		if s.onPublish != nil {
			s.onPublish(ctx, post)
		}

		sub.Status = domain.ModStatusApproved
		sub.ReviewerID = reviewer.ID
		sub.ReviewComment = strings.TrimSpace(comment)
		sub.ReviewedAt = &now
		if uErr := s.repo.UpdateSubmission(ctx, sub); uErr != nil {
			return uErr
		}
		s.recordAudit(ctx, reviewer.Username, "moderation.post_approved", fmt.Sprintf("post:%d", post.ID), "ok", sub.ReviewComment)
		s.publishModEvent(eventbus.EventPostApproved, sub, post.Slug)
		eventbus.PublishTyped(s.bus, eventbus.EventPostPublished, eventbus.PostEventPayload{
			PostID:   post.ID,
			AuthorID: post.AuthorID,
			Slug:     post.Slug,
			Title:    post.Title,
			Lang:     post.Lang,
			Status:   string(post.Status),
			NoIndex:  post.NoIndex,
		})

	case domain.ModTargetProject:
		if s.constructs == nil {
			return domain.ErrNotFound
		}
		c, cErr := s.constructs.GetByID(ctx, sub.TargetID)
		if cErr != nil {
			return cErr
		}
		if sub.IsRevision {
			if sub.ProposedTitle != "" {
				c.Name = sub.ProposedTitle
			}
			if sub.ProposedSlug != "" {
				c.Slug = sub.ProposedSlug
			}
			c.Description = sub.ProposedBodyMD
			c.StackTags = splitCSV(sub.ProposedTags)
			c.RepoURL = meta.RepoURL
			c.LiveURL = meta.LiveURL
			c.SEOTitle = meta.SEOTitle
			c.SEODescription = meta.SEODescription
			c.OGImageID = meta.OGImageID
		}
		c.PublishStatus = domain.PublishStatusPublished
		c.ModeratorVerified = true
		if uErr := s.constructs.Update(ctx, c); uErr != nil {
			return uErr
		}
		if rErr := s.repo.SetConstructModerationState(ctx, c.ID, domain.PublishStatusPublished, true, reviewer.ID); rErr != nil {
			return rErr
		}

		sub.Status = domain.ModStatusApproved
		sub.ReviewerID = reviewer.ID
		sub.ReviewComment = strings.TrimSpace(comment)
		sub.ReviewedAt = &now
		if uErr := s.repo.UpdateSubmission(ctx, sub); uErr != nil {
			return uErr
		}
		s.recordAudit(ctx, reviewer.Username, "moderation.project_approved", fmt.Sprintf("project:%d", c.ID), "ok", sub.ReviewComment)
		s.publishModEvent(eventbus.EventProjectApproved, sub, c.Slug)
	default:
		return domain.ErrValidation
	}

	s.evaluateAutoTrust(ctx, sub.AuthorID)
	return nil
}

func (s *Service) evaluateAutoTrust(ctx context.Context, authorID int64) {
	if authorID <= 0 || s.rbacSvc == nil || s.accounts == nil || s.repo == nil {
		return
	}
	cfg := s.loadConfig(ctx)
	if !cfg.AutoTrustEnabled || cfg.AutoTrustThreshold <= 0 {
		return
	}
	approvedCount, err := s.repo.CountApprovedByAuthor(ctx, authorID)
	if err != nil || approvedCount < cfg.AutoTrustThreshold {
		return
	}
	author, err := s.accounts.GetUserByID(ctx, authorID)
	if err != nil || (author.Status != "" && author.Status != domain.UserStatusActive) {
		return
	}
	if s.rbacSvc.Can(ctx, author, rbac.PermPostPublishDirect, nil) && s.rbacSvc.Can(ctx, author, rbac.PermProjectPublishDirect, nil) {
		return
	}
	if err := s.rbacSvc.AssignRole(ctx, "system:auto-trust", authorID, rbac.RoleMaintainer); err == nil {
		s.recordAudit(ctx, "system:auto-trust", "moderation.auto_trust", fmt.Sprintf("user:%d:%s", authorID, author.Username), "ok", fmt.Sprintf("approved=%d", approvedCount))
	}
}

// RequestChanges sends a submission back to the author with a mandatory comment.
func (s *Service) RequestChanges(ctx context.Context, reviewer *domain.User, submissionID int64, comment string) error {
	if !s.isEnabled() {
		return domain.ErrNotFound
	}
	if reviewer == nil || !s.can(ctx, reviewer, rbac.PermModerationReview, nil) {
		return domain.ErrForbidden
	}
	trimmed := strings.TrimSpace(comment)
	if trimmed == "" {
		return fmt.Errorf("%w: comment is required when requesting changes", domain.ErrValidation)
	}
	sub, err := s.repo.GetSubmissionByID(ctx, submissionID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	sub.Status = domain.ModStatusChangesRequested
	sub.ReviewerID = reviewer.ID
	sub.ReviewComment = trimmed
	sub.ReviewedAt = &now
	if err := s.repo.UpdateSubmission(ctx, sub); err != nil {
		return err
	}

	if sub.TargetType == domain.ModTargetPost && !sub.IsRevision {
		_ = s.repo.SetPostModerationState(ctx, sub.TargetID, domain.ModStatusChangesRequested, false, reviewer.ID)
	} else if sub.TargetType == domain.ModTargetProject && !sub.IsRevision {
		_ = s.repo.SetConstructModerationState(ctx, sub.TargetID, domain.PublishStatusChangesRequested, false, reviewer.ID)
	}

	evName := eventbus.EventPostChangesRequested
	auditName := "moderation.post_changes_requested"
	if sub.TargetType == domain.ModTargetProject {
		evName = eventbus.EventProjectChangesRequested
		auditName = "moderation.project_changes_requested"
	}
	s.recordAudit(ctx, reviewer.Username, auditName, fmt.Sprintf("%s:%d", sub.TargetType, sub.TargetID), "ok", trimmed)
	s.publishModEvent(evName, sub, sub.ProposedSlug)
	return nil
}

// RejectSubmission rejects a submission with a mandatory reason.
func (s *Service) RejectSubmission(ctx context.Context, reviewer *domain.User, submissionID int64, reason string) error {
	if !s.isEnabled() {
		return domain.ErrNotFound
	}
	if reviewer == nil || !s.can(ctx, reviewer, rbac.PermModerationReview, nil) {
		return domain.ErrForbidden
	}
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return fmt.Errorf("%w: rejection reason is required", domain.ErrValidation)
	}
	sub, err := s.repo.GetSubmissionByID(ctx, submissionID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	sub.Status = domain.ModStatusRejected
	sub.ReviewerID = reviewer.ID
	sub.ReviewComment = trimmed
	sub.ReviewedAt = &now
	if err := s.repo.UpdateSubmission(ctx, sub); err != nil {
		return err
	}

	if sub.TargetType == domain.ModTargetPost && !sub.IsRevision {
		_ = s.repo.SetPostModerationState(ctx, sub.TargetID, domain.ModStatusRejected, false, reviewer.ID)
	} else if sub.TargetType == domain.ModTargetProject && !sub.IsRevision {
		_ = s.repo.SetConstructModerationState(ctx, sub.TargetID, domain.PublishStatusRejected, false, reviewer.ID)
	}

	evName := eventbus.EventPostRejected
	auditName := "moderation.post_rejected"
	if sub.TargetType == domain.ModTargetProject {
		evName = eventbus.EventProjectRejected
		auditName = "moderation.project_rejected"
	}
	s.recordAudit(ctx, reviewer.Username, auditName, fmt.Sprintf("%s:%d", sub.TargetType, sub.TargetID), "ok", trimmed)
	s.publishModEvent(evName, sub, sub.ProposedSlug)
	return nil
}

// BulkDecide applies "approve" or "reject" across selected submission IDs.
func (s *Service) BulkDecide(ctx context.Context, reviewer *domain.User, ids []int64, decision, comment string) (int, error) {
	if !s.isEnabled() {
		return 0, domain.ErrNotFound
	}
	if reviewer == nil || !s.can(ctx, reviewer, rbac.PermModerationReview, nil) {
		return 0, domain.ErrForbidden
	}
	processed := 0
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		var err error
		switch strings.ToLower(strings.TrimSpace(decision)) {
		case "approve":
			err = s.ApproveSubmission(ctx, reviewer, id, comment)
		case "reject":
			reason := strings.TrimSpace(comment)
			if reason == "" {
				return processed, fmt.Errorf("%w: rejection reason is required", domain.ErrValidation)
			}
			err = s.RejectSubmission(ctx, reviewer, id, reason)
		default:
			return processed, fmt.Errorf("%w: unsupported bulk action %q", domain.ErrValidation, decision)
		}
		if err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}

// CreateReport records a user-filed complaint and emits EventReportCreated.
func (s *Service) CreateReport(ctx context.Context, reporter *domain.User, targetType string, targetID int64, reasonCode, details string) (*domain.ModerationReport, error) {
	if !s.isEnabled() {
		return nil, domain.ErrNotFound
	}
	if reporter == nil || (reporter.Status != "" && reporter.Status != domain.UserStatusActive) {
		return nil, domain.ErrUnauthorized
	}
	if err := s.checkNotMuted(ctx, reporter); err != nil {
		return nil, err
	}
	if !isAllowedReportReason(reasonCode) {
		return nil, fmt.Errorf("%w: invalid report reason", domain.ErrValidation)
	}
	label, err := s.resolveReportTargetLabel(ctx, targetType, targetID)
	if err != nil {
		return nil, err
	}

	cleanDetails, err := domain.ValidateOptionalText("details", details, domain.MaxReportDetailsLen)
	if err != nil {
		return nil, err
	}

	rep := &domain.ModerationReport{
		TargetType:  targetType,
		TargetID:    targetID,
		TargetLabel: label,
		ReporterID:  reporter.ID,
		ReasonCode:  strings.ToLower(strings.TrimSpace(reasonCode)),
		Details:     cleanDetails,
		Status:      domain.ReportStatusOpen,
	}
	if err := s.repo.CreateReport(ctx, rep); err != nil {
		return nil, err
	}
	s.recordAudit(ctx, reporter.Username, "moderation.report_created", fmt.Sprintf("%s:%d", targetType, targetID), "ok", rep.ReasonCode)
	eventbus.PublishTyped(s.bus, eventbus.EventReportCreated, eventbus.ReportEventPayload{
		ReportID:    rep.ID,
		TargetType:  rep.TargetType,
		TargetID:    rep.TargetID,
		TargetLabel: rep.TargetLabel,
		ReporterID:  rep.ReporterID,
		ReasonCode:  rep.ReasonCode,
		Details:     rep.Details,
	})
	return rep, nil
}

// IngestExternalReport inserts a report arriving on EventBus from another module (e.g. comments) when ReportID == 0.
func (s *Service) IngestExternalReport(ctx context.Context, ev eventbus.ReportEventPayload) error {
	if !s.isEnabled() || s.repo == nil || ev.ReportID > 0 {
		return nil
	}
	reason := strings.ToLower(strings.TrimSpace(ev.ReasonCode))
	if !isAllowedReportReason(reason) {
		reason = "other"
	}
	targetType := strings.ToLower(strings.TrimSpace(ev.TargetType))
	if targetType != domain.ModTargetPost && targetType != domain.ModTargetProject && targetType != domain.ModTargetComment && targetType != domain.ModTargetUser {
		return nil
	}
	cleanDetails, err := domain.ValidateOptionalText("details", ev.Details, domain.MaxReportDetailsLen)
	if err != nil {
		return err
	}
	rep := &domain.ModerationReport{
		TargetType:  targetType,
		TargetID:    ev.TargetID,
		TargetLabel: strings.TrimSpace(ev.TargetLabel),
		ReporterID:  ev.ReporterID,
		ReasonCode:  reason,
		Details:     cleanDetails,
		Status:      domain.ReportStatusOpen,
	}
	return s.repo.CreateReport(ctx, rep)
}

func (s *Service) resolveReportTargetLabel(ctx context.Context, targetType string, targetID int64) (string, error) {
	if targetID <= 0 {
		return "", domain.ErrValidation
	}
	switch targetType {
	case domain.ModTargetPost:
		p, err := s.posts.GetByID(ctx, targetID)
		if err != nil {
			return "", err
		}
		return p.Title, nil
	case domain.ModTargetProject:
		if s.constructs == nil {
			return "", domain.ErrNotFound
		}
		c, err := s.constructs.GetByID(ctx, targetID)
		if err != nil {
			return "", err
		}
		return c.Name, nil
	case domain.ModTargetUser:
		if s.accounts == nil {
			return "", domain.ErrNotFound
		}
		u, err := s.accounts.GetUserByID(ctx, targetID)
		if err != nil {
			return "", err
		}
		return "@" + u.Username, nil
	case domain.ModTargetComment:
		return fmt.Sprintf("comment #%d", targetID), nil
	default:
		return "", fmt.Errorf("%w: unsupported report target type", domain.ErrValidation)
	}
}

// GetReport retrieves a single moderation report for moderators.
func (s *Service) GetReport(ctx context.Context, actor *domain.User, id int64) (*domain.ModerationReport, error) {
	if !s.isEnabled() {
		return nil, domain.ErrNotFound
	}
	if !s.can(ctx, actor, rbac.PermModerationReview, nil) {
		return nil, domain.ErrForbidden
	}
	return s.repo.GetReportByID(ctx, id)
}

// ListReports lists content complaints for moderators.
func (s *Service) ListReports(ctx context.Context, reviewer *domain.User, filter domain.ModerationReportFilter) ([]domain.ModerationReport, error) {
	if !s.isEnabled() {
		return nil, domain.ErrNotFound
	}
	if !s.can(ctx, reviewer, rbac.PermModerationReview, nil) {
		return nil, domain.ErrForbidden
	}
	return s.repo.ListReports(ctx, filter)
}

// ListActions returns recent moderation actions including revert status.
func (s *Service) ListActions(ctx context.Context, reviewer *domain.User, limit int) ([]domain.ModerationAction, error) {
	if !s.isEnabled() {
		return nil, domain.ErrNotFound
	}
	if !s.can(ctx, reviewer, rbac.PermModerationReview, nil) {
		return nil, domain.ErrForbidden
	}
	return s.repo.ListActions(ctx, limit)
}

// DismissReport marks a report dismissed without modifying target content.
func (s *Service) DismissReport(ctx context.Context, reviewer *domain.User, reportID int64, note string) error {
	if !s.isEnabled() {
		return domain.ErrNotFound
	}
	if reviewer == nil || !s.can(ctx, reviewer, rbac.PermModerationReview, nil) {
		return domain.ErrForbidden
	}
	if err := s.repo.ResolveReport(ctx, reportID, domain.ReportStatusDismissed, reviewer.ID, strings.TrimSpace(note)); err != nil {
		return err
	}
	s.recordAudit(ctx, reviewer.Username, "moderation.report_dismissed", fmt.Sprintf("report:%d", reportID), "ok", strings.TrimSpace(note))
	return nil
}

// ApplyModerationAction executes hide/delete/warn/mute/ban with full JSON rollback state and audit logging.
func (s *Service) ApplyModerationAction(
	ctx context.Context,
	reviewer *domain.User,
	reportID *int64,
	targetType string,
	targetID int64,
	actionType string,
	reason string,
	muteHours int,
) (*domain.ModerationAction, error) {
	if !s.isEnabled() {
		return nil, domain.ErrNotFound
	}
	if reviewer == nil || !s.can(ctx, reviewer, rbac.PermModerationReview, nil) {
		return nil, domain.ErrForbidden
	}
	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		return nil, fmt.Errorf("%w: moderation action reason is required", domain.ErrValidation)
	}

	act := &domain.ModerationAction{
		ReportID:   reportID,
		TargetType: targetType,
		TargetID:   targetID,
		ActionType: actionType,
		ActorID:    reviewer.ID,
		Reason:     trimmedReason,
	}

	switch actionType {
	case domain.ModActionHide:
		switch targetType {
		case domain.ModTargetPost:
			p, err := s.posts.GetByID(ctx, targetID)
			if err != nil {
				return nil, err
			}
			snap, _ := json.Marshal(actionPostSnapshot{Post: *p})
			act.PreviousState = string(snap)
			p.Status = domain.PostStatusDraft
			p.ModerationStatus = domain.ModStatusRejected
			if err := s.posts.Update(ctx, p); err != nil {
				return nil, err
			}
		case domain.ModTargetProject:
			if s.constructs == nil {
				return nil, domain.ErrNotFound
			}
			c, err := s.constructs.GetByID(ctx, targetID)
			if err != nil {
				return nil, err
			}
			snap, _ := json.Marshal(actionConstructSnapshot{Construct: *c})
			act.PreviousState = string(snap)
			c.PublishStatus = domain.PublishStatusHidden
			if err := s.constructs.Update(ctx, c); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("%w: hide is supported for post or project", domain.ErrValidation)
		}

	case domain.ModActionDelete:
		switch targetType {
		case domain.ModTargetPost:
			p, err := s.posts.GetByID(ctx, targetID)
			if err != nil {
				return nil, err
			}
			snap, _ := json.Marshal(actionPostSnapshot{Deleted: true, Post: *p})
			act.PreviousState = string(snap)
			if err := s.posts.Delete(ctx, targetID); err != nil {
				return nil, err
			}
		case domain.ModTargetProject:
			if s.constructs == nil {
				return nil, domain.ErrNotFound
			}
			c, err := s.constructs.GetByID(ctx, targetID)
			if err != nil {
				return nil, err
			}
			snap, _ := json.Marshal(actionConstructSnapshot{Deleted: true, Construct: *c})
			act.PreviousState = string(snap)
			if err := s.constructs.Delete(ctx, targetID); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("%w: delete is supported for post or project", domain.ErrValidation)
		}

	case domain.ModActionWarn, domain.ModActionMute, domain.ModActionBan:
		userID, err := s.resolveSubjectUserID(ctx, targetType, targetID)
		if err != nil {
			return nil, err
		}
		act.TargetType = domain.ModTargetUser
		act.TargetID = userID
		if s.accounts == nil {
			return nil, domain.ErrNotFound
		}
		targetUser, err := s.accounts.GetUserByID(ctx, userID)
		if err != nil {
			return nil, err
		}
		// Moderators cannot mute or ban role administrators unless the reviewer also holds role.manage.
		if (actionType == domain.ModActionMute || actionType == domain.ModActionBan) &&
			s.can(ctx, targetUser, rbac.PermRoleManage, nil) && !s.can(ctx, reviewer, rbac.PermRoleManage, nil) {
			return nil, domain.ErrForbidden
		}
		snap, _ := json.Marshal(actionUserSnapshot{PrevStatus: targetUser.Status})
		act.PreviousState = string(snap)
		if actionType == domain.ModActionMute {
			if muteHours <= 0 {
				muteHours = 24
			}
			exp := time.Now().UTC().Add(time.Duration(muteHours) * time.Hour)
			act.ExpiresAt = &exp
		}
		if actionType == domain.ModActionBan {
			if targetUser.ID == reviewer.ID {
				return nil, domain.ErrForbidden
			}
			if err := s.accounts.UpdateStatus(ctx, targetUser.ID, domain.UserStatusBanned); err != nil {
				return nil, err
			}
			_ = s.accounts.DeleteAllUserSessions(ctx, targetUser.ID)
			if s.adminSessions != nil {
				_ = s.adminSessions.DeleteByUserID(ctx, targetUser.ID)
			}
		}
	default:
		return nil, fmt.Errorf("%w: unsupported action %q", domain.ErrValidation, actionType)
	}

	if err := s.repo.CreateAction(ctx, act); err != nil {
		return nil, err
	}
	if reportID != nil && *reportID > 0 {
		_ = s.repo.ResolveReport(ctx, *reportID, domain.ReportStatusResolved, reviewer.ID, actionType+": "+trimmedReason)
	}
	s.recordAudit(ctx, reviewer.Username, "moderation.action_"+actionType, fmt.Sprintf("%s:%d", act.TargetType, act.TargetID), "ok", trimmedReason)
	return act, nil
}

func (s *Service) resolveSubjectUserID(ctx context.Context, targetType string, targetID int64) (int64, error) {
	switch targetType {
	case domain.ModTargetUser:
		return targetID, nil
	case domain.ModTargetPost:
		p, err := s.posts.GetByID(ctx, targetID)
		if err != nil {
			return 0, err
		}
		if p.AuthorID <= 0 {
			return 0, fmt.Errorf("%w: target post has no author account", domain.ErrValidation)
		}
		return p.AuthorID, nil
	case domain.ModTargetProject:
		if s.constructs == nil {
			return 0, domain.ErrNotFound
		}
		c, err := s.constructs.GetByID(ctx, targetID)
		if err != nil {
			return 0, err
		}
		if c.AuthorID <= 0 {
			return 0, fmt.Errorf("%w: target project has no author account", domain.ErrValidation)
		}
		return c.AuthorID, nil
	default:
		return 0, fmt.Errorf("%w: cannot resolve user from target type %q", domain.ErrValidation, targetType)
	}
}

// RevertAction restores the snapshot captured before act was applied and marks it reverted in audit_log.
func (s *Service) RevertAction(ctx context.Context, reviewer *domain.User, actionID int64, reason string) error {
	if !s.isEnabled() {
		return domain.ErrNotFound
	}
	if reviewer == nil || !s.can(ctx, reviewer, rbac.PermModerationReview, nil) {
		return domain.ErrForbidden
	}
	act, err := s.repo.GetActionByID(ctx, actionID)
	if err != nil {
		return err
	}
	if act.RevertedAt != nil {
		return fmt.Errorf("%w: action already reverted", domain.ErrConflict)
	}

	switch act.ActionType {
	case domain.ModActionHide, domain.ModActionDelete:
		switch act.TargetType {
		case domain.ModTargetPost:
			var snap actionPostSnapshot
			if err := json.Unmarshal([]byte(act.PreviousState), &snap); err != nil {
				return err
			}
			if snap.Deleted {
				if err := s.repo.RestoreDeletedPost(ctx, &snap.Post); err != nil {
					return err
				}
			} else {
				if err := s.posts.Update(ctx, &snap.Post); err != nil {
					return err
				}
			}
		case domain.ModTargetProject:
			if s.constructs == nil {
				return domain.ErrNotFound
			}
			var snap actionConstructSnapshot
			if err := json.Unmarshal([]byte(act.PreviousState), &snap); err != nil {
				return err
			}
			if snap.Deleted {
				if err := s.repo.RestoreDeletedConstruct(ctx, &snap.Construct); err != nil {
					return err
				}
			} else {
				if err := s.constructs.Update(ctx, &snap.Construct); err != nil {
					return err
				}
			}
		}
	case domain.ModActionBan:
		if s.accounts != nil {
			var snap actionUserSnapshot
			_ = json.Unmarshal([]byte(act.PreviousState), &snap)
			prev := snap.PrevStatus
			if prev == "" {
				prev = domain.UserStatusActive
			}
			if err := s.accounts.UpdateStatus(ctx, act.TargetID, prev); err != nil {
				return err
			}
		}
	case domain.ModActionWarn, domain.ModActionMute:
		// Marking reverted_at removes active warning / mute immediately.
	default:
		return domain.ErrValidation
	}

	revReason := strings.TrimSpace(reason)
	if err := s.repo.MarkActionReverted(ctx, actionID, reviewer.ID, revReason); err != nil {
		return err
	}
	s.recordAudit(ctx, reviewer.Username, "moderation.action_reverted", fmt.Sprintf("action:%d", actionID), "ok", revReason)
	return nil
}

// CheckPostPreviewAccess returns nil only when caller owns the post or holds moderation.review.
func (s *Service) CheckPostPreviewAccess(ctx context.Context, caller *domain.User, post *domain.Post) error {
	if post == nil || caller == nil {
		return domain.ErrNotFound
	}
	if post.AuthorID == caller.ID || s.can(ctx, caller, rbac.PermModerationReview, nil) {
		return nil
	}
	return domain.ErrNotFound
}

// CheckProjectPreviewAccess returns nil only when caller owns the construct or holds moderation.review.
func (s *Service) CheckProjectPreviewAccess(ctx context.Context, caller *domain.User, c *domain.Construct) error {
	if c == nil || caller == nil {
		return domain.ErrNotFound
	}
	if c.AuthorID == caller.ID || s.can(ctx, caller, rbac.PermModerationReview, nil) {
		return nil
	}
	return domain.ErrNotFound
}

// NormalizeLang validates lang input cleanly.
func NormalizeLang(lang, fallback string) string {
	if strings.TrimSpace(lang) == "" {
		return ""
	}
	return i18n.NormalizeLang(lang)
}

func (s *Service) publishModEvent(eventType string, sub *domain.ModerationSubmission, slug string) {
	if s.bus == nil || sub == nil {
		return
	}
	if slug == "" {
		slug = sub.ProposedSlug
	}
	eventbus.PublishTyped(s.bus, eventType, eventbus.ModerationEventPayload{
		TargetType:   sub.TargetType,
		TargetID:     sub.TargetID,
		SubmissionID: sub.ID,
		AuthorID:     sub.AuthorID,
		ReviewerID:   sub.ReviewerID,
		Status:       sub.Status,
		Comment:      sub.ReviewComment,
		Slug:         slug,
		Title:        sub.ProposedTitle,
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

func splitCSV(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func isAllowedReportReason(code string) bool {
	low := strings.ToLower(strings.TrimSpace(code))
	for _, r := range domain.AllowedReportReasons {
		if r == low {
			return true
		}
	}
	return false
}
