package server

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path"
	"runtime/debug"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/analytics"
	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/security"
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

// AdminRouteState holds the active runtime admin routing and access-control settings.
type AdminRouteState struct {
	MountPath   string
	ActivePath  string
	Conceal     bool
	IPAllowlist *security.IPAllowlist
}

// AdminRouteOptions supplies optional callbacks for enhanced admin route access control.
type AdminRouteOptions struct {
	// UserSessionFn resolves an active end-user session (e.g. simplecms_user_session).
	UserSessionFn func(*http.Request) (*domain.UserSession, *domain.User)
	// CanAccessAdminPanel reports whether user holds at least one admin panel permission.
	CanAccessAdminPanel func(context.Context, *domain.User) bool
}

// AdminNavMiddleware marks the request context with the active admin path only
// when the caller holds a valid admin session authorized to access the admin panel.
// Anonymous visitors and ordinary non-admin users never receive admin nav context.
func AdminNavMiddleware(
	authMgr *auth.Manager,
	opts AdminRouteOptions,
	adminPathFn func() string,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authMgr != nil && opts.CanAccessAdminPanel != nil && !strings.HasPrefix(r.URL.Path, "/static/") && authMgr.HasSessionCookie(r) {
				if _, user, err := authMgr.Authenticate(r); err == nil && user != nil {
					w.Header().Set("Cache-Control", "private, no-store")
					if opts.UserSessionFn != nil {
						if _, public := opts.UserSessionFn(r); public != nil && public.ID != user.ID {
							// Revoke conflicting sessions before any handler can prefer the admin cookie.
							if err := authMgr.DestroySession(r.Context(), w, r); err != nil {
								http.Error(w, "Failed to end admin session", http.StatusInternalServerError)
								return
							}
							next.ServeHTTP(w, r)
							return
						}
					}
					if !opts.CanAccessAdminPanel(r.Context(), user) {
						next.ServeHTTP(w, r)
						return
					}
					adminPath := "/_sysadmin"
					if adminPathFn != nil {
						if p := strings.TrimRight(strings.TrimSpace(adminPathFn()), "/"); p != "" {
							adminPath = p
						}
					}
					r = r.WithContext(handler.WithAdminNav(r.Context(), adminPath))
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// AdminRouteMiddleware enforces dynamic admin_path rewriting, obsolete prefix 404s,
// IPAllowlist across all admin routes, and admin_conceal 404s for unauthenticated subpaths.
// Public pages are left completely untouched.
func AdminRouteMiddleware(
	getState func() AdminRouteState,
	cfMgr *cloudflare.Manager,
	authMgr *auth.Manager,
	audit domain.AuditRepository,
	notFoundFn http.HandlerFunc,
) func(http.Handler) http.Handler {
	return AdminRouteMiddlewareWithOptions(getState, cfMgr, authMgr, audit, notFoundFn, AdminRouteOptions{})
}

// AdminRouteMiddlewareWithOptions enforces dynamic admin_path rewriting, obsolete prefix 404s,
// IPAllowlist, admin_conceal, non-admin user isolation (403/404), and 401/404 for unauthenticated
// non-navigation admin requests while preserving browser GET/HEAD login redirects when not concealed.
func AdminRouteMiddlewareWithOptions(
	getState func() AdminRouteState,
	cfMgr *cloudflare.Manager,
	authMgr *auth.Manager,
	audit domain.AuditRepository,
	notFoundFn http.HandlerFunc,
	opts AdminRouteOptions,
) func(http.Handler) http.Handler {
	deny404 := func(w http.ResponseWriter, r *http.Request) {
		if notFoundFn != nil {
			notFoundFn(w, r)
			return
		}
		http.NotFound(w, r)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if getState == nil {
				next.ServeHTTP(w, r)
				return
			}
			st := getState()
			activePath := strings.TrimRight(strings.TrimSpace(st.ActivePath), "/")
			mountPath := strings.TrimRight(strings.TrimSpace(st.MountPath), "/")
			if activePath == "" {
				activePath = "/_sysadmin"
			}
			if mountPath == "" {
				mountPath = activePath
			}

			rawPath := r.URL.Path
			cleanPath := path.Clean(rawPath)
			if cleanPath == "." {
				cleanPath = "/"
			}

			matchesActive := pathHasPrefix(rawPath, activePath) || pathHasPrefix(cleanPath, activePath)
			if matchesActive {
				w.Header().Set("Cache-Control", "private, no-store")
				// 1. Enforce IP allowlist across all admin routes (login, 2FA, pages, APIs, SSE, backups, security).
				if st.IPAllowlist != nil && st.IPAllowlist.Enabled() {
					clientIP := auth.ClientIP(r)
					if cfMgr != nil {
						clientIP = cfMgr.ClientIP(r)
					}
					if !st.IPAllowlist.Allow(clientIP) {
						if audit != nil {
							daySalt := time.Now().UTC().Format("2006-01-02")
							sum := sha256.Sum256([]byte(daySalt + ":" + clientIP))
							ipHash := hex.EncodeToString(sum[:8])
							_ = audit.Record(r.Context(), &domain.AuditEntry{
								Actor:  "anonymous",
								Action: "admin.ip_denied",
								Target: rawPath,
								Status: "denied",
								Detail: "ip_hash=" + ipHash,
							})
						}
						if st.Conceal {
							deny404(w, r)
							return
						}
						http.Error(w, "Forbidden", http.StatusForbidden)
						return
					}
				}

				// 2. Enforce admin session authorization, non-admin isolation, conceal, and API 401s.
				sub := adminSubpath(cleanPath, activePath)
				isAuthGate := sub == "/login" || sub == "/login/2fa"
				isLogout := sub == "/logout"

				adminAuthed := false
				var adminUser *domain.User
				if authMgr != nil && authMgr.HasSessionCookie(r) {
					if _, u, err := authMgr.Authenticate(r); err == nil && u != nil {
						adminAuthed = true
						adminUser = u
					}
				}

				if adminAuthed {
					// Active admin session must still hold admin panel permission (e.g. if demoted).
					if !isLogout && opts.CanAccessAdminPanel != nil && !opts.CanAccessAdminPanel(r.Context(), adminUser) {
						if st.Conceal {
							deny404(w, r)
							return
						}
						http.Error(w, "Forbidden", http.StatusForbidden)
						return
					}
				} else {
					// Authenticated ordinary end-users without admin panel permission receive 404 (concealed)
					// or 403 Forbidden (non-concealed); never redirect them to <admin>/login.
					if opts.UserSessionFn != nil {
						if _, endUser := opts.UserSessionFn(r); endUser != nil {
							allowed := false
							if opts.CanAccessAdminPanel != nil {
								allowed = opts.CanAccessAdminPanel(r.Context(), endUser)
							} else {
								allowed = endUser.Role == "admin"
							}
							if !allowed || !isAuthGate {
								if st.Conceal {
									deny404(w, r)
									return
								}
								http.Error(w, "Forbidden", http.StatusForbidden)
								return
							}
						}
					}

					if !isAuthGate {
						if st.Conceal {
							if !isLogout {
								deny404(w, r)
								return
							}
							if isAdminAPIOrNonNavRequest(r, sub) {
								deny404(w, r)
								return
							}
						} else if isAdminAPIOrNonNavRequest(r, sub) {
							http.Error(w, "Unauthorized", http.StatusUnauthorized)
							return
						}
					}
				}

				// 3. Rewrite dynamic activePath -> canonical mountPath registered on ServeMux.
				if activePath != mountPath {
					// Reject non-canonical subpaths (//, /./, /../) so ServeMux never emits a 301 disclosing mountPath.
					if rawPath != cleanPath && rawPath != activePath+"/" {
						deny404(w, r)
						return
					}
					tail := ""
					if cleanPath != activePath {
						tail = adminSubpath(cleanPath, activePath)
						if tail == "/" {
							tail = ""
						}
					}
					r2 := r.Clone(r.Context())
					u2 := *r.URL
					u2.Path = mountPath + tail
					u2.RawPath = ""
					r2.URL = &u2
					next.ServeHTTP(w, r2)
					return
				}

				next.ServeHTTP(w, r)
				return
			}

			// Obsolete mountPath or default /_sysadmin returns genuine 404 once admin_path has moved.
			if (activePath != mountPath && (pathHasPrefix(rawPath, mountPath) || pathHasPrefix(cleanPath, mountPath))) ||
				(activePath != "/_sysadmin" && (pathHasPrefix(rawPath, "/_sysadmin") || pathHasPrefix(cleanPath, "/_sysadmin"))) {
				deny404(w, r)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func isAdminAPIOrNonNavRequest(r *http.Request, sub string) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return true
	}
	if strings.HasPrefix(sub, "/sse/") {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("HX-Request")), "true") {
		return true
	}
	lowerSub := strings.ToLower(sub)
	if strings.HasSuffix(lowerSub, ".json") || strings.HasSuffix(lowerSub, ".zip") {
		return true
	}
	return acceptsJSONOverHTML(r.Header.Get("Accept"))
}

func acceptsJSONOverHTML(accept string) bool {
	if accept == "" {
		return false
	}
	lower := strings.ToLower(accept)
	jsonIdx := strings.Index(lower, "application/json")
	if jsonIdx < 0 {
		return false
	}
	htmlIdx := strings.Index(lower, "text/html")
	if htmlIdx < 0 {
		return true
	}
	return jsonIdx < htmlIdx
}

func pathHasPrefix(p, prefix string) bool {
	return p == prefix || strings.HasPrefix(p, prefix+"/")
}

func adminSubpath(p, prefix string) string {
	if p == prefix {
		return "/"
	}
	sub := strings.TrimPrefix(p, prefix)
	if sub == "" {
		return "/"
	}
	return sub
}

// XRobotsMiddlewareWithAdminPath sets X-Robots-Tag using a custom admin path prefix.
func XRobotsMiddlewareWithAdminPath(settings domain.SettingsRepository, adminPath string) func(http.Handler) http.Handler {
	adminPath = strings.TrimRight(strings.TrimSpace(adminPath), "/")
	if adminPath == "" {
		adminPath = "/_sysadmin"
	}
	return XRobotsMiddlewareWithAdminPathFunc(settings, func() string { return adminPath })
}

// XRobotsMiddlewareWithAdminPathFunc sets X-Robots-Tag tracking dynamic runtime admin_path changes.
func XRobotsMiddlewareWithAdminPathFunc(settings domain.SettingsRepository, adminPathFn func() string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			adminPath := "/_sysadmin"
			if adminPathFn != nil {
				if p := strings.TrimRight(strings.TrimSpace(adminPathFn()), "/"); p != "" {
					adminPath = p
				}
			}
			p := r.URL.Path
			isServicePath := pathHasPrefix(p, adminPath) ||
				strings.HasPrefix(p, "/setup") ||
				strings.HasPrefix(p, "/api/") ||
				strings.HasPrefix(p, "/auth/") ||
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
