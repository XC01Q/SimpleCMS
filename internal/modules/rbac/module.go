package rbac

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/module"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// AdminGuard provides authentication, CSRF, and permission middleware for admin routes.
type AdminGuard interface {
	RequireAuth(next http.Handler) http.Handler
	RequireCSRF(next http.Handler) http.Handler
	RequirePermission(perm string, next http.Handler) http.Handler
}

// RolesHandler handles HTTP actions for /_sysadmin/roles.
type RolesHandler interface {
	HandlePage(w http.ResponseWriter, r *http.Request)
	HandleCreate(w http.ResponseWriter, r *http.Request)
	HandleUpdate(w http.ResponseWriter, r *http.Request)
	HandleDelete(w http.ResponseWriter, r *http.Request)
	HandleAssign(w http.ResponseWriter, r *http.Request)
	HandleRevoke(w http.ResponseWriter, r *http.Request)
}

// Deps supplies dependencies for the rbac module.
type Deps struct {
	Guard AdminGuard
	Roles RolesHandler
}

// Module manages role-based access control, permissions, and user role assignments.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the rbac module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string        { return "rbac" }
func (m *Module) Version() string   { return "1.0.0" }
func (m *Module) Deps() []string    { return []string{"core"} }
func (m *Module) Migrations() fs.FS { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: "role.manage", LabelKey: "perm.role_manage", Roles: []string{"admin"}},
	}
}

func (m *Module) NavItems() []module.NavItem {
	return []module.NavItem{
		{ID: "roles", ModuleID: "rbac", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.roles", Path: "/roles", Order: 75},
	}
}

func (m *Module) AdminRoutes(r module.Router) {
	if m.deps.Guard == nil || m.deps.Roles == nil {
		return
	}
	g := m.deps.Guard
	rh := m.deps.Roles
	limiter := auth.NewRateLimiter(2.0, 20)

	r.Handle("GET /roles", g.RequireAuth(g.RequirePermission("role.manage", http.HandlerFunc(rh.HandlePage))))
	r.Handle("POST /roles/create", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("role.manage", http.HandlerFunc(rh.HandleCreate))))))
	r.Handle("POST /roles/{name}/update", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("role.manage", http.HandlerFunc(rh.HandleUpdate))))))
	r.Handle("POST /roles/{name}/delete", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("role.manage", http.HandlerFunc(rh.HandleDelete))))))
	r.Handle("POST /roles/assign", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("role.manage", http.HandlerFunc(rh.HandleAssign))))))
	r.Handle("POST /roles/revoke", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("role.manage", http.HandlerFunc(rh.HandleRevoke))))))
}
