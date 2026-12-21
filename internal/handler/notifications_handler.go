package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/notifications"
	"github.com/simplecms/simplecms/internal/security"
)

// NotificationRow enriches a notification with a localized actor summary line.
type NotificationRow struct {
	Notification domain.Notification
	ActorLine    string
}

// NotificationsViewData holds template state for /me/notifications.
type NotificationsViewData struct {
	AccountViewData

	UnreadCount   int
	Notifications []NotificationRow
	Prefs         domain.NotificationPrefs
	SMTPReady     bool
}

// NotificationsHandler manages /me/notifications, notification preferences, mark-read actions, and live SSE.
type NotificationsHandler struct {
	renderer  *TemplateRenderer
	settings  domain.SettingsRepository
	svc       *notifications.Service
	bus       *eventbus.Bus
	modCheck  func(string) bool
	adminPath string
	sseLimit  *security.SSELimiter
}

// NewNotificationsHandler constructs NotificationsHandler.
func NewNotificationsHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	svc *notifications.Service,
	bus *eventbus.Bus,
) *NotificationsHandler {
	return &NotificationsHandler{
		renderer: renderer,
		settings: settings,
		svc:      svc,
		bus:      bus,
		sseLimit: security.NewSSELimiter(5, 200),
	}
}

// SetAdminPath informs safe redirects never to target the configured admin prefix.
func (h *NotificationsHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches module enablement state.
func (h *NotificationsHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

func (h *NotificationsHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

// HandlePage renders /me/notifications inbox and notification channel/category preferences.
func (h *NotificationsHandler) HandlePage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	us, user := currentAccountSession(r)
	if user == nil {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
	sc.AdminPath = h.adminBase()
	ApplyModuleChecker(&sc, h.modCheck)
	sc.CurrentUser = user
	if us != nil {
		sc.UserCSRFToken = us.CSRFToken
	}

	items, _ := h.svc.ListForUser(ctx, user.ID, 100)
	rows := make([]NotificationRow, 0, len(items))
	for _, item := range items {
		rows = append(rows, NotificationRow{
			Notification: item,
			ActorLine:    notifications.FormatActorText(sc.Lang, item),
		})
	}
	prefs, _ := h.svc.GetPrefs(ctx, user.ID)

	data := NotificationsViewData{
		AccountViewData: AccountViewData{
			SiteContext: sc,
			PageTitle:   i18n.T(sc.Lang, "notif.page_title"),
			ActiveNav:   "account",
			CSRFToken:   sc.UserCSRFToken,
			AccountUser: user,
			Error:       strings.TrimSpace(r.URL.Query().Get("err")),
			Success:     strings.TrimSpace(r.URL.Query().Get("ok")),
		},
		UnreadCount:   h.svc.CountUnread(ctx, user.ID),
		Notifications: rows,
		Prefs:         prefs,
		SMTPReady:     h.svc.IsExternalSMTPReady(ctx),
	}
	h.renderer.RenderPage(w, http.StatusOK, "me_notifications.html", data)
}

// HandleMarkRead marks a single notification owned by the active user as read.
func (h *NotificationsHandler) HandleMarkRead(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	if err := h.svc.MarkRead(r.Context(), user.ID, id); err != nil {
		http.Redirect(w, r, "/me/notifications?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/me/notifications?ok="+url.QueryEscape("read"), http.StatusSeeOther)
}

// HandleMarkAllRead marks all notifications belonging to the active user as read.
func (h *NotificationsHandler) HandleMarkAllRead(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if err := h.svc.MarkAllRead(r.Context(), user.ID); err != nil {
		http.Redirect(w, r, "/me/notifications?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/me/notifications?ok="+url.QueryEscape("read_all"), http.StatusSeeOther)
}

// HandleSavePrefs saves the current user's notification preferences.
func (h *NotificationsHandler) HandleSavePrefs(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	_ = r.ParseForm()
	p := domain.NotificationPrefs{
		UserID:           user.ID,
		InAppEnabled:     r.FormValue("in_app_enabled") == "on" || r.FormValue("in_app_enabled") == "true",
		EmailEnabled:     r.FormValue("email_enabled") == "on" || r.FormValue("email_enabled") == "true",
		NotifyReplies:    r.FormValue("notify_replies") == "on" || r.FormValue("notify_replies") == "true",
		NotifyModeration: r.FormValue("notify_moderation") == "on" || r.FormValue("notify_moderation") == "true",
		NotifyNewPosts:   r.FormValue("notify_new_posts") == "on" || r.FormValue("notify_new_posts") == "true",
		NotifyReactions:  r.FormValue("notify_reactions") == "on" || r.FormValue("notify_reactions") == "true",
	}
	if err := h.svc.SavePrefs(r.Context(), p); err != nil {
		http.Redirect(w, r, "/me/notifications?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/me/notifications?ok="+url.QueryEscape("prefs_saved"), http.StatusSeeOther)
}

// HandleSSE streams real-time notification frames to the logged-in user for the HUD bell badge.
func (h *NotificationsHandler) HandleSSE(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if user == nil || h.bus == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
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

	unread := h.svc.CountUnread(r.Context(), user.ID)
	_, _ = fmt.Fprintf(w, "event: notification\ndata: {\"unread_count\":%d}\n\n", unread)
	flusher.Flush()

	topic := fmt.Sprintf("notif:user:%d", user.ID)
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
			_, _ = fmt.Fprintf(w, "event: notification\ndata: %s\n\n", b)
			flusher.Flush()
		}
	}
}
