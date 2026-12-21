package handler

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/simplecms/simplecms/internal/accounts"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/mail"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/security"
)

// UsersAdminViewData holds template state for /_sysadmin/users.
type UsersAdminViewData struct {
	SiteContext
	HeadSEO
	PageTitle        string
	PageDescription  string
	OGType           string
	CanonicalURL     string
	ActiveNav        string
	AdminNav         string
	IsSetupPage      bool
	CSRFToken        string
	Username         string
	Error            string
	Success          string
	NewInviteCode    string
	Users            []domain.User
	UserRolesMap     map[int64][]string
	Roles            []domain.Role
	Invites          []domain.Invite
	RegistrationMode string
	SMTPEnabled      bool
	SMTPHost         string
	SMTPPort         string
	SMTPUser         string
	SMTPFrom         string
	SMTPPassSaved    bool
	VaultEnabled     bool
}

// AccountsAdminHandler serves /_sysadmin/users for invites, status moderation, registration mode, and SMTP relay config.
type AccountsAdminHandler struct {
	renderer  *TemplateRenderer
	settings  domain.SettingsRepository
	accounts  *accounts.Service
	rbacSvc   *rbac.Service
	vault     *security.Vault
	modCheck  func(string) bool
	adminPath string
}

// NewAccountsAdminHandler constructs an AccountsAdminHandler.
func NewAccountsAdminHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	accountsSvc *accounts.Service,
	rbacSvc *rbac.Service,
	vault *security.Vault,
) *AccountsAdminHandler {
	return &AccountsAdminHandler{
		renderer: renderer,
		settings: settings,
		accounts: accountsSvc,
		rbacSvc:  rbacSvc,
		vault:    vault,
	}
}

