package handler

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/rbac"
)

// RolesViewData holds template state for /_sysadmin/roles.
type RolesViewData struct {
	SiteContext
	HeadSEO
	PageTitle       string
	PageDescription string
	OGType          string
	CanonicalURL    string
	ActiveNav       string
	AdminNav        string
	IsSetupPage     bool
	CSRFToken       string
	Username        string
	Error           string
	Success         string
	Roles           []domain.Role
	Permissions     []domain.PermissionInfo
	UsersWithRoles  []domain.UserRoleSummary
}

// RBACAdminHandler serves /_sysadmin/roles for managing RBAC roles, permissions, and assignments.
type RBACAdminHandler struct {
	renderer  *TemplateRenderer
	settings  domain.SettingsRepository
	rbacSvc   *rbac.Service
	modCheck  func(string) bool
	adminPath string
}

// NewRBACAdminHandler constructs an RBACAdminHandler.
func NewRBACAdminHandler(renderer *TemplateRenderer, settings domain.SettingsRepository, rbacSvc *rbac.Service) *RBACAdminHandler {
	return &RBACAdminHandler{
		renderer: renderer,
		settings: settings,
		rbacSvc:  rbacSvc,
	}
}

// SetAdminPath sets the admin route prefix.
func (h *RBACAdminHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches module enablement state for admin nav visibility.
func (h *RBACAdminHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

func (h *RBACAdminHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func (h *RBACAdminHandler) buildViewData(r *http.Request) RolesViewData {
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

	data := RolesViewData{
		SiteContext: sc,
		HeadSEO:     HeadSEO{RobotsMeta: "noindex, nofollow"},
		PageTitle:   "03 // RBAC_ROLES",
		ActiveNav:   "admin",
		AdminNav:    "roles",
		CSRFToken:   csrfTok,
		Username:    username,
	}
	if h.rbacSvc != nil {
		data.Roles, _ = h.rbacSvc.ListRoles(ctx)
		data.Permissions, _ = h.rbacSvc.ListPermissions(ctx)
		data.UsersWithRoles, _ = h.rbacSvc.ListUsersWithRoles(ctx)
	}
	return data
}

// HandlePage renders /_sysadmin/roles.
func (h *RBACAdminHandler) HandlePage(w http.ResponseWriter, r *http.Request) {
	data := h.buildViewData(r)
	switch r.URL.Query().Get("msg") {
	case "created":
		data.Success = i18n.T(data.Lang, "admin.roles.msg_created")
	case "updated":
		data.Success = i18n.T(data.Lang, "admin.roles.msg_updated")
	case "deleted":
		data.Success = i18n.T(data.Lang, "admin.roles.msg_deleted")
	case "assigned":
		data.Success = i18n.T(data.Lang, "admin.roles.msg_assigned")
	case "revoked":
		data.Success = i18n.T(data.Lang, "admin.roles.msg_revoked")
	}
	if errMsg := strings.TrimSpace(r.URL.Query().Get("err")); errMsg != "" {
		data.Error = errMsg
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_roles.html", data)
}

// HandleCreate creates a custom RBAC role with selected permissions.
func (h *RBACAdminHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if h.rbacSvc == nil || !h.rbacSvc.Can(r.Context(), user, rbac.PermRoleManage, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	_ = r.ParseForm()
	name := strings.TrimSpace(r.FormValue("name"))
	desc := strings.TrimSpace(r.FormValue("description"))
	perms := r.Form["permissions"]

	if _, err := h.rbacSvc.CreateRole(r.Context(), user.Username, name, desc, perms); err != nil {
		data := h.buildViewData(r)
		data.Error = err.Error()
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_roles.html", data)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/roles?msg=created", http.StatusSeeOther)
}

// HandleUpdate replaces permissions assigned to an existing role, enforcing the self-lockout guard.
func (h *RBACAdminHandler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if h.rbacSvc == nil || !h.rbacSvc.Can(r.Context(), user, rbac.PermRoleManage, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	roleName := strings.TrimSpace(r.PathValue("name"))
	_ = r.ParseForm()
	perms := r.Form["permissions"]

	if err := h.rbacSvc.UpdateRolePermissions(r.Context(), user.Username, roleName, perms); err != nil {
		data := h.buildViewData(r)
		if errors.Is(err, domain.ErrSelfLockout) {
			data.Error = i18n.T(data.Lang, "admin.roles.err_self_lockout")
		} else {
			data.Error = err.Error()
		}
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_roles.html", data)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/roles?msg=updated", http.StatusSeeOther)
}

// HandleDelete deletes a custom non-system role, enforcing the self-lockout guard.
func (h *RBACAdminHandler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if h.rbacSvc == nil || !h.rbacSvc.Can(r.Context(), user, rbac.PermRoleManage, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	roleName := strings.TrimSpace(r.PathValue("name"))
	if err := h.rbacSvc.DeleteRole(r.Context(), user.Username, roleName); err != nil {
		msg := err.Error()
		if errors.Is(err, domain.ErrSelfLockout) {
			lang := LoadSiteContextForRequest(r.Context(), r, h.settings, nil, "", true).Lang
			msg = i18n.T(lang, "admin.roles.err_self_lockout")
		}
		http.Redirect(w, r, h.adminBase()+"/roles?err="+url.QueryEscape(msg), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/roles?msg=deleted", http.StatusSeeOther)
}

// HandleAssign assigns a role to a target user.
func (h *RBACAdminHandler) HandleAssign(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if h.rbacSvc == nil || !h.rbacSvc.Can(r.Context(), user, rbac.PermRoleManage, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("user_id")), 10, 64)
	if err != nil || uid <= 0 {
		http.Redirect(w, r, h.adminBase()+"/roles?err=invalid+user", http.StatusSeeOther)
		return
	}
	roleName := strings.TrimSpace(r.FormValue("role"))
	if err := h.rbacSvc.AssignRole(r.Context(), user.Username, uid, roleName); err != nil {
		http.Redirect(w, r, h.adminBase()+"/roles?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/roles?msg=assigned", http.StatusSeeOther)
}

// HandleRevoke revokes a role from a target user while blocking self-lockout.
func (h *RBACAdminHandler) HandleRevoke(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	if h.rbacSvc == nil || !h.rbacSvc.Can(r.Context(), user, rbac.PermRoleManage, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	uid, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("user_id")), 10, 64)
	if err != nil || uid <= 0 {
		http.Redirect(w, r, h.adminBase()+"/roles?err=invalid+user", http.StatusSeeOther)
		return
	}
	roleName := strings.TrimSpace(r.FormValue("role"))
	if err := h.rbacSvc.RevokeRole(r.Context(), user.Username, user.ID, uid, roleName); err != nil {
		msg := err.Error()
		if errors.Is(err, domain.ErrSelfLockout) {
			lang := LoadSiteContextForRequest(r.Context(), r, h.settings, nil, "", true).Lang
			msg = i18n.T(lang, "admin.roles.err_self_lockout")
		}
		data := h.buildViewData(r)
		data.Error = msg
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_roles.html", data)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/roles?msg=revoked", http.StatusSeeOther)
}
