package handler

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/moderation"
)

// ModerationAdminViewData holds view state for /_sysadmin/moderation.
type ModerationAdminViewData struct {
	AdminViewData

	Tab              string
	FilterType       string
	FilterStatus     string
	FilterAuthor     string
	FilterReportStat string
	Submissions      []domain.ModerationSubmission
	SelectedSub      *domain.ModerationSubmission
	SelectedHTML     template.HTML
	SelectedDiff     []domain.DiffLine
	Reports          []domain.ModerationReport
	ReportPage       int
	ReportPrevPage   int
	ReportNextPage   int
	ReportHasPrev    bool
	ReportHasNext    bool
	Actions          []domain.ModerationAction
	PendingCount     int
	OpenReportsCount int
	Reasons          []string
	Config           moderation.AutoCheckConfig
}

// ModerationAdminHandler serves /_sysadmin/moderation queue, previews, diffs, reports, reversible actions, and moderation settings.
type ModerationAdminHandler struct {
	renderer  *TemplateRenderer
	settings  domain.SettingsRepository
	modSvc    *moderation.Service
	modCheck  func(string) bool
	adminPath string
}

// NewModerationAdminHandler constructs a ModerationAdminHandler.
func NewModerationAdminHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	modSvc *moderation.Service,
) *ModerationAdminHandler {
	return &ModerationAdminHandler{
		renderer: renderer,
		settings: settings,
		modSvc:   modSvc,
	}
}

