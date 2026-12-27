package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/simplecms/simplecms/internal/accounts"
	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/turnstile"
)

type acctCtxKey int

const (
	acctCtxSessionKey acctCtxKey = iota + 1
	acctCtxUserKey
	acctCtxBackgroundKey
)

// AccountViewData holds template state for /login, /register, /recover, /me, and /u/{username}.
type AccountViewData struct {
	SiteContext
	HeadSEO
	PageTitle        string
	PageDescription  string
	OGType           string
	CanonicalURL     string
	ActiveNav        string
	IsSetupPage      bool
	CSRFToken        string
	Error            string
	Success          string
	Next             string
	RegistrationMode string
	RecoveryCodes    []string
	AccountUser      *domain.User
	AccountAvatarURL string
	AccountRoles     []string
	Sessions         []domain.UserSession
	CurrentSessionID string
	RecoveryLeft     int
	AllowedThemes    []string
	ProfileUser      *domain.User
	ProfileAvatarURL string
	ProfileRoles     []string
}

// AccountsPublicHandler serves end-user authentication, /me portal, GDPR export/delete, and /u/{username}.
// Security boundary: it NEVER exposes, checks, or redirects toward AdminPath.
type AccountsPublicHandler struct {
	bgPrefs         domain.BackgroundPrefsRepository
	renderer        *TemplateRenderer
	settings        domain.SettingsRepository
	accounts        *accounts.Service
	rbacSvc         *rbac.Service
	media           *cms.MediaService
	csrf            *auth.CSRFManager
	turnstile       *turnstile.Service
	modCheck        func(string) bool
	adminPath       string
	notFound        http.HandlerFunc
	endAdminSession func(http.ResponseWriter, *http.Request) bool
}

func (h *AccountsPublicHandler) SetAdminSessionEnd(fn func(http.ResponseWriter, *http.Request) bool) {
	h.endAdminSession = fn
}

func (h *AccountsPublicHandler) endAdminAccess(w http.ResponseWriter, r *http.Request) bool {
	return h.endAdminSession == nil || h.endAdminSession(w, r)
}

func (h *AccountsPublicHandler) SetBackgroundPrefs(repo domain.BackgroundPrefsRepository) {
	h.bgPrefs = repo
}

// NewAccountsPublicHandler constructs an AccountsPublicHandler.
func NewAccountsPublicHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	accountsSvc *accounts.Service,
	rbacSvc *rbac.Service,
	mediaSvc *cms.MediaService,
	csrfMgr *auth.CSRFManager,
	ts *turnstile.Service,
) *AccountsPublicHandler {
	return &AccountsPublicHandler{
		renderer:  renderer,
		settings:  settings,
		accounts:  accountsSvc,
		rbacSvc:   rbacSvc,
		media:     mediaSvc,
		csrf:      csrfMgr,
		turnstile: ts,
	}
}

