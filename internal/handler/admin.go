package handler

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/accounts"
	"github.com/simplecms/simplecms/internal/analytics"
	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/module"
	"github.com/simplecms/simplecms/internal/oauth"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/security"
	"github.com/simplecms/simplecms/internal/seo"
	"github.com/simplecms/simplecms/internal/turnstile"
)

const (
	// TwoFactorChallengeCookieName stores the signed short-lived 2FA challenge ID.
	TwoFactorChallengeCookieName = "simplecms_2fa_challenge"
	twoFactorChallengeMaxAge     = 300
	challengeSecretSettingKey    = "challenge_secret"
)

// TwoFactorChallengeViewData carries safe display context for admin_login_2fa.html.
type TwoFactorChallengeViewData struct {
	Provider string
}

type ctxKey int

const (
	ctxSessionKey ctxKey = iota + 1
	ctxUserKey
)

// AdminHandler serves the /_sysadmin Control Center, CRUD editors, backups, and SSE logs.
type AdminHandler struct {
	renderer          *TemplateRenderer
	settings          domain.SettingsRepository
	users             domain.UserRepository
	authMgr           *auth.Manager
	csrfMgr           *auth.CSRFManager
	posts             *cms.PostService
	constructs        *cms.ConstructService
	media             *cms.MediaService
	backup            *cms.BackupService
	analytics         domain.AnalyticsRepository
	tracker           *analytics.Tracker
	collector         *metrics.Collector
	bus               *eventbus.Bus
	turnstile         *turnstile.Service
	indexNow          *seo.IndexNowService
	cfPurgeFn         func(ctx context.Context, urls []string)
	registry          *module.Registry
	authorizer        domain.Authorizer
	audit             domain.AuditRepository
	loginLimiter      *accounts.AccountLimiter
	sseLimit          *security.SSELimiter
	baseURL           string
	modCheck          func(string) bool
	userSessFn        func(*http.Request) (*domain.UserSession, *domain.User)
	onSync            func(context.Context)
	adminPath         string
	mountPath         string
	totpSvc           *auth.TOTPService
	oauthSvc          *oauth.Service
	secureCookies     bool
	challengeSecretMu sync.RWMutex
	challengeSecret   []byte
}

// SetMountPath records the canonical internal ServeMux prefix for admin routes
// when runtime admin_path is dynamically rewritten by AdminRouteMiddleware.
func (h *AdminHandler) SetMountPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.mountPath = p
}

func (h *AdminHandler) adminSubpath(reqPath string) (string, bool) {
	for _, prefix := range []string{h.adminBase(), h.mountPath} {
		if prefix == "" {
			continue
		}
		if reqPath == prefix {
			return "/", true
		}
		if strings.HasPrefix(reqPath, prefix+"/") {
			return strings.TrimPrefix(reqPath, prefix), true
		}
	}
	return "", false
}

// SetTOTPService attaches the TOTP 2FA service and cookie Secure flag for 2FA challenges.
func (h *AdminHandler) SetTOTPService(svc *auth.TOTPService, secureCookies bool) {
	h.totpSvc = svc
	h.secureCookies = secureCookies
}

// SetOAuthService attaches the OAuth/OIDC service so login pages can show enabled providers.
func (h *AdminHandler) SetOAuthService(svc *oauth.Service) {
	h.oauthSvc = svc
}

var dummyPasswordHash string

func init() {
	if h, err := auth.HashPassword("simplecms-timing-equalizer-dummy-password"); err == nil {
		dummyPasswordHash = h
	}
}

// SetAdminPath sets the admin route prefix (default "/_sysadmin").
func (h *AdminHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

func (h *AdminHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

// NewAdminHandler creates an AdminHandler.
func NewAdminHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	users domain.UserRepository,
	authMgr *auth.Manager,
	csrfMgr *auth.CSRFManager,
	posts *cms.PostService,
	constructs *cms.ConstructService,
	media *cms.MediaService,
	backup *cms.BackupService,
	analyticsRepo domain.AnalyticsRepository,
	tracker *analytics.Tracker,
	collector *metrics.Collector,
	bus *eventbus.Bus,
	ts *turnstile.Service,
) *AdminHandler {
	return &AdminHandler{
		renderer:     renderer,
		settings:     settings,
		users:        users,
		authMgr:      authMgr,
		csrfMgr:      csrfMgr,
		posts:        posts,
		constructs:   constructs,
		media:        media,
		backup:       backup,
		analytics:    analyticsRepo,
		tracker:      tracker,
		collector:    collector,
		bus:          bus,
		turnstile:    ts,
		loginLimiter: accounts.NewAccountLimiter(1*time.Second, 60*time.Second, 5),
		sseLimit:     security.NewSSELimiter(5, 200),
	}
}

// SetBaseURL installs the fallback base URL (SIMPLECMS_BASE_URL) for URL validation.
func (h *AdminHandler) SetBaseURL(u string) {
	h.baseURL = strings.TrimRight(strings.TrimSpace(u), "/")
}

// SetAuditRepo attaches the audit log repository for sensitive admin actions (e.g., backups).
func (h *AdminHandler) SetAuditRepo(repo domain.AuditRepository) {
	h.audit = repo
}

// SetUserSessionResolver attaches a callback to resolve end-user sessions so ordinary
// logged-in users receive 403 Forbidden instead of admin login redirects.
func (h *AdminHandler) SetUserSessionResolver(fn func(*http.Request) (*domain.UserSession, *domain.User)) {
	h.userSessFn = fn
}

// SetOnSync attaches a callback invoked after module states change (e.g. to resync RBAC permissions).
func (h *AdminHandler) SetOnSync(fn func(context.Context)) {
	h.onSync = fn
}

func (h *AdminHandler) hasNonAdminUserSession(r *http.Request) bool {
	if h.userSessFn == nil {
		return false
	}
	_, u := h.userSessFn(r)
	return u != nil && !h.canAccessAdminPanel(r.Context(), u)
}

func (h *AdminHandler) isAPIOrNonNavRequest(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return true
	}
	if strings.EqualFold(r.Header.Get("HX-Request"), "true") {
		return true
	}
	if sub, ok := h.adminSubpath(r.URL.Path); ok && strings.HasPrefix(sub, "/sse/") {
		return true
	}
	lowerPath := strings.ToLower(r.URL.Path)
	if strings.HasSuffix(lowerPath, ".json") || strings.HasSuffix(lowerPath, ".zip") {
		return true
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	if strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html") {
		return true
	}
	return false
}

func (h *AdminHandler) uploadLimit() int64 {
	if h.media != nil {
		return h.media.MaxUploadBytes()
	}
	return cms.MaxUploadBytes
}

func (h *AdminHandler) can(ctx context.Context, user *domain.User, perm string) bool {
	if user == nil || h.authorizer == nil {
		return false
	}
	return h.authorizer.Can(ctx, user, perm, nil)
}

