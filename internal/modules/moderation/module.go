package moderation

import (
	"context"
	"io/fs"
	"net/http"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/eventbus"
	modpkg "github.com/simplecms/simplecms/internal/moderation"
	"github.com/simplecms/simplecms/internal/module"
	"github.com/simplecms/simplecms/internal/rbac"
)

// AdminGuard provides authentication, CSRF, and permission middleware for admin routes.
type AdminGuard = module.AdminGuard

// UserGuard enforces authenticated end-user sessions and session-bound CSRF tokens.
type UserGuard = module.UserGuard

// ModerationAdminHandler handles HTTP actions for /_sysadmin/moderation.
type ModerationAdminHandler interface {
	HandlePage(w http.ResponseWriter, r *http.Request)
	HandleApprove(w http.ResponseWriter, r *http.Request)
	HandleRequestChanges(w http.ResponseWriter, r *http.Request)
	HandleReject(w http.ResponseWriter, r *http.Request)
	HandleBulk(w http.ResponseWriter, r *http.Request)
	HandleReportAction(w http.ResponseWriter, r *http.Request)
	HandleReportDismiss(w http.ResponseWriter, r *http.Request)
	HandleActionRevert(w http.ResponseWriter, r *http.Request)
	HandleSettingsSave(w http.ResponseWriter, r *http.Request)
}

// AuthorPortalHandler handles /me author submission editors, previews, and content reports.
type AuthorPortalHandler interface {
	HandlePostNewGet(w http.ResponseWriter, r *http.Request)
	HandlePostEditGet(w http.ResponseWriter, r *http.Request)
	HandlePostSave(w http.ResponseWriter, r *http.Request)
	HandlePostSubmit(w http.ResponseWriter, r *http.Request)
	HandlePostWithdraw(w http.ResponseWriter, r *http.Request)
	HandlePostPreview(w http.ResponseWriter, r *http.Request)
	HandlePostMarkdownPreview(w http.ResponseWriter, r *http.Request)
	HandlePostImageUpload(w http.ResponseWriter, r *http.Request)
	HandleProjectNewGet(w http.ResponseWriter, r *http.Request)
	HandleProjectEditGet(w http.ResponseWriter, r *http.Request)
	HandleProjectSave(w http.ResponseWriter, r *http.Request)
	HandleProjectSubmit(w http.ResponseWriter, r *http.Request)
	HandleProjectWithdraw(w http.ResponseWriter, r *http.Request)
	HandleProjectPreview(w http.ResponseWriter, r *http.Request)
	HandleReportCreate(w http.ResponseWriter, r *http.Request)
}

// Deps supplies dependencies for the moderation module.
type Deps struct {
	Service   *modpkg.Service
	Guard     AdminGuard
	UserGuard UserGuard
	AdminH    ModerationAdminHandler
	AuthorH   AuthorPortalHandler
	Bus       *eventbus.Bus
}

// Module manages user content review queues, auto-checks, auto-trust promotion, reports, and reversible actions.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the moderation module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string             { return "moderation" }
func (m *Module) Version() string        { return "1.0.0" }
func (m *Module) Deps() []string         { return []string{"core", "rbac", "accounts", "datalogs"} }
func (m *Module) OptionalDeps() []string { return []string{"constructs", "notifications"} }
func (m *Module) Migrations() fs.FS      { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: rbac.PermModerationReview, LabelKey: "perm.moderation_review", Roles: []string{"admin", "moderator"}},
	}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{Key: modpkg.SettingAutoTrustEnabled, ModuleID: "moderation", Type: module.SettingBool, Default: "false", LabelKey: "mod.set.auto_trust_enabled"},
		{Key: modpkg.SettingAutoTrustThreshold, ModuleID: "moderation", Type: module.SettingInt, Default: "5", LabelKey: "mod.set.auto_trust_threshold"},
		{Key: modpkg.SettingMaxLinks, ModuleID: "moderation", Type: module.SettingInt, Default: "10", LabelKey: "mod.set.max_links"},
		{Key: modpkg.SettingStopWords, ModuleID: "moderation", Type: module.SettingString, Default: "", LabelKey: "mod.set.stop_words"},
		{Key: modpkg.SettingShowVerifiedBadge, ModuleID: "moderation", Type: module.SettingBool, Default: "true", LabelKey: "mod.set.show_verified_badge"},
		{Key: modpkg.SettingMaxImageKB, ModuleID: "moderation", Type: module.SettingInt, Default: "5120", LabelKey: "mod.set.max_image_kb"},
	}
}

