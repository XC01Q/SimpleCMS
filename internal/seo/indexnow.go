package seo

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

const (
	defaultIndexNowEndpoint = "https://api.indexnow.org/indexnow"
	indexNowQueueCap        = 256
	indexNowMaxBatch        = 100
)

// IndexNowService asynchronously submits published/updated/deleted URLs to IndexNow.
type IndexNowService struct {
	settings domain.SettingsRepository
	logs     domain.IndexNowRepository
	baseURL  string

	mu           sync.RWMutex
	endpoint     string
	allowedHosts map[string]bool
	httpClient   *http.Client
	retryDelay   time.Duration
	lastSubmit   time.Time

	queue chan string
}

// NewIndexNowService creates an IndexNowService.
func NewIndexNowService(settings domain.SettingsRepository, logs domain.IndexNowRepository, baseURL string) *IndexNowService {
	return &IndexNowService{
		settings: settings,
		logs:     logs,
		baseURL:  strings.TrimRight(baseURL, "/"),
		endpoint: defaultIndexNowEndpoint,
		allowedHosts: map[string]bool{
			"api.indexnow.org": true,
		},
		retryDelay: 300 * time.Millisecond,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		queue: make(chan string, indexNowQueueCap),
	}
}

// SetEndpointForTest overrides the IndexNow API endpoint for httptest tests.
func (s *IndexNowService) SetEndpointForTest(rawURL string) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endpoint = rawURL
	s.allowedHosts[strings.ToLower(u.Host)] = true
	s.retryDelay = 10 * time.Millisecond
}

// GenerateKey creates a random 32-char hexadecimal IndexNow verification key.
func GenerateIndexNowKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Enqueue schedules URLs for async IndexNow submission without blocking callers.
func (s *IndexNowService) Enqueue(urls ...string) {
	if s == nil {
		return
	}
	for _, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		select {
		case s.queue <- u:
		default:
			// Drop on full queue to avoid blocking CMS writes.
		}
	}
}

// Run drains the queue in batches until ctx is cancelled.
func (s *IndexNowService) Run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	seen := make(map[string]struct{})
	var batch []string

	flush := func() {
		if len(batch) == 0 {
			return
		}
		_, _ = s.SubmitNow(ctx, batch)
		batch = batch[:0]
		clear(seen)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case u := <-s.queue:
			if _, ok := seen[u]; !ok {
				seen[u] = struct{}{}
				batch = append(batch, u)
			}
			if len(batch) >= indexNowMaxBatch {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

// SubmitNow validates configuration and posts urlList to IndexNow with backoff retries.
func (s *IndexNowService) SubmitNow(ctx context.Context, urls []string) (int, error) {
	if len(urls) == 0 {
		return 0, nil
	}
	all, err := s.settings.GetAll(ctx)
	if err != nil {
		return 0, err
	}
	gs := LoadGlobalSettings(all)
	if !gs.IndexSite || gs.IndexNowKey == "" {
		return 0, nil
	}

	base := strings.TrimSpace(all["site_domain"])
	if base == "" {
		base = s.baseURL
	}
	parsedBase, err := url.Parse(base)
	if err != nil || parsedBase.Host == "" {
		return 0, fmt.Errorf("invalid site domain for IndexNow")
	}
	baseHost := parsedBase.Host
	baseOrigin := strings.TrimRight(base, "/")

	dedup := make(map[string]struct{}, len(urls))
	cleanURLs := make([]string, 0, len(urls))
	for _, raw := range urls {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if strings.HasPrefix(raw, "/") {
			raw = baseOrigin + raw
		}
		u, uErr := url.Parse(raw)
		if uErr != nil || !strings.EqualFold(u.Host, baseHost) {
			continue
		}
		if _, exists := dedup[raw]; !exists {
			dedup[raw] = struct{}{}
			cleanURLs = append(cleanURLs, raw)
		}
	}
	if len(cleanURLs) == 0 {
		return 0, nil
	}

	s.mu.Lock()
	// Rate cap: at least 500ms between live batches
	if !s.lastSubmit.IsZero() && time.Since(s.lastSubmit) < s.retryDelay {
		wait := s.retryDelay - time.Since(s.lastSubmit)
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(wait):
		}
		s.mu.Lock()
	}
	endpoint := s.endpoint
	allowed := s.allowedHosts
	retryDelay := s.retryDelay
	s.lastSubmit = time.Now()
	s.mu.Unlock()

	epURL, err := url.Parse(endpoint)
	if err != nil || !allowed[strings.ToLower(epURL.Host)] {
		return 0, fmt.Errorf("disallowed IndexNow host")
	}

	payload, err := json.Marshal(map[string]any{
		"host":        baseHost,
		"key":         gs.IndexNowKey,
		"keyLocation": baseOrigin + "/" + gs.IndexNowKey + ".txt",
		"urlList":     cleanURLs,
	})
	if err != nil {
		return 0, err
	}

	var statusCode int
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return statusCode, ctx.Err()
			case <-time.After(retryDelay * time.Duration(1<<(attempt-1))):
			}
		}

		reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if reqErr != nil {
			cancel()
			lastErr = reqErr
			continue
		}
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		req.Header.Set("User-Agent", "Mozilla/5.0")

		resp, doErr := s.httpClient.Do(req)
		if doErr != nil {
			cancel()
			lastErr = doErr
			continue
		}
		statusCode = resp.StatusCode
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		cancel()

		if statusCode == http.StatusOK || statusCode == http.StatusAccepted {
			lastErr = nil
			break
		}
		lastErr = fmt.Errorf("indexnow returned status %d", statusCode)
		if statusCode != http.StatusTooManyRequests && statusCode < 500 {
			break
		}
	}

	resultMsg := "ok"
	if lastErr != nil {
		resultMsg = lastErr.Error()
	}
	if s.logs != nil {
		_ = s.logs.Record(ctx, &domain.IndexNowLog{
			URLCount:   len(cleanURLs),
			StatusCode: statusCode,
			Result:     resultMsg,
		})
	}
	return statusCode, lastErr
}
