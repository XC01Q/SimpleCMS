package analytics

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
)

const (
	channelCapacity  = 512
	batchFlushSize   = 32
	saltSettingKey   = "analytics_salt"
	saltDateKey      = "analytics_salt_date"
	activeReaderTTL  = 5 * time.Minute
)

// Tracker implements cookie-less, privacy-first web analytics with buffered batch SQLite writes.
type Tracker struct {
	repo     domain.AnalyticsRepository
	settings domain.SettingsRepository

	ch        chan domain.AnalyticsEvent
	dropped   atomic.Int64
	enabled   atomic.Bool
	adminPath string

	saltMu   sync.Mutex
	salt     string
	saltDate string

	activeMu sync.RWMutex
	active   map[string]time.Time

	flushMu sync.Mutex
}

// NewTracker creates an analytics Tracker.
func NewTracker(repo domain.AnalyticsRepository, settings domain.SettingsRepository, bufCap int) *Tracker {
	if bufCap <= 0 {
		bufCap = channelCapacity
	}
	t := &Tracker{
		repo:     repo,
		settings: settings,
		ch:       make(chan domain.AnalyticsEvent, bufCap),
		active:   make(map[string]time.Time),
	}
	t.enabled.Store(true)
	return t
}

// SetEnabled toggles analytics recording at runtime.
func (t *Tracker) SetEnabled(v bool) {
	t.enabled.Store(v)
}

// SetAdminPath configures the admin route prefix excluded from analytics.
func (t *Tracker) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	t.saltMu.Lock()
	t.adminPath = p
	t.saltMu.Unlock()
}

func (t *Tracker) adminBase() string {
	t.saltMu.Lock()
	p := t.adminPath
	t.saltMu.Unlock()
	if p == "" {
		return "/_sysadmin"
	}
	return p
}

// Enabled reports whether analytics recording is active.
func (t *Tracker) Enabled() bool {
	return t.enabled.Load()
}

// DroppedCount returns the total number of events dropped due to channel saturation.
func (t *Tracker) DroppedCount() int64 {
	return t.dropped.Load()
}

// Track inspects an incoming HTTP request and queues a privacy-preserving event without blocking.
func (t *Tracker) Track(r *http.Request, isAdmin bool) {
	if !t.enabled.Load() || isAdmin || r.Method != http.MethodGet {
		return
	}
	path := r.URL.Path
	if isExcludedPath(path, t.adminBase()) {
		return
	}
	ua := r.UserAgent()
	if IsBotUserAgent(ua) {
		return
	}

	now := time.Now().UTC()
	ip := auth.ClientIP(r)
	salt := t.dailySalt(r.Context(), now)
	hash := computeVisitorHash(salt, ip, ua)

	t.recordActiveReader(hash, now)

	ev := domain.AnalyticsEvent{
		Path:        path,
		VisitorHash: hash,
		Referrer:    sanitizeReferrer(r.Referer(), r.Host),
		OS:          ParseOS(ua),
		Browser:     ParseBrowser(ua),
		CreatedAt:   now,
	}

	select {
	case t.ch <- ev:
	default:
		t.dropped.Add(1)
	}
}

// Run starts the background batch writer until ctx is cancelled, then flushes buffered events.
func (t *Tracker) Run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	batch := make([]domain.AnalyticsEvent, 0, batchFlushSize)
	flush := func(flushCtx context.Context) {
		if len(batch) == 0 {
			return
		}
		_ = t.writeBatch(flushCtx, batch)
		batch = batch[:0]
	}

	for {
		select {
		case <-ctx.Done():
			// Drain remaining queued events with a short shutdown context.
			drainCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			for {
				select {
				case ev := <-t.ch:
					batch = append(batch, ev)
					if len(batch) >= batchFlushSize {
						flush(drainCtx)
					}
				default:
					flush(drainCtx)
					cancel()
					return
				}
			}
		case ev := <-t.ch:
			batch = append(batch, ev)
			if len(batch) >= batchFlushSize {
				flush(ctx)
			}
		case <-ticker.C:
			flush(ctx)
			t.pruneActiveReaders(time.Now().UTC())
		}
	}
}

// Flush drains all currently buffered events and persists them immediately.
func (t *Tracker) Flush(ctx context.Context) error {
	var batch []domain.AnalyticsEvent
	for {
		select {
		case ev := <-t.ch:
			batch = append(batch, ev)
		default:
			if len(batch) == 0 {
				return nil
			}
			return t.writeBatch(ctx, batch)
		}
	}
}

func (t *Tracker) writeBatch(ctx context.Context, batch []domain.AnalyticsEvent) error {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()

	now := time.Now().UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	seenToday := make(map[string]bool, len(batch))

	for i := range batch {
		vh := batch[i].VisitorHash
		if seenToday[vh] {
			batch[i].IsUnique = false
			continue
		}
		exists, err := t.repo.HasVisitorToday(ctx, vh, dayStart)
		if err == nil && !exists {
			batch[i].IsUnique = true
		} else {
			batch[i].IsUnique = false
		}
		seenToday[vh] = true
	}

	return t.repo.InsertBatch(ctx, batch)
}

