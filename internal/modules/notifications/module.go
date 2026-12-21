package notifications

import (
	"context"
	"io/fs"
	"net/http"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/module"
	notifpkg "github.com/simplecms/simplecms/internal/notifications"
)

// UserGuard enforces end-user session authentication and session-bound CSRF validation.
type UserGuard interface {
	RequireUserAuth(next http.Handler) http.Handler
	RequireUserCSRF(next http.Handler) http.Handler
}

// PortalHandler serves /me/notifications inbox, preferences, mark-read actions, and live SSE updates.
type PortalHandler interface {
	HandlePage(w http.ResponseWriter, r *http.Request)
	HandleSSE(w http.ResponseWriter, r *http.Request)
	HandleMarkRead(w http.ResponseWriter, r *http.Request)
	HandleMarkAllRead(w http.ResponseWriter, r *http.Request)
	HandleSavePrefs(w http.ResponseWriter, r *http.Request)
}

// Deps supplies dependencies for the notifications module.
type Deps struct {
	Service   *notifpkg.Service
	UserGuard UserGuard
	Handler   PortalHandler
	Bus       *eventbus.Bus
}

// Module provides aggregated in-app notifications, live SSE updates, and safe external-SMTP email alerts.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the notifications module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string             { return "notifications" }
func (m *Module) Version() string        { return "1.0.0" }
func (m *Module) Deps() []string         { return []string{"core", "accounts"} }
func (m *Module) OptionalDeps() []string { return []string{"moderation"} }
func (m *Module) Migrations() fs.FS {
	return migrationsFS
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{Key: notifpkg.SettingMaxPerUser, ModuleID: "notifications", Type: module.SettingInt, Default: "200", LabelKey: "notif.set.max_per_user"},
		{Key: notifpkg.SettingEmailEnabled, ModuleID: "notifications", Type: module.SettingBool, Default: "false", LabelKey: "notif.set.email_enabled"},
	}
}

func (m *Module) Routes(r module.Router) {
	ug := m.deps.UserGuard
	h := m.deps.Handler
	if ug == nil || h == nil {
		return
	}
	limiter := auth.NewRateLimiter(2.0, 20)

	r.Handle("GET /me/notifications", ug.RequireUserAuth(http.HandlerFunc(h.HandlePage)))
	r.Handle("GET /me/notifications/sse", ug.RequireUserAuth(http.HandlerFunc(h.HandleSSE)))
	r.Handle("POST /me/notifications/{id}/read", limiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(h.HandleMarkRead)))))
	r.Handle("POST /me/notifications/read-all", limiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(h.HandleMarkAllRead)))))
	r.Handle("POST /me/notifications/prefs", limiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(h.HandleSavePrefs)))))
}

func (m *Module) Jobs() []module.Job {
	if m.deps.Bus == nil || m.deps.Service == nil {
		return nil
	}
	return []module.Job{{
		Name: "notifications-event-listener",
		Run: func(ctx context.Context) error {
			stops := []func(){
				eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventCommentCreated, m.deps.Service.HandleCommentCreated),
				eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventReactionAdded, m.deps.Service.HandleReactionAdded),
				eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventPostPublished, m.deps.Service.HandlePostPublished),
				eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventPostApproved, m.deps.Service.HandleModerationDecision),
				eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventPostRejected, m.deps.Service.HandleModerationDecision),
				eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventPostChangesRequested, m.deps.Service.HandleModerationDecision),
				eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventProjectApproved, m.deps.Service.HandleModerationDecision),
				eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventProjectRejected, m.deps.Service.HandleModerationDecision),
				eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventProjectChangesRequested, m.deps.Service.HandleModerationDecision),
			}
			<-ctx.Done()
			for _, stop := range stops {
				stop()
			}
			return ctx.Err()
		},
	}}
}