// RequireAuth enforces valid signed admin session cookies and re-validates admin panel access.
func (h *AdminHandler) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, user, err := h.authMgr.Authenticate(r)
		if err != nil {
			if h.hasNonAdminUserSession(r) {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			if h.isAPIOrNonNavRequest(r) {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, h.adminBase()+"/login", http.StatusFound)
			return
		}
		if !h.canAccessAdminPanel(r.Context(), user) {
			_ = h.authMgr.DestroySession(r.Context(), w, r)
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		ctx := context.WithValue(r.Context(), ctxSessionKey, sess)
		ctx = context.WithValue(ctx, ctxUserKey, user)
		if h.totpSvc != nil && h.totpSvc.IsAdmin2FARequired(r.Context()) && !h.totpSvc.IsUser2FAEnabled(r.Context(), user.ID) {
			if !h.isAllowedDuring2FAEnrollment(r.URL.Path) {
				if h.isAPIOrNonNavRequest(r) {
					http.Error(w, "Two-factor authentication enrollment required", http.StatusForbidden)
					return
				}
				http.Redirect(w, r, h.adminBase()+"/security?enroll_required=1", http.StatusSeeOther)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *AdminHandler) isAllowedDuring2FAEnrollment(reqPath string) bool {
	if strings.HasPrefix(reqPath, "/static/") {
		return true
	}
	sub, ok := h.adminSubpath(reqPath)
	if !ok {
		return false
	}
	switch sub {
	case "/security",
		"/security/2fa/begin",
		"/security/2fa/confirm",
		"/logout":
		return true
	}
	return false
}

// SetAuthorizer installs the RBAC authorizer used by admin permission guards.
func (h *AdminHandler) SetAuthorizer(authz domain.Authorizer) {
	h.authorizer = authz
}

// RequirePermission enforces that the authenticated admin user holds perm via the unified Authorizer.
// When no authorizer is configured, it fails closed to role == "admin" only.
func (h *AdminHandler) RequirePermission(perm string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, user := currentSession(r)
		if !h.can(r.Context(), user, perm) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireCSRF validates the session-bound CSRF token on non-safe HTTP methods.
func (h *AdminHandler) RequireCSRF(next http.Handler) http.Handler {
	return auth.RequireSessionCSRF(next, func(r *http.Request) (*domain.Session, bool) {
		sess, ok := r.Context().Value(ctxSessionKey).(*domain.Session)
		return sess, ok
	})
}

func currentSession(r *http.Request) (*domain.Session, *domain.User) {
	sess, _ := r.Context().Value(ctxSessionKey).(*domain.Session)
	user, _ := r.Context().Value(ctxUserKey).(*domain.User)
	return sess, user
}

func (h *AdminHandler) baseData(r *http.Request, adminNav, pageTitle string) AdminViewData {
	sc := LoadSiteContextForRequest(r.Context(), r, h.settings, nil, "", true)
	sc.AdminPath = h.adminBase()
	ApplyModuleChecker(&sc, h.modCheck)
	sess, user := currentSession(r)
	sc.CurrentUser = user
	var csrfTok, username string
	if sess != nil {
		csrfTok = sess.CSRFToken
	}
	if user != nil {
		username = user.Username
	}
	return AdminViewData{
		SiteContext:   sc,
		HeadSEO:       HeadSEO{RobotsMeta: "noindex, nofollow"},
		PageTitle:     pageTitle,
		ActiveNav:     "admin",
		AdminNav:      adminNav,
		CSRFToken:     csrfTok,
		Username:      username,
		AllowedThemes: cms.AllowedThemes,
		Themes:        cms.Themes(),
	}
}

// SetSEO attaches optional IndexNow queue and Cloudflare cache purge callback.
func (h *AdminHandler) SetSEO(indexNow *seo.IndexNowService, cfPurgeFn func(ctx context.Context, urls []string)) {
	h.indexNow = indexNow
	h.cfPurgeFn = cfPurgeFn
}

// SetModuleRegistry attaches the module registry for grouped settings and nav visibility.
func (h *AdminHandler) SetModuleRegistry(reg *module.Registry) {
	h.registry = reg
	if reg != nil {
		h.modCheck = reg.IsEnabled
	}
}

// HandleLoginGet renders the admin login gate.
func (h *AdminHandler) HandleLoginGet(w http.ResponseWriter, r *http.Request) {
	if _, u, err := h.authMgr.Authenticate(r); err == nil && h.canAccessAdminPanel(r.Context(), u) {
		http.Redirect(w, r, h.adminBase(), http.StatusFound)
		return
	}
	if h.hasNonAdminUserSession(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	tok, err := h.csrfMgr.GenerateToken()
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if err := h.csrfMgr.SetFormCookie(r.Context(), w, tok); err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	sc := LoadSiteContextForRequest(r.Context(), r, h.settings, nil, "", true)
	sc.AdminPath = h.adminBase()
	sc.ShowAdminNav = false
	ApplyModuleChecker(&sc, h.modCheck)
	if h.turnstile != nil {
		tsCfg := h.turnstile.PublicConfig(r.Context(), "login")
		sc.TurnstileAnyEnabled = h.turnstile.IsAnyEnabled(r.Context())
		sc.TurnstileEnabled = tsCfg.Enabled
		sc.TurnstileSiteKey = tsCfg.SiteKey
		sc.TurnstileWidgetMode = tsCfg.WidgetMode
	}
	var oauthProviders []oauth.ProviderView
	if h.oauthSvc != nil {
		oauthProviders, _ = h.oauthSvc.ListEnabledProviders(r.Context())
	}
	var errMsg string
	switch r.URL.Query().Get("err") {
	case "2fa_expired":
		errMsg = i18n.T(sc.Lang, "auth.2fa.err_expired")
	case "oauth_failed":
		errMsg = i18n.T(sc.Lang, "auth.oauth.err_failed")
	case "oauth_unlinked":
		errMsg = i18n.T(sc.Lang, "auth.oauth.err_unlinked")
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_login.html", AdminViewData{
		SiteContext:    sc,
		HeadSEO:        HeadSEO{RobotsMeta: "noindex, nofollow"},
		PageTitle:      "Admin Login",
		ActiveNav:      "admin",
		CSRFToken:      tok,
		Error:          errMsg,
		OAuthProviders: oauthProviders,
	})
}

// HandleLoginPost verifies form CSRF + Argon2id credentials and creates a signed session cookie.
func (h *AdminHandler) HandleLoginPost(w http.ResponseWriter, r *http.Request) {
	if err := h.csrfMgr.VerifyFormToken(r); err != nil {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}

	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")

	if h.loginLimiter != nil {
		if ok, retryAfter := h.loginLimiter.Check(r, username); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(max(1, int(retryAfter.Seconds()))))
			h.renderLoginError(w, r, "Too many failed attempts. Please wait before trying again.")
			return
		}
	}

	user, err := h.users.GetByUsername(r.Context(), username)
	if err != nil {
		if dummyPasswordHash != "" {
			_, _ = auth.VerifyPassword(password, dummyPasswordHash)
		}
		if h.loginLimiter != nil {
			h.loginLimiter.RecordFailure(r, username)
		}
		h.renderLoginError(w, r, "Invalid username or password")
		return
	}
	ok, err := auth.VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		if h.loginLimiter != nil {
			h.loginLimiter.RecordFailure(r, username)
		}
		h.renderLoginError(w, r, "Invalid username or password")
		return
	}
	if user.Status != "" && user.Status != domain.UserStatusActive {
		if h.loginLimiter != nil {
			h.loginLimiter.RecordFailure(r, username)
		}
		h.renderLoginError(w, r, "Invalid username or password")
		return
	}
	if !h.canAccessAdminPanel(r.Context(), user) {
		if h.loginLimiter != nil {
			h.loginLimiter.RecordFailure(r, username)
		}
		h.renderLoginError(w, r, "Invalid username or password")
		return
	}
	if h.loginLimiter != nil {
		h.loginLimiter.RecordSuccess(username)
	}

	h.CompleteAuthenticatedLogin(w, r, user, "")
}

// CanAccessAdminPanel reports whether user holds at least one admin panel permission.
func (h *AdminHandler) CanAccessAdminPanel(ctx context.Context, user *domain.User) bool {
	return h.canAccessAdminPanel(ctx, user)
}

func (h *AdminHandler) canAccessAdminPanel(ctx context.Context, user *domain.User) bool {
	if user == nil || h.authorizer == nil {
		return false
	}
	panelPerms := []string{
		"core.admin",
		rbac.PermModerationReview,
		rbac.PermCommentModerate,
		rbac.PermRoleManage,
		rbac.PermUserManage,
		rbac.PermModuleManage,
		"datalogs.read",
		"constructs.read",
		"seo.read",
		"cloudflare.read",
		"core.media",
		"core.settings",
		"core.backup",
	}
	for _, perm := range panelPerms {
		if h.authorizer.Can(ctx, user, perm, nil) {
			return true
		}
	}
	return false
}

// CompleteAuthenticatedLogin enforces local TOTP 2FA challenge (if enabled) before
// issuing a full session, and enforces require_admin_2fa enrollment redirects.
func (h *AdminHandler) CompleteAuthenticatedLogin(w http.ResponseWriter, r *http.Request, user *domain.User, provider string) {
	if h.totpSvc != nil && h.totpSvc.IsUser2FAEnabled(r.Context(), user.ID) {
		ch, err := h.totpSvc.CreateChallenge(r.Context(), user.ID, "admin_login", provider)
		if err != nil {
			http.Error(w, "Failed to initiate two-factor challenge", http.StatusInternalServerError)
			return
		}
		if err := h.setChallengeCookie(r.Context(), w, ch.ID); err != nil {
			http.Error(w, "Failed to initiate two-factor challenge", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		// #nosec G710 -- fixed internal admin route prefix
		http.Redirect(w, r, h.adminBase()+"/login/2fa", http.StatusSeeOther)
		return
	}

	if !h.EndSession(w, r) {
		return
	}
	if _, err := h.authMgr.CreateSession(r.Context(), w, user.ID); err != nil {
		http.Error(w, "Failed to create session", http.StatusInternalServerError)
		return
	}

	if h.audit != nil {
		detail := "password"
		if provider != "" {
			detail = "oauth:" + provider
		}
		_ = h.audit.Record(r.Context(), &domain.AuditEntry{
			Actor:  user.Username,
			Action: "admin.login",
			Target: fmt.Sprintf("user:%d", user.ID),
			Status: "ok",
			Detail: detail,
		})
	}

	if h.totpSvc != nil && h.totpSvc.IsAdmin2FARequired(r.Context()) && !h.totpSvc.IsUser2FAEnabled(r.Context(), user.ID) {
		// #nosec G710 -- fixed internal admin route prefix
		http.Redirect(w, r, h.adminBase()+"/security?enroll_required=1", http.StatusSeeOther)
		return
	}

	dest := h.DefaultAdminDest(r.Context(), user)
	// #nosec G710 -- fixed internal admin route prefix
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

// DefaultAdminDest returns the landing admin route for user based on RBAC permissions.
func (h *AdminHandler) DefaultAdminDest(ctx context.Context, user *domain.User) string {
	dest := h.adminBase()
	if h.authorizer != nil && !h.authorizer.Can(ctx, user, "core.admin", nil) {
		switch {
		case h.authorizer.Can(ctx, user, rbac.PermModerationReview, nil):
			dest = h.adminBase() + "/moderation"
		case h.authorizer.Can(ctx, user, rbac.PermCommentModerate, nil):
			dest = h.adminBase() + "/comments"
		case h.authorizer.Can(ctx, user, "datalogs.read", nil):
			dest = h.adminBase() + "/posts"
		case h.authorizer.Can(ctx, user, "constructs.read", nil):
			dest = h.adminBase() + "/constructs"
		case h.authorizer.Can(ctx, user, "core.media", nil):
			dest = h.adminBase() + "/media"
		case h.authorizer.Can(ctx, user, "core.backup", nil):
			dest = h.adminBase() + "/backups"
		case h.authorizer.Can(ctx, user, rbac.PermModuleManage, nil):
			dest = h.adminBase() + "/modules"
		case h.authorizer.Can(ctx, user, "core.settings", nil):
			dest = h.adminBase() + "/settings"
		case h.authorizer.Can(ctx, user, rbac.PermRoleManage, nil):
			dest = h.adminBase() + "/roles"
		case h.authorizer.Can(ctx, user, rbac.PermUserManage, nil):
			dest = h.adminBase() + "/users"
		case h.authorizer.Can(ctx, user, "seo.read", nil):
			dest = h.adminBase() + "/seo"
		case h.authorizer.Can(ctx, user, "cloudflare.read", nil):
			dest = h.adminBase() + "/cloudflare"
		}
	}
	return dest
}

// HandleLogin2FAGet renders the TOTP / recovery code verification challenge step.
func (h *AdminHandler) HandleLogin2FAGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, u, err := h.authMgr.Authenticate(r); err == nil && h.canAccessAdminPanel(r.Context(), u) {
		http.Redirect(w, r, h.adminBase(), http.StatusFound)
		return
	}
	if h.hasNonAdminUserSession(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if _, err := h.readChallengeCookie(r); err != nil {
		http.Redirect(w, r, h.adminBase()+"/login?err=2fa_expired", http.StatusSeeOther)
		return
	}

	tok, err := h.csrfMgr.GenerateToken()
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if err := h.csrfMgr.SetFormCookie(r.Context(), w, tok); err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	sc := LoadSiteContextForRequest(r.Context(), r, h.settings, nil, "", true)
	sc.AdminPath = h.adminBase()
	sc.ShowAdminNav = false
	ApplyModuleChecker(&sc, h.modCheck)
	h.renderer.RenderPage(w, http.StatusOK, "admin_login_2fa.html", AdminViewData{
		SiteContext: sc,
		HeadSEO:     HeadSEO{RobotsMeta: "noindex, nofollow"},
		PageTitle:   "Two-Factor Verification",
		ActiveNav:   "admin",
		CSRFToken:   tok,
		TwoFactor:   &TwoFactorChallengeViewData{},
	})
}

// HandleLogin2FAPost validates CSRF + TOTP/recovery code against the signed pending challenge cookie.
func (h *AdminHandler) HandleLogin2FAPost(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := h.csrfMgr.VerifyFormToken(r); err != nil {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}
	if h.totpSvc == nil {
		http.Redirect(w, r, h.adminBase()+"/login", http.StatusSeeOther)
		return
	}
	challengeID, err := h.readChallengeCookie(r)
	if err != nil {
		h.clearChallengeCookie(w)
		http.Redirect(w, r, h.adminBase()+"/login?err=2fa_expired", http.StatusSeeOther)
		return
	}
	if h.loginLimiter != nil {
		if ok, retryAfter := h.loginLimiter.Check(r, "2fa:"+challengeID[:min(12, len(challengeID))]); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(max(1, int(retryAfter.Seconds()))))
			h.render2FAError(w, r, "Too many failed attempts. Please wait before trying again.")
			return
		}
	}

	code := strings.TrimSpace(r.FormValue("code"))
	ch, err := h.totpSvc.VerifyChallenge(r.Context(), challengeID, code)
	if err != nil {
		if errors.Is(err, auth.ErrChallengeExpired) || errors.Is(err, auth.ErrChallengeLocked) {
			h.clearChallengeCookie(w)
			http.Redirect(w, r, h.adminBase()+"/login?err=2fa_expired", http.StatusSeeOther)
			return
		}
		if h.loginLimiter != nil {
			h.loginLimiter.RecordFailure(r, "2fa:"+challengeID[:min(12, len(challengeID))])
		}
		h.render2FAError(w, r, "Invalid verification code")
		return
	}

	user, err := h.users.GetByID(r.Context(), ch.UserID)
	if err != nil || user == nil || (user.Status != "" && user.Status != domain.UserStatusActive) {
		h.clearChallengeCookie(w)
		http.Redirect(w, r, h.adminBase()+"/login?err=2fa_expired", http.StatusSeeOther)
		return
	}
	if !h.canAccessAdminPanel(r.Context(), user) {
		h.clearChallengeCookie(w)
		http.Redirect(w, r, h.adminBase()+"/login?err=2fa_expired", http.StatusSeeOther)
		return
	}

	if h.loginLimiter != nil {
		h.loginLimiter.RecordSuccess("2fa:" + challengeID[:min(12, len(challengeID))])
	}

	if !h.EndSession(w, r) {
		return
	}
	if _, err := h.authMgr.CreateSession(r.Context(), w, user.ID); err != nil {
		http.Error(w, "Failed to create session", http.StatusInternalServerError)
		return
	}
	if h.audit != nil {
		detail := "totp"
		if ch.Provider != "" {
			detail = "oauth:" + ch.Provider + "+totp"
		}
		_ = h.audit.Record(r.Context(), &domain.AuditEntry{
			Actor:  user.Username,
			Action: "admin.login_2fa",
			Target: fmt.Sprintf("user:%d", user.ID),
			Status: "ok",
			Detail: detail,
		})
	}

	dest := h.DefaultAdminDest(r.Context(), user)
	// #nosec G710 -- fixed internal admin route prefix
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

func (h *AdminHandler) render2FAError(w http.ResponseWriter, r *http.Request, msg string) {
	tok, _ := h.csrfMgr.GenerateToken()
	_ = h.csrfMgr.SetFormCookie(r.Context(), w, tok)
	sc := LoadSiteContextForRequest(r.Context(), r, h.settings, nil, "", true)
	sc.AdminPath = h.adminBase()
	sc.ShowAdminNav = false
	ApplyModuleChecker(&sc, h.modCheck)
	h.renderer.RenderPage(w, http.StatusUnauthorized, "admin_login_2fa.html", AdminViewData{
		SiteContext: sc,
		HeadSEO:     HeadSEO{RobotsMeta: "noindex, nofollow"},
		PageTitle:   "Two-Factor Verification",
		ActiveNav:   "admin",
		CSRFToken:   tok,
		Error:       msg,
		TwoFactor:   &TwoFactorChallengeViewData{},
	})
}

func (h *AdminHandler) getChallengeSecret(ctx context.Context) ([]byte, error) {
	h.challengeSecretMu.RLock()
	if len(h.challengeSecret) >= 32 {
		s := h.challengeSecret
		h.challengeSecretMu.RUnlock()
		return s, nil
	}
	h.challengeSecretMu.RUnlock()

	h.challengeSecretMu.Lock()
	defer h.challengeSecretMu.Unlock()
	if len(h.challengeSecret) >= 32 {
		return h.challengeSecret, nil
	}
	if h.settings != nil {
		raw, err := h.settings.Get(ctx, challengeSecretSettingKey)
		if err == nil && len(raw) >= 64 {
			if decoded, decErr := hex.DecodeString(raw); decErr == nil && len(decoded) >= 32 {
				h.challengeSecret = decoded
				return h.challengeSecret, nil
			}
		} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("generate challenge secret: %w", err)
	}
	if h.settings != nil {
		if err := h.settings.Set(ctx, challengeSecretSettingKey, hex.EncodeToString(buf)); err != nil {
			return nil, fmt.Errorf("persist challenge secret: %w", err)
		}
	}
	h.challengeSecret = buf
	return h.challengeSecret, nil
}

func (h *AdminHandler) setChallengeCookie(ctx context.Context, w http.ResponseWriter, challengeID string) error {
	secret, err := h.getChallengeSecret(ctx)
	if err != nil {
		return err
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(challengeID))
	sig := hex.EncodeToString(mac.Sum(nil))
	// #nosec G124 -- Secure flag is configurable via SIMPLECMS_SECURE_COOKIES
	http.SetCookie(w, &http.Cookie{
		Name:     TwoFactorChallengeCookieName,
		Value:    challengeID + "." + sig,
		Path:     "/",
		MaxAge:   twoFactorChallengeMaxAge,
		Expires:  time.Now().UTC().Add(twoFactorChallengeMaxAge * time.Second),
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteStrictMode,
	})
	return nil
}

func (h *AdminHandler) readChallengeCookie(r *http.Request) (string, error) {
	c, err := r.Cookie(TwoFactorChallengeCookieName)
	if err != nil || c.Value == "" {
		return "", domain.ErrUnauthorized
	}
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", domain.ErrUnauthorized
	}
	secret, err := h.getChallengeSecret(r.Context())
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(parts[0]))
	exp := mac.Sum(nil)
	got, err := hex.DecodeString(parts[1])
	if err != nil || !hmac.Equal(got, exp) {
		return "", domain.ErrUnauthorized
	}
	return parts[0], nil
}

func (h *AdminHandler) clearChallengeCookie(w http.ResponseWriter) {
	// #nosec G124 -- Secure flag is configurable via SIMPLECMS_SECURE_COOKIES
	http.SetCookie(w, &http.Cookie{
		Name:     TwoFactorChallengeCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *AdminHandler) renderLoginError(w http.ResponseWriter, r *http.Request, msg string) {
	tok, _ := h.csrfMgr.GenerateToken()
	_ = h.csrfMgr.SetFormCookie(r.Context(), w, tok)
	sc := LoadSiteContextForRequest(r.Context(), r, h.settings, nil, "", true)
	sc.AdminPath = h.adminBase()
	sc.ShowAdminNav = false
	ApplyModuleChecker(&sc, h.modCheck)
	if h.turnstile != nil {
		tsCfg := h.turnstile.PublicConfig(r.Context(), "login")
		sc.TurnstileAnyEnabled = h.turnstile.IsAnyEnabled(r.Context())
		sc.TurnstileEnabled = tsCfg.Enabled
		sc.TurnstileSiteKey = tsCfg.SiteKey
		sc.TurnstileWidgetMode = tsCfg.WidgetMode
	}
	var oauthProviders []oauth.ProviderView
	if h.oauthSvc != nil {
		oauthProviders, _ = h.oauthSvc.ListEnabledProviders(r.Context())
	}
	h.renderer.RenderPage(w, http.StatusUnauthorized, "admin_login.html", AdminViewData{
		SiteContext:    sc,
		HeadSEO:        HeadSEO{RobotsMeta: "noindex, nofollow"},
		PageTitle:      "Admin Login",
		ActiveNav:      "admin",
		CSRFToken:      tok,
		Error:          msg,
		OAuthProviders: oauthProviders,
	})
}

// EndSession also cancels pending two-factor login on a public account change.
func (h *AdminHandler) EndSession(w http.ResponseWriter, r *http.Request) bool {
	if _, err := r.Cookie(TwoFactorChallengeCookieName); err == nil {
		h.clearChallengeCookie(w)
	}
	if h.authMgr.HasSessionCookie(r) {
		if err := h.authMgr.DestroySession(r.Context(), w, r); err != nil {
			http.Error(w, "Failed to end admin session", http.StatusInternalServerError)
			return false
		}
	}
	return true
}

func (h *AdminHandler) HandleLogout(w http.ResponseWriter, r *http.Request) {
	if !h.EndSession(w, r) {
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// HandleDashboard renders /_sysadmin with analytics SVG chart, telemetry, and SSE log stream.
func (h *AdminHandler) HandleDashboard(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if !h.can(r.Context(), user, "core.admin") {
		if h.can(r.Context(), user, rbac.PermModerationReview) {
			http.Redirect(w, r, h.adminBase()+"/moderation", http.StatusSeeOther)
			return
		}
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	data := h.baseData(r, "dashboard", "03 // SYS_ADMIN")
	if h.collector != nil {
		snap := h.collector.Snapshot(r.Context())
		data.Metrics = snap
		data.MemMB = float64(snap.MemAllocBytes) / (1024 * 1024)
		data.DBSizeStr = formatBytes(snap.DBSizeBytes)
	}
	if h.analytics != nil {
		since := time.Now().UTC().Add(-30 * 24 * time.Hour)
		if summary, err := h.analytics.GetSummary(r.Context(), since); err == nil {
			data.Analytics = summary
		}
		if st, err := h.analytics.GetSearchTraffic(r.Context(), since); err == nil {
			data.SearchTraffic = st
		}
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_dashboard.html", data)
}

// HandlePosts lists all posts and optionally loads a selected post for editing.
func (h *AdminHandler) HandlePosts(w http.ResponseWriter, r *http.Request) {
	data := h.baseData(r, "posts", "03 // DATALOGS_EDITOR")
	posts, err := h.posts.List(r.Context(), domain.PostFilter{Limit: 100})
	if err == nil {
		data.Posts = posts
	}
	if h.media != nil {
		data.MediaList, _ = h.media.List(r.Context())
	}
	if idStr := r.URL.Query().Get("id"); idStr != "" {
		if id, err := strconv.ParseInt(idStr, 10, 64); err == nil && id > 0 {
			if p, err := h.posts.GetByID(r.Context(), id); err == nil {
				data.EditPost = p
				data.EditCoverImageURL = findMediaURL(data.MediaList, p.CoverImageID)
				revs, _ := h.posts.ListRevisions(r.Context(), p.ID)
				data.Revisions = revs
			}
		}
	}
	if r.URL.Query().Get("saved") == "1" {
		data.Success = "Post saved to SQLite."
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_posts.html", data)
}

// HandlePostSave creates or updates a datalog post (supports multipart cover image upload).
func (h *AdminHandler) HandlePostSave(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if !h.can(r.Context(), user, rbac.PermPostSubmit) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if isMultipartRequest(r) {
		limit := h.uploadLimit()
		r.Body = http.MaxBytesReader(w, r.Body, limit+(2<<20))
		// #nosec G120 -- request body bounded by MaxBytesReader above
		if err := r.ParseMultipartForm(limit + (1 << 20)); err != nil {
			h.renderPostSaveError(w, r, nil, uploadHTTPStatus(err), "Invalid multipart upload: "+err.Error())
			return
		}
	}
	reqStatus := domain.PostStatus(r.FormValue("status"))
	if (reqStatus == domain.PostStatusPublished || reqStatus == domain.PostStatusScheduled) &&
		!h.can(r.Context(), user, rbac.PermPostPublishDirect) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	idStr := strings.TrimSpace(r.FormValue("id"))
	var tags []string
	for _, t := range strings.Split(r.FormValue("tags"), ",") {
		t = strings.TrimSpace(t)
		if t != "" {
			tags = append(tags, t)
		}
	}

	var pubAt *time.Time
	if rawPub := strings.TrimSpace(r.FormValue("published_at")); rawPub != "" {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02 15:04"} {
			if parsed, err := time.Parse(layout, rawPub); err == nil {
				utc := parsed.UTC()
				pubAt = &utc
				break
			}
		}
	}

	canonicalURL := strings.TrimSpace(r.FormValue("canonical_url"))
	allSettings, _ := h.settings.GetAll(r.Context())
	baseDomain := strings.TrimRight(strings.TrimSpace(allSettings["site_domain"]), "/")
	if baseDomain == "" {
		baseDomain = h.baseURL
	}
	noIndexVal := r.FormValue("noindex") == "true" || r.FormValue("noindex") == "on"
	removeCover := r.FormValue("remove_cover") == "true" || r.FormValue("remove_cover") == "on" || r.FormValue("remove_cover") == "1"
	submittedCoverID := strings.TrimSpace(r.FormValue("cover_image_id"))
	_, coverFieldPresent := r.Form["cover_image_id"]

	post := &domain.Post{
		Slug:             r.FormValue("slug"),
		Title:            r.FormValue("title"),
		Summary:          r.FormValue("summary"),
		BodyMD:           r.FormValue("body_md"),
		Status:           domain.PostStatus(r.FormValue("status")),
		Tags:             tags,
		PublishedAt:      pubAt,
		SEOTitle:         strings.TrimSpace(r.FormValue("seo_title")),
		SEODescription:   strings.TrimSpace(r.FormValue("seo_description")),
		CanonicalURL:     canonicalURL,
		OGImageID:        strings.TrimSpace(r.FormValue("og_image_id")),
		CoverImageID:     submittedCoverID,
		NoIndex:          noIndexVal,
		Lang:             i18n.NormalizeLang(fallbackStr(r.FormValue("lang"), allSettings["site_lang"])),
		TranslationGroup: strings.TrimSpace(r.FormValue("translation_group")),
		Excerpt:          strings.TrimSpace(r.FormValue("excerpt")),
	}
	if strings.TrimSpace(r.FormValue("lang")) == "" {
		post.Lang = ""
	}

	var uploadedCoverID, oldCoverID string
	var err error
	var errStatus = http.StatusUnprocessableEntity

	// Resolve existing post authorization before saving any uploaded cover image.
	var existingPost *domain.Post
	if idStr != "" {
		id, pErr := strconv.ParseInt(idStr, 10, 64)
		if pErr != nil || id <= 0 {
			err = domain.ErrValidation
		} else {
			existingPost, err = h.posts.GetByID(r.Context(), id)
			if err == nil {
				if user == nil || (existingPost.AuthorID != user.ID && !h.can(r.Context(), user, rbac.PermPostPublishDirect)) {
					http.NotFound(w, r)
					return
				}
				oldCoverID = existingPost.CoverImageID
			}
		}
	}

	if err == nil {
		if removeCover {
			post.CoverImageID = ""
		} else if isMultipartRequest(r) && h.media != nil {
			file, hdr, fErr := r.FormFile("cover_image")
			if fErr == nil {
				defer file.Close()
				if hdr.Size > 0 {
					m, upErr := h.media.Upload(r.Context(), hdr.Filename, file, false)
					if upErr != nil {
						err = upErr
						errStatus = uploadHTTPStatus(upErr)
					} else {
						uploadedCoverID = m.ID
						post.CoverImageID = m.ID
					}
				}
			} else if !errors.Is(fErr, http.ErrMissingFile) {
				err = fErr
				errStatus = http.StatusBadRequest
			}
		}
		if err == nil && !removeCover && uploadedCoverID == "" && existingPost != nil && submittedCoverID == "" && !coverFieldPresent {
			post.CoverImageID = existingPost.CoverImageID
		}
	}

	if err == nil {
		if err = seo.ValidateSafeURL(canonicalURL, baseDomain); err == nil {
			if existingPost != nil {
				post.ID = existingPost.ID
				post.AuthorID = existingPost.AuthorID
				post.ModerationStatus = existingPost.ModerationStatus
				post.ModeratorVerified = existingPost.ModeratorVerified
				err = h.posts.Update(r.Context(), post)
			} else {
				if user != nil {
					post.AuthorID = user.ID
				}
				err = h.posts.Create(r.Context(), post)
			}
		}
	}

	if err != nil {
		if uploadedCoverID != "" && h.media != nil {
			_ = h.media.DeleteIfUnreferenced(r.Context(), uploadedCoverID)
		}
		h.renderPostSaveError(w, r, post, errStatus, err.Error())
		return
	}

	if oldCoverID != "" && oldCoverID != post.CoverImageID && h.media != nil {
		_ = h.media.DeleteIfUnreferenced(r.Context(), oldCoverID)
	}

	postPayload := eventbus.PostEventPayload{
		PostID:   post.ID,
		AuthorID: post.AuthorID,
		Slug:     post.Slug,
		Title:    post.Title,
		Lang:     post.Lang,
		Status:   string(post.Status),
		NoIndex:  post.NoIndex,
	}
	eventbus.PublishTyped(h.bus, eventbus.EventPostSubmitted, postPayload)
	if post.Status == domain.PostStatusPublished {
		eventbus.PublishTyped(h.bus, eventbus.EventPostPublished, postPayload)
	}

	if post.Status == domain.PostStatusPublished && !post.NoIndex {
		siteBase := resolveBaseURL(r, baseDomain)
		postURL := siteBase + "/datalogs/" + post.Slug
		if h.indexNow != nil {
			h.indexNow.Enqueue(postURL)
		}
		if h.cfPurgeFn != nil {
			h.cfPurgeFn(r.Context(), []string{
				postURL,
				siteBase + "/",
				siteBase + "/datalogs",
				siteBase + "/sitemap.xml",
				siteBase + "/rss.xml",
				siteBase + "/atom.xml",
			})
		}
	}

	http.Redirect(w, r, fmt.Sprintf("%s/posts?id=%d&saved=1", h.adminBase(), post.ID), http.StatusSeeOther)
}

func (h *AdminHandler) renderPostSaveError(w http.ResponseWriter, r *http.Request, post *domain.Post, status int, msg string) {
	data := h.baseData(r, "posts", "03 // DATALOGS_EDITOR")
	data.Posts, _ = h.posts.List(r.Context(), domain.PostFilter{Limit: 100})
	if h.media != nil {
		data.MediaList, _ = h.media.List(r.Context())
	}
	data.EditPost = post
	if post != nil {
		data.EditCoverImageURL = findMediaURL(data.MediaList, post.CoverImageID)
	}
	data.Error = msg
	if status <= 0 {
		status = http.StatusUnprocessableEntity
	}
	h.renderer.RenderPage(w, status, "admin_posts.html", data)
}

func findMediaURL(list []domain.Media, id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	for _, m := range list {
		if m.ID == id && m.StoredName != "" {
			return "/media/" + filepath.Base(m.StoredName)
		}
	}
	return ""
}

// HandlePostImageUpload handles POST <admin>/posts/upload-image for inline Markdown image insertion.
func (h *AdminHandler) HandlePostImageUpload(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if !h.can(r.Context(), user, "datalogs.write") && !h.can(r.Context(), user, rbac.PermPostSubmit) {
		writeJSONError(w, http.StatusForbidden, "Forbidden")
		return
	}
	handleInlineImageUpload(w, r, h.media, 0)
}

func handleInlineImageUpload(w http.ResponseWriter, r *http.Request, media *cms.MediaService, uploaderID int64) {
	w.Header().Set("Cache-Control", "no-store")
	if media == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "Media service unavailable")
		return
	}
	limit := media.MaxUploadBytes()
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20))
	// #nosec G120 -- request body bounded by MaxBytesReader above
	if err := r.ParseMultipartForm(limit + (1 << 20)); err != nil {
		writeJSONError(w, uploadHTTPStatus(err), "Invalid image upload")
		return
	}
	file, hdr, err := r.FormFile("image")
	if errors.Is(err, http.ErrMissingFile) {
		file, hdr, err = r.FormFile("file")
	}
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "Image file is required")
		return
	}
	defer file.Close()

	m, err := media.UploadForUser(r.Context(), hdr.Filename, file, false, uploaderID)
	if err != nil {
		writeJSONError(w, uploadHTTPStatus(err), err.Error())
		return
	}
	mediaURL := "/media/" + m.StoredName
	alt := markdownAltFromFilename(hdr.Filename)
	writeJSON(w, http.StatusOK, map[string]string{
		"id":       m.ID,
		"url":      mediaURL,
		"markdown": fmt.Sprintf("![%s](%s)", alt, mediaURL),
	})
}

func isMultipartRequest(r *http.Request) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type"))), "multipart/form-data")
}