// ActiveReaders returns the number of unique visitor hashes active within the last 5 minutes.
func (t *Tracker) ActiveReaders() int {
	now := time.Now().UTC()
	t.pruneActiveReaders(now)
	t.activeMu.RLock()
	defer t.activeMu.RUnlock()
	return len(t.active)
}

func (t *Tracker) recordActiveReader(hash string, now time.Time) {
	t.activeMu.Lock()
	if _, exists := t.active[hash]; !exists && len(t.active) >= 20000 {
		cutoff := now.Add(-activeReaderTTL)
		for k, seen := range t.active {
			if seen.Before(cutoff) {
				delete(t.active, k)
			}
		}
		if len(t.active) >= 20000 {
			t.activeMu.Unlock()
			return
		}
	}
	t.active[hash] = now
	t.activeMu.Unlock()
}

func (t *Tracker) pruneActiveReaders(now time.Time) {
	cutoff := now.Add(-activeReaderTTL)
	t.activeMu.Lock()
	for k, seen := range t.active {
		if seen.Before(cutoff) {
			delete(t.active, k)
		}
	}
	t.activeMu.Unlock()
}

func (t *Tracker) dailySalt(ctx context.Context, now time.Time) string {
	today := now.UTC().Format("2006-01-02")

	t.saltMu.Lock()
	defer t.saltMu.Unlock()

	if t.saltDate == today && t.salt != "" {
		return t.salt
	}

	if t.settings != nil {
		storedDate, errD := t.settings.Get(ctx, saltDateKey)
		storedSalt, errS := t.settings.Get(ctx, saltSettingKey)
		if errD == nil && errS == nil && storedDate == today && storedSalt != "" {
			t.saltDate = today
			t.salt = storedSalt
			return t.salt
		}
	}

	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	newSalt := hex.EncodeToString(buf)
	t.saltDate = today
	t.salt = newSalt

	if t.settings != nil {
		_ = t.settings.SetMany(ctx, map[string]string{
			saltDateKey:    today,
			saltSettingKey: newSalt,
		})
	}
	return newSalt
}

func computeVisitorHash(salt, ip, ua string) string {
	sum := sha256.Sum256([]byte(salt + "|" + ip + "|" + ua))
	return hex.EncodeToString(sum[:])
}

func isExcludedPath(path, adminPrefix string) bool {
	if adminPrefix == "" {
		adminPrefix = "/_sysadmin"
	}
	if strings.HasPrefix(path, adminPrefix) ||
		strings.HasPrefix(path, "/api/") ||
		strings.HasPrefix(path, "/static/") ||
		strings.HasPrefix(path, "/media/") ||
		strings.HasPrefix(path, "/setup") {
		return true
	}
	switch path {
	case "/metrics", "/favicon.ico", "/robots.txt", "/sitemap.xml", "/rss.xml":
		return true
	}
	return false
}

// IsBotUserAgent detects common crawler, feed reader, and CLI automation user agents.
func IsBotUserAgent(ua string) bool {
	if strings.TrimSpace(ua) == "" {
		return true
	}
	l := strings.ToLower(ua)
	botTokens := []string{
		"bot", "crawler", "spider", "slurp", "curl/", "wget/",
		"python-requests", "go-http-client", "headless", "lighthouse",
		"uptime", "monitoring", "pingdom", "ahrefs", "semrush",
	}
	for _, tok := range botTokens {
		if strings.Contains(l, tok) {
			return true
		}
	}
	return false
}

// ParseOS extracts a coarse OS family name from a User-Agent string.
func ParseOS(ua string) string {
	l := strings.ToLower(ua)
	switch {
	case strings.Contains(l, "android"):
		return "Android"
	case strings.Contains(l, "iphone") || strings.Contains(l, "ipad") || strings.Contains(l, "ios"):
		return "iOS"
	case strings.Contains(l, "windows"):
		return "Windows"
	case strings.Contains(l, "mac os x") || strings.Contains(l, "macintosh"):
		return "macOS"
	case strings.Contains(l, "linux"):
		return "Linux"
	default:
		return "Other"
	}
}

// ParseBrowser extracts a coarse browser family name from a User-Agent string.
func ParseBrowser(ua string) string {
	l := strings.ToLower(ua)
	switch {
	case strings.Contains(l, "edg/"):
		return "Edge"
	case strings.Contains(l, "opr/") || strings.Contains(l, "opera"):
		return "Opera"
	case strings.Contains(l, "firefox/"):
		return "Firefox"
	case strings.Contains(l, "chrome/") || strings.Contains(l, "chromium/"):
		return "Chrome"
	case strings.Contains(l, "safari/"):
		return "Safari"
	default:
		return "Other"
	}
}

func sanitizeReferrer(raw, currentHost string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	if strings.EqualFold(u.Host, currentHost) {
		return ""
	}
	return strings.ToLower(u.Host)
}
