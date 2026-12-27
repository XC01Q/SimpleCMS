package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/comments"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/security"
	"github.com/simplecms/simplecms/internal/turnstile"
)

// CommentsAdminViewData holds view state for /_sysadmin/comments.
type CommentsAdminViewData struct {
	AdminViewData

	StatusFilter string
	Comments     []domain.Comment
	LocalReports []domain.CommentReport
	Config       comments.Config
}

// CommentsHandler manages public/user comment threads, SSE streams, template slots, and /_sysadmin/comments.
type CommentsHandler struct {
	renderer          *TemplateRenderer
	settings          domain.SettingsRepository
	svc               *comments.Service
	csrf              *auth.CSRFManager
	turnstile         *turnstile.Service
	authz             domain.Authorizer
	bus               *eventbus.Bus
	userSessFn        func(*http.Request) (*domain.UserSession, *domain.User)
	adminSessFn       func(*http.Request) (*domain.Session, *domain.User)
	adminPanelChecker func(context.Context, *domain.User) bool
	modCheck          func(string) bool
	adminPath         string
	sseLimit          *security.SSELimiter
}

// NewCommentsHandler constructs CommentsHandler and registers datalog, construct, and admin analytics slots.
func NewCommentsHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	svc *comments.Service,
	csrfMgr *auth.CSRFManager,
	ts *turnstile.Service,
	authz domain.Authorizer,
	bus *eventbus.Bus,
) *CommentsHandler {
	h := &CommentsHandler{
		renderer:  renderer,
		settings:  settings,
		svc:       svc,
		csrf:      csrfMgr,
		turnstile: ts,
		authz:     authz,
		bus:       bus,
		sseLimit:  security.NewSSELimiter(5, 200),
	}
	if renderer != nil {
		renderer.RegisterSlot("datalog.after_article", "comments", 20, h.renderDatalogCommentsSlot)
		renderer.RegisterSlot("construct.after_card", "comments", 20, h.renderConstructCommentsSlot)
		renderer.RegisterSlot("admin.dashboard.engagement", "comments", 10, h.renderAdminEngagementSlot)
	}
	return h
}

// SetAdminPath configures the admin route prefix.
func (h *CommentsHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches module enablement state for admin navigation filtering.
func (h *CommentsHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

// SetUserSessionResolver attaches optional end-user session resolution for public routes not wrapped in RequireUserAuth.
func (h *CommentsHandler) SetUserSessionResolver(fn func(*http.Request) (*domain.UserSession, *domain.User)) {
	h.userSessFn = fn
}

// SetAdminSessionResolver attaches optional admin session resolution (`simplecms_session`)
// so logged-in admins can view pending comments and post comments using their admin session CSRF token.
func (h *CommentsHandler) SetAdminSessionResolver(fn func(*http.Request) (*domain.Session, *domain.User)) {
	h.adminSessFn = fn
}

// SetAdminPanelChecker attaches a callback indicating whether a user has admin panel access
// so moderators/admins can see all pending comments with a pending badge.
func (h *CommentsHandler) SetAdminPanelChecker(fn func(context.Context, *domain.User) bool) {
	h.adminPanelChecker = fn
}

func (h *CommentsHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func (h *CommentsHandler) resolveSession(r *http.Request) (*domain.UserSession, *domain.User) {
	if us, u := currentAccountSession(r); u != nil {
		return us, u
	}
	if h.userSessFn != nil {
		return h.userSessFn(r)
	}
	return nil, nil
}

// resolveViewerSession resolves either an end-user session or an admin session.
func (h *CommentsHandler) resolveViewerSession(r *http.Request) (user *domain.User, csrfTok string) {
	if us, u := h.resolveSession(r); u != nil {
		if us != nil {
			csrfTok = us.CSRFToken
		}
		return u, csrfTok
	}
	if as, u := currentSession(r); u != nil {
		if as != nil {
			csrfTok = as.CSRFToken
		}
		return u, csrfTok
	}
	if h.adminSessFn != nil {
		if as, u := h.adminSessFn(r); u != nil {
			if as != nil {
				csrfTok = as.CSRFToken
			}
			return u, csrfTok
		}
	}
	return nil, ""
}

func (h *CommentsHandler) canViewAllPending(ctx context.Context, user *domain.User) bool {
	if user == nil {
		return false
	}
	if rbac.Can(ctx, h.authz, user, rbac.PermCommentModerate, nil) {
		return true
	}
	if h.adminPanelChecker != nil && h.adminPanelChecker(ctx, user) {
		return true
	}
	return false
}

// HandleList renders an HTMX partial comment thread (or guest comment form) for target_type & target_id.
func (h *CommentsHandler) HandleList(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Vary", "Cookie, Accept-Language")
	ctx := r.Context()
	targetType := strings.TrimSpace(r.URL.Query().Get("target_type"))
	targetID, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("target_id")), 10, 64)
	if targetID <= 0 || (targetType != domain.ModTargetPost && targetType != domain.ModTargetProject) {
		http.NotFound(w, r)
		return
	}
	sortOrder := strings.TrimSpace(r.URL.Query().Get("sort"))
	offset, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("offset")))
	if offset < 0 {
		offset = 0
	}
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
	u, userCSRF := h.resolveViewerSession(r)

	if r.URL.Query().Get("guest_form") == "1" {
		cfg := h.svc.LoadConfig(ctx)
		if !cfg.GuestEnabled || h.svc.IsTargetDisabled(ctx, targetType, targetID) {
			http.NotFound(w, r)
			return
		}
		guestCSRF := ""
		if h.csrf != nil {
			if tok, err := h.csrf.GenerateToken(); err == nil {
				if err := h.csrf.SetFormCookie(ctx, w, tok); err == nil {
					guestCSRF = tok
				}
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(h.buildGuestFormHTML(ctx, sc.Lang, targetType, targetID, guestCSRF, cfg.MaxLength))) // #nosec G705 -- HTML escaped inside helper
		return
	}

	// Ignore untrusted ?msg= query parameters so external links cannot spoof flash banners.
	out := h.renderThreadPage(ctx, sc.Lang, u, userCSRF, targetType, targetID, sortOrder, limit, offset, "", offset > 0 && r.URL.Query().Get("more") == "1")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(out)) // #nosec G705 -- HTML escaped inside helper
}