func uploadHTTPStatus(err error) int {
	if err == nil {
		return http.StatusOK
	}
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return http.StatusRequestEntityTooLarge
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "exceeds") && strings.Contains(msg, "limit") {
		return http.StatusRequestEntityTooLarge
	}
	if strings.Contains(msg, "unsupported file type") {
		return http.StatusUnsupportedMediaType
	}
	return http.StatusBadRequest
}

func markdownAltFromFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	base = strings.NewReplacer("-", " ", "_", " ", "[", "", "]", "", "(", "", ")", "", "\r", " ", "\n", " ", "`", "").Replace(base)
	base = strings.Join(strings.Fields(base), " ")
	runes := []rune(base)
	if len(runes) > 80 {
		base = string(runes[:80])
	}
	if base == "" {
		return "image"
	}
	return base
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// HandlePostDelete deletes a post by ID.
func (h *AdminHandler) HandlePostDelete(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	existing, err := h.posts.GetByID(r.Context(), id)
	if err != nil || existing == nil {
		http.NotFound(w, r)
		return
	}
	if user == nil || (existing.AuthorID != user.ID && !h.can(r.Context(), user, rbac.PermPostPublishDirect)) {
		http.NotFound(w, r)
		return
	}
	if err := h.posts.Delete(r.Context(), id); err != nil && !errors.Is(err, domain.ErrNotFound) {
		http.Error(w, "Delete failed", http.StatusInternalServerError)
		return
	}
	if existing.CoverImageID != "" && h.media != nil {
		_ = h.media.DeleteIfUnreferenced(r.Context(), existing.CoverImageID)
	}
	if existing != nil {
		eventbus.PublishTyped(h.bus, eventbus.EventPostDeleted, eventbus.PostEventPayload{
			PostID:  existing.ID,
			Slug:    existing.Slug,
			Title:   existing.Title,
			Lang:    existing.Lang,
			Status:  string(existing.Status),
			NoIndex: existing.NoIndex,
		})
	}
	if existing != nil && existing.Status == domain.PostStatusPublished {
		allSettings, _ := h.settings.GetAll(r.Context())
		siteBase := resolveBaseURL(r, allSettings["site_domain"])
		postURL := siteBase + "/datalogs/" + existing.Slug
		if h.indexNow != nil {
			h.indexNow.Enqueue(postURL)
		}
		if h.cfPurgeFn != nil {
			h.cfPurgeFn(r.Context(), []string{postURL, siteBase + "/datalogs", siteBase + "/sitemap.xml"})
		}
	}
	http.Redirect(w, r, h.adminBase()+"/posts", http.StatusSeeOther)
}

