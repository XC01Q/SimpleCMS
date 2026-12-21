package reactions

import (
	"io/fs"
	"net/http"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/module"
	reactpkg "github.com/simplecms/simplecms/internal/reactions"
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

// PublicHandler handles reaction toggles, bookmarks, and author/post subscriptions.
type PublicHandler interface {
	HandleToggleReaction(w http.ResponseWriter, r *http.Request)
	HandleToggleBookmark(w http.ResponseWriter, r *http.Request)
	HandleToggleSubscription(w http.ResponseWriter, r *http.Request)
}

// AdminHandler handles /_sysadmin/reactions configuration, stats, and JSON exports.
type AdminHandler interface {
	HandleAdminPage(w http.ResponseWriter, r *http.Request)
	HandleAdminSettingsSave(w http.ResponseWriter, r *http.Request)
	HandleAdminExportJSON(w http.ResponseWriter, r *http.Request)
}

// Deps supplies dependencies for the reactions module.
type Deps struct {
	Service   *reactpkg.Service
	Guard     AdminGuard
	UserGuard UserGuard
	PublicH   PublicHandler
	AdminH    AdminHandler
}

// Module provides toggleable reactions, bookmarks, and author/post subscriptions.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the reactions module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string             { return "reactions" }
func (m *Module) Version() string        { return "1.0.0" }
func (m *Module) Deps() []string         { return []string{"core", "accounts"} }
func (m *Module) OptionalDeps() []string { return []string{"notifications", "analytics"} }
func (m *Module) Migrations() fs.FS      { return migrationsFS }

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{Key: reactpkg.SettingAllowedKinds, ModuleID: "reactions", Type: module.SettingString, Default: "like,heart,fire,rocket,eyes", LabelKey: "reactions.set.allowed_kinds"},
		{Key: reactpkg.SettingEnableDislike, ModuleID: "reactions", Type: module.SettingBool, Default: "false", LabelKey: "reactions.set.enable_dislike"},
	}
}

func (m *Module) Routes(r module.Router) {
	ug := m.deps.UserGuard
	ph := m.deps.PublicH
	if ug == nil || ph == nil {
		return
	}
	limiter := auth.NewRateLimiter(2.0, 30)

	r.Handle("POST /reactions/toggle", limiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ph.HandleToggleReaction)))))
	r.Handle("POST /bookmarks/toggle", limiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ph.HandleToggleBookmark)))))
	r.Handle("POST /subscriptions/toggle", limiter.Middleware(ug.RequireUserAuth(ug.RequireUserCSRF(http.HandlerFunc(ph.HandleToggleSubscription)))))
}

func (m *Module) AdminRoutes(r module.Router) {
	g := m.deps.Guard
	adm := m.deps.AdminH
	if g == nil || adm == nil {
		return
	}
	limiter := auth.NewRateLimiter(2.0, 20)

	r.Handle("GET /reactions", g.RequireAuth(g.RequirePermission("core.admin", http.HandlerFunc(adm.HandleAdminPage))))
	r.Handle("POST /reactions/settings", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("core.settings", http.HandlerFunc(adm.HandleAdminSettingsSave))))))
	r.Handle("GET /reactions/export.json", g.RequireAuth(g.RequirePermission("analytics.read", http.HandlerFunc(adm.HandleAdminExportJSON))))
}

func (m *Module) NavItems() []module.NavItem {
	return []module.NavItem{
		{ID: "reactions", ModuleID: "reactions", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.reactions", Path: "/reactions", Order: 28},
	}
}