// HandleCreate validates CSRF + auth/guest policy + anti-spam and creates a comment.
func (h *CommentsHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		if r.Header.Get("HX-Request") != "" {
			sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`<div class="flash-err">` + html.EscapeString(i18n.T(sc.Lang, "comments.err_validation")) + `</div>`)) // #nosec G705 -- HTML escaped
			return
		}
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	u, userCSRF := h.resolveViewerSession(r)
	if u != nil {
		if err := auth.VerifySessionCSRF(r, userCSRF); err != nil {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
	} else {
		if h.csrf == nil || h.csrf.VerifyFormToken(r) != nil {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
	}

	targetType := strings.TrimSpace(r.FormValue("target_type"))
	if targetType != domain.ModTargetPost && targetType != domain.ModTargetProject {
		sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
		if r.Header.Get("HX-Request") != "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`<div class="flash-err">` + html.EscapeString(i18n.T(sc.Lang, "comments.err_validation")) + `</div>`)) // #nosec G705 -- HTML escaped
			return
		}
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	targetID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_id")), 10, 64)
	var parentID int64
	if rawParent := strings.TrimSpace(r.FormValue("parent_id")); rawParent != "" {
		if pVal, err := strconv.ParseInt(rawParent, 10, 64); err == nil && pVal > 0 {
			parentID = pVal
		}
	}

	sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
	created, err := h.svc.Create(ctx, r, u, comments.CreateInput{
		TargetType:     targetType,
		TargetID:       targetID,
		ParentID:       parentID,
		GuestName:      r.FormValue("guest_name"),
		BodyMD:         r.FormValue("body_md"),
		Honeypot:       r.FormValue("website_url"),
		TurnstileToken: r.FormValue("cf-turnstile-response"),
	})

	msg := ""
	if err != nil {
		msg = "err:" + h.translateCreateError(sc.Lang, err)
	} else if created.Status == domain.CommentStatusPending {
		msg = "ok:" + i18n.T(sc.Lang, "comments.msg_pending")
	} else {
		msg = "ok:" + i18n.T(sc.Lang, "comments.msg_posted")
	}

	if r.Header.Get("HX-Request") != "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err != nil {
			w.WriteHeader(commentErrorHTTPStatus(err))
		}
		if targetType != domain.ModTargetPost && targetType != domain.ModTargetProject {
			_, _ = w.Write([]byte(`<div class="flash-err">` + html.EscapeString(i18n.T(sc.Lang, "comments.err_validation")) + `</div>`)) // #nosec G705 -- HTML escaped
			return
		}
		_, _ = w.Write([]byte(h.renderThreadBlock(ctx, sc.Lang, u, userCSRF, targetType, targetID, r.FormValue("sort"), 20, 0, msg))) // #nosec G705 -- HTML escaped inside helper
		return
	}
	if err != nil {
		http.Error(w, h.translateCreateError(sc.Lang, err), commentErrorHTTPStatus(err))
		return
	}
	h.redirectToCommentTarget(w, r, targetType, targetID)
}

// HandleEdit updates a comment inside its author's configured edit window.
func (h *CommentsHandler) HandleEdit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, u := currentAccountSession(r)
	if u == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	updated, err := h.svc.Edit(ctx, u, id, r.FormValue("body_md"))
	if err != nil {
		http.Error(w, err.Error(), commentErrorHTTPStatus(err))
		return
	}
	if r.Header.Get("HX-Request") != "" {
		sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
		us, _ := currentAccountSession(r)
		userCSRF := ""
		if us != nil {
			userCSRF = us.CSRFToken
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(h.renderThreadBlock(ctx, sc.Lang, u, userCSRF, updated.TargetType, updated.TargetID, r.FormValue("sort"), 20, 0, "ok:"+i18n.T(sc.Lang, "comments.msg_edited")))) // #nosec G705 -- HTML escaped inside helper
		return
	}
	h.redirectToCommentTarget(w, r, updated.TargetType, updated.TargetID)
}

