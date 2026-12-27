package cms

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// PostService provides high-level datalog post management with Markdown rendering and revisions.
type PostService struct {
	repo         domain.PostRepository
	renderer     *MarkdownRenderer
	onSlugChange func(ctx context.Context, oldSlug, newSlug string)
}

// NewPostService creates a PostService.
func NewPostService(repo domain.PostRepository, renderer *MarkdownRenderer) *PostService {
	if renderer == nil {
		renderer = NewMarkdownRenderer()
	}
	return &PostService{
		repo:     repo,
		renderer: renderer,
	}
}

// SetSlugChangeHook registers a callback invoked when a post's slug changes on update.
func (s *PostService) SetSlugChangeHook(fn func(ctx context.Context, oldSlug, newSlug string)) {
	s.onSlugChange = fn
}

// Create validates, renders, and persists a new post along with its initial revision snapshot.
func (s *PostService) Create(ctx context.Context, post *domain.Post) error {
	if err := s.preparePost(post); err != nil {
		return err
	}
	if err := s.repo.Create(ctx, post); err != nil {
		return err
	}
	return s.repo.AddRevision(ctx, &domain.PostRevision{
		PostID:      post.ID,
		RevisionSHA: post.RevisionSHA,
		Title:       post.Title,
		BodyMD:      post.BodyMD,
	})
}

// Update re-renders Markdown, updates the post, and records a revision when content changed.
func (s *PostService) Update(ctx context.Context, post *domain.Post) error {
	existing, err := s.repo.GetByID(ctx, post.ID)
	if err != nil {
		return err
	}
	if err := s.preparePost(post); err != nil {
		return err
	}
	if err := s.repo.Update(ctx, post); err != nil {
		return err
	}
	if existing.Slug != "" && existing.Slug != post.Slug && s.onSlugChange != nil {
		s.onSlugChange(ctx, existing.Slug, post.Slug)
	}
	if existing.RevisionSHA != post.RevisionSHA {
		return s.repo.AddRevision(ctx, &domain.PostRevision{
			PostID:      post.ID,
			RevisionSHA: post.RevisionSHA,
			Title:       post.Title,
			BodyMD:      post.BodyMD,
		})
	}
	return nil
}

func (s *PostService) preparePost(post *domain.Post) error {
	title, err := domain.ValidateRequiredText("title", post.Title, domain.MaxPostTitleLen)
	if err != nil {
		return err
	}
	post.Title = title

	rawSlug, err := domain.ValidateOptionalText("slug", post.Slug, domain.MaxPostSlugLen)
	if err != nil {
		return err
	}
	if rawSlug == "" {
		post.Slug = Slugify(post.Title)
	} else {
		post.Slug = Slugify(rawSlug)
	}
	slug, err := domain.ValidateRequiredText("slug", post.Slug, domain.MaxPostSlugLen)
	if err != nil {
		return err
	}
	post.Slug = slug

	summary, err := domain.ValidateOptionalText("summary", post.Summary, domain.MaxPostSummaryLen)
	if err != nil {
		return err
	}
	post.Summary = summary

	excerpt, err := domain.ValidateOptionalText("excerpt", post.Excerpt, domain.MaxPostExcerptLen)
	if err != nil {
		return err
	}
	post.Excerpt = excerpt

	bodyMD, err := domain.ValidateOptionalText("body_md", post.BodyMD, domain.MaxPostBodyLen)
	if err != nil {
		return err
	}
	post.BodyMD = bodyMD

	if len(post.Tags) > 0 {
		cleanTags := make([]string, 0, len(post.Tags))
		for _, rawTag := range post.Tags {
			tag, tErr := domain.ValidateOptionalText("tag", rawTag, domain.MaxPostTagLen)
			if tErr != nil {
				return tErr
			}
			if tag == "" {
				continue
			}
			cleanTags = append(cleanTags, tag)
		}
		if len(cleanTags) > domain.MaxPostTagsCount {
			return &domain.FieldValidationError{
				Field:  "tags",
				Code:   "too_many",
				Max:    domain.MaxPostTagsCount,
				Actual: len(cleanTags),
			}
		}
		post.Tags = cleanTags
	}

	seoTitle, err := domain.ValidateOptionalText("seo_title", post.SEOTitle, domain.MaxSEOTitleLen)
	if err != nil {
		return err
	}
	post.SEOTitle = seoTitle

	seoDesc, err := domain.ValidateOptionalText("seo_description", post.SEODescription, domain.MaxSEODescriptionLen)
	if err != nil {
		return err
	}
	post.SEODescription = seoDesc

	canonicalURL, err := domain.ValidateOptionalText("canonical_url", post.CanonicalURL, domain.MaxCanonicalURLLen)
	if err != nil {
		return err
	}
	post.CanonicalURL = canonicalURL

	translationGroup, err := domain.ValidateOptionalText("translation_group", post.TranslationGroup, domain.MaxTranslationGroupLen)
	if err != nil {
		return err
	}
	post.TranslationGroup = translationGroup

	post.CoverImageID = strings.TrimSpace(post.CoverImageID)

	if post.Status == "" {
		post.Status = domain.PostStatusDraft
	}
	switch post.Status {
	case domain.PostStatusDraft, domain.PostStatusPublished, domain.PostStatusScheduled:
	default:
		return fmt.Errorf("%w: invalid post status %q", domain.ErrValidation, post.Status)
	}

	if post.Status == domain.PostStatusPublished && post.PublishedAt == nil {
		now := time.Now().UTC()
		post.PublishedAt = &now
	}
	if post.Status == domain.PostStatusScheduled && post.PublishedAt == nil {
		return fmt.Errorf("%w: scheduled posts require published_at timestamp", domain.ErrValidation)
	}

	rendered, err := s.renderer.Render(post.BodyMD)
	if err != nil {
		return fmt.Errorf("render markdown: %w", err)
	}
	post.BodyHTML = rendered
	post.ReadingTimeMin = ReadingTimeMinutes(post.BodyMD)
	post.RevisionSHA = RevisionSHA(post.Title, post.BodyMD)
	return nil
}

func (s *PostService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

func (s *PostService) GetByID(ctx context.Context, id int64) (*domain.Post, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *PostService) GetBySlug(ctx context.Context, slug string) (*domain.Post, error) {
	return s.repo.GetBySlug(ctx, slug)
}

func (s *PostService) List(ctx context.Context, filter domain.PostFilter) ([]domain.Post, error) {
	return s.repo.List(ctx, filter)
}

func (s *PostService) ListByTranslationGroup(ctx context.Context, group string) ([]domain.Post, error) {
	return s.repo.ListByTranslationGroup(ctx, group)
}

func (s *PostService) ListAllTags(ctx context.Context) ([]domain.NameCount, error) {
	return s.repo.ListAllTags(ctx)
}

func (s *PostService) ListRevisions(ctx context.Context, postID int64) ([]domain.PostRevision, error) {
	return s.repo.ListRevisions(ctx, postID)
}

func (s *PostService) PublishScheduled(ctx context.Context) (int64, error) {
	return s.repo.PublishScheduled(ctx, time.Now().UTC())
}