// SetAdminPath informs redirect sanitization ONLY so user logins can never redirect onto the hidden admin path.
func (h *AccountsPublicHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches module enablement state for layout navigation.
func (h *AccountsPublicHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

// SetNotFound attaches the unified public 404 renderer.
func (h *AccountsPublicHandler) SetNotFound(fn http.HandlerFunc) {
	h.notFound = fn
}

// RequireUserAuth enforces valid signed user session cookies (`simplecms_user_session`).
func (h *AccountsPublicHandler) RequireUserAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, user, err := h.accounts.Authenticate(r)
		if err != nil {
			http.Redirect(w, r, "/login?next="+url.QueryEscape(safeAccountRedirect(r.URL.Path, h.adminPath)), http.StatusFound)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		ctx := context.WithValue(r.Context(), acctCtxSessionKey, sess)
		if h.bgPrefs != nil && r.Method == http.MethodGet && (h.modCheck == nil || h.modCheck("background")) {
			ctx = context.WithValue(ctx, acctCtxBackgroundKey, h.bgPrefs)
		}
		ctx = context.WithValue(ctx, acctCtxUserKey, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireUserCSRF validates session-bound CSRF token on mutating /me/* and /logout requests.
func (h *AccountsPublicHandler) RequireUserCSRF(next http.Handler) http.Handler {
	return auth.RequireSessionCSRF(next, func(r *http.Request) (*domain.Session, bool) {
		sess, _ := currentAccountSession(r)
		if sess == nil || sess.CSRFToken == "" {
			return nil, false
		}
		return &domain.Session{ID: sess.ID, UserID: sess.UserID, CSRFToken: sess.CSRFToken}, true
	})
}

func currentAccountSession(r *http.Request) (*domain.UserSession, *domain.User) {
	sess, _ := r.Context().Value(acctCtxSessionKey).(*domain.UserSession)
	user, _ := r.Context().Value(acctCtxUserKey).(*domain.User)
	return sess, user
}

func (h *AccountsPublicHandler) baseView(r *http.Request, scope, titleKey string) AccountViewData {
	ctx := r.Context()
	sc := LoadSiteContextForRequest(ctx, r, h.settings, h.mediaRepoOrNil(), "", false)
	ApplyModuleChecker(&sc, h.modCheck)
	// Never expose hidden AdminPath from public account screens.
	sc.AdminPath = "/me"
	sc.ShowAdminNav = false
	sc.HideAdminNav = true

	if h.turnstile != nil {
		sc.TurnstileAnyEnabled = h.turnstile.IsAnyEnabled(ctx)
		if scope != "" {
			tsCfg := h.turnstile.PublicConfig(ctx, scope)
			sc.TurnstileEnabled = tsCfg.Enabled
			sc.TurnstileSiteKey = tsCfg.SiteKey
			sc.TurnstileWidgetMode = tsCfg.WidgetMode
		}
	}

	sess, user := currentAccountSession(r)
	if user == nil && h.accounts != nil {
		if aSess, aUser, err := h.accounts.Authenticate(r); err == nil {
			sess, user = aSess, aUser
		}
	}
	sc.CurrentUser = user

	regMode := domain.RegModeClosed
	if h.accounts != nil {
		regMode = h.accounts.RegistrationMode(ctx)
	}

	data := AccountViewData{
		SiteContext:      sc,
		HeadSEO:          HeadSEO{RobotsMeta: "noindex, nofollow"},
		PageTitle:        i18n.T(sc.Lang, titleKey),
		ActiveNav:        "account",
		RegistrationMode: regMode,
		AllowedThemes:    cms.AllowedThemes,
	}
	if sess != nil {
		data.CSRFToken = sess.CSRFToken
		data.CurrentSessionID = sess.ID
	}
	if user != nil {
		data.AccountUser = user
		data.AccountAvatarURL = h.resolveMediaURL(ctx, user.AvatarID)
		if h.rbacSvc != nil {
			data.AccountRoles, _ = h.rbacSvc.GetUserRoles(ctx, user.ID)
			sc.CurrentUserRoles = data.AccountRoles
			data.SiteContext = sc
		}
	}
	return data
}

func (h *AccountsPublicHandler) mediaRepoOrNil() domain.MediaRepository {
	return nil
}

func (h *AccountsPublicHandler) resolveMediaURL(ctx context.Context, mediaID string) string {
	if h.media == nil || strings.TrimSpace(mediaID) == "" {
		return ""
	}
	m, err := h.media.GetByID(ctx, mediaID)
	if err != nil {
		return ""
	}
	if m.DitheredName != "" {
		return "/media/" + m.DitheredName
	}
	return "/media/" + m.StoredName
}

func (h *AccountsPublicHandler) issueFormCSRF(w http.ResponseWriter, r *http.Request) string {
	if h.csrf == nil {
		return ""
	}
	tok, err := h.csrf.GenerateToken()
	if err != nil {
		return ""
	}
	_ = h.csrf.SetFormCookie(r.Context(), w, tok)
	return tok
}

// HandleLoginGet renders GET /login with double-submit CSRF cookie and Turnstile config.
func (h *AccountsPublicHandler) HandleLoginGet(w http.ResponseWriter, r *http.Request) {
	data := h.baseView(r, "login", "acct.login.title")
	data.CSRFToken = h.issueFormCSRF(w, r)
	data.Next = safeAccountRedirect(r.URL.Query().Get("next"), h.adminPath)
	h.renderer.RenderPage(w, http.StatusOK, "account_login.html", data)
}

// HandleLoginPost handles POST /login with dual rate-limiting, CSRF verification, and uniform credentials errors.
func (h *AccountsPublicHandler) HandleLoginPost(w http.ResponseWriter, r *http.Request) {
	if h.csrf != nil {
		if err := h.csrf.VerifyFormToken(r); err != nil {
			http.Error(w, "Invalid CSRF token", http.StatusForbidden)
			return
		}
	}
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	nextPath := safeAccountRedirect(r.FormValue("next"), h.adminPath)

	_, _, err := h.accounts.Login(r.Context(), w, r, username, password)
	if err != nil {
		data := h.baseView(r, "login", "acct.login.title")
		data.CSRFToken = h.issueFormCSRF(w, r)
		data.Next = nextPath
		status := http.StatusUnauthorized
		if errors.Is(err, domain.ErrRateLimited) {
			status = http.StatusTooManyRequests
			data.Error = i18n.T(data.Lang, "acct.err.rate_limited")
		} else {
			data.Error = i18n.T(data.Lang, "acct.err.invalid_creds")
		}
		h.renderer.RenderPage(w, status, "account_login.html", data)
		return
	}
	if !h.endAdminAccess(w, r) {
		return
	}
	// #nosec G710 -- nextPath is sanitized as a same-origin relative path by safeAccountRedirect
	http.Redirect(w, r, nextPath, http.StatusSeeOther)
}

// HandleLogout terminates the active user session cookie.
func (h *AccountsPublicHandler) HandleLogout(w http.ResponseWriter, r *http.Request) {
	if !h.endAdminAccess(w, r) {
		return
	}
	_ = h.accounts.Logout(r.Context(), w, r)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// HandleRegisterGet renders GET /register.
func (h *AccountsPublicHandler) HandleRegisterGet(w http.ResponseWriter, r *http.Request) {
	data := h.baseView(r, "register", "acct.register.title")
	data.CSRFToken = h.issueFormCSRF(w, r)
	h.renderer.RenderPage(w, http.StatusOK, "account_register.html", data)
}

// HandleRegisterPost processes user registration (closed/invite/open) and displays single-use recovery codes ONCE.
func (h *AccountsPublicHandler) HandleRegisterPost(w http.ResponseWriter, r *http.Request) {
	if h.csrf != nil {
		if err := h.csrf.VerifyFormToken(r); err != nil {
			http.Error(w, "Invalid CSRF token", http.StatusForbidden)
			return
		}
	}

	input := accounts.RegisterInput{
		Username:    r.FormValue("username"),
		DisplayName: r.FormValue("display_name"),
		Email:       r.FormValue("email"),
		Password:    r.FormValue("password"),
		InviteCode:  r.FormValue("invite_code"),
		Honeypot:    r.FormValue("website_url"),
	}
	user, codes, err := h.accounts.Register(r.Context(), r, input)
	if err != nil {
		data := h.baseView(r, "register", "acct.register.title")
		data.CSRFToken = h.issueFormCSRF(w, r)
		status := http.StatusUnprocessableEntity
		switch {
		case errors.Is(err, accounts.ErrRegistrationClosed):
			status = http.StatusForbidden
			data.Error = i18n.T(data.Lang, "acct.err.reg_closed")
		case errors.Is(err, accounts.ErrInvalidInvite):
			data.Error = i18n.T(data.Lang, "acct.err.invalid_invite")
		case errors.Is(err, domain.ErrRateLimited):
			status = http.StatusTooManyRequests
			data.Error = i18n.T(data.Lang, "acct.err.rate_limited")
		case errors.Is(err, domain.ErrConflict):
			data.Error = i18n.T(data.Lang, "acct.err.user_exists")
		default:
			data.Error = err.Error()
		}
		h.renderer.RenderPage(w, status, "account_register.html", data)
		return
	}

	if !h.endAdminAccess(w, r) {
		return
	}
	sess, _ := h.accounts.CreateSession(r.Context(), w, user.ID, "Web Browser")
	data := h.baseView(r, "", "acct.me.title")
	data.AccountUser = user
	data.CurrentUser = user
	data.RecoveryCodes = codes
	data.Success = i18n.T(data.Lang, "acct.register.success_codes")
	if sess != nil {
		data.CSRFToken = sess.CSRFToken
		data.UserCSRFToken = sess.CSRFToken
		data.CurrentSessionID = sess.ID
	}
	h.populateMeState(r.Context(), &data, user.ID)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	h.renderer.RenderPage(w, http.StatusOK, "account_me.html", data)
}

// HandleRecoverGet renders GET /recover (password reset using single-use recovery code).
func (h *AccountsPublicHandler) HandleRecoverGet(w http.ResponseWriter, r *http.Request) {
	data := h.baseView(r, "", "acct.recover.title")
	data.CSRFToken = h.issueFormCSRF(w, r)
	h.renderer.RenderPage(w, http.StatusOK, "account_recover.html", data)
}

// HandleRecoverPost consumes a single-use recovery code and sets a new password.
func (h *AccountsPublicHandler) HandleRecoverPost(w http.ResponseWriter, r *http.Request) {
	if h.csrf != nil {
		if err := h.csrf.VerifyFormToken(r); err != nil {
			http.Error(w, "Invalid CSRF token", http.StatusForbidden)
			return
		}
	}
	username := strings.TrimSpace(r.FormValue("username"))
	code := strings.TrimSpace(r.FormValue("recovery_code"))
	newPass := r.FormValue("new_password")

	if err := h.accounts.ResetWithRecoveryCode(r.Context(), r, username, code, newPass); err != nil {
		data := h.baseView(r, "", "acct.recover.title")
		data.CSRFToken = h.issueFormCSRF(w, r)
		status := http.StatusUnprocessableEntity
		if errors.Is(err, domain.ErrRateLimited) {
			status = http.StatusTooManyRequests
			data.Error = i18n.T(data.Lang, "acct.err.rate_limited")
		} else if errors.Is(err, accounts.ErrInvalidRecoveryCode) {
			data.Error = i18n.T(data.Lang, "acct.err.invalid_recovery")
		} else {
			data.Error = err.Error()
		}
		h.renderer.RenderPage(w, status, "account_recover.html", data)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (h *AccountsPublicHandler) populateMeState(ctx context.Context, data *AccountViewData, userID int64) {
	data.Sessions, _ = h.accounts.ListSessions(ctx, userID)
	data.RecoveryLeft, _ = h.accounts.CountUnusedRecoveryCodes(ctx, userID)
}

// HandleMe renders the personal account portal GET /me.
func (h *AccountsPublicHandler) HandleMe(w http.ResponseWriter, r *http.Request) {
	data := h.baseView(r, "", "acct.me.title")
	if data.AccountUser != nil {
		h.populateMeState(r.Context(), &data, data.AccountUser.ID)
	}
	switch r.URL.Query().Get("msg") {
	case "profile":
		data.Success = i18n.T(data.Lang, "acct.me.msg_profile")
	case "avatar":
		data.Success = i18n.T(data.Lang, "acct.me.msg_avatar")
	case "password":
		data.Success = i18n.T(data.Lang, "acct.me.msg_password")
	case "privacy":
		data.Success = i18n.T(data.Lang, "acct.me.msg_privacy")
	case "session_revoked":
		data.Success = i18n.T(data.Lang, "acct.me.msg_session_revoked")
	}
	h.renderer.RenderPage(w, http.StatusOK, "account_me.html", data)
}

// HandleProfileSave updates profile fields and the signed-in account’s theme.
func (h *AccountsPublicHandler) HandleProfileSave(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	displayName, err := domain.ValidateOptionalText("display_name", r.FormValue("display_name"), domain.MaxUserDisplayNameLen)
	if err != nil {
		data := h.baseView(r, "", "acct.me.title")
		data.Error = err.Error()
		h.populateMeState(r.Context(), &data, user.ID)
		h.renderer.RenderPage(w, http.StatusBadRequest, "account_me.html", data)
		return
	}
	bio, err := domain.ValidateOptionalText("bio", r.FormValue("bio"), domain.MaxUserBioLen)
	if err != nil {
		data := h.baseView(r, "", "acct.me.title")
		data.Error = err.Error()
		h.populateMeState(r.Context(), &data, user.ID)
		h.renderer.RenderPage(w, http.StatusBadRequest, "account_me.html", data)
		return
	}
	theme := user.Theme
	if r.PostForm.Has("personal_theme") {
		theme = strings.TrimSpace(r.PostForm.Get("personal_theme"))
		if theme != "" && !cms.IsValidTheme(theme) {
			http.Error(w, "Invalid theme", http.StatusUnprocessableEntity)
			return
		}
	}
	if err := h.accounts.UpdateProfile(
		r.Context(),
		user.ID,
		displayName,
		bio,
		r.FormValue("lang"),
		theme,
		user.AvatarID,
	); err != nil {
		data := h.baseView(r, "", "acct.me.title")
		data.Error = err.Error()
		h.populateMeState(r.Context(), &data, user.ID)
		status := http.StatusUnprocessableEntity
		if errors.Is(err, domain.ErrValidation) {
			status = http.StatusBadRequest
		}
		h.renderer.RenderPage(w, status, "account_me.html", data)
		return
	}
	http.Redirect(w, r, "/me?msg=profile", http.StatusSeeOther)
}

// HandleAvatarUpload processes an avatar upload through MediaService with optional Floyd-Steinberg dithering.
func (h *AccountsPublicHandler) HandleAvatarUpload(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if h.media == nil {
		http.Redirect(w, r, "/me", http.StatusSeeOther)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	// #nosec G120 -- bounded by MaxBytesReader above
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		data := h.baseView(r, "", "acct.me.title")
		data.Error = "Invalid upload form"
		h.populateMeState(r.Context(), &data, user.ID)
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "account_me.html", data)
		return
	}
	file, hdr, err := r.FormFile("avatar_file")
	if err != nil {
		data := h.baseView(r, "", "acct.me.title")
		data.Error = err.Error()
		h.populateMeState(r.Context(), &data, user.ID)
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "account_me.html", data)
		return
	}
	defer file.Close()

	dither := r.FormValue("dither") == "true"
	m, upErr := h.media.Upload(r.Context(), hdr.Filename, file, dither)
	if upErr != nil {
		data := h.baseView(r, "", "acct.me.title")
		data.Error = upErr.Error()
		h.populateMeState(r.Context(), &data, user.ID)
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "account_me.html", data)
		return
	}
	_ = h.accounts.UpdateProfile(r.Context(), user.ID, user.DisplayName, user.Bio, user.Lang, user.Theme, m.ID)
	http.Redirect(w, r, "/me?msg=avatar", http.StatusSeeOther)
}

// HandlePasswordChange verifies old password, hashes new password, revokes other sessions, and rotates session cookie.
func (h *AccountsPublicHandler) HandlePasswordChange(w http.ResponseWriter, r *http.Request) {
	sess, user := currentAccountSession(r)
	curPass := r.FormValue("current_password")
	newPass := r.FormValue("new_password")
	if _, err := h.accounts.ChangePassword(r.Context(), w, r, user, sess.ID, curPass, newPass); err != nil {
		data := h.baseView(r, "", "acct.me.title")
		data.Error = err.Error()
		h.populateMeState(r.Context(), &data, user.ID)
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "account_me.html", data)
		return
	}
	http.Redirect(w, r, "/me?msg=password", http.StatusSeeOther)
}

// HandlePrivacySave toggles public profile visibility (/u/{username}).
func (h *AccountsPublicHandler) HandlePrivacySave(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	pub := r.FormValue("public_profile") == "true"
	_ = h.accounts.UpdatePrivacy(r.Context(), user.ID, pub)
	http.Redirect(w, r, "/me?msg=privacy", http.StatusSeeOther)
}

// HandleRecoveryRegenerate issues fresh recovery codes after password confirmation.
func (h *AccountsPublicHandler) HandleRecoveryRegenerate(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	codes, err := h.accounts.RegenerateRecoveryCodes(r.Context(), user, r.FormValue("password"))
	data := h.baseView(r, "", "acct.me.title")
	h.populateMeState(r.Context(), &data, user.ID)
	if err != nil {
		data.Error = i18n.T(data.Lang, "acct.err.invalid_creds")
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "account_me.html", data)
		return
	}
	data.RecoveryCodes = codes
	data.Success = i18n.T(data.Lang, "acct.register.success_codes")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	h.renderer.RenderPage(w, http.StatusOK, "account_me.html", data)
}

// HandleSessionRevoke revokes a single owned session (IDOR-safe).
func (h *AccountsPublicHandler) HandleSessionRevoke(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	sid := strings.TrimSpace(r.PathValue("id"))
	if err := h.accounts.RevokeSession(r.Context(), user.ID, sid); err != nil {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/me?msg=session_revoked", http.StatusSeeOther)
}

// HandleSessionRevokeAll revokes all sessions of the authenticated user and redirects to /login.
func (h *AccountsPublicHandler) HandleSessionRevokeAll(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if !h.endAdminAccess(w, r) {
		return
	}
	if err := h.accounts.LogoutAll(r.Context(), w, user.ID); err != nil {
		http.Error(w, "Failed to end sessions", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// HandleExportJSON exports the authenticated user's personal data as a JSON download.
func (h *AccountsPublicHandler) HandleExportJSON(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	payload, err := h.accounts.ExportUserData(r.Context(), user.ID)
	if err != nil {
		http.Error(w, "Export failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="simplecms-account-export.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

// HandleDeleteAccount deletes the user's account with password confirmation and post keep/delete option.
func (h *AccountsPublicHandler) HandleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	keepPosts := r.FormValue("keep_posts") != "false"
	if err := h.accounts.DeleteAccount(r.Context(), w, user, r.FormValue("password"), keepPosts); err != nil {
		data := h.baseView(r, "", "acct.me.title")
		if errors.Is(err, domain.ErrSelfLockout) {
			data.Error = i18n.T(data.Lang, "admin.roles.err_self_lockout")
		} else {
			data.Error = i18n.T(data.Lang, "acct.err.invalid_creds")
		}
		h.populateMeState(r.Context(), &data, user.ID)
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "account_me.html", data)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// HandlePublicProfile renders /u/{username} or uniform 404 when private, inactive, or absent.
func (h *AccountsPublicHandler) HandlePublicProfile(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.PathValue("username"))
	u, roles, err := h.accounts.PublicProfile(r.Context(), username)
	if err != nil {
		if h.notFound != nil {
			h.notFound(w, r)
			return
		}
		http.NotFound(w, r)
		return
	}
	data := h.baseView(r, "", "acct.profile.title")
	data.RobotsMeta = ""
	data.PageTitle = u.DisplayName + " (@" + u.Username + ")"
	data.ProfileUser = u
	data.ProfileAvatarURL = h.resolveMediaURL(r.Context(), u.AvatarID)
	data.ProfileRoles = roles
	h.renderer.RenderPage(w, http.StatusOK, "account_profile.html", data)
}

func safeAccountRedirect(raw, adminPath string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "/me"
	}
	if strings.ContainsAny(raw, "\r\n\t\\") {
		return "/me"
	}
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || u.Scheme != "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") || strings.ContainsAny(u.Path, "\r\n\t\\") {
		return "/me"
	}
	if adminPath != "" && strings.HasPrefix(u.Path, adminPath) {
		return "/me"
	}
	return u.Path
}
