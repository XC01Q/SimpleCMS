package cms

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/security"
)

// ConstructService manages portfolio constructs and periodic health probing.
type ConstructService struct {
	repo       domain.ConstructRepository
	bus        *eventbus.Bus
	httpClient *http.Client
	allowLocal bool
}

// NewConstructService creates a ConstructService with SSRF-protected outbound HTTP transport.
func NewConstructService(repo domain.ConstructRepository, bus *eventbus.Bus) *ConstructService {
	return &ConstructService{
		repo: repo,
		bus:  bus,
		httpClient: &http.Client{
			Timeout:   5 * time.Second,
			Transport: security.NewSafeTransport(),
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// AllowLocalForTest disables public-host/IP blocking strictly for httptest-backed unit tests.
func (s *ConstructService) AllowLocalForTest() {
	s.allowLocal = true
	s.httpClient = &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// Create validates and creates a construct.
func (s *ConstructService) Create(ctx context.Context, c *domain.Construct) error {
	if err := prepareConstruct(c, s.allowLocal); err != nil {
		return err
	}
	return s.repo.Create(ctx, c)
}

// Update validates and updates a construct.
func (s *ConstructService) Update(ctx context.Context, c *domain.Construct) error {
	if err := prepareConstruct(c, s.allowLocal); err != nil {
		return err
	}
	return s.repo.Update(ctx, c)
}

func prepareConstruct(c *domain.Construct, allowLocal bool) error {
	name, err := domain.ValidateRequiredText("name", c.Name, domain.MaxConstructNameLen)
	if err != nil {
		return err
	}
	c.Name = name

	rawSlug, err := domain.ValidateOptionalText("slug", c.Slug, domain.MaxConstructSlugLen)
	if err != nil {
		return err
	}
	if rawSlug == "" {
		c.Slug = Slugify(c.Name)
	} else {
		c.Slug = Slugify(rawSlug)
	}
	slug, err := domain.ValidateRequiredText("slug", c.Slug, domain.MaxConstructSlugLen)
	if err != nil {
		return err
	}
	c.Slug = slug

	desc, err := domain.ValidateOptionalText("description", c.Description, domain.MaxConstructDescLen)
	if err != nil {
		return err
	}
	c.Description = desc

	repoURL, err := domain.ValidateOptionalText("repo_url", c.RepoURL, domain.MaxConstructURLLen)
	if err != nil {
		return err
	}
	c.RepoURL = repoURL

	liveURL, err := domain.ValidateOptionalText("live_url", c.LiveURL, domain.MaxConstructURLLen)
	if err != nil {
		return err
	}
	c.LiveURL = liveURL

	healthcheckURL, err := domain.ValidateOptionalText("healthcheck_url", c.HealthcheckURL, domain.MaxConstructURLLen)
	if err != nil {
		return err
	}
	c.HealthcheckURL = healthcheckURL

	seoTitle, err := domain.ValidateOptionalText("seo_title", c.SEOTitle, domain.MaxSEOTitleLen)
	if err != nil {
		return err
	}
	c.SEOTitle = seoTitle

	seoDesc, err := domain.ValidateOptionalText("seo_description", c.SEODescription, domain.MaxSEODescriptionLen)
	if err != nil {
		return err
	}
	c.SEODescription = seoDesc

	translationGroup, err := domain.ValidateOptionalText("translation_group", c.TranslationGroup, domain.MaxTranslationGroupLen)
	if err != nil {
		return err
	}
	c.TranslationGroup = translationGroup

	for _, u := range []string{c.RepoURL, c.LiveURL, c.HealthcheckURL} {
		if u == "" {
			continue
		}
		parsed, err := url.Parse(u)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return fmt.Errorf("%w: invalid URL %q", domain.ErrValidation, u)
		}
	}
	if hc := c.HealthcheckURL; hc != "" && !allowLocal {
		if parsed, err := url.Parse(hc); err == nil {
			if err := security.ValidatePublicHost(parsed.Hostname()); err != nil {
				return fmt.Errorf("%w: disallowed healthcheck host: %v", domain.ErrValidation, err)
			}
		}
	}
	if c.Status == "" {
		if c.HealthcheckURL == "" {
			c.Status = domain.ConstructStatusSleeping
		} else {
			c.Status = domain.ConstructStatusUnknown
		}
	}
	return nil
}

func (s *ConstructService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

func (s *ConstructService) GetByID(ctx context.Context, id int64) (*domain.Construct, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *ConstructService) List(ctx context.Context) ([]domain.Construct, error) {
	return s.repo.List(ctx)
}

// ListPublic returns only constructs approved/published for public visibility.
func (s *ConstructService) ListPublic(ctx context.Context) ([]domain.Construct, error) {
	return s.repo.ListPublic(ctx)
}

// ListByAuthor returns constructs owned by authorID.
func (s *ConstructService) ListByAuthor(ctx context.Context, authorID int64) ([]domain.Construct, error) {
	return s.repo.ListByAuthor(ctx, authorID)
}

func (s *ConstructService) ListHealthChecks(ctx context.Context, constructID int64, limit int) ([]domain.ConstructHealthCheck, error) {
	return s.repo.ListHealthChecks(ctx, constructID, limit)
}

// ProbeConstruct executes an HTTP GET probe against c.HealthcheckURL and persists the sample.
func (s *ConstructService) ProbeConstruct(ctx context.Context, c *domain.Construct) (*domain.ConstructHealthCheck, error) {
	if strings.TrimSpace(c.HealthcheckURL) == "" {
		return nil, nil
	}

	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, c.HealthcheckURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "SimpleCMS-Healthcheck")

	start := time.Now()
	resp, err := s.httpClient.Do(req)
	latencyMS := int(time.Since(start).Milliseconds())

	chk := &domain.ConstructHealthCheck{
		ConstructID: c.ID,
		LatencyMS:   latencyMS,
		CheckedAt:   time.Now().UTC(),
	}

	if err != nil {
		chk.Status = domain.ConstructStatusOffline
		chk.StatusCode = 0
	} else {
		_ = resp.Body.Close()
		chk.StatusCode = resp.StatusCode
		switch {
		case resp.StatusCode >= 200 && resp.StatusCode < 400:
			if latencyMS >= 1500 {
				chk.Status = domain.ConstructStatusDegraded
			} else {
				chk.Status = domain.ConstructStatusOnline
			}
		case resp.StatusCode >= 400 && resp.StatusCode < 500:
			chk.Status = domain.ConstructStatusDegraded
		default:
			chk.Status = domain.ConstructStatusOffline
		}
	}

	if err := s.repo.RecordHealthCheck(ctx, chk); err != nil {
		return nil, err
	}

	if s.bus != nil {
		s.bus.Publish(eventbus.Event{
			Topic:     "constructs",
			Type:      "healthcheck",
			Timestamp: chk.CheckedAt,
			Payload: map[string]any{
				"construct_id": c.ID,
				"slug":         c.Slug,
				"status":       chk.Status,
				"latency_ms":   chk.LatencyMS,
				"status_code":  chk.StatusCode,
			},
		})
	}

	return chk, nil
}

// ProbeAll probes all published constructs that define a HealthcheckURL and prunes checks older than 7 days.
func (s *ConstructService) ProbeAll(ctx context.Context) error {
	list, err := s.repo.ListPublic(ctx)
	if err != nil {
		return err
	}
	for i := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if strings.TrimSpace(list[i].HealthcheckURL) == "" {
			continue
		}
		_, _ = s.ProbeConstruct(ctx, &list[i])
	}
	_, _ = s.repo.PruneHealthChecks(ctx, time.Now().UTC().Add(-7*24*time.Hour))
	return nil
}

// RunHealthcheckWorker blocks until ctx is cancelled, waiting for any in-flight ProbeAll to finish.
func (s *ConstructService) RunHealthcheckWorker(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	timer := time.NewTimer(5 * time.Second)
	select {
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	case <-timer.C:
		_ = s.ProbeAll(ctx)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			_ = s.ProbeAll(ctx)
		}
	}
}

// StartHealthcheckWorker periodically probes construct healthcheck URLs until ctx is cancelled.
func (s *ConstructService) StartHealthcheckWorker(ctx context.Context, interval time.Duration) {
	go func() {
		_ = s.RunHealthcheckWorker(ctx, interval)
	}()
}
