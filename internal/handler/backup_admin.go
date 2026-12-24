package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
)

// BackupAdminViewData holds view state rendered by admin_backups.html.
type BackupAdminViewData struct {
	Records          []domain.BackupRecord
	ScheduleHours    int
	RetentionCount   int
	LastStatus       string
	LastAt           string
	LastError        string
	DBEngine         string
	BackupDirDisplay string
}

// BackupAdminHandler serves <admin>/backups management, download, delete, restore, and schedule settings.
type BackupAdminHandler struct {
	renderer  *TemplateRenderer
	settings  domain.SettingsRepository
	backupMgr *cms.BackupManager
	audit     domain.AuditRepository
	backupDir string
	modCheck  func(string) bool
	adminPath string
}

// NewBackupAdminHandler constructs a BackupAdminHandler.
func NewBackupAdminHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	backupMgr *cms.BackupManager,
	audit domain.AuditRepository,
	backupDir string,
) *BackupAdminHandler {
	return &BackupAdminHandler{
		renderer:  renderer,
		settings:  settings,
		backupMgr: backupMgr,
		audit:     audit,
		backupDir: backupDir,
	}
}

// SetAdminPath sets the active admin route prefix.
func (h *BackupAdminHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches module enablement state for admin navigation chrome.
func (h *BackupAdminHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

func (h *BackupAdminHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func (h *BackupAdminHandler) buildViewData(r *http.Request) AdminViewData {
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
	schedHours, _ := strconv.Atoi(strings.TrimSpace(all[cms.SettingBackupScheduleHours]))
	retCount, _ := strconv.Atoi(strings.TrimSpace(all[cms.SettingBackupRetentionCount]))
	dbEngine := strings.TrimSpace(all["db_engine"])
	if dbEngine == "" {
		dbEngine = "sqlite"
	}

	var records []domain.BackupRecord
	if h.backupMgr != nil {
		records, _ = h.backupMgr.ListBackups(ctx)
	}

	dirDisplay := "backups"
	if h.backupDir != "" {
		dirDisplay = filepath.Base(h.backupDir)
	}

	return AdminViewData{
		SiteContext:   sc,
		HeadSEO:       HeadSEO{RobotsMeta: "noindex, nofollow"},
		PageTitle:     "03 // BACKUP_MANAGER",
		ActiveNav:     "admin",
		AdminNav:      "backups",
		CSRFToken:     csrfTok,
		Username:      username,
		AllowedThemes: cms.AllowedThemes,
		Themes:        cms.Themes(),
		Backups: &BackupAdminViewData{
			Records:          records,
			ScheduleHours:    schedHours,
			RetentionCount:   retCount,
			LastStatus:       strings.TrimSpace(all[cms.SettingBackupLastStatus]),
			LastAt:           strings.TrimSpace(all[cms.SettingBackupLastAt]),
			LastError:        strings.TrimSpace(all[cms.SettingBackupLastError]),
			DBEngine:         dbEngine,
			BackupDirDisplay: dirDisplay,
		},
	}
}

func (h *BackupAdminHandler) renderError(w http.ResponseWriter, r *http.Request, msg string) {
	data := h.buildViewData(r)
	data.Error = msg
	h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_backups.html", data)
}

func (h *BackupAdminHandler) actor(r *http.Request) string {
	if _, u := currentSession(r); u != nil && u.Username != "" {
		return u.Username
	}
	return "admin"
}

func (h *BackupAdminHandler) recordAudit(ctx context.Context, actor, action, target, status, detail string) {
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

// HandlePage renders <admin>/backups.
func (h *BackupAdminHandler) HandlePage(w http.ResponseWriter, r *http.Request) {
	data := h.buildViewData(r)
	switch r.URL.Query().Get("ok") {
	case "created":
		data.Success = i18n.T(data.Lang, "admin.backups.msg_created")
	case "deleted":
		data.Success = i18n.T(data.Lang, "admin.backups.msg_deleted")
	case "restored":
		data.Success = i18n.T(data.Lang, "admin.backups.msg_restored")
	case "settings_saved":
		data.Success = i18n.T(data.Lang, "admin.backups.msg_settings_saved")
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_backups.html", data)
}

// HandleCreate triggers an immediate backup snapshot.
func (h *BackupAdminHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	if h.backupMgr == nil {
		h.renderError(w, r, "Backup manager is not configured")
		return
	}
	if _, err := h.backupMgr.CreateBackup(r.Context(), h.actor(r)); err != nil {
		h.renderError(w, r, err.Error())
		return
	}
	http.Redirect(w, r, h.adminBase()+"/backups?ok=created", http.StatusSeeOther)
}

// HandleDownload streams a backup archive after strict ID lookup and path containment checks.
func (h *BackupAdminHandler) HandleDownload(w http.ResponseWriter, r *http.Request) {
	if h.backupMgr == nil {
		http.NotFound(w, r)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	fullPath, downloadName, err := h.backupMgr.ResolveDownloadPath(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	safeName := filepath.Base(downloadName)
	safeName = strings.ReplaceAll(safeName, `"`, "")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safeName))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	h.recordAudit(r.Context(), h.actor(r), "backup.download", id, "ok", safeName)
	// #nosec G703 -- fullPath resolved and containment-checked by backupMgr.ResolveDownloadPath
	http.ServeFile(w, r, fullPath)
}

// HandleDelete safely removes a backup archive and metadata record.
func (h *BackupAdminHandler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	if h.backupMgr == nil {
		http.NotFound(w, r)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if err := h.backupMgr.DeleteBackup(r.Context(), id, h.actor(r)); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		h.renderError(w, r, err.Error())
		return
	}
	http.Redirect(w, r, h.adminBase()+"/backups?ok=deleted", http.StatusSeeOther)
}

// HandleRestore restores a verified backup snapshot after explicit confirmation and password check.
func (h *BackupAdminHandler) HandleRestore(w http.ResponseWriter, r *http.Request) {
	if h.backupMgr == nil {
		h.renderError(w, r, "Backup manager is not configured")
		return
	}
	confirm := r.FormValue("confirm_restore") == "true" || r.FormValue("confirm_restore") == "on"
	if !confirm {
		h.renderError(w, r, "Explicit restore confirmation is required")
		return
	}

	_, user := currentSession(r)
	if user == nil || strings.TrimSpace(user.PasswordHash) == "" {
		h.renderError(w, r, "Current password confirmation is required to restore a backup")
		return
	}
	ok, err := auth.VerifyPassword(r.FormValue("confirm_password"), user.PasswordHash)
	if err != nil || !ok {
		h.renderError(w, r, "Current password confirmation failed")
		return
	}

	id := strings.TrimSpace(r.PathValue("id"))
	if err := h.backupMgr.RestoreBackup(r.Context(), id, h.actor(r)); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		h.renderError(w, r, err.Error())
		return
	}
	http.Redirect(w, r, h.adminBase()+"/backups?ok=restored", http.StatusSeeOther)
}

// HandleSettingsSave persists backup schedule hours (0, 24, 168) and retention count (0..365).
func (h *BackupAdminHandler) HandleSettingsSave(w http.ResponseWriter, r *http.Request) {
	hours, err := strconv.Atoi(strings.TrimSpace(r.FormValue("backup_schedule_hours")))
	if err != nil || (hours != 0 && hours != 24 && hours != 168) {
		h.renderError(w, r, "Backup schedule must be 0 (manual), 24 (daily), or 168 (weekly)")
		return
	}
	retention, err := strconv.Atoi(strings.TrimSpace(r.FormValue("backup_retention_count")))
	if err != nil || retention < 0 || retention > 365 {
		h.renderError(w, r, "Backup retention count must be between 0 and 365")
		return
	}
	if err := h.settings.SetMany(r.Context(), map[string]string{
		cms.SettingBackupScheduleHours:  strconv.Itoa(hours),
		cms.SettingBackupRetentionCount: strconv.Itoa(retention),
	}); err != nil {
		h.renderError(w, r, "Failed to save backup settings")
		return
	}
	h.recordAudit(r.Context(), h.actor(r), "backup.settings_update", "backup_schedule", "ok", fmt.Sprintf("hours=%d retention=%d", hours, retention))
	http.Redirect(w, r, h.adminBase()+"/backups?ok=settings_saved", http.StatusSeeOther)
}
