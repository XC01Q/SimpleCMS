package seo

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/simplecms/simplecms/internal/domain"
)

// RedirectService manages cached 301/302/410 URL redirects with loop and chain protection.
type RedirectService struct {
	repo    domain.RedirectRepository
	baseURL string

	mu        sync.RWMutex
	cache     map[string]domain.Redirect
	adminPath string
}

// NewRedirectService creates a RedirectService and loads initial rules if DB is ready.
func NewRedirectService(ctx context.Context, repo domain.RedirectRepository, baseURL string) *RedirectService {
	s := &RedirectService{
		repo:      repo,
		baseURL:   strings.TrimRight(baseURL, "/"),
		cache:     make(map[string]domain.Redirect),
		adminPath: "/_sysadmin",
	}
	if repo != nil {
		_ = s.Refresh(ctx)
	}
	return s
}

// SetAdminPath sets the reserved admin route prefix that redirects may not shadow.
func (s *RedirectService) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	s.mu.Lock()
	s.adminPath = p
	s.mu.Unlock()
}

func (s *RedirectService) adminBase() string {
	s.mu.RLock()
	p := s.adminPath
	s.mu.RUnlock()
	if p == "" {
		return "/_sysadmin"
	}
	return p
}

// Refresh reloads all redirect rules from SQLite into the in-memory map.
func (s *RedirectService) Refresh(ctx context.Context) error {
	list, err := s.repo.List(ctx)
	if err != nil {
		return err
	}
	next := make(map[string]domain.Redirect, len(list))
	for _, r := range list {
		next[normalizeRedirectPath(r.FromPath)] = r
	}
	s.mu.Lock()
	s.cache = next
	s.mu.Unlock()
	return nil
}

// List returns all persisted redirect rules.
func (s *RedirectService) List(ctx context.Context) ([]domain.Redirect, error) {
	return s.repo.List(ctx)
}

// Upsert validates, checks for loops/chains > 3, persists, and refreshes the redirect cache.
func (s *RedirectService) Upsert(ctx context.Context, fromPath, toURL string, code int) error {
	fromPath = normalizeRedirectPath(fromPath)
	if fromPath == "" || !strings.HasPrefix(fromPath, "/") {
		return fmt.Errorf("%w: from_path must start with /", domain.ErrValidation)
	}
	if strings.HasPrefix(fromPath, s.adminBase()) || strings.HasPrefix(fromPath, "/setup") {
		return fmt.Errorf("%w: cannot shadow reserved admin/setup paths", domain.ErrValidation)
	}
	if code != http.StatusMovedPermanently && code != http.StatusFound && code != http.StatusGone {
		return fmt.Errorf("%w: redirect code must be 301, 302, or 410", domain.ErrValidation)
	}

	toURL = strings.TrimSpace(toURL)
	if code == http.StatusGone {
		toURL = ""
	} else {
		if toURL == "" {
			return fmt.Errorf("%w: target URL is required for 301/302", domain.ErrValidation)
		}
		if err := ValidateSafeURL(toURL, s.baseURL); err != nil {
			return fmt.Errorf("%w: %v", domain.ErrValidation, err)
		}
	}

	if err := s.validateGraph(fromPath, toURL, code); err != nil {
		return err
	}

	if err := s.repo.Upsert(ctx, &domain.Redirect{
		FromPath: fromPath,
		ToURL:    toURL,
		Code:     code,
	}); err != nil {
		return err
	}
	return s.Refresh(ctx)
}

func (s *RedirectService) validateGraph(fromPath, toURL string, code int) error {
	if code == http.StatusGone {
		return nil
	}

	s.mu.RLock()
	snapshot := make(map[string]domain.Redirect, len(s.cache)+1)
	for k, v := range s.cache {
		snapshot[k] = v
	}
	s.mu.RUnlock()

	snapshot[fromPath] = domain.Redirect{FromPath: fromPath, ToURL: toURL, Code: code}

	// Detect cycles or chains longer than 3 hops starting at fromPath
	visited := map[string]bool{fromPath: true}
	cur := extractPath(toURL)
	for hop := 1; hop <= 4; hop++ {
		if cur == "" {
			return nil
		}
		if visited[cur] {
			return fmt.Errorf("%w: redirect loop detected involving %s", domain.ErrValidation, cur)
		}
		visited[cur] = true
		nextRule, exists := snapshot[cur]
		if !exists || nextRule.Code == http.StatusGone {
			return nil
		}
		if hop >= 3 {
			return fmt.Errorf("%w: redirect chain exceeds maximum length of 3", domain.ErrValidation)
		}
		cur = extractPath(nextRule.ToURL)
	}
	return nil
}

// Delete removes a redirect rule by ID and refreshes the cache.
func (s *RedirectService) Delete(ctx context.Context, id int64) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	return s.Refresh(ctx)
}

// ExportCSV writes all redirects as CSV (from_path,to_url,code,hits).
func (s *RedirectService) ExportCSV(ctx context.Context, w io.Writer) error {
	list, err := s.repo.List(ctx)
	if err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"from_path", "to_url", "code", "hits"}); err != nil {
		return err
	}
	for _, r := range list {
		if err := cw.Write([]string{csvSafeCell(r.FromPath), csvSafeCell(r.ToURL), strconv.Itoa(r.Code), strconv.FormatInt(r.Hits, 10)}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func csvSafeCell(s string) string {
	if s == "" {
		return s
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + s
		}
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return "'" + s
	default:
		return s
	}
}

// ImportCSV parses CSV lines (from_path,to_url,code) and upserts valid rules.
func (s *RedirectService) ImportCSV(ctx context.Context, r io.Reader) (int, error) {
	cr := csv.NewReader(io.LimitReader(r, 1<<20))
	records, err := cr.ReadAll()
	if err != nil {
		return 0, fmt.Errorf("%w: invalid CSV: %v", domain.ErrValidation, err)
	}
	count := 0
	for i, row := range records {
		if len(row) < 2 {
			continue
		}
		if i == 0 && strings.EqualFold(strings.TrimSpace(row[0]), "from_path") {
			continue
		}
		code := http.StatusMovedPermanently
		if len(row) >= 3 && strings.TrimSpace(row[2]) != "" {
			if parsed, pErr := strconv.Atoi(strings.TrimSpace(row[2])); pErr == nil {
				code = parsed
			}
		}
		if err := s.Upsert(ctx, row[0], row[1], code); err != nil {
			return count, fmt.Errorf("row %d: %w", i+1, err)
		}
		count++
	}
	return count, nil
}

// Middleware intercepts matching paths before the router and serves 301/302/410 responses.
func (s *RedirectService) Middleware(onGone http.HandlerFunc) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			p := normalizeRedirectPath(r.URL.Path)
			if strings.HasPrefix(p, s.adminBase()) || strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/static/") {
				next.ServeHTTP(w, r)
				return
			}

			s.mu.RLock()
			rule, ok := s.cache[p]
			s.mu.RUnlock()
			if !ok {
				next.ServeHTTP(w, r)
				return
			}

			_ = s.repo.IncrementHit(r.Context(), rule.FromPath)
			if rule.Code == http.StatusGone {
				if onGone != nil {
					onGone(w, r)
					return
				}
				http.Error(w, "410 Gone", http.StatusGone)
				return
			}
			http.Redirect(w, r, rule.ToURL, rule.Code)
		})
	}
}

func normalizeRedirectPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if idx := strings.IndexByte(p, '?'); idx >= 0 {
		p = p[:idx]
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

func extractPath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "/") {
		return normalizeRedirectPath(raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return normalizeRedirectPath(u.Path)
}

var _ = errors.Is
