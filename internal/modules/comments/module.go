package comments

import (
	"context"
	"io/fs"
	"net/http"

	"github.com/simplecms/simplecms/internal/auth"
	cmspkg "github.com/simplecms/simplecms/internal/comments"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/module"
	"github.com/simplecms/simplecms/internal/rbac"
)

// AdminGuard enforces admin session authentication, CSRF validation, and RBAC permission checks.
type AdminGuard interface {
	RequireAuth(next http.Handler) http.Handler
	RequireCSRF(next http.Handler) http.Handler
	RequirePermission(perm string, next http.Handler) http.Handler
}

// UserGuard enforces end-user session authentication and session-bound CSRF validation.
type UserGuard interface {
	RequireUserAuth(next http.Handler) http.Handler
	RequireUserCSRF(next http.Handler) http.Handler
}

// PublicHandler handles public/authenticated comment thread actions and SSE updates.
type PublicHandler interface {
	HandleList(w http.ResponseWriter, r *http.Request)
	HandleCreate(w http.ResponseWriter, r *http.Request)
	HandleEdit(w http.ResponseWriter, r *http.Request)
	HandleDelete(w http.ResponseWriter, r *http.Request)
	HandleReport(w http.ResponseWriter, r *http.Request)
	HandleSSE(w http.ResponseWriter, r *http.Request)
}

// AdminHandler handles /_sysadmin/comments management, reports, settings, and exports.
type AdminHandler interface {
	HandleAdminPage(w http.ResponseWriter, r *http.Request)
	HandleAdminSetStatus(w http.ResponseWriter, r *http.Request)
	HandleAdminResolveReport(w http.ResponseWriter, r *http.Request)
	HandleAdminTargetToggle(w http.ResponseWriter, r *http.Request)
	HandleAdminSettingsSave(w http.ResponseWriter, r *http.Request)
	HandleAdminExportJSON(w http.ResponseWriter, r *http.Request)
}

// Deps supplies dependencies for the comments module.
type Deps struct {
	Service   *cmspkg.Service
	Guard     AdminGuard
	UserGuard UserGuard
	PublicH   PublicHandler
	AdminH    AdminHandler
	Bus       *eventbus.Bus
}

// Module provides nested comments on posts & constructs with strict Markdown, premoderation, and SSE updates.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the comments module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string             { return "comments" }
func (m *Module) Version() string        { return "1.0.0" }
func (m *Module) Deps() []string         { return []string{"core", "rbac", "accounts"} }
func (m *Module) OptionalDeps() []string { return []string{"moderation", "notifications", "constructs", "analytics", "reactions"} }
func (m *Module) Migrations() fs.FS      { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: rbac.PermCommentModerate, LabelKey: "perm.comment_moderate", Roles: []string{"admin", "moderator"}},
	}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{Key: cmspkg.SettingPolicy, ModuleID: "comments", Type: module.SettingString, Default: "all_registered", LabelKey: "comments.set.policy"},
		{Key: cmspkg.SettingMaxDepth, ModuleID: "comments", Type: module.SettingInt, Default: "3", LabelKey: "comments.set.max_depth"},
		{Key: cmspkg.SettingEditWindowMin, ModuleID: "comments", Type: module.SettingInt, Default: "15", LabelKey: "comments.set.edit_window_min"},
		{Key: cmspkg.SettingMaxLength, ModuleID: "comments", Type: module.SettingInt, Default: "2000", LabelKey: "comments.set.max_length"},
		{Key: cmspkg.SettingPremodFirstN, ModuleID: "comments", Type: module.SettingInt, Default: "1", LabelKey: "comments.set.premod_first_n"},
		{Key: cmspkg.SettingAutohideReports, ModuleID: "comments", Type: module.SettingInt, Default: "3", LabelKey: "comments.set.autohide_reports"},
		{Key: cmspkg.SettingMinAccountAgeLinksHours, ModuleID: "comments", Type: module.SettingInt, Default: "24", LabelKey: "comments.set.min_age_links_hours"},
		{Key: cmspkg.SettingGuestEnabled, ModuleID: "comments", Type: module.SettingBool, Default: "false", LabelKey: "comments.set.guest_enabled"},
		{Key: cmspkg.SettingMaxLinks, ModuleID: "comments", Type: module.SettingInt, Default: "2", LabelKey: "comments.set.max_links"},
		{Key: cmspkg.SettingStopWords, ModuleID: "comments", Type: module.SettingString, Default: "", LabelKey: "comments.set.stop_words"},
	}
}

func (m *Module) Routes(r module.Router) {
	ug := m.deps.UserGuard
	ph := m.deps.PublicH
	if ph == nil {
		return
	}
	createLimiter := auth.NewRateLimiter(0.5, 10)
	mutLimiter := auth.NewRateLimiter(1.0, 20)

	r.Handle("GET /comments", http.HandlerFunc(ph.HandleList))
	r.Handle("GET /comments/sse", http.HandlerFunc(ph.HandleSSE))
	r.Handle("POST /comments", createLimiter.Middleware(http.HandlerFunc(ph.HandleCreate)))
	if ug != nil {
		r.Handle("POST /comments/{id}/edit", mutLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ph.HandleEdit)))))
		r.Handle("POST /comments/{id}/delete", mutLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ph.HandleDelete)))))
		r.Handle("POST /comments/{id}/report", mutLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ph.HandleReport)))))
	}
}

func (m *Module) AdminRoutes(r module.Router) {
	g := m.deps.Guard
	adm := m.deps.AdminH
	if g == nil || adm == nil {
		return
	}
	limiter := auth.NewRateLimiter(3.0, 30)

	r.Handle("GET /comments", g.RequireAuth(g.RequirePermission(rbac.PermCommentModerate, http.HandlerFunc(adm.HandleAdminPage))))
	r.Handle("POST /comments/{id}/status", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission(rbac.PermCommentModerate, http.HandlerFunc(adm.HandleAdminSetStatus))))))
	r.Handle("POST /comments/reports/{id}/resolve", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission(rbac.PermCommentModerate, http.HandlerFunc(adm.HandleAdminResolveReport))))))
	r.Handle("POST /comments/target-toggle", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission(rbac.PermCommentModerate, http.HandlerFunc(adm.HandleAdminTargetToggle))))))
	r.Handle("POST /comments/settings", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("core.settings", http.HandlerFunc(adm.HandleAdminSettingsSave))))))
	r.Handle("GET /comments/export.json", g.RequireAuth(g.RequirePermission("analytics.read", http.HandlerFunc(adm.HandleAdminExportJSON))))
}

func (m *Module) NavItems() []module.NavItem {
	return []module.NavItem{
		{ID: "comments", ModuleID: "comments", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.comments", Path: "/comments", Order: 27},
	}
}

func (m *Module) Jobs() []module.Job {
	if m.deps.Bus == nil || m.deps.Service == nil {
		return nil
	}
	return []module.Job{{
		Name: "comments-reaction-listener",
		Run: func(ctx context.Context) error {
			stop := eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventReactionAdded, func(evCtx context.Context, p eventbus.ReactionEventPayload) {
				m.deps.Service.HandleReactionDelta(evCtx, p)
			})
			<-ctx.Done()
			stop()
			return ctx.Err()
		},
	}}
}