// HandleConstructs lists constructs and renders the construct form.
func (h *AdminHandler) HandleConstructs(w http.ResponseWriter, r *http.Request) {
	data := h.baseData(r, "constructs", "03 // CONSTRUCTS_MANAGER")
	data.Constructs, _ = h.constructs.List(r.Context())
	if idStr := r.URL.Query().Get("id"); idStr != "" {
		if id, err := strconv.ParseInt(idStr, 10, 64); err == nil && id > 0 {
			if c, err := h.constructs.GetByID(r.Context(), id); err == nil {
				data.EditConstruct = c
			}
		}
	}
	if r.URL.Query().Get("saved") == "1" {
		data.Success = "Construct saved."
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_constructs.html", data)
}

// HandleConstructSave creates or updates a construct.
func (h *AdminHandler) HandleConstructSave(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if !h.can(r.Context(), user, rbac.PermProjectSubmit) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	idStr := strings.TrimSpace(r.FormValue("id"))
	var stack []string
	for _, t := range strings.Split(r.FormValue("stack_tags"), ",") {
		t = strings.TrimSpace(t)
		if t != "" {
			stack = append(stack, t)
		}
	}

	c := &domain.Construct{
		Slug:             r.FormValue("slug"),
		Name:             r.FormValue("name"),
		Description:      r.FormValue("description"),
		StackTags:        stack,
		RepoURL:          r.FormValue("repo_url"),
		LiveURL:          r.FormValue("live_url"),
		HealthcheckURL:   r.FormValue("healthcheck_url"),
		Lang:             strings.TrimSpace(r.FormValue("lang")),
		TranslationGroup: strings.TrimSpace(r.FormValue("translation_group")),
	}
	if c.Lang != "" {
		c.Lang = i18n.NormalizeLang(c.Lang)
	}

	var err error
	if idStr != "" {
		id, pErr := strconv.ParseInt(idStr, 10, 64)
		if pErr != nil || id <= 0 {
			err = domain.ErrValidation
		} else {
			existing, getErr := h.constructs.GetByID(r.Context(), id)
			if getErr != nil {
				err = getErr
			} else {
				if user == nil || (existing.AuthorID != user.ID && !h.can(r.Context(), user, rbac.PermProjectPublishDirect)) {
					http.NotFound(w, r)
					return
				}
				c.ID = id
				c.Status = existing.Status
				c.LastLatencyMS = existing.LastLatencyMS
				c.LastCheckedAt = existing.LastCheckedAt
				c.IconMediaID = existing.IconMediaID
				c.AuthorID = existing.AuthorID
				c.PublishStatus = existing.PublishStatus
				c.ModeratorVerified = existing.ModeratorVerified
				err = h.constructs.Update(r.Context(), c)
			}
		}
	} else {
		if user != nil {
			c.AuthorID = user.ID
		}
		if h.can(r.Context(), user, rbac.PermProjectPublishDirect) {
			c.PublishStatus = domain.PublishStatusPublished
		} else {
			c.PublishStatus = domain.PublishStatusDraft
		}
		err = h.constructs.Create(r.Context(), c)
	}

	if err != nil {
		data := h.baseData(r, "constructs", "03 // CONSTRUCTS_MANAGER")
		data.Constructs, _ = h.constructs.List(r.Context())
		data.EditConstruct = c
		data.Error = err.Error()
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_constructs.html", data)
		return
	}

	http.Redirect(w, r, h.adminBase()+"/constructs?saved=1", http.StatusSeeOther)
}

// HandleConstructProbe triggers an immediate healthcheck probe for a construct.
func (h *AdminHandler) HandleConstructProbe(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	c, err := h.constructs.GetByID(r.Context(), id)
	if err != nil || c == nil {
		http.NotFound(w, r)
		return
	}
	if user == nil || (c.AuthorID != user.ID && !h.can(r.Context(), user, rbac.PermProjectPublishDirect)) {
		http.NotFound(w, r)
		return
	}
	_, _ = h.constructs.ProbeConstruct(r.Context(), c)
	http.Redirect(w, r, h.adminBase()+"/constructs", http.StatusSeeOther)
}

// HandleConstructDelete deletes a construct by ID.
func (h *AdminHandler) HandleConstructDelete(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	existing, err := h.constructs.GetByID(r.Context(), id)
	if err != nil || existing == nil {
		http.NotFound(w, r)
		return
	}
	if user == nil || (existing.AuthorID != user.ID && !h.can(r.Context(), user, rbac.PermProjectPublishDirect)) {
		http.NotFound(w, r)
		return
	}
	_ = h.constructs.Delete(r.Context(), id)
	http.Redirect(w, r, h.adminBase()+"/constructs", http.StatusSeeOther)
}

// HandleMedia renders the Media Manager gallery.
func (h *AdminHandler) HandleMedia(w http.ResponseWriter, r *http.Request) {
	data := h.baseData(r, "media", "03 // MEDIA_MANAGER")
	data.MediaList, _ = h.media.List(r.Context())
	if r.URL.Query().Get("uploaded") == "1" {
		data.Success = "Media uploaded and verified."
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_media.html", data)
}

// HandleMediaUpload validates, resizes, optionally dithers, and stores an uploaded image.
func (h *AdminHandler) HandleMediaUpload(w http.ResponseWriter, r *http.Request) {
	limit := h.uploadLimit()
	r.Body = http.MaxBytesReader(w, r.Body, limit+(2<<20))
	// #nosec G120 -- request body bounded by MaxBytesReader above
	if err := r.ParseMultipartForm(limit + (1 << 20)); err != nil {
		h.renderMediaError(w, r, "Invalid multipart upload")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		h.renderMediaError(w, r, "File is required")
		return
	}
	defer file.Close()

	dither := r.FormValue("dither") == "true"
	if _, err := h.media.Upload(r.Context(), hdr.Filename, file, dither); err != nil {
		h.renderMediaError(w, r, err.Error())
		return
	}
	http.Redirect(w, r, h.adminBase()+"/media?uploaded=1", http.StatusSeeOther)
}

func (h *AdminHandler) renderMediaError(w http.ResponseWriter, r *http.Request, msg string) {
	data := h.baseData(r, "media", "03 // MEDIA_MANAGER")
	data.MediaList, _ = h.media.List(r.Context())
	data.Error = msg
	h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_media.html", data)
}

// HandleMediaDelete deletes a media file and DB record.
func (h *AdminHandler) HandleMediaDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		http.NotFound(w, r)
		return
	}
	_ = h.media.Delete(r.Context(), id)
	http.Redirect(w, r, h.adminBase()+"/media", http.StatusSeeOther)
}

