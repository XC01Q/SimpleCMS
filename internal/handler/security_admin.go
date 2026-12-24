package handler

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/oauth"
	"github.com/simplecms/simplecms/internal/security"
)

// SecurityCenterViewData holds secret-free state rendered by admin_security.html.
type SecurityCenterViewData struct {
	AdminPath             string
	AdminPathEnvLocked    bool
	AdminConceal          bool
	AdminConcealEnvLocked bool
	VisibleIP             string
	IPAllowlistEnabled    bool
	IPAllowlistEnvLocked  bool
	IPAllowlistEntries    string
	VaultEnabled          bool
	TwoFactorEnabled      bool
	RequireAdmin2FA       bool
	RecoveryCodesLeft     int
	EnrollRequired        bool
	EnrollQRDataURI       template.URL
	EnrollManualKey       string
	RecoveryCodes         []string
	OAuthProviders        []oauth.ProviderView
	LinkedIdentities      []domain.UserIdentity
	HasPassword           bool
	ActiveSessionsCount   int
	OAuthTestResult       *oauth.TestResult
	CallbackBaseURL       string
	CLIHints              []string
}

// SecurityAdminConfig configures optional environment locks and runtime callbacks for SecurityAdminHandler.
type SecurityAdminConfig struct {
	AdminPathEnvLocked    bool
	AdminConcealEnvLocked bool
	IPAllowlistEnvLocked  bool
	BaseURL               string
	ClientIPFn            func(*http.Request) string
	OnAdminRouteChange    func(newPath string, conceal bool)
	OnIPAllowlistChange   func(al *security.IPAllowlist)
}

// SecurityAdminHandler serves the unified <admin>/security center.
type SecurityAdminHandler struct {
	renderer  *TemplateRenderer
	settings  domain.SettingsRepository
	secRepo   domain.SecurityAuthRepository
	sessions  domain.SessionRepository
	audit     domain.AuditRepository
	vault     *security.Vault
	totpSvc   *auth.TOTPService
	oauthSvc  *oauth.Service
	oauthH    *OAuthHandler
	cfg       SecurityAdminConfig
	modCheck  func(string) bool
	adminPath string
}

// NewSecurityAdminHandler constructs a SecurityAdminHandler.
func NewSecurityAdminHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	secRepo domain.SecurityAuthRepository,
	sessions domain.SessionRepository,
	audit domain.AuditRepository,
	vault *security.Vault,
	totpSvc *auth.TOTPService,
	oauthSvc *oauth.Service,
	cfg SecurityAdminConfig,
) *SecurityAdminHandler {
	return &SecurityAdminHandler{
		renderer: renderer,
		settings: settings,
		secRepo:  secRepo,
		sessions: sessions,
		audit:    audit,
		vault:    vault,
		totpSvc:  totpSvc,
		oauthSvc: oauthSvc,
		cfg:      cfg,
	}
}

