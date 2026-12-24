package handler

import (
	"errors"
	"html/template"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/oauth"
	"github.com/simplecms/simplecms/internal/security"
)

const (
	// OAuthStateCookieName stores the single-use CSRF state for OAuth2/OIDC callbacks.
	OAuthStateCookieName = "simplecms_oauth_state"
	oauthStateMaxAge     = 600
)

// oauthLinkRedirectTmpl avoids cross-origin 302 redirects on POST form submissions, which
// Chromium and Safari block under strict CSP `form-action 'self'`. Zero inline scripts.
var oauthLinkRedirectTmpl = template.Must(template.New("oauth_link_redirect").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta http-equiv="refresh" content="0;url={{.AuthURL}}">
<title>Redirecting to identity provider</title>
</head>
<body>
<p>Redirecting to your identity provider&hellip; <a href="{{.AuthURL}}">Continue</a></p>
</body>
</html>
`))

// OAuthHandler handles /auth/{provider}/login and /auth/{provider}/callback for login and account linking.
type OAuthHandler struct {
	oauthSvc      *oauth.Service
	authMgr       *auth.Manager
	users         domain.UserRepository
	settings      domain.SettingsRepository
	adminH        *AdminHandler
	baseURL       string
	secureCookies bool
	adminPath     string
	adminConceal  atomic.Bool
	ipAllowlistFn func() *security.IPAllowlist
	clientIPFn    func(*http.Request) string
}

// NewOAuthHandler constructs an OAuthHandler.
func NewOAuthHandler(
	oauthSvc *oauth.Service,
	authMgr *auth.Manager,
	users domain.UserRepository,
	settings domain.SettingsRepository,
	adminH *AdminHandler,
	baseURL string,
	secureCookies bool,
) *OAuthHandler {
	return &OAuthHandler{
		oauthSvc:      oauthSvc,
		authMgr:       authMgr,
		users:         users,
		settings:      settings,
		adminH:        adminH,
		baseURL:       strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		secureCookies: secureCookies,
	}
}

// SetAdminPath sets the active admin route prefix for login/security redirects.
func (h *OAuthHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetAdminConceal configures whether admin routes and errors are concealed as uniform 404 responses.
func (h *OAuthHandler) SetAdminConceal(conceal bool) {
	h.adminConceal.Store(conceal)
}

// SetAccessControl configures runtime IP allowlist enforcement for OAuth endpoints.
func (h *OAuthHandler) SetAccessControl(ipAllowlistFn func() *security.IPAllowlist, clientIPFn func(*http.Request) string) {
	h.ipAllowlistFn = ipAllowlistFn
	h.clientIPFn = clientIPFn
}

func (h *OAuthHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func (h *OAuthHandler) isConcealed(r *http.Request) bool {
	if h.adminConceal.Load() {
		return true
	}
	if h.settings != nil && r != nil {
		if v, err := h.settings.Get(r.Context(), "admin_conceal"); err == nil && strings.EqualFold(strings.TrimSpace(v), "true") {
			return true
		}
	}
	return false
}

func (h *OAuthHandler) checkIPAllowlist(w http.ResponseWriter, r *http.Request) bool {
	if h.ipAllowlistFn == nil {
		return true
	}
	al := h.ipAllowlistFn()
	if al == nil || !al.Enabled() {
		return true
	}
	clientIP := auth.ClientIP(r)
	if h.clientIPFn != nil {
		clientIP = h.clientIPFn(r)
	}
	if !al.Allow(clientIP) {
		if h.isConcealed(r) {
			http.NotFound(w, r)
			return false
		}
		http.Error(w, "Forbidden", http.StatusForbidden)
		return false
	}
	return true
}

func (h *OAuthHandler) failRedirectOrNotFound(w http.ResponseWriter, r *http.Request, target string) {
	if h.isConcealed(r) {
		http.NotFound(w, r)
		return
	}
	// #nosec G710 -- internal admin route prefix target
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (h *OAuthHandler) redirectURI(r *http.Request, provider string) (string, error) {
	base := h.baseURL
	if h.settings != nil && r != nil {
		if dom, err := h.settings.Get(r.Context(), "site_domain"); err == nil && strings.TrimSpace(dom) != "" {
			base = strings.TrimRight(strings.TrimSpace(dom), "/")
		}
	}
	if base == "" {
		return "", errors.New("explicit site_domain or SIMPLECMS_BASE_URL is required for OAuth redirect URI")
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("invalid configured base URL for OAuth redirect URI")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if scheme != "https" && (scheme != "http" || !isOAuthLoopbackHost(host)) {
		return "", errors.New("OAuth redirect URI base must use HTTPS (or HTTP loopback for local development)")
	}
	cleanBase := scheme + "://" + u.Host + strings.TrimRight(u.Path, "/")
	return cleanBase + "/auth/" + url.PathEscape(provider) + "/callback", nil
}

func isOAuthLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return err == nil && addr.Unmap().IsLoopback()
}

func isSafeOAuthAuthURL(raw string) bool {
	if strings.ContainsAny(raw, "\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "https" {
		return true
	}
	return scheme == "http" && isOAuthLoopbackHost(strings.ToLower(u.Hostname()))
}

// HandleLogin starts an OAuth2/OIDC login flow with PKCE S256 and HttpOnly SameSite=Lax state cookie.
// Unconfirmed account linking via GET ?purpose=link is rejected; use StartLinkFlow via POST instead.
func (h *OAuthHandler) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if !h.checkIPAllowlist(w, r) {
		return
	}
	if h.oauthSvc == nil {
		http.NotFound(w, r)
		return
	}
	purpose := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("purpose")))
	if purpose == oauth.PurposeLink {
		if h.isConcealed(r) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	h.startAuthFlow(w, r, provider, oauth.PurposeLogin, 0, strings.TrimSpace(r.URL.Query().Get("return_to")))
}

// StartLinkFlow initiates a confirmed OAuth2/OIDC account-linking flow for an authenticated user.
func (h *OAuthHandler) StartLinkFlow(w http.ResponseWriter, r *http.Request, provider string, user *domain.User) {
	if !h.checkIPAllowlist(w, r) {
		return
	}
	if h.oauthSvc == nil {
		http.NotFound(w, r)
		return
	}
	if user == nil || user.ID <= 0 {
		h.failRedirectOrNotFound(w, r, h.adminBase()+"/login")
		return
	}
	provider = strings.ToLower(strings.TrimSpace(provider))
	h.startAuthFlow(w, r, provider, oauth.PurposeLink, user.ID, strings.TrimSpace(r.FormValue("return_to")))
}

func (h *OAuthHandler) startAuthFlow(w http.ResponseWriter, r *http.Request, provider, purpose string, userID int64, returnTo string) {
	if _, ok := oauth.GetProviderSpec(provider); !ok {
		http.NotFound(w, r)
		return
	}

	failTarget := h.adminBase() + "/login?err=oauth_failed"
	if purpose == oauth.PurposeLink {
		failTarget = h.adminBase() + "/security?err=oauth_failed"
	}

	redirURI, err := h.redirectURI(r, provider)
	if err != nil {
		h.failRedirectOrNotFound(w, r, failTarget)
		return
	}

	authURL, stateVal, err := h.oauthSvc.BeginAuth(
		r.Context(),
		provider,
		purpose,
		userID,
		redirURI,
		returnTo,
	)
	if err != nil {
		if errors.Is(err, oauth.ErrProviderDisabled) {
			http.NotFound(w, r)
			return
		}
		h.failRedirectOrNotFound(w, r, failTarget)
		return
	}
	if !isSafeOAuthAuthURL(authURL) {
		h.failRedirectOrNotFound(w, r, failTarget)
		return
	}

	// SameSite=Lax is required so the state cookie is sent on the top-level GET callback from the provider.
	// #nosec G124 -- Secure flag is configurable via SIMPLECMS_SECURE_COOKIES
	http.SetCookie(w, &http.Cookie{
		Name:     OAuthStateCookieName,
		Value:    stateVal,
		Path:     "/auth/",
		MaxAge:   oauthStateMaxAge,
		Expires:  time.Now().UTC().Add(oauthStateMaxAge * time.Second),
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
	w.Header().Set("Cache-Control", "no-store")
	if purpose == oauth.PurposeLink {
		// Return a 200 HTML meta-refresh trampoline so strict CSP `form-action 'self'` does not
		// block the cross-origin redirect to the IdP after a POST form submission.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.WriteHeader(http.StatusOK)
		_ = oauthLinkRedirectTmpl.Execute(w, struct{ AuthURL string }{AuthURL: authURL})
		return
	}
	// #nosec G710 -- authURL validated by isSafeOAuthAuthURL (HTTPS or loopback HTTP, no userinfo/CRLF)
	http.Redirect(w, r, authURL, http.StatusFound)
}

// HandleCallback validates state atomically, verifies identity, links accounts, or logs in
// strictly by (provider, subject) while enforcing local 2FA before issuing a full session.
func (h *OAuthHandler) HandleCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.checkIPAllowlist(w, r) {
		return
	}
	if h.oauthSvc == nil {
		http.NotFound(w, r)
		return
	}
	cookieVal := ""
	if c, err := r.Cookie(OAuthStateCookieName); err == nil {
		cookieVal = c.Value
	}
	if h.isConcealed(r) && cookieVal == "" {
		http.NotFound(w, r)
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if _, ok := oauth.GetProviderSpec(provider); !ok {
		http.NotFound(w, r)
		return
	}

	// Always clear the single-use state cookie immediately.
	// #nosec G124 -- Secure flag is configurable via SIMPLECMS_SECURE_COOKIES
	http.SetCookie(w, &http.Cookie{
		Name:     OAuthStateCookieName,
		Value:    "",
		Path:     "/auth/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})

	redirURI, err := h.redirectURI(r, provider)
	if err != nil {
		h.failRedirectOrNotFound(w, r, h.adminBase()+"/login?err=oauth_failed")
		return
	}

	stateParam := strings.TrimSpace(r.URL.Query().Get("state"))
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	extID, err := h.oauthSvc.HandleCallback(r.Context(), provider, stateParam, cookieVal, code, redirURI)
	if err != nil {
		target := h.adminBase() + "/login?err=oauth_failed"
		if h.authMgr != nil {
			if _, user, authErr := h.authMgr.Authenticate(r); authErr == nil && user != nil {
				target = h.adminBase() + "/security?err=oauth_failed"
			}
		}
		h.failRedirectOrNotFound(w, r, target)
		return
	}

	if extID.Purpose == oauth.PurposeLink {
		if h.authMgr == nil {
			h.failRedirectOrNotFound(w, r, h.adminBase()+"/login?err=oauth_failed")
			return
		}
		_, user, authErr := h.authMgr.Authenticate(r)
		if authErr != nil || user == nil || user.ID != extID.UserID {
			h.failRedirectOrNotFound(w, r, h.adminBase()+"/security?err=oauth_failed")
			return
		}
		if _, err := h.oauthSvc.LinkIdentity(r.Context(), user, extID); err != nil {
			if errors.Is(err, domain.ErrConflict) {
				h.failRedirectOrNotFound(w, r, h.adminBase()+"/security?err=oauth_conflict")
				return
			}
			h.failRedirectOrNotFound(w, r, h.adminBase()+"/security?err=oauth_failed")
			return
		}
		// #nosec G710 -- internal admin route prefix target
		http.Redirect(w, r, h.adminBase()+"/security?ok=oauth_linked", http.StatusSeeOther)
		return
	}

	// Strictly look up by (provider, subject) — NEVER auto-link by email.
	ident, err := h.oauthSvc.LookupLoginUser(r.Context(), extID)
	if err != nil || ident == nil {
		h.failRedirectOrNotFound(w, r, h.adminBase()+"/login?err=oauth_unlinked")
		return
	}
	user, err := h.users.GetByID(r.Context(), ident.UserID)
	if err != nil || user == nil || (user.Status != "" && user.Status != domain.UserStatusActive) {
		h.failRedirectOrNotFound(w, r, h.adminBase()+"/login?err=oauth_failed")
		return
	}
	if h.adminH == nil || !h.adminH.CanAccessAdminPanel(r.Context(), user) {
		h.failRedirectOrNotFound(w, r, h.adminBase()+"/login?err=oauth_failed")
		return
	}

	// CompleteAuthenticatedLogin enforces local TOTP 2FA challenge BEFORE issuing a full session.
	h.adminH.CompleteAuthenticatedLogin(w, r, user, provider)
}