// HandleSettingsGet renders the runtime settings editor grouped by module.
func (h *AdminHandler) HandleSettingsGet(w http.ResponseWriter, r *http.Request) {
	data := h.baseData(r, "settings", "03 // RUNTIME_SETTINGS")
	data.Settings, _ = h.settings.GetAll(r.Context())
	data.ExtraSettingModules = h.extraSettingGroups(r.Context())
	if r.URL.Query().Get("saved") == "1" {
		data.Success = i18n.T(data.Lang, "admin.settings.saved")
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_settings.html", data)
}

func (h *AdminHandler) extraSettingGroups(ctx context.Context) []DynamicSettingGroup {
	if h.registry == nil {
		return nil
	}
	builtin := map[string]bool{
		"core": true, "datalogs": true, "constructs": true,
		"analytics": true, "seo": true, "cloudflare": true,
		"i18n": true, "background": true,
	}
	grouped := h.registry.AllSettings()
	var groups []DynamicSettingGroup
	for _, mod := range h.registry.ResolvedModules() {
		id := mod.ID()
		if builtin[id] || !h.registry.IsEnabled(id) {
			continue
		}
		defs := grouped[id]
		if len(defs) == 0 {
			continue
		}
		var fields []DynamicSettingField
		for _, def := range defs {
			val := def.Default
			if def.Sensitive {
				val = ""
			} else if loaded, err := h.registry.LoadModuleSetting(ctx, def); err == nil {
				val = loaded
			}
			fields = append(fields, DynamicSettingField{Def: def, Value: val})
		}
		groups = append(groups, DynamicSettingGroup{ModuleID: id, Fields: fields})
	}
	return groups
}

// HandleSettingsPost updates runtime site configuration and feature flags.
func (h *AdminHandler) HandleSettingsPost(w http.ResponseWriter, r *http.Request) {
	siteName := strings.TrimSpace(r.FormValue("site_name"))
	theme := strings.TrimSpace(r.FormValue("default_theme"))
	if siteName == "" || !cms.IsValidTheme(theme) {
		data := h.baseData(r, "settings", "03 // RUNTIME_SETTINGS")
		data.Settings, _ = h.settings.GetAll(r.Context())
		data.ExtraSettingModules = h.extraSettingGroups(r.Context())
		data.Error = "Invalid site name or theme"
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_settings.html", data)
		return
	}

	siteLang := i18n.NormalizeLang(r.FormValue("site_lang"))
	adminLang := i18n.NormalizeLang(fallbackStr(r.FormValue("admin_lang"), siteLang))

	analyticsEnabled := r.FormValue("feature_analytics") == "true"
	updates := map[string]string{
		"site_name":            siteName,
		"site_domain":          strings.TrimSpace(r.FormValue("site_domain")),
		"site_subtitle":        strings.TrimSpace(r.FormValue("site_subtitle")),
		"site_lang":            siteLang,
		"admin_lang":           adminLang,
		"owner_name":           strings.TrimSpace(r.FormValue("owner_name")),
		"owner_role":           strings.TrimSpace(r.FormValue("owner_role")),
		"owner_bio":            strings.TrimSpace(r.FormValue("owner_bio")),
		"owner_avatar_id":      strings.TrimSpace(r.FormValue("owner_avatar_id")),
		"owner_banner_id":      strings.TrimSpace(r.FormValue("owner_banner_id")),
		"default_theme":        theme,
		"default_animations":   fallbackStr(strings.ToLower(strings.TrimSpace(r.FormValue("default_animations"))), "on"),
		"default_background":   NormalizeBackgroundMode(r.FormValue("default_background")),
		"feature_datalogs":     strconv.FormatBool(r.FormValue("feature_datalogs") == "true"),
		"feature_constructs":   strconv.FormatBool(r.FormValue("feature_constructs") == "true"),
		"feature_cli":          strconv.FormatBool(r.FormValue("feature_cli") == "true"),
		"feature_telemetry":    strconv.FormatBool(r.FormValue("feature_telemetry") == "true"),
		"feature_analytics":    strconv.FormatBool(analyticsEnabled),
		"feature_healthchecks": strconv.FormatBool(r.FormValue("feature_healthchecks") == "true"),
	}
	if defScene := strings.ToLower(strings.TrimSpace(r.FormValue("background_default_scene"))); IsValidBackgroundScene(defScene) {
		updates["background_default_scene"] = defScene
	}
	if r.PostForm.Has("background_allowed_scenes") {
		allowed := allowedScenes(r.PostForm.Get("background_allowed_scenes"))
		updates["background_allowed_scenes"] = strings.Join(allowed, ",")
		if !sceneAllowed(updates["background_allowed_scenes"], updates["background_default_scene"]) {
			updates["background_default_scene"] = allowed[0]
		}
	}
	if rotSec := strings.TrimSpace(r.FormValue("background_rotate_interval_sec")); rotSec != "" {
		updates["background_rotate_interval_sec"] = clampIntStr(rotSec, 10, 600, "45")
	}
	if fx := strings.ToLower(strings.TrimSpace(r.FormValue("background_event_effects"))); fx == "on" || fx == "off" {
		updates["background_event_effects"] = fx
	}

	if err := h.settings.SetMany(r.Context(), updates); err != nil {
		http.Error(w, "Failed to save settings", http.StatusInternalServerError)
		return
	}
	if h.registry != nil {
		modStates := map[string]bool{
			"datalogs":   r.FormValue("feature_datalogs") == "true",
			"constructs": r.FormValue("feature_constructs") == "true",
			"analytics":  analyticsEnabled,
		}
		if err := h.registry.SyncModuleStates(r.Context(), modStates); err != nil {
			slog.Error("sync module states after settings save", "error", err)
		} else if h.onSync != nil {
			h.onSync(r.Context())
		}
		for _, grp := range h.extraSettingGroups(r.Context()) {
			for _, f := range grp.Fields {
				formKey := "mod_setting_" + f.Def.Key
				if _, ok := r.Form[formKey]; ok {
					val := r.FormValue(formKey)
					if f.Def.Sensitive && strings.TrimSpace(val) == "" {
						continue
					}
					if err := h.registry.SaveModuleSetting(r.Context(), f.Def, val); err != nil {
						data := h.baseData(r, "settings", "03 // RUNTIME_SETTINGS")
						data.Settings, _ = h.settings.GetAll(r.Context())
						data.ExtraSettingModules = h.extraSettingGroups(r.Context())
						data.Error = err.Error()
						h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_settings.html", data)
						return
					}
				}
			}
		}
	}
	if h.tracker != nil {
		h.tracker.SetEnabled(analyticsEnabled)
	}

	http.Redirect(w, r, h.adminBase()+"/settings?saved=1", http.StatusSeeOther)
}

// HandleBackupZip streams a full SQLite VACUUM INTO + media .zip archive.
type lazyZIPWriter struct {
	w       http.ResponseWriter
	fname   string
	started bool
}

func (lw *lazyZIPWriter) Write(p []byte) (int, error) {
	if !lw.started {
		lw.w.Header().Set("Content-Type", "application/zip")
		lw.w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, lw.fname))
		lw.w.Header().Set("Cache-Control", "no-store")
		lw.started = true
	}
	return lw.w.Write(p)
}