// SetAdminPath sets the active admin route prefix.
func (h *SecurityAdminHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches module enablement state for admin navigation chrome.
func (h *SecurityAdminHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

// SetOAuthHandler attaches the OAuthHandler used to initiate confirmed POST-only account linking flows.
func (h *SecurityAdminHandler) SetOAuthHandler(oauthH *OAuthHandler) {
	h.oauthH = oauthH
}

func (h *SecurityAdminHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func (h *SecurityAdminHandler) visibleIP(r *http.Request) string {
	if h.cfg.ClientIPFn != nil {
		return h.cfg.ClientIPFn(r)
	}
	return auth.ClientIP(r)
}

func (h *SecurityAdminHandler) buildViewData(r *http.Request) AdminViewData {
	ctx := r.Context()
	sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", true)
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

	all, _ := h.settings.GetAll(ctx)
	activeConceal := strings.EqualFold(strings.TrimSpace(all["admin_conceal"]), "true")
	ipEnabled := strings.EqualFold(strings.TrimSpace(all[security.SettingAdminIPAllowlistEnabled]), "true")
	ipEntries := strings.TrimSpace(all[security.SettingAdminIPAllowlistCIDRs])
	if ipEntries == "" {
		ipEntries = strings.TrimSpace(all["admin_ip_allowlist"])
	}

	sec := &SecurityCenterViewData{
		AdminPath:             h.adminBase(),
		AdminPathEnvLocked:    h.cfg.AdminPathEnvLocked,
		AdminConceal:          activeConceal,
		AdminConcealEnvLocked: h.cfg.AdminConcealEnvLocked,
		VisibleIP:             h.visibleIP(r),
		IPAllowlistEnabled:    ipEnabled,
		IPAllowlistEnvLocked:  h.cfg.IPAllowlistEnvLocked,
		IPAllowlistEntries:    ipEntries,
		VaultEnabled:          h.vault != nil && h.vault.Enabled(),
		EnrollRequired:        r.URL.Query().Get("enroll_required") == "1",
		CallbackBaseURL:       fallbackStr(strings.TrimRight(strings.TrimSpace(all["site_domain"]), "/"), strings.TrimRight(strings.TrimSpace(h.cfg.BaseURL), "/")),
		CLIHints: []string{
			fmt.Sprintf("simplecms 2fa reset --user %s", fallbackStr(username, "<username>")),
			"simplecms ipallow disable",
			"simplecms admin-path reset",
		},
	}

	if h.totpSvc != nil {
		sec.RequireAdmin2FA = h.totpSvc.IsAdmin2FARequired(ctx)
		if user != nil {
			sec.TwoFactorEnabled = h.totpSvc.IsUser2FAEnabled(ctx, user.ID)
			if sec.TwoFactorEnabled {
				sec.RecoveryCodesLeft, _ = h.totpSvc.CountUnusedRecoveryCodes(ctx, user.ID)
			}
		}
	}
	if user != nil {
		sec.HasPassword = strings.TrimSpace(user.PasswordHash) != ""
		if h.secRepo != nil {
			sec.LinkedIdentities, _ = h.secRepo.ListUserIdentities(ctx, user.ID)
		}
	}
	if h.oauthSvc != nil {
		sec.OAuthProviders, _ = h.oauthSvc.ListProviders(ctx)
	}
	if h.sessions != nil {
		if cnt, err := h.sessions.CountActive(ctx, time.Now().UTC()); err == nil {
			sec.ActiveSessionsCount = int(cnt)
		} else if sess != nil {
			sec.ActiveSessionsCount = 1
		}
	}

	return AdminViewData{
		SiteContext:   sc,
		HeadSEO:       HeadSEO{RobotsMeta: "noindex, nofollow"},
		PageTitle:     "03 // SECURITY_CENTER",
		ActiveNav:     "admin",
		AdminNav:      "security",
		CSRFToken:     csrfTok,
		Username:      username,
		AllowedThemes: cms.AllowedThemes,
		Themes:        cms.Themes(),
		Security:      sec,
	}
}

// HandlePage renders <admin>/security.
func (h *SecurityAdminHandler) HandlePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	data := h.buildViewData(r)
	switch r.URL.Query().Get("ok") {
	case "route_saved":
		data.Success = i18n.T(data.Lang, "admin.security.msg_route_saved")
	case "ip_saved":
		data.Success = i18n.T(data.Lang, "admin.security.msg_ip_saved")
	case "2fa_disabled":
		data.Success = i18n.T(data.Lang, "admin.security.msg_2fa_disabled")
	case "2fa_policy_saved":
		data.Success = i18n.T(data.Lang, "admin.security.msg_2fa_policy_saved")
	case "oauth_saved":
		data.Success = i18n.T(data.Lang, "admin.security.msg_oauth_saved")
	case "oauth_linked":
		data.Success = i18n.T(data.Lang, "admin.security.msg_oauth_linked")
	case "oauth_unlinked":
		data.Success = i18n.T(data.Lang, "admin.security.msg_oauth_unlinked")
	}
	switch r.URL.Query().Get("err") {
	case "oauth_conflict":
		data.Error = i18n.T(data.Lang, "admin.security.err_oauth_conflict")
	case "oauth_failed":
		data.Error = i18n.T(data.Lang, "auth.oauth.err_failed")
	}
	if data.Security != nil && data.Security.EnrollRequired && !data.Security.TwoFactorEnabled {
		data.Error = i18n.T(data.Lang, "admin.security.enroll_required_msg")
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_security.html", data)
}

func (h *SecurityAdminHandler) renderError(w http.ResponseWriter, r *http.Request, msg string) {
	w.Header().Set("Cache-Control", "no-store")
	data := h.buildViewData(r)
	data.Error = msg
	h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_security.html", data)
}

func (h *SecurityAdminHandler) verifyConfirmPassword(user *domain.User, password string) error {
	if user == nil || strings.TrimSpace(user.PasswordHash) == "" {
		return errors.New("password confirmation is unavailable for passwordless accounts")
	}
	ok, err := auth.VerifyPassword(password, user.PasswordHash)
	if err != nil || !ok {
		return auth.ErrInvalidPassword
	}
	return nil
}

func (h *SecurityAdminHandler) recordAudit(ctx context.Context, user *domain.User, action, target, status, detail string) {
	if h.audit == nil {
		return
	}
	actor := "admin"
	if user != nil && user.Username != "" {
		actor = user.Username
	}
	_ = h.audit.Record(ctx, &domain.AuditEntry{
		Actor:  actor,
		Action: action,
		Target: target,
		Status: status,
		Detail: detail,
	})
}

// HandleAdminPathSave validates and updates admin_path and admin_conceal.
func (h *SecurityAdminHandler) HandleAdminPathSave(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if err := h.verifyConfirmPassword(user, r.FormValue("confirm_password")); err != nil {
		h.renderError(w, r, "Current password confirmation failed")
		return
	}

	nextPath := h.adminBase()
	if !h.cfg.AdminPathEnvLocked {
		rawPath := strings.TrimSpace(r.FormValue("admin_path"))
		validated, err := config.ValidateAdminPath(rawPath)
		if err != nil {
			h.renderError(w, r, err.Error())
			return
		}
		nextPath = validated
	}

	all, _ := h.settings.GetAll(r.Context())
	nextConceal := strings.EqualFold(strings.TrimSpace(all["admin_conceal"]), "true")
	if !h.cfg.AdminConcealEnvLocked {
		nextConceal = r.FormValue("admin_conceal") == "true" || r.FormValue("admin_conceal") == "on"
	}

	updates := map[string]string{}
	if !h.cfg.AdminPathEnvLocked {
		updates["admin_path"] = nextPath
	}
	if !h.cfg.AdminConcealEnvLocked {
		updates["admin_conceal"] = strconv.FormatBool(nextConceal)
	}
	if len(updates) > 0 {
		if err := h.settings.SetMany(r.Context(), updates); err != nil {
			h.renderError(w, r, "Failed to persist admin route settings")
			return
		}
	}

	if h.cfg.OnAdminRouteChange != nil {
		h.cfg.OnAdminRouteChange(nextPath, nextConceal)
	}
	h.SetAdminPath(nextPath)
	h.recordAudit(r.Context(), user, "admin.route_update", "admin_path", "ok", fmt.Sprintf("path=%s conceal=%t", nextPath, nextConceal))

	// #nosec G710 -- strictly validated internal admin route prefix
	http.Redirect(w, r, nextPath+"/security?ok=route_saved", http.StatusSeeOther)
}

// HandleIPAllowlistSave validates entries (with self-lockout protection), persists, and reloads runtime allowlist.
func (h *SecurityAdminHandler) HandleIPAllowlistSave(w http.ResponseWriter, r *http.Request) {
	if h.cfg.IPAllowlistEnvLocked {
		h.renderError(w, r, "Admin IP allowlist is locked by SIMPLECMS_ADMIN_IP_ALLOWLIST")
		return
	}
	_, user := currentSession(r)
	if user != nil && strings.TrimSpace(user.PasswordHash) != "" {
		if err := h.verifyConfirmPassword(user, r.FormValue("confirm_password")); err != nil {
			h.renderError(w, r, "Current password confirmation failed")
			return
		}
	}
	enabled := r.FormValue("ip_allowlist_enabled") == "true" || r.FormValue("ip_allowlist_enabled") == "on"
	entries := strings.TrimSpace(r.FormValue("ip_allowlist_entries"))
	confirmLockout := r.FormValue("confirm_lockout") == "true" || r.FormValue("confirm_lockout") == "on"

	normalizedEntries := ""
	if entries != "" {
		parsed, err := security.ValidateAllowlistCSV(entries)
		if err != nil {
			h.renderError(w, r, err.Error())
			return
		}
		normalizedEntries = strings.Join(parsed, ",")
	}
	if enabled && !confirmLockout {
		if err := security.ValidateSelfIncluded(normalizedEntries, h.visibleIP(r)); err != nil {
			h.renderError(w, r, fmt.Sprintf("%s (your visible IP is %s; confirm lockout override to proceed anyway)", err.Error(), h.visibleIP(r)))
			return
		}
	}
	al, err := security.NewIPAllowlist(enabled, normalizedEntries)
	if err != nil {
		h.renderError(w, r, err.Error())
		return
	}

	if err := h.settings.SetMany(r.Context(), map[string]string{
		security.SettingAdminIPAllowlistEnabled: strconv.FormatBool(enabled),
		security.SettingAdminIPAllowlistCIDRs:   normalizedEntries,
	}); err != nil {
		h.renderError(w, r, "Failed to persist IP allowlist settings")
		return
	}
	if h.cfg.OnIPAllowlistChange != nil {
		h.cfg.OnIPAllowlistChange(al)
	}
	h.recordAudit(r.Context(), user, "admin.ip_allowlist_update", "ip_allowlist", "ok", fmt.Sprintf("enabled=%t count=%d", enabled, len(al.Entries())))
	http.Redirect(w, r, h.adminBase()+"/security?ok=ip_saved", http.StatusSeeOther)
}

// Handle2FABegin generates an unverified TOTP secret and renders QR data URI + manual key with no-store.
func (h *SecurityAdminHandler) Handle2FABegin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.totpSvc == nil {
		h.renderError(w, r, "Two-factor service is unavailable")
		return
	}
	_, user := currentSession(r)
	res, err := h.totpSvc.BeginEnrollment(r.Context(), user)
	if err != nil {
		h.renderError(w, r, err.Error())
		return
	}
	data := h.buildViewData(r)
	if strings.HasPrefix(res.QRDataURI, "data:image/png;base64,") {
		// #nosec G203 -- locally generated PNG base64 QR data URI validated by prefix
		data.Security.EnrollQRDataURI = template.URL(res.QRDataURI)
	}
	data.Security.EnrollManualKey = res.ManualKey
	h.renderer.RenderPage(w, http.StatusOK, "admin_security.html", data)
}

// Handle2FAConfirm verifies the first TOTP code, enables 2FA, and displays 10 recovery codes ONCE with no-store.
func (h *SecurityAdminHandler) Handle2FAConfirm(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.totpSvc == nil {
		h.renderError(w, r, "Two-factor service is unavailable")
		return
	}
	_, user := currentSession(r)
	code := strings.TrimSpace(r.FormValue("totp_code"))
	codes, err := h.totpSvc.ConfirmEnrollment(r.Context(), user, code)
	if err != nil {
		h.renderError(w, r, err.Error())
		return
	}
	data := h.buildViewData(r)
	data.Security.RecoveryCodes = codes
	data.Success = i18n.T(data.Lang, "admin.security.msg_2fa_enabled")
	h.renderer.RenderPage(w, http.StatusOK, "admin_security.html", data)
}

// Handle2FARegenRecovery requires password + second factor and renders 10 new recovery codes once with no-store.
func (h *SecurityAdminHandler) Handle2FARegenRecovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.totpSvc == nil {
		h.renderError(w, r, "Two-factor service is unavailable")
		return
	}
	_, user := currentSession(r)
	codes, err := h.totpSvc.RegenerateRecoveryCodes(r.Context(), user, r.FormValue("confirm_password"), r.FormValue("totp_code"))
	if err != nil {
		h.renderError(w, r, err.Error())
		return
	}
	data := h.buildViewData(r)
	data.Security.RecoveryCodes = codes
	data.Success = i18n.T(data.Lang, "admin.security.msg_recovery_regenerated")
	h.renderer.RenderPage(w, http.StatusOK, "admin_security.html", data)
}

// Handle2FADisable requires password + second factor and disables 2FA for the current user.
func (h *SecurityAdminHandler) Handle2FADisable(w http.ResponseWriter, r *http.Request) {
	if h.totpSvc == nil {
		h.renderError(w, r, "Two-factor service is unavailable")
		return
	}
	sess, user := currentSession(r)
	if err := h.totpSvc.Disable(r.Context(), user, r.FormValue("confirm_password"), r.FormValue("totp_code")); err != nil {
		h.renderError(w, r, err.Error())
		return
	}
	if h.sessions != nil && user != nil {
		if sess != nil && sess.ID != "" {
			_ = h.sessions.DeleteByUserIDExcept(r.Context(), user.ID, sess.ID)
		} else {
			_ = h.sessions.DeleteByUserID(r.Context(), user.ID)
		}
	}
	http.Redirect(w, r, h.adminBase()+"/security?ok=2fa_disabled", http.StatusSeeOther)
}

// Handle2FAPolicy toggles the global admin_require_2fa enforcement flag.
func (h *SecurityAdminHandler) Handle2FAPolicy(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if err := h.verifyConfirmPassword(user, r.FormValue("confirm_password")); err != nil {
		h.renderError(w, r, "Current password confirmation failed")
		return
	}
	required := r.FormValue("require_admin_2fa") == "true" || r.FormValue("require_admin_2fa") == "on"
	if err := h.settings.Set(r.Context(), auth.SettingAdminRequire2FA, strconv.FormatBool(required)); err != nil {
		h.renderError(w, r, "Failed to update 2FA policy")
		return
	}
	h.recordAudit(r.Context(), user, "admin.2fa_policy_update", auth.SettingAdminRequire2FA, "ok", fmt.Sprintf("required=%t", required))
	http.Redirect(w, r, h.adminBase()+"/security?ok=2fa_policy_saved", http.StatusSeeOther)
}

// HandleOAuthSave stores OAuth/OIDC provider config; blank client_secret preserves existing encrypted secret.
func (h *SecurityAdminHandler) HandleOAuthSave(w http.ResponseWriter, r *http.Request) {
	if h.oauthSvc == nil {
		h.renderError(w, r, "OAuth service is unavailable")
		return
	}
	_, user := currentSession(r)
	if user != nil && strings.TrimSpace(user.PasswordHash) != "" {
		if err := h.verifyConfirmPassword(user, r.FormValue("confirm_password")); err != nil {
			h.renderError(w, r, "Current password confirmation failed")
			return
		}
	}
	actor := "admin"
	if user != nil {
		actor = user.Username
	}
	err := h.oauthSvc.SaveProviderConfig(r.Context(), actor, oauth.ProviderInput{
		ID:           strings.TrimSpace(r.FormValue("provider_id")),
		DisplayName:  strings.TrimSpace(r.FormValue("display_name")),
		Enabled:      r.FormValue("enabled") == "true" || r.FormValue("enabled") == "on",
		ClientID:     strings.TrimSpace(r.FormValue("client_id")),
		ClientSecret: r.FormValue("client_secret"),
		IssuerURL:    strings.TrimSpace(r.FormValue("issuer_url")),
		Scopes:       strings.TrimSpace(r.FormValue("scopes")),
	})
	if err != nil {
		h.renderError(w, r, err.Error())
		return
	}
	http.Redirect(w, r, h.adminBase()+"/security?ok=oauth_saved", http.StatusSeeOther)
}

// HandleOAuthTest runs a safe OIDC/OAuth discovery check and renders the redacted outcome.
func (h *SecurityAdminHandler) HandleOAuthTest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.oauthSvc == nil {
		h.renderError(w, r, "OAuth service is unavailable")
		return
	}
	providerID := strings.TrimSpace(r.FormValue("provider_id"))
	res, err := h.oauthSvc.TestProviderConfig(r.Context(), providerID)
	data := h.buildViewData(r)
	if err != nil {
		data.Security.OAuthTestResult = &oauth.TestResult{
			Provider: providerID,
			OK:       false,
			Detail:   err.Error(),
		}
		data.Error = err.Error()
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_security.html", data)
		return
	}
	data.Security.OAuthTestResult = res
	data.Success = res.Detail
	h.renderer.RenderPage(w, http.StatusOK, "admin_security.html", data)
}

