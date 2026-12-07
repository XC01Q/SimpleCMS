package seo

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/simplecms/simplecms/internal/domain"
)

const defaultNotFoundMaxRows = 1000

// NotFoundTracker records genuine 404 misses (without IP or User-Agent) while dropping bot scan noise.
type NotFoundTracker struct {
	repo    domain.NotFoundRepository
	maxRows int
}

// NewNotFoundTracker creates a NotFoundTracker.
func NewNotFoundTracker(repo domain.NotFoundRepository) *NotFoundTracker {
	return &NotFoundTracker{
		repo:    repo,
		maxRows: defaultNotFoundMaxRows,
	}
}

// IsBotScanPath returns true for common automated vulnerability scanner paths (.php, wp-*, .env, .git, etc.).
func IsBotScanPath(path string) bool {
	l := strings.ToLower(strings.TrimSpace(path))
	if l == "" {
		return true
	}
	noiseTokens := []string{
		".php", ".asp", ".aspx", ".jsp", ".cgi",
		"wp-admin", "wp-login", "wp-content", "wp-includes",
		"xmlrpc", "phpmyadmin", "cgi-bin", "/.env", "/.git",
		"/.well-known/apple", "wlwmanifest", "vendor/phpunit",
	}
	for _, tok := range noiseTokens {
		if strings.Contains(l, tok) {
			return true
		}
	}
	return false
}

// Record logs a 404 path and referer host for GET requests, ignoring admin/API/static paths and bot scans.
func (t *NotFoundTracker) Record(ctx context.Context, r *http.Request) {
	if t == nil || t.repo == nil || r.Method != http.MethodGet {
		return
	}
	p := r.URL.Path
	if strings.HasPrefix(p, "/_sysadmin") ||
		strings.HasPrefix(p, "/api/") ||
		strings.HasPrefix(p, "/static/") ||
		strings.HasPrefix(p, "/setup") ||
		p == "/favicon.ico" {
		return
	}
	if IsBotScanPath(p) {
		return
	}
	if len(p) > 256 {
		p = p[:256]
	}

	var refHost string
	if ref := strings.TrimSpace(r.Referer()); ref != "" {
		if u, err := url.Parse(ref); err == nil && u.Host != "" && !strings.EqualFold(u.Host, r.Host) {
			refHost = strings.ToLower(u.Host)
		}
	}

	_ = t.repo.Record(ctx, p, refHost, t.maxRows)
}
