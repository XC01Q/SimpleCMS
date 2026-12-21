package server

import (
	"bufio"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/analytics"
	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/metrics"
)

const (
	defaultCSP   = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
	turnstileCSP = "default-src 'self'; script-src 'self' https://challenges.cloudflare.com; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; frame-src 'self' https://challenges.cloudflare.com; connect-src 'self' https://challenges.cloudflare.com; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
)

// SecurityHeaders attaches strict HTTP security headers to every response.
func SecurityHeaders(next http.Handler) http.Handler {
	return SecurityHeadersWithTurnstile(nil)(next)
}

// SecurityHeadersWithTurnstile attaches strict HTTP security headers and allows
// challenges.cloudflare.com only when Turnstile is active.
func SecurityHeadersWithTurnstile(isTurnstileEnabled func(*http.Request) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Del("Server")
			h.Del("X-Powered-By")
			csp := defaultCSP
			if isTurnstileEnabled != nil && isTurnstileEnabled(r) {
				csp = turnstileCSP
			}
			h.Set("Content-Security-Policy", csp)
			h.Set("X-Frame-Options", "DENY")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
			if r.TLS != nil {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Recoverer catches panics in HTTP handlers and returns a 500 Internal Server Error.
func Recoverer(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					logger.Error("http handler panic",
						"panic", rec,
						"method", r.Method,
						"path", r.URL.Path,
						"stack", string(debug.Stack()),
					)
					http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// statusRecorder captures the HTTP status code while preserving http.Flusher for SSE.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (sr *statusRecorder) WriteHeader(code int) {
	if !sr.wroteHeader {
		sr.status = code
		sr.wroteHeader = true
	}
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(b []byte) (int, error) {
	if !sr.wroteHeader {
		sr.status = http.StatusOK
		sr.wroteHeader = true
	}
	return sr.ResponseWriter.Write(b)
}

func (sr *statusRecorder) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (sr *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hj, ok := sr.ResponseWriter.(http.Hijacker); ok {
		return hj.Hijack()
	}
	return nil, nil, fmt.Errorf("underlying ResponseWriter does not implement http.Hijacker")
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

// RequestLogger logs requests via slog, updates telemetry latency, and publishes to EventBus "logs".
func RequestLogger(logger *slog.Logger, bus *eventbus.Bus, collector *metrics.Collector) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{
				ResponseWriter: w,
				status:         http.StatusOK,
			}

			next.ServeHTTP(rec, r)

			dur := time.Since(start)
			if collector != nil && !strings.Contains(r.URL.Path, "/sse/") {
				collector.RecordHTTP(dur)
			}

			logger.Info("http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration_ms", dur.Milliseconds(),
			)

			if bus != nil {
				bus.Publish(eventbus.Event{
					Topic:     "logs",
					Type:      "http",
					Timestamp: time.Now().UTC(),
					Payload: map[string]any{
						"method":      r.Method,
						"path":        r.URL.Path,
						"status":      rec.status,
						"duration_ms": dur.Milliseconds(),
						"line":        fmt.Sprintf("[HTTP %d] %s %s (%dms)", rec.status, r.Method, r.URL.Path, dur.Milliseconds()),
					},
				})
			}
		})
	}
}

// AnalyticsMiddleware records privacy-first page views for public GET requests when enabled.
func AnalyticsMiddleware(tracker *analytics.Tracker, settings domain.SettingsRepository, authMgr *auth.Manager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tracker != nil && r.Method == http.MethodGet {
				enabled := true
				if settings != nil {
					if v, err := settings.Get(r.Context(), "feature_analytics"); err == nil && v == "false" {
						enabled = false
					}
				}
				if enabled {
					isAdmin := false
					if authMgr != nil && authMgr.HasSessionCookie(r) {
						if _, _, err := authMgr.Authenticate(r); err == nil {
							isAdmin = true
						}
					}
					tracker.Track(r, isAdmin)
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// XRobotsMiddleware sets X-Robots-Tag: noindex, nofollow on admin/setup/API/metrics routes
// and globally across the site when seo_index_site == "false".
func XRobotsMiddleware(settings domain.SettingsRepository) func(http.Handler) http.Handler {
	return XRobotsMiddlewareWithAdminPath(settings, "/_sysadmin")
}

// XRobotsMiddlewareWithAdminPath sets X-Robots-Tag using a custom admin path prefix.
func XRobotsMiddlewareWithAdminPath(settings domain.SettingsRepository, adminPath string) func(http.Handler) http.Handler {
	adminPath = strings.TrimRight(strings.TrimSpace(adminPath), "/")
	if adminPath == "" {
		adminPath = "/_sysadmin"
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := r.URL.Path
			isServicePath := strings.HasPrefix(p, adminPath) ||
				strings.HasPrefix(p, "/setup") ||
				strings.HasPrefix(p, "/api/") ||
				p == "/metrics" ||
				p == "/me" || strings.HasPrefix(p, "/me/") ||
				p == "/login" || p == "/register" || p == "/recover"

			globalNoIndex := false
			if !isServicePath && settings != nil {
				if v, err := settings.Get(r.Context(), "seo_index_site"); err == nil && v == "false" {
					globalNoIndex = true
				}
			}

			if isServicePath || globalNoIndex {
				w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			}
			next.ServeHTTP(w, r)
		})
	}
}