func (h *AdminHandler) HandleBackupZip(w http.ResponseWriter, r *http.Request) {
	fname := fmt.Sprintf("simplecms-backup-%s.zip", time.Now().UTC().Format("20060102-150405"))
	lw := &lazyZIPWriter{w: w, fname: fname}
	if err := h.backup.WriteFullBackupZip(r.Context(), lw); err != nil {
		slog.Error("full backup zip failed", "error", err)
		if !lw.started {
			http.Error(w, "Failed to generate backup", http.StatusInternalServerError)
			return
		}
		panic(http.ErrAbortHandler)
	}
	if h.audit != nil {
		actor := "admin"
		if _, u := currentSession(r); u != nil {
			actor = u.Username
		}
		_ = h.audit.Record(r.Context(), &domain.AuditEntry{
			Actor:  actor,
			Action: "backup.download",
			Target: fname,
			Status: "ok",
		})
	}
}

// HandleExportMarkdownZip streams all posts as YAML-frontmatter .md files inside a .zip archive.
func (h *AdminHandler) HandleExportMarkdownZip(w http.ResponseWriter, r *http.Request) {
	fname := fmt.Sprintf("simplecms-datalogs-%s.zip", time.Now().UTC().Format("20060102-150405"))
	lw := &lazyZIPWriter{w: w, fname: fname}
	if err := h.backup.WriteMarkdownExportZip(r.Context(), lw); err != nil {
		slog.Error("markdown export zip failed", "error", err)
		if !lw.started {
			http.Error(w, "Failed to export markdown", http.StatusInternalServerError)
			return
		}
		panic(http.ErrAbortHandler)
	}
}

// HandleSSELogs streams real-time backend HTTP/domain logs to the admin terminal.
func (h *AdminHandler) HandleSSELogs(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}
	release, ok := h.sseLimit.Acquire(auth.ClientIP(r))
	if !ok {
		http.Error(w, "Too many active streams", http.StatusTooManyRequests)
		return
	}
	defer release()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := h.bus.Subscribe("logs", 64)
	defer unsub()
	flusher.Flush()

	authorized := func() bool {
		_, user, err := h.authMgr.Authenticate(r)
		return err == nil && h.can(r.Context(), user, "core.admin")
	}

	keepAlive := time.NewTicker(15 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
			if !authorized() {
				return
			}
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open || !authorized() {
				return
			}
			b, err := json.Marshal(ev.Payload)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", b)
			flusher.Flush()
		}
	}
}