// SetAdminPath configures the admin route prefix.
func (h *ModerationAdminHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches module enablement state for admin navigation filtering.
func (h *ModerationAdminHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

func (h *ModerationAdminHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func redirectModeration(w http.ResponseWriter, r *http.Request, target string) {
	if !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") || strings.ContainsAny(target, "\r\n\t\\") {
		target = "/"
	}
	// #nosec G710 -- target validated as relative single-slash path without CR/LF/TAB or backslash
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func sanitizeAdminErr(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	runes := 0
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			continue
		}
		if runes >= 200 {
			break
		}
		b.WriteRune(r)
		runes++
	}
	return strings.TrimSpace(b.String())
}

func (h *ModerationAdminHandler) buildViewData(r *http.Request) ModerationAdminViewData {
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

	tab := strings.TrimSpace(r.URL.Query().Get("tab"))
	if tab != "reports" && tab != "settings" {
		tab = "queue"
	}

	filterType := strings.TrimSpace(r.URL.Query().Get("type"))
	filterStatus := strings.TrimSpace(r.URL.Query().Get("status"))
	filterAuthor := strings.TrimSpace(r.URL.Query().Get("author"))
	filterRepStatus := strings.TrimSpace(r.URL.Query().Get("report_status"))

	subs, _ := h.modSvc.ListSubmissions(ctx, user, domain.ModerationSubmissionFilter{
		TargetType:  filterType,
		Status:      filterStatus,
		AuthorQuery: filterAuthor,
		Limit:       100,
	})
	const reportPageSize = 50
	// Cap page number to prevent signed int overflow in (reportPage - 1) * reportPageSize.
	const maxReportPage = 100000
	reportPage := 1
	if rawPage := strings.TrimSpace(r.URL.Query().Get("page")); rawPage != "" {
		if parsed, err := strconv.Atoi(rawPage); err == nil && parsed >= 1 {
			if parsed > maxReportPage {
				parsed = maxReportPage
			}
			reportPage = parsed
		}
	}
	reps, _ := h.modSvc.ListReports(ctx, user, domain.ModerationReportFilter{
		Status: filterRepStatus,
		Limit:  reportPageSize + 1,
		Offset: (reportPage - 1) * reportPageSize,
	})
	reportHasNext := len(reps) > reportPageSize
	if reportHasNext {
		reps = reps[:reportPageSize]
	}
	reportHasPrev := reportPage > 1
	reportPrevPage := reportPage - 1
	if reportPrevPage < 1 {
		reportPrevPage = 1
	}
	reportNextPage := reportPage + 1
	acts, _ := h.modSvc.ListActions(ctx, user, 40)

	var selected *domain.ModerationSubmission
	if idStr := strings.TrimSpace(r.URL.Query().Get("id")); idStr != "" {
		if id, err := strconv.ParseInt(idStr, 10, 64); err == nil && id > 0 {
			if sub, err := h.modSvc.GetSubmission(ctx, id); err == nil {
				selected = sub
			}
		}
	} else if len(subs) > 0 {
		selected = &subs[0]
	}

	var selHTML string
	var selDiff []domain.DiffLine
	if selected != nil {
		selHTML, selDiff = h.modSvc.BuildSubmissionPreview(selected)
	}

	pendingCnt := 0
	for _, s := range subs {
		if s.Status == domain.ModStatusPending {
			pendingCnt++
		}
	}
	openRepCnt := 0
	for _, rp := range reps {
		if rp.Status == domain.ReportStatusOpen {
			openRepCnt++
		}
	}
	allSettings, _ := h.settings.GetAll(ctx)

	return ModerationAdminViewData{
		AdminViewData: AdminViewData{
			SiteContext: sc,
			HeadSEO:     HeadSEO{RobotsMeta: "noindex, nofollow"},
			PageTitle:   i18n.T(sc.Lang, "mod.admin.page_title"),
			ActiveNav:   "admin",
			AdminNav:    "moderation",
			CSRFToken:   csrfTok,
			Username:    username,
		},
		Tab:              tab,
		FilterType:       filterType,
		FilterStatus:     filterStatus,
		FilterAuthor:     filterAuthor,
		FilterReportStat: filterRepStatus,
		Submissions:      subs,
		SelectedSub:      selected,
		// #nosec G203 -- markdown rendered and sanitized with bluemonday.UGCPolicy()
		SelectedHTML:     template.HTML(selHTML),
		SelectedDiff:     selDiff,
		Reports:          reps,
		ReportPage:       reportPage,
		ReportPrevPage:   reportPrevPage,
		ReportNextPage:   reportNextPage,
		ReportHasPrev:    reportHasPrev,
		ReportHasNext:    reportHasNext,
		Actions:          acts,
		PendingCount:     pendingCnt,
		OpenReportsCount: openRepCnt,
		Reasons:          domain.AllowedReportReasons,
		Config:           moderation.LoadAutoCheckConfig(allSettings),
	}
}

// HandlePage renders /_sysadmin/moderation.
func (h *ModerationAdminHandler) HandlePage(w http.ResponseWriter, r *http.Request) {
	data := h.buildViewData(r)
	if qErr := sanitizeAdminErr(r.URL.Query().Get("err")); qErr != "" {
		data.Error = qErr
	}
	switch r.URL.Query().Get("saved") {
	case "approved":
		data.Success = i18n.T(data.Lang, "mod.admin.msg_approved")
	case "changes":
		data.Success = i18n.T(data.Lang, "mod.admin.msg_changes")
	case "rejected":
		data.Success = i18n.T(data.Lang, "mod.admin.msg_rejected")
	case "bulk":
		data.Success = i18n.T(data.Lang, "mod.admin.msg_bulk")
	case "action":
		data.Success = i18n.T(data.Lang, "mod.admin.msg_action")
	case "dismissed":
		data.Success = i18n.T(data.Lang, "mod.admin.msg_dismissed")
	case "reverted":
		data.Success = i18n.T(data.Lang, "mod.admin.msg_reverted")
	case "settings":
		data.Success = i18n.T(data.Lang, "admin.settings.saved")
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_moderation.html", data)
}

// HandleApprove approves and publishes a queued submission.
func (h *ModerationAdminHandler) HandleApprove(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	_, user := currentSession(r)
	comment := strings.TrimSpace(r.FormValue("comment"))
	if err := h.modSvc.ApproveSubmission(r.Context(), user, id, comment); err != nil {
		redirectModeration(w, r, h.adminBase()+"/moderation?err="+url.QueryEscape(err.Error()))
		return
	}
	redirectModeration(w, r, h.adminBase()+"/moderation?saved=approved")
}

// HandleRequestChanges returns a submission to its author with a mandatory comment.
func (h *ModerationAdminHandler) HandleRequestChanges(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	_, user := currentSession(r)
	comment := strings.TrimSpace(r.FormValue("comment"))
	if err := h.modSvc.RequestChanges(r.Context(), user, id, comment); err != nil {
		redirectModeration(w, r, fmt.Sprintf("%s/moderation?id=%d&err=%s", h.adminBase(), id, url.QueryEscape(err.Error())))
		return
	}
	redirectModeration(w, r, h.adminBase()+"/moderation?saved=changes")
}

// HandleReject rejects a submission with a mandatory reason.
func (h *ModerationAdminHandler) HandleReject(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	_, user := currentSession(r)
	reason := strings.TrimSpace(r.FormValue("reason"))
	if err := h.modSvc.RejectSubmission(r.Context(), user, id, reason); err != nil {
		redirectModeration(w, r, fmt.Sprintf("%s/moderation?id=%d&err=%s", h.adminBase(), id, url.QueryEscape(err.Error())))
		return
	}
	redirectModeration(w, r, h.adminBase()+"/moderation?saved=rejected")
}

// HandleBulk runs bulk approve/reject across selected submissions.
func (h *ModerationAdminHandler) HandleBulk(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	_, user := currentSession(r)
	decision := strings.TrimSpace(r.FormValue("decision"))
	comment := strings.TrimSpace(r.FormValue("comment"))

	var ids []int64
	for _, raw := range r.Form["ids"] {
		if id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		redirectModeration(w, r, h.adminBase()+"/moderation?err=no_items_selected")
		return
	}
	if _, err := h.modSvc.BulkDecide(r.Context(), user, ids, decision, comment); err != nil {
		redirectModeration(w, r, h.adminBase()+"/moderation?err="+url.QueryEscape(err.Error()))
		return
	}
	redirectModeration(w, r, h.adminBase()+"/moderation?saved=bulk")
}

// HandleReportAction enforces a reversible moderation action tied to a content report.
func (h *ModerationAdminHandler) HandleReportAction(w http.ResponseWriter, r *http.Request) {
	repID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || repID <= 0 {
		http.NotFound(w, r)
		return
	}
	_, user := currentSession(r)
	target, err := h.modSvc.GetReport(r.Context(), user, repID)
	if err != nil {
		if errors.Is(err, domain.ErrForbidden) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "Failed to load report", http.StatusInternalServerError)
		return
	}
	if target == nil {
		http.NotFound(w, r)
		return
	}

	actionType := strings.TrimSpace(r.FormValue("action_type"))
	reason := strings.TrimSpace(r.FormValue("reason"))
	muteHours, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("mute_hours")))
	if _, err := h.modSvc.ApplyModerationAction(r.Context(), user, &target.ID, target.TargetType, target.TargetID, actionType, reason, muteHours); err != nil {
		redirectModeration(w, r, h.adminBase()+"/moderation?tab=reports&err="+url.QueryEscape(err.Error()))
		return
	}
	redirectModeration(w, r, h.adminBase()+"/moderation?tab=reports&saved=action")
}

