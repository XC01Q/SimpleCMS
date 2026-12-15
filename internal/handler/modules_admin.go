package handler

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/module"
)

// ModulesAdminHandler serves /_sysadmin/modules for inspecting modules, switching presets, and toggling modules.
type ModulesAdminHandler struct {
	renderer  *TemplateRenderer
	registry  *module.Registry
	settings  domain.SettingsRepository
	audit     domain.AuditRepository
	onSync    func(context.Context)
	adminPath string
}

// SetOnSync registers a callback executed after module toggles or preset changes.
func (h *ModulesAdminHandler) SetOnSync(fn func(context.Context)) {
	h.onSync = fn
}

// NewModulesAdminHandler constructs a ModulesAdminHandler.
func NewModulesAdminHandler(
	renderer *TemplateRenderer,
	registry *module.Registry,
	settings domain.SettingsRepository,
	audit domain.AuditRepository,
) *ModulesAdminHandler {
	return &ModulesAdminHandler{
		renderer: renderer,
		registry: registry,
		settings: settings,
		audit:    audit,
	}
}

// SetAdminPath sets the admin route prefix.
func (h *ModulesAdminHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

func (h *ModulesAdminHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func (h *ModulesAdminHandler) buildViewData(r *http.Request) AdminViewData {
	ctx := r.Context()
	sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", true)
	sc.AdminPath = h.adminBase()
	if h.registry != nil {
		ApplyModuleChecker(&sc, h.registry.IsEnabled)
	}
	sess, user := currentSession(r)
	sc.CurrentUser = user
	var csrfTok, username string
	if sess != nil {
		csrfTok = sess.CSRFToken
	}
	if user != nil {
		username = user.Username
	}
	data := AdminViewData{
		SiteContext:   sc,
		HeadSEO:       HeadSEO{RobotsMeta: "noindex, nofollow"},
		PageTitle:     "03 // MODULES_CONTROL",
		ActiveNav:     "admin",
		AdminNav:      "modules",
		CSRFToken:     csrfTok,
		Username:      username,
		Presets:       module.AllPresets(),
		AllowedThemes: []string{"gnome-dark", "blueprint-cyan", "gits-phosphor", "dedsec-crimson", "night-city"},
	}
	if h.registry != nil {
		data.ActivePreset = h.registry.ActivePreset()
		data.ModuleStatuses = h.registry.Statuses(ctx)
	}
	return data
}

// HandlePage renders /_sysadmin/modules.
func (h *ModulesAdminHandler) HandlePage(w http.ResponseWriter, r *http.Request) {
	data := h.buildViewData(r)
	switch r.URL.Query().Get("saved") {
	case "toggle":
		data.Success = i18n.T(data.Lang, "admin.modules.msg_toggled")
	case "preset":
		data.Success = i18n.T(data.Lang, "admin.modules.msg_preset_applied")
	}
	if warnID := strings.TrimSpace(r.URL.Query().Get("warn_disable")); warnID != "" && h.registry != nil {
		for _, st := range data.ModuleStatuses {
			if st.ID == warnID && len(st.EnabledDependents) > 0 {
				data.ConfirmDisable = warnID
				data.ConfirmDependents = st.EnabledDependents
				break
			}
		}
	}
	if errMsg := strings.TrimSpace(r.URL.Query().Get("err")); errMsg != "" {
		data.Error = errMsg
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_modules.html", data)
}

// HandleToggle enables or disables a module with dependency checks and audit logging.
func (h *ModulesAdminHandler) HandleToggle(w http.ResponseWriter, r *http.Request) {
	if h.registry == nil {
		http.NotFound(w, r)
		return
	}
	modID := strings.TrimSpace(strings.ToLower(r.FormValue("module_id")))
	action := strings.TrimSpace(strings.ToLower(r.FormValue("action")))
	cascade := r.FormValue("confirm_cascade") == "true"

	actor := "admin"
	if _, u := currentSession(r); u != nil && u.Username != "" {
		actor = u.Username
	}

	ctx := r.Context()
	switch action {
	case "enable":
		enabledList, err := h.registry.Enable(ctx, modID)
		if err != nil {
			h.recordAudit(ctx, actor, "module.enable", modID, "error", err.Error())
			http.Redirect(w, r, h.adminBase()+"/modules?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
			return
		}
		h.syncFeatureMirrors(ctx)
		h.recordAudit(ctx, actor, "module.enable", modID, "ok", "enabled="+strings.Join(enabledList, ","))
	case "disable":
		disabledList, err := h.registry.Disable(ctx, modID, cascade)
		if err != nil {
			var depErr *module.DependentsError
			if errors.As(err, &depErr) {
				http.Redirect(w, r, h.adminBase()+"/modules?warn_disable="+url.QueryEscape(modID), http.StatusSeeOther)
				return
			}
			h.recordAudit(ctx, actor, "module.disable", modID, "error", err.Error())
			http.Redirect(w, r, h.adminBase()+"/modules?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
			return
		}
		h.syncFeatureMirrors(ctx)
		h.recordAudit(ctx, actor, "module.disable", modID, "ok", "disabled="+strings.Join(disabledList, ","))
	default:
		http.Redirect(w, r, h.adminBase()+"/modules?err=invalid_action", http.StatusSeeOther)
		return
	}

	http.Redirect(w, r, h.adminBase()+"/modules?saved=toggle", http.StatusSeeOther)
}

// HandlePreset switches the active module preset without touching database content.
func (h *ModulesAdminHandler) HandlePreset(w http.ResponseWriter, r *http.Request) {
	if h.registry == nil {
		http.NotFound(w, r)
		return
	}
	preset := strings.TrimSpace(strings.ToLower(r.FormValue("preset")))
	actor := "admin"
	if _, u := currentSession(r); u != nil && u.Username != "" {
		actor = u.Username
	}
	ctx := r.Context()
	if err := h.registry.ApplyPreset(ctx, preset); err != nil {
		h.recordAudit(ctx, actor, "module.preset", preset, "error", err.Error())
		http.Redirect(w, r, h.adminBase()+"/modules?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	h.syncFeatureMirrors(ctx)
	h.recordAudit(ctx, actor, "module.preset", preset, "ok", "enabled="+strings.Join(h.registry.EnabledIDs(), ","))
	http.Redirect(w, r, h.adminBase()+"/modules?saved=preset", http.StatusSeeOther)
}

func (h *ModulesAdminHandler) syncFeatureMirrors(ctx context.Context) {
	if h.settings == nil || h.registry == nil {
		return
	}
	_ = h.settings.SetMany(ctx, map[string]string{
		"feature_datalogs":   strconv.FormatBool(h.registry.IsEnabled("datalogs")),
		"feature_constructs": strconv.FormatBool(h.registry.IsEnabled("constructs")),
		"feature_analytics":  strconv.FormatBool(h.registry.IsEnabled("analytics")),
	})
	if h.onSync != nil {
		h.onSync(ctx)
	}
}

func (h *ModulesAdminHandler) recordAudit(ctx context.Context, actor, action, target, status, detail string) {
	if h.audit == nil {
		return
	}
	_ = h.audit.Record(ctx, &domain.AuditEntry{
		Actor:  actor,
		Action: action,
		Target: target,
		Status: status,
		Detail: detail,
	})
}