// HandleOAuthUnlink removes a linked external identity owned by the current user,
// requiring password confirmation (when present), TOTP verification (when 2FA is enabled),
// and refusing to unlink the user's last remaining login method.
func (h *SecurityAdminHandler) HandleOAuthUnlink(w http.ResponseWriter, r *http.Request) {
	if h.oauthSvc == nil {
		h.renderError(w, r, "OAuth service is unavailable")
		return
	}
	_, user := currentSession(r)
	if user == nil || user.ID <= 0 {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("identity_id")), 10, 64)
	if err != nil || id <= 0 {
		h.renderError(w, r, "Invalid identity ID")
		return
	}
	target := fmt.Sprintf("identity:%d", id)
	hasPassword := strings.TrimSpace(user.PasswordHash) != ""
	if hasPassword {
		if err := h.verifyConfirmPassword(user, r.FormValue("confirm_password")); err != nil {
			h.recordAudit(r.Context(), user, "admin.oauth_unlink", target, "denied", "invalid password confirmation")
			h.renderError(w, r, "Current password confirmation failed")
			return
		}
	}
	if h.totpSvc != nil && h.totpSvc.IsUser2FAEnabled(r.Context(), user.ID) {
		if err := h.totpSvc.VerifyLoginCode(r.Context(), user.ID, strings.TrimSpace(r.FormValue("totp_code"))); err != nil {
			h.recordAudit(r.Context(), user, "admin.oauth_unlink", target, "denied", "invalid second factor")
			h.renderError(w, r, err.Error())
			return
		}
	}
	if err := h.oauthSvc.UnlinkIdentity(r.Context(), user, id, hasPassword); err != nil {
		h.recordAudit(r.Context(), user, "admin.oauth_unlink", target, "denied", err.Error())
		h.renderError(w, r, err.Error())
		return
	}
	h.recordAudit(r.Context(), user, "admin.oauth_unlink", target, "ok", "external identity unlinked")
	http.Redirect(w, r, h.adminBase()+"/security?ok=oauth_unlinked", http.StatusSeeOther)
}