// SetAdminPath sets the admin route prefix.
func (h *AccountsAdminHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches module enablement state for admin nav visibility.
func (h *AccountsAdminHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

func (h *AccountsAdminHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func (h *AccountsAdminHandler) buildViewData(r *http.Request) UsersAdminViewData {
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
	port := fallbackStr(all[accounts.SettingSMTPPort], "587")

	data := UsersAdminViewData{
		SiteContext:      sc,
		HeadSEO:          HeadSEO{RobotsMeta: "noindex, nofollow"},
		PageTitle:        "03 // USERS_AND_INVITES",
		ActiveNav:        "admin",
		AdminNav:         "users",
		CSRFToken:        csrfTok,
		Username:         username,
		UserRolesMap:     make(map[int64][]string),
		RegistrationMode: fallbackStr(all[accounts.SettingRegistrationMode], domain.RegModeClosed),
		SMTPEnabled:      all[accounts.SettingSMTPEnabled] == "true",
		SMTPHost:         all[accounts.SettingSMTPHost],
		SMTPPort:         port,
		SMTPUser:         all[accounts.SettingSMTPUser],
		SMTPFrom:         all[accounts.SettingSMTPFrom],
		SMTPPassSaved:    all[accounts.SettingSMTPPassEnc] != "",
		VaultEnabled:     h.vault != nil && h.vault.Enabled(),
	}
	if h.accounts != nil {
		data.Users, _ = h.accounts.ListUsers(ctx)
		data.Invites, _ = h.accounts.ListInvites(ctx)
	}
	if h.rbacSvc != nil {
		data.Roles, _ = h.rbacSvc.ListRoles(ctx)
		if ur, err := h.rbacSvc.ListUsersWithRoles(ctx); err == nil {
			for _, item := range ur {
				data.UserRolesMap[item.UserID] = item.Roles
			}
		}
	}
	return data
}

// HandlePage renders /_sysadmin/users.
func (h *AccountsAdminHandler) HandlePage(w http.ResponseWriter, r *http.Request) {
	data := h.buildViewData(r)
	switch r.URL.Query().Get("msg") {
	case "saved":
		data.Success = i18n.T(data.Lang, "admin.users.msg_saved")
	case "status":
		data.Success = i18n.T(data.Lang, "admin.users.msg_status")
	case "revoked":
		data.Success = i18n.T(data.Lang, "admin.users.msg_invite_revoked")
	}
	if errMsg := strings.TrimSpace(r.URL.Query().Get("err")); errMsg != "" {
		data.Error = errMsg
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_users.html", data)
}

// HandleSettingsSave saves registration policy and external-relay-only SMTP configuration.
func (h *AccountsAdminHandler) HandleSettingsSave(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if h.rbacSvc != nil && !h.rbacSvc.Can(r.Context(), user, rbac.PermUserManage, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	regMode := strings.ToLower(strings.TrimSpace(r.FormValue("registration_mode")))
	switch regMode {
	case domain.RegModeClosed, domain.RegModeInvite, domain.RegModeOpen:
	default:
		regMode = domain.RegModeClosed
	}

	smtpEnabled := r.FormValue("smtp_enabled") == "true"
	smtpHost := strings.TrimSpace(r.FormValue("smtp_host"))
	smtpPortStr := strings.TrimSpace(r.FormValue("smtp_port"))
	if smtpPortStr == "" {
		smtpPortStr = "587"
	}
	smtpPort, pErr := strconv.Atoi(smtpPortStr)
	if pErr != nil || smtpPort < 1 || smtpPort > 65535 {
		smtpPort = 587
		smtpPortStr = "587"
	}
	smtpUser := strings.TrimSpace(r.FormValue("smtp_user"))
	smtpFrom := strings.TrimSpace(r.FormValue("smtp_from"))
	smtpPass := r.FormValue("smtp_pass")

	if smtpEnabled {
		if err := mail.ValidateRelayConfig(mail.Config{
			Enabled:  true,
			Host:     smtpHost,
			Port:     smtpPort,
			Username: smtpUser,
			From:     smtpFrom,
		}); err != nil {
			data := h.buildViewData(r)
			data.Error = err.Error()
			h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_users.html", data)
			return
		}
	}

	updates := map[string]string{
		accounts.SettingRegistrationMode: regMode,
		accounts.SettingSMTPEnabled:      strconv.FormatBool(smtpEnabled),
		accounts.SettingSMTPHost:         smtpHost,
		accounts.SettingSMTPPort:         smtpPortStr,
		accounts.SettingSMTPUser:         smtpUser,
		accounts.SettingSMTPFrom:         smtpFrom,
	}
	if strings.TrimSpace(smtpPass) != "" {
		if h.vault == nil || !h.vault.Enabled() {
			data := h.buildViewData(r)
			data.Error = security.ErrVaultDisabled.Error()
			h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_users.html", data)
			return
		}
		enc, err := h.vault.Encrypt(smtpPass)
		if err != nil {
			data := h.buildViewData(r)
			data.Error = err.Error()
			h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_users.html", data)
			return
		}
		updates[accounts.SettingSMTPPassEnc] = enc
	}

	if err := h.settings.SetMany(r.Context(), updates); err != nil {
		data := h.buildViewData(r)
		data.Error = err.Error()
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_users.html", data)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/users?msg=saved", http.StatusSeeOther)
}

// HandleUserStatus changes an account status (active, pending, suspended, banned).
func (h *AccountsAdminHandler) HandleUserStatus(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if h.rbacSvc != nil && !h.rbacSvc.Can(r.Context(), user, rbac.PermUserManage, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid <= 0 {
		http.Redirect(w, r, h.adminBase()+"/users?err=invalid+user", http.StatusSeeOther)
		return
	}
	status := strings.TrimSpace(r.FormValue("status"))
	if err := h.accounts.UpdateUserStatus(r.Context(), user.Username, uid, status); err != nil {
		msg := err.Error()
		if errors.Is(err, domain.ErrSelfLockout) {
			lang := LoadSiteContextForRequest(r.Context(), r, h.settings, nil, "", true).Lang
			msg = i18n.T(lang, "admin.roles.err_self_lockout")
		}
		data := h.buildViewData(r)
		data.Error = msg
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_users.html", data)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/users?msg=status", http.StatusSeeOther)
}

// HandleInviteCreate generates a single-use invite code and renders it once in the response.
func (h *AccountsAdminHandler) HandleInviteCreate(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if h.rbacSvc != nil && !h.rbacSvc.Can(r.Context(), user, rbac.PermUserManage, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	roleName := strings.TrimSpace(r.FormValue("role"))
	if roleName != "" && !strings.EqualFold(roleName, rbac.RoleReader) {
		if h.rbacSvc != nil && !h.rbacSvc.Can(r.Context(), user, rbac.PermRoleManage, nil) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
	}
	ttlHours, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("ttl_hours")))
	rawCode, _, err := h.accounts.CreateInvite(r.Context(), user.Username, user.ID, roleName, ttlHours)
	if err != nil {
		data := h.buildViewData(r)
		data.Error = err.Error()
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_users.html", data)
		return
	}
	data := h.buildViewData(r)
	data.NewInviteCode = rawCode
	data.Success = i18n.T(data.Lang, "admin.users.msg_invite_created")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	h.renderer.RenderPage(w, http.StatusOK, "admin_users.html", data)
}

// HandleInviteRevoke deletes an invite by ID.
func (h *AccountsAdminHandler) HandleInviteRevoke(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if h.rbacSvc != nil && !h.rbacSvc.Can(r.Context(), user, rbac.PermUserManage, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Redirect(w, r, h.adminBase()+"/users?err=invalid+invite", http.StatusSeeOther)
		return
	}
	if err := h.accounts.RevokeInvite(r.Context(), user.Username, id); err != nil {
		http.Redirect(w, r, h.adminBase()+"/users?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/users?msg=revoked", http.StatusSeeOther)
}