// HandleDelete soft-deletes a comment by its author or a moderator.
func (h *CommentsHandler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	us, u := currentAccountSession(r)
	if u == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	if err := h.svc.SoftDelete(ctx, u, id); err != nil {
		http.Error(w, err.Error(), commentErrorHTTPStatus(err))
		return
	}
	targetType := strings.TrimSpace(r.FormValue("target_type"))
	if targetType != "" && targetType != domain.ModTargetPost && targetType != domain.ModTargetProject {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	targetID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_id")), 10, 64)
	if r.Header.Get("HX-Request") != "" && targetType != "" && targetID > 0 {
		sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
		userCSRF := ""
		if us != nil {
			userCSRF = us.CSRFToken
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(h.renderThreadBlock(ctx, sc.Lang, u, userCSRF, targetType, targetID, r.FormValue("sort"), 20, 0, "ok:"+i18n.T(sc.Lang, "comments.msg_deleted")))) // #nosec G705 -- HTML escaped inside helper
		return
	}
	h.redirectToCommentTarget(w, r, targetType, targetID)
}

// HandleReport records an abuse/spam report on a comment (forwarding to moderation when active or local reports).
func (h *CommentsHandler) HandleReport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	us, u := currentAccountSession(r)
	if u == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	reason := strings.TrimSpace(r.FormValue("reason"))
	if reason == "" {
		reason = "spam"
	}
	autoHidden, err := h.svc.Report(ctx, u, id, reason, r.FormValue("details"))
	if err != nil {
		http.Error(w, err.Error(), commentErrorHTTPStatus(err))
		return
	}
	sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
	msgKey := "comments.msg_reported"
	if autoHidden {
		msgKey = "comments.msg_autohidden"
	}
	targetType := strings.TrimSpace(r.FormValue("target_type"))
	if targetType != "" && targetType != domain.ModTargetPost && targetType != domain.ModTargetProject {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	targetID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_id")), 10, 64)
	if r.Header.Get("HX-Request") != "" && targetType != "" && targetID > 0 {
		userCSRF := ""
		if us != nil {
			userCSRF = us.CSRFToken
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(h.renderThreadBlock(ctx, sc.Lang, u, userCSRF, targetType, targetID, r.FormValue("sort"), 20, 0, "ok:"+i18n.T(sc.Lang, msgKey)))) // #nosec G705 -- HTML escaped inside helper
		return
	}
	h.redirectToCommentTarget(w, r, targetType, targetID)
}

// HandleSSE streams real-time comment events for a given target_type and target_id.
func (h *CommentsHandler) HandleSSE(w http.ResponseWriter, r *http.Request) {
	if h.bus == nil {
		http.NotFound(w, r)
		return
	}
	targetType := strings.TrimSpace(r.URL.Query().Get("target_type"))
	targetID, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("target_id")), 10, 64)
	if targetID <= 0 || (targetType != domain.ModTargetPost && targetType != domain.ModTargetProject) {
		http.NotFound(w, r)
		return
	}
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
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	readyPayload, _ := json.Marshal(struct {
		TargetType string `json:"target_type"`
		TargetID   int64  `json:"target_id"`
	}{TargetType: targetType, TargetID: targetID})
	_, _ = fmt.Fprintf(w, "event: ready\ndata: %s\n\n", readyPayload) // #nosec G705 -- JSON-encoded SSE payload from validated target_type/target_id
	flusher.Flush()

	topic := fmt.Sprintf("comments:%s:%d", targetType, targetID)
	ch, unsub := h.bus.Subscribe(topic, 16)
	defer unsub()

	keepAlive := time.NewTicker(15 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			b, err := json.Marshal(ev.Payload)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: comment\ndata: %s\n\n", b)
			flusher.Flush()
		}
	}
}