// HandleOAuthLinkStart initiates a CSRF-protected, password-confirmed POST-only OAuth account linking flow.
func (h *SecurityAdminHandler) HandleOAuthLinkStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}
	_, user := currentSession(r)
	if user == nil || user.ID <= 0 {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	provider := strings.ToLower(strings.TrimSpace(r.PathValue("provider")))
	if _, ok := oauth.GetProviderSpec(provider); !ok {
		http.NotFound(w, r)
		return
	}
	if strings.TrimSpace(user.PasswordHash) != "" {
		if err := h.verifyConfirmPassword(user, r.FormValue("confirm_password")); err != nil {
			h.recordAudit(r.Context(), user, "admin.oauth_link_start", provider, "denied", "invalid password confirmation")
			h.renderError(w, r, "Current password confirmation failed")
			return
		}
	}
	if h.oauthH == nil {
		h.recordAudit(r.Context(), user, "admin.oauth_link_start", provider, "error", "oauth handler unavailable")
		h.renderError(w, r, "OAuth service is unavailable")
		return
	}
	h.recordAudit(r.Context(), user, "admin.oauth_link_start", provider, "initiated", "account link flow requested")
	h.oauthH.StartLinkFlow(w, r, provider, user)
}

// HandleOAuthLinkRedirect rejects unconfirmed GET link initiation; superseded by POST HandleOAuthLinkStart.
func (h *SecurityAdminHandler) HandleOAuthLinkRedirect(w http.ResponseWriter, r *http.Request) {
	http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
}