func (m *Module) Routes(r module.Router) {
	ug := m.deps.UserGuard
	ah := m.deps.AuthorH
	if ug == nil || ah == nil {
		return
	}
	postLimiter := auth.NewRateLimiter(2.0, 20)
	uploadLimiter := auth.NewRateLimiter(1.0, 10)
	reportLimiter := auth.NewRateLimiter(0.5, 10)

	r.Handle("GET /me/posts/new", ug.RequireUserAuth(http.HandlerFunc(ah.HandlePostNewGet)))
	r.Handle("GET /me/posts/{id}/edit", ug.RequireUserAuth(http.HandlerFunc(ah.HandlePostEditGet)))
	r.Handle("POST /me/posts/save", postLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ah.HandlePostSave)))))
	r.Handle("POST /me/posts/upload-image", uploadLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ah.HandlePostImageUpload)))))
	r.Handle("POST /me/posts/{id}/submit", postLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ah.HandlePostSubmit)))))
	r.Handle("POST /me/posts/{id}/withdraw", postLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ah.HandlePostWithdraw)))))
	r.Handle("GET /me/posts/{id}/preview", ug.RequireUserAuth(http.HandlerFunc(ah.HandlePostPreview)))
	r.Handle("POST /me/posts/preview-md", postLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ah.HandlePostMarkdownPreview)))))

	r.Handle("GET /me/projects/new", ug.RequireUserAuth(http.HandlerFunc(ah.HandleProjectNewGet)))
	r.Handle("GET /me/projects/{id}/edit", ug.RequireUserAuth(http.HandlerFunc(ah.HandleProjectEditGet)))
	r.Handle("POST /me/projects/save", postLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ah.HandleProjectSave)))))
	r.Handle("POST /me/projects/{id}/submit", postLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ah.HandleProjectSubmit)))))
	r.Handle("POST /me/projects/{id}/withdraw", postLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ah.HandleProjectWithdraw)))))
	r.Handle("GET /me/projects/{id}/preview", ug.RequireUserAuth(http.HandlerFunc(ah.HandleProjectPreview)))

	r.Handle("POST /reports", reportLimiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ah.HandleReportCreate)))))
}

func (m *Module) AdminRoutes(r module.Router) {
	g := m.deps.Guard
	adm := m.deps.AdminH
	if g == nil || adm == nil {
		return
	}
	limiter := auth.NewRateLimiter(3.0, 30)

	r.Handle("GET /moderation", g.RequireAuth(g.RequirePermission(rbac.PermModerationReview, http.HandlerFunc(adm.HandlePage))))
	r.Handle("POST /moderation/{id}/approve", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission(rbac.PermModerationReview, http.HandlerFunc(adm.HandleApprove))))))
	r.Handle("POST /moderation/{id}/changes", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission(rbac.PermModerationReview, http.HandlerFunc(adm.HandleRequestChanges))))))
	r.Handle("POST /moderation/{id}/reject", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission(rbac.PermModerationReview, http.HandlerFunc(adm.HandleReject))))))
	r.Handle("POST /moderation/bulk", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission(rbac.PermModerationReview, http.HandlerFunc(adm.HandleBulk))))))
	r.Handle("POST /moderation/reports/{id}/action", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission(rbac.PermModerationReview, http.HandlerFunc(adm.HandleReportAction))))))
	r.Handle("POST /moderation/reports/{id}/dismiss", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission(rbac.PermModerationReview, http.HandlerFunc(adm.HandleReportDismiss))))))
	r.Handle("POST /moderation/actions/{id}/revert", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission(rbac.PermModerationReview, http.HandlerFunc(adm.HandleActionRevert))))))
	r.Handle("POST /moderation/settings", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("core.settings", http.HandlerFunc(adm.HandleSettingsSave))))))
}

func (m *Module) NavItems() []module.NavItem {
	return []module.NavItem{
		{ID: "moderation", ModuleID: "moderation", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.moderation", Path: "/moderation", Order: 25},
	}
}

func (m *Module) Jobs() []module.Job {
	if m.deps.Bus == nil || m.deps.Service == nil {
		return nil
	}
	return []module.Job{{
		Name: "moderation-report-listener",
		Run: func(ctx context.Context) error {
			stop := eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventReportCreated, func(evCtx context.Context, p eventbus.ReportEventPayload) {
				_ = m.deps.Service.IngestExternalReport(evCtx, p)
			})
			<-ctx.Done()
			stop()
			return ctx.Err()
		},
	}}
}