// HandleAdminPage renders /_sysadmin/comments management queue, local reports, and settings.
func (h *CommentsHandler) HandleAdminPage(w http.ResponseWriter, r *http.Request) {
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
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	if statusFilter == "" {
		statusFilter = "all"
	}
	repoFilter := statusFilter
	if repoFilter == "all" {
		repoFilter = ""
	}
	list, _ := h.svc.AdminList(ctx, user, repoFilter, 200)
	reps, _ := h.svc.ListLocalReports(ctx, user)

	var okMsg string
	switch strings.TrimSpace(r.URL.Query().Get("ok")) {
	case "updated":
		okMsg = i18n.T(sc.Lang, "comments.msg_edited")
	case "resolved":
		okMsg = "Report resolved."
	case "target_updated":
		okMsg = "Target comment settings updated."
	case "settings_saved":
		okMsg = i18n.T(sc.Lang, "admin.settings.saved")
	}

	data := CommentsAdminViewData{
		AdminViewData: AdminViewData{
			SiteContext: sc,
			PageTitle:   i18n.T(sc.Lang, "comments.admin_title"),
			ActiveNav:   "admin",
			AdminNav:    "comments",
			CSRFToken:   csrfTok,
			Username:    username,
			Error:       sanitizeAdminErr(r.URL.Query().Get("err")),
			Success:     okMsg,
		},
		StatusFilter: statusFilter,
		Comments:     list,
		LocalReports: reps,
		Config:       h.svc.LoadConfig(ctx),
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_comments.html", data)
}

// HandleAdminSetStatus updates comment visibility status (published/pending/hidden/deleted).
func (h *CommentsHandler) HandleAdminSetStatus(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	if err := h.svc.AdminSetStatus(r.Context(), user, id, r.FormValue("status")); err != nil {
		http.Redirect(w, r, h.adminBase()+"/comments?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/comments?ok="+url.QueryEscape("updated"), http.StatusSeeOther)
}

// HandleAdminResolveReport marks a local comment report as resolved.
func (h *CommentsHandler) HandleAdminResolveReport(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	if err := h.svc.ResolveLocalReport(r.Context(), user, id); err != nil {
		http.Redirect(w, r, h.adminBase()+"/comments?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/comments?ok="+url.QueryEscape("resolved"), http.StatusSeeOther)
}

// HandleAdminTargetToggle enables or disables comments on a specific post or project.
func (h *CommentsHandler) HandleAdminTargetToggle(w http.ResponseWriter, r *http.Request) {
	_, user := currentSession(r)
	_ = r.ParseForm()
	targetType := strings.TrimSpace(r.FormValue("target_type"))
	targetID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_id")), 10, 64)
	disabled := r.FormValue("disabled") == "true" || r.FormValue("disabled") == "on" || r.FormValue("disabled") == "1"
	if err := h.svc.SetTargetDisabled(r.Context(), user, targetType, targetID, disabled); err != nil {
		http.Redirect(w, r, h.adminBase()+"/comments?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/comments?ok="+url.QueryEscape("target_updated"), http.StatusSeeOther)
}

// HandleAdminSettingsSave updates comment policy, anti-spam, premoderation, and guest thresholds.
func (h *CommentsHandler) HandleAdminSettingsSave(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	policy := strings.TrimSpace(r.FormValue("comments_policy"))
	if policy != "all_registered" && policy != "verified_only" && policy != "disabled" {
		policy = "all_registered"
	}
	vals := map[string]string{
		comments.SettingPolicy:                  policy,
		comments.SettingMaxDepth:                clampIntStr(r.FormValue("comments_max_depth"), 1, 6, "3"),
		comments.SettingEditWindowMin:           clampIntStr(r.FormValue("comments_edit_window_min"), 0, 1440, "15"),
		comments.SettingMaxLength:               clampIntStr(r.FormValue("comments_max_length"), 50, 10000, "2000"),
		comments.SettingPremodFirstN:            clampIntStr(r.FormValue("comments_premod_first_n"), 0, 50, "1"),
		comments.SettingAutohideReports:         clampIntStr(r.FormValue("comments_autohide_reports"), 0, 100, "3"),
		comments.SettingMinAccountAgeLinksHours: clampIntStr(r.FormValue("comments_min_account_age_links_hours"), 0, 720, "24"),
		comments.SettingGuestEnabled:            boolStr(r.FormValue("comments_guest_enabled") == "on" || r.FormValue("comments_guest_enabled") == "true"),
		comments.SettingMaxLinks:                clampIntStr(r.FormValue("comments_max_links"), 0, 20, "2"),
		comments.SettingStopWords:               strings.TrimSpace(r.FormValue("comments_stop_words")),
	}
	if err := h.settings.SetMany(r.Context(), vals); err != nil {
		http.Redirect(w, r, h.adminBase()+"/comments?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/comments?ok="+url.QueryEscape("settings_saved"), http.StatusSeeOther)
}

// HandleAdminExportJSON exports per-post engagement statistics as downloadable JSON.
func (h *CommentsHandler) HandleAdminExportJSON(w http.ResponseWriter, r *http.Request) {
	stats, err := h.svc.EngagementStats(r.Context(), 100)
	if err != nil {
		http.Error(w, "Export failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", `attachment; filename="comments-engagement.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(map[string]any{
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"engagement":  stats,
	})
}

func (h *CommentsHandler) renderDatalogCommentsSlot(data any) template.HTML {
	pv, ok := data.(PageViewData)
	if !ok || pv.ActivePost == nil || pv.ActivePost.ID <= 0 {
		return ""
	}
	// #nosec G203 -- built cleanly with html.EscapeString and bluemonday-sanitized Comment.BodyHTML
	return template.HTML(h.renderThreadBlock(context.Background(), pv.Lang, pv.CurrentUser, pv.UserCSRFToken, domain.ModTargetPost, pv.ActivePost.ID, "newest", 20, 0, ""))
}

func (h *CommentsHandler) renderConstructCommentsSlot(data any) template.HTML {
	cc, ok := data.(ConstructCard)
	if !ok || cc.Construct.ID <= 0 {
		return ""
	}
	lang := cc.Lang
	if lang == "" {
		lang = "en"
	}
	targetID := fmt.Sprintf("construct-comments-%d", cc.Construct.ID)
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="construct-comments-wrap">`)
	fmt.Fprintf(&b, `<button type="button" class="btn btn-sm" hx-get="/comments?target_type=project&amp;target_id=%d" hx-target="#%s" hx-swap="innerHTML">%s</button>`,
		cc.Construct.ID, targetID, html.EscapeString(i18n.T(lang, "comments.toggle_project")))
	fmt.Fprintf(&b, `<div id="%s"></div></div>`, targetID)
	// #nosec G203 -- constructed from integer ID and translated labels
	return template.HTML(b.String())
}

func (h *CommentsHandler) renderAdminEngagementSlot(data any) template.HTML {
	av, ok := data.(AdminViewData)
	if !ok || !av.FeatureAnalytics || !av.ModComments {
		return ""
	}
	stats, err := h.svc.EngagementStats(context.Background(), 10)
	if err != nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="analytics-card engagement-card">`)
	fmt.Fprintf(&b, `<div class="kv-row"><h3>%s</h3><a class="btn btn-sm" href="%s/comments/export.json">%s</a></div>`,
		html.EscapeString(i18n.T(av.Lang, "comments.engagement_title")),
		html.EscapeString(av.AdminPath),
		html.EscapeString(i18n.T(av.Lang, "comments.export_json")))
	if len(stats) == 0 {
		fmt.Fprintf(&b, `<p class="mono kv-key">%s</p>`, html.EscapeString(i18n.T(av.Lang, "comments.no_comments")))
	} else {
		fmt.Fprintf(&b, `<table class="data-table"><thead><tr><th>%s</th><th>%s</th><th>%s</th></tr></thead><tbody>`,
			html.EscapeString(i18n.T(av.Lang, "admin.col.title")),
			html.EscapeString(i18n.T(av.Lang, "comments.col_comments")),
			html.EscapeString(i18n.T(av.Lang, "reactions.col_likes")))
		for _, st := range stats {
			fmt.Fprintf(&b, `<tr><td>%s</td><td>%d</td><td>%d</td></tr>`,
				html.EscapeString(st.Title), st.CommentsCount, st.LikesCount)
		}
		b.WriteString(`</tbody></table>`)
	}
	b.WriteString(`</section>`)
	// #nosec G203 -- all strings HTML-escaped
	return template.HTML(b.String())
}

func (h *CommentsHandler) renderThreadBlock(ctx context.Context, lang string, user *domain.User, userCSRF, targetType string, targetID int64, sortOrder string, limit, offset int, flash string) string {
	return h.renderThreadPage(ctx, lang, user, userCSRF, targetType, targetID, sortOrder, limit, offset, flash, false)
}

func (h *CommentsHandler) renderThreadPage(ctx context.Context, lang string, user *domain.User, userCSRF, targetType string, targetID int64, sortOrder string, limit, offset int, flash string, more bool) string {
	if targetType != domain.ModTargetPost && targetType != domain.ModTargetProject {
		return ""
	}
	if sortOrder != "oldest" && sortOrder != "popular" {
		sortOrder = "newest"
	}
	cfg := h.svc.LoadConfig(ctx)
	includeAllPending := h.canViewAllPending(ctx, user)
	items, total, _ := h.svc.ListThreadForViewer(ctx, user, includeAllPending, targetType, targetID, sortOrder, limit+1, offset)
	hasNext := len(items) > limit
	if hasNext {
		items = items[:limit]
	}
	disabled := cfg.Policy == "disabled" || h.svc.IsTargetDisabled(ctx, targetType, targetID)
	containerID := html.EscapeString(fmt.Sprintf("comments-thread-%s-%d", targetType, targetID))

	var b strings.Builder
	if !more {
		fmt.Fprintf(&b, `<section class="comments-section" id="%s" data-comments-sse="/comments/sse?target_type=%s&amp;target_id=%d" data-comments-reload="/comments?target_type=%s&amp;target_id=%d&amp;sort=%s">`,
			containerID, html.EscapeString(targetType), targetID, html.EscapeString(targetType), targetID, html.EscapeString(sortOrder))

		// Header & Sort controls
		b.WriteString(`<div class="comments-header">`)
		fmt.Fprintf(&b, `<h3 class="comments-title">%s <span class="badge">%d</span></h3>`,
			html.EscapeString(i18n.Tn(lang, "comments.count", total)), total)
		b.WriteString(`<div class="comments-sort">`)
		for _, sOpt := range []string{"newest", "oldest", "popular"} {
			activeCls := ""
			if sOpt == sortOrder {
				activeCls = " active"
			}
			fmt.Fprintf(&b, `<button type="button" class="nav-pill%s" hx-get="/comments?target_type=%s&amp;target_id=%d&amp;sort=%s" hx-target="#%s" hx-swap="outerHTML">%s</button>`,
				activeCls, html.EscapeString(targetType), targetID, sOpt, containerID, html.EscapeString(i18n.T(lang, "comments.sort."+sOpt)))
		}
		b.WriteString(`</div></div>`)

		if flash != "" {
			cls := "flash-ok"
			text := strings.TrimPrefix(flash, "ok:")
			if strings.HasPrefix(flash, "err:") {
				cls = "flash-err"
				text = strings.TrimPrefix(flash, "err:")
			}
			fmt.Fprintf(&b, `<div class="%s">%s</div>`, cls, html.EscapeString(text))
		}

		if disabled {
			fmt.Fprintf(&b, `<p class="mono kv-key">%s</p>`, html.EscapeString(i18n.T(lang, "comments.disabled_notice")))
		} else if user != nil {
			if cfg.Policy == domain.CommentPolicyVerifiedOnly && user.EmailHash == "" && !rbac.Can(ctx, h.authz, user, rbac.PermCommentModerate, nil) {
				fmt.Fprintf(&b, `<p class="mono kv-key">%s</p>`, html.EscapeString(i18n.T(lang, "comments.verified_only_notice")))
			} else {
				b.WriteString(h.buildUserCommentForm(lang, containerID, targetType, targetID, sortOrder, userCSRF, cfg.MaxLength))
			}
		} else if cfg.GuestEnabled {
			guestBoxID := html.EscapeString(fmt.Sprintf("guest-comment-box-%s-%d", targetType, targetID))
			fmt.Fprintf(&b, `<div id="%s"><button type="button" class="btn btn-sm" hx-get="/comments?target_type=%s&amp;target_id=%d&amp;guest_form=1" hx-target="#%s" hx-swap="innerHTML">%s</button></div>`,
				guestBoxID, html.EscapeString(targetType), targetID, guestBoxID, html.EscapeString(i18n.T(lang, "comments.guest_open")))
		} else {
			fmt.Fprintf(&b, `<p class="mono kv-key"><a href="/login">%s</a></p>`, html.EscapeString(i18n.T(lang, "comments.login_to_comment")))
		}

		b.WriteString(`<div class="comments-list">`)
	}
	if len(items) == 0 && !more {
		fmt.Fprintf(&b, `<p class="mono kv-key">%s</p>`, html.EscapeString(i18n.T(lang, "comments.no_comments")))
	} else {
		now := time.Now().UTC()
		isMod := user != nil && rbac.Can(ctx, h.authz, user, rbac.PermCommentModerate, nil)
		for _, c := range items {
			h.writeCommentCard(&b, lang, containerID, targetType, targetID, sortOrder, user, userCSRF, isMod, cfg, now, c)
		}
	}
	if hasNext {
		nextOff := offset + limit
		fmt.Fprintf(&b, `<div class="comments-more"><button type="button" class="btn btn-sm" hx-get="/comments?target_type=%s&amp;target_id=%d&amp;sort=%s&amp;offset=%d&amp;limit=%d&amp;more=1" hx-target="closest .comments-more" hx-swap="outerHTML">%s</button></div>`,
			html.EscapeString(targetType), targetID, html.EscapeString(sortOrder), nextOff, limit, html.EscapeString(i18n.T(lang, "comments.load_more")))
	}

	if !more {
		b.WriteString(`</div></section>`)
	}
	return b.String()
}

func (h *CommentsHandler) buildUserCommentForm(lang, containerID, targetType string, targetID int64, sortOrder, csrfTok string, maxLength int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<form class="comment-form" method="post" action="/comments" hx-post="/comments" hx-target="#%s" hx-swap="outerHTML">`, containerID)
	fmt.Fprintf(&b, `<input type="hidden" name="_csrf" value="%s"/>`, html.EscapeString(csrfTok))
	fmt.Fprintf(&b, `<input type="hidden" name="target_type" value="%s"/>`, html.EscapeString(targetType))
	fmt.Fprintf(&b, `<input type="hidden" name="target_id" value="%d"/>`, targetID)
	fmt.Fprintf(&b, `<input type="hidden" name="sort" value="%s"/>`, html.EscapeString(sortOrder))
	b.WriteString(`<input type="hidden" name="parent_id" value="" data-parent-input="true"/>`)
	b.WriteString(`<div class="hp-field" aria-hidden="true"><input type="text" name="website_url" tabindex="-1" autocomplete="off" value=""/></div>`)
	fmt.Fprintf(&b, `<div class="reply-banner hidden" data-reply-banner="true"><span data-reply-label="true"></span> <button type="button" class="btn btn-xs" data-reply-cancel="true">%s</button></div>`, html.EscapeString(i18n.T(lang, "comments.cancel_reply")))
	fmt.Fprintf(&b, `<textarea name="body_md" rows="3" required maxlength="%d" placeholder="%s"></textarea>`, maxLength, html.EscapeString(i18n.T(lang, "comments.placeholder")))
	fmt.Fprintf(&b, `<button type="submit" class="btn btn-primary btn-sm">%s</button>`, html.EscapeString(i18n.T(lang, "comments.submit")))
	b.WriteString(`</form>`)
	return b.String()
}

func (h *CommentsHandler) buildGuestFormHTML(ctx context.Context, lang, targetType string, targetID int64, guestCSRF string, maxLength int) string {
	if targetType != domain.ModTargetPost && targetType != domain.ModTargetProject {
		return ""
	}
	containerID := html.EscapeString(fmt.Sprintf("comments-thread-%s-%d", targetType, targetID))
	var b strings.Builder
	fmt.Fprintf(&b, `<form class="comment-form" method="post" action="/comments" hx-post="/comments" hx-target="#%s" hx-swap="outerHTML">`, containerID)
	fmt.Fprintf(&b, `<input type="hidden" name="_csrf" value="%s"/>`, html.EscapeString(guestCSRF))
	fmt.Fprintf(&b, `<input type="hidden" name="target_type" value="%s"/>`, html.EscapeString(targetType))
	fmt.Fprintf(&b, `<input type="hidden" name="target_id" value="%d"/>`, targetID)
	b.WriteString(`<div class="hp-field" aria-hidden="true"><input type="text" name="website_url" tabindex="-1" autocomplete="off" value=""/></div>`)
	fmt.Fprintf(&b, `<input type="text" name="guest_name" required maxlength="%d" placeholder="%s"/>`, domain.MaxGuestNameLen, html.EscapeString(i18n.T(lang, "comments.guest_name")))
	fmt.Fprintf(&b, `<textarea name="body_md" rows="3" required maxlength="%d" placeholder="%s"></textarea>`, maxLength, html.EscapeString(i18n.T(lang, "comments.placeholder")))
	if h.turnstile != nil {
		if pc := h.turnstile.WidgetForGuest(ctx); pc.SiteKey != "" {
			fmt.Fprintf(&b, `<div class="cf-turnstile" data-sitekey="%s" data-appearance="%s"></div>`, html.EscapeString(pc.SiteKey), html.EscapeString(pc.WidgetMode))
		}
	}
	fmt.Fprintf(&b, `<button type="submit" class="btn btn-primary btn-sm">%s</button>`, html.EscapeString(i18n.T(lang, "comments.submit")))
	b.WriteString(`</form>`)
	return b.String()
}

func (h *CommentsHandler) writeCommentCard(b *strings.Builder, lang, containerID, targetType string, targetID int64, sortOrder string, viewer *domain.User, userCSRF string, isMod bool, cfg comments.Config, now time.Time, c domain.Comment) {
	depth := c.Depth
	if depth < 0 {
		depth = 0
	}
	if depth > 3 {
		depth = 3
	}
	cardCls := fmt.Sprintf("comment-card depth-%d", depth)
	if c.Status == domain.CommentStatusPending {
		cardCls += " comment-pending"
	}
	fmt.Fprintf(b, `<article class="%s" id="comment-%d">`, cardCls, c.ID)
	b.WriteString(`<div class="comment-meta">`)
	author := c.AuthorDisplay
	if author == "" {
		author = c.AuthorUsername
	}
	if author == "" {
		author = c.GuestName
	}
	if author == "" {
		author = "guest"
	}
	fmt.Fprintf(b, `<strong class="comment-author">%s</strong>`, html.EscapeString(author))
	fmt.Fprintf(b, `<span class="mono kv-key">%s</span>`, html.EscapeString(c.CreatedAt.UTC().Format("2006-01-02 15:04")))
	if c.Status == domain.CommentStatusPending {
		pendingLabel := i18n.T(lang, "comments.pending_badge")
		if pendingLabel == "comments.pending_badge" {
			pendingLabel = "PENDING MODERATION"
		}
		fmt.Fprintf(b, `<span class="badge badge-warn">[%s]</span>`, html.EscapeString(pendingLabel))
	}
	if c.EditedAt != nil {
		fmt.Fprintf(b, `<span class="badge">%s</span>`, html.EscapeString(i18n.T(lang, "comments.edited")))
	}
	b.WriteString(`</div>`)

	if c.DeletedAt != nil {
		fmt.Fprintf(b, `<div class="comment-body deleted mono kv-key">%s</div>`, html.EscapeString(i18n.T(lang, "comments.deleted_placeholder")))
	} else {
		fmt.Fprintf(b, `<div class="comment-body">%s</div>`, c.BodyHTML)
	}

	if c.DeletedAt == nil && viewer != nil {
		b.WriteString(`<div class="comment-actions">`)
		if c.Status != domain.CommentStatusPending {
			fmt.Fprintf(b, `<button type="button" class="btn btn-xs" data-reply-to="%d" data-reply-author="%s">%s</button>`,
				c.ID, html.EscapeString(author), html.EscapeString(i18n.T(lang, "comments.reply")))
		}

		editWin := time.Duration(cfg.EditWindowMin) * time.Minute
		canEdit := c.AuthorID != nil && *c.AuthorID == viewer.ID && (editWin <= 0 || now.Sub(c.CreatedAt) <= editWin)
		if canEdit {
			fmt.Fprintf(b, `<button type="button" class="btn btn-xs" data-edit-comment="%d">%s</button>`, c.ID, html.EscapeString(i18n.T(lang, "comments.edit")))
		}
		if isMod || (c.AuthorID != nil && *c.AuthorID == viewer.ID) {
			fmt.Fprintf(b, `<form method="post" action="/comments/%d/delete" hx-post="/comments/%d/delete" hx-target="#%s" hx-swap="outerHTML" class="inline-form">`, c.ID, c.ID, containerID)
			fmt.Fprintf(b, `<input type="hidden" name="_csrf" value="%s"/><input type="hidden" name="target_type" value="%s"/><input type="hidden" name="target_id" value="%d"/><input type="hidden" name="sort" value="%s"/>`,
				html.EscapeString(userCSRF), html.EscapeString(targetType), targetID, html.EscapeString(sortOrder))
			fmt.Fprintf(b, `<button type="submit" class="btn btn-xs">%s</button></form>`, html.EscapeString(i18n.T(lang, "comments.delete")))
		}
		if c.AuthorID == nil || *c.AuthorID != viewer.ID {
			fmt.Fprintf(b, `<form method="post" action="/comments/%d/report" hx-post="/comments/%d/report" hx-target="#%s" hx-swap="outerHTML" class="inline-form">`, c.ID, c.ID, containerID)
			fmt.Fprintf(b, `<input type="hidden" name="_csrf" value="%s"/><input type="hidden" name="target_type" value="%s"/><input type="hidden" name="target_id" value="%d"/><input type="hidden" name="reason" value="spam"/>`,
				html.EscapeString(userCSRF), html.EscapeString(targetType), targetID)
			fmt.Fprintf(b, `<button type="submit" class="btn btn-xs">%s</button></form>`, html.EscapeString(i18n.T(lang, "comments.report")))
		}
		b.WriteString(`</div>`)

		if canEdit {
			fmt.Fprintf(b, `<form id="edit-form-%d" class="comment-edit-form hidden" method="post" action="/comments/%d/edit" hx-post="/comments/%d/edit" hx-target="#%s" hx-swap="outerHTML">`, c.ID, c.ID, c.ID, containerID)
			fmt.Fprintf(b, `<input type="hidden" name="_csrf" value="%s"/><input type="hidden" name="sort" value="%s"/>`, html.EscapeString(userCSRF), html.EscapeString(sortOrder))
			fmt.Fprintf(b, `<textarea name="body_md" rows="2" required maxlength="%d">%s</textarea>`, cfg.MaxLength, html.EscapeString(c.BodyMD))
			fmt.Fprintf(b, `<button type="submit" class="btn btn-primary btn-xs">%s</button></form>`, html.EscapeString(i18n.T(lang, "comments.save_edit")))
		}
	}
	b.WriteString(`</article>`)
}

func (h *CommentsHandler) translateCreateError(_ string, err error) string {
	return err.Error()
}

func commentErrorHTTPStatus(err error) int {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrUnauthorized):
		return http.StatusUnauthorized
	case errors.Is(err, domain.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, domain.ErrRateLimited):
		return http.StatusTooManyRequests
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict
	default:
		return http.StatusUnprocessableEntity
	}
}

func clampIntStr(raw string, minVal, maxVal int, def string) string {
	v, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	if v < minVal {
		v = minVal
	}
	if v > maxVal {
		v = maxVal
	}
	return strconv.Itoa(v)
}

func (h *CommentsHandler) redirectToCommentTarget(w http.ResponseWriter, r *http.Request, targetType string, targetID int64) {
	if h.svc != nil && targetID > 0 {
		candidate := h.svc.TargetURL(r.Context(), targetType, targetID)
		if dest, ok := commentReturnURL(candidate); ok {
			fragment := "#" + url.PathEscape(dest.Fragment)
			if dest.Path == "/constructs" {
				http.Redirect(w, r, "/constructs"+fragment, http.StatusSeeOther)
			} else {
				slug := strings.TrimPrefix(dest.Path, "/datalogs/")
				http.Redirect(w, r, "/datalogs/"+url.PathEscape(slug)+fragment, http.StatusSeeOther)
			}
			return
		}
	}
	http.Redirect(w, r, safeFixedReturnPath(targetType), http.StatusSeeOther)
}

var commentRoute = regexp.MustCompile(`^(/datalogs/[^/\\%?#[:cntrl:] ]+#comments-thread-post-|/constructs#construct-comments-)[1-9][0-9]*$`)

func commentReturnURL(candidate string) (url.URL, bool) {
	u, err := url.Parse(candidate)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		strings.Contains(u.Path, "..") || strings.HasSuffix(u.Path, "/.") || !commentRoute.MatchString(u.Path+"#"+u.Fragment) {
		return url.URL{}, false
	}
	return url.URL{Path: u.Path, Fragment: u.Fragment}, true
}

func safeFixedReturnPath(targetType string) string {
	switch targetType {
	case domain.ModTargetProject:
		return "/constructs"
	case domain.ModTargetPost:
		return "/datalogs"
	default:
		return "/me"
	}
}

func boolStr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