// HandleReportDismiss dismisses a report without altering target content.
func (h *ModerationAdminHandler) HandleReportDismiss(w http.ResponseWriter, r *http.Request) {
	repID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || repID <= 0 {
		http.NotFound(w, r)
		return
	}
	_, user := currentSession(r)
	note := strings.TrimSpace(r.FormValue("note"))
	if err := h.modSvc.DismissReport(r.Context(), user, repID, note); err != nil {
		redirectModeration(w, r, h.adminBase()+"/moderation?tab=reports&err="+url.QueryEscape(err.Error()))
		return
	}
	redirectModeration(w, r, h.adminBase()+"/moderation?tab=reports&saved=dismissed")
}

// HandleActionRevert rolls back a previous moderation action using its stored snapshot.
func (h *ModerationAdminHandler) HandleActionRevert(w http.ResponseWriter, r *http.Request) {
	actID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || actID <= 0 {
		http.NotFound(w, r)
		return
	}
	_, user := currentSession(r)
	reason := strings.TrimSpace(r.FormValue("reason"))
	if err := h.modSvc.RevertAction(r.Context(), user, actID, reason); err != nil {
		redirectModeration(w, r, h.adminBase()+"/moderation?tab=reports&err="+url.QueryEscape(err.Error()))
		return
	}
	redirectModeration(w, r, h.adminBase()+"/moderation?tab=reports&saved=reverted")
}

// HandleSettingsSave persists moderation threshold, stop-words, link limit, and verified badge settings (requires core.settings).
func (h *ModerationAdminHandler) HandleSettingsSave(w http.ResponseWriter, r *http.Request) {
	autoTrust := strconv.FormatBool(r.FormValue("mod_auto_trust_enabled") == "true" || r.FormValue("mod_auto_trust_enabled") == "on")
	showBadge := strconv.FormatBool(r.FormValue("mod_show_verified_badge") == "true" || r.FormValue("mod_show_verified_badge") == "on")

	thresh, err := strconv.Atoi(strings.TrimSpace(r.FormValue("mod_auto_trust_threshold")))
	if err != nil || thresh < 1 || thresh > 1000 {
		thresh = 5
	}
	maxLinks, err := strconv.Atoi(strings.TrimSpace(r.FormValue("mod_max_links")))
	if err != nil || maxLinks < 0 || maxLinks > 500 {
		maxLinks = 10
	}
	maxImgKB, err := strconv.Atoi(strings.TrimSpace(r.FormValue("mod_max_image_kb")))
	if err != nil || maxImgKB < 64 || maxImgKB > 10240 {
		maxImgKB = 5120
	}

	updates := map[string]string{
		moderation.SettingAutoTrustEnabled:   autoTrust,
		moderation.SettingAutoTrustThreshold: strconv.Itoa(thresh),
		moderation.SettingMaxLinks:           strconv.Itoa(maxLinks),
		moderation.SettingStopWords:          strings.TrimSpace(r.FormValue("mod_stop_words")),
		moderation.SettingShowVerifiedBadge:  showBadge,
		moderation.SettingMaxImageKB:         strconv.Itoa(maxImgKB),
	}
	if err := h.settings.SetMany(r.Context(), updates); err != nil {
		http.Error(w, "Failed to save moderation settings", http.StatusInternalServerError)
		return
	}
	redirectModeration(w, r, h.adminBase()+"/moderation?tab=settings&saved=settings")
}
