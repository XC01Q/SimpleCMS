package accounts

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"time"

	accountspkg "github.com/simplecms/simplecms/internal/accounts"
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

// PublicHandler handles user registration, login, /me dashboard, and public profiles.
type PublicHandler interface {
	HandleLoginGet(w http.ResponseWriter, r *http.Request)
	HandleLoginPost(w http.ResponseWriter, r *http.Request)
	HandleLogout(w http.ResponseWriter, r *http.Request)
	HandleRegisterGet(w http.ResponseWriter, r *http.Request)
	HandleRegisterPost(w http.ResponseWriter, r *http.Request)
	HandleRecoverGet(w http.ResponseWriter, r *http.Request)
	HandleRecoverPost(w http.ResponseWriter, r *http.Request)
	HandleMe(w http.ResponseWriter, r *http.Request)
	HandleProfileSave(w http.ResponseWriter, r *http.Request)
	HandleAvatarUpload(w http.ResponseWriter, r *http.Request)
	HandlePasswordChange(w http.ResponseWriter, r *http.Request)
	HandlePrivacySave(w http.ResponseWriter, r *http.Request)
	HandleRecoveryRegenerate(w http.ResponseWriter, r *http.Request)
	HandleSessionRevoke(w http.ResponseWriter, r *http.Request)
	HandleSessionRevokeAll(w http.ResponseWriter, r *http.Request)
	HandleExportJSON(w http.ResponseWriter, r *http.Request)
	HandleDeleteAccount(w http.ResponseWriter, r *http.Request)
	HandlePublicProfile(w http.ResponseWriter, r *http.Request)
	RequireUserAuth(next http.Handler) http.Handler
	RequireUserCSRF(next http.Handler) http.Handler
}

// AdminUsersHandler handles /_sysadmin/users and invite codes.
type AdminUsersHandler interface {
	HandlePage(w http.ResponseWriter, r *http.Request)
	HandleSettingsSave(w http.ResponseWriter, r *http.Request)
	HandleUserStatus(w http.ResponseWriter, r *http.Request)
	HandleInviteCreate(w http.ResponseWriter, r *http.Request)
	HandleInviteRevoke(w http.ResponseWriter, r *http.Request)
}

// TurnstileGuard optionally enforces Turnstile verification on public auth forms.
type TurnstileGuard interface {
	RequireTurnstile(scope string, next http.Handler) http.Handler
}

// Deps supplies dependencies for the accounts module.
type Deps struct {
	Service   *accountspkg.Service
	Guard     AdminGuard
	PublicH   PublicHandler
	AdminH    AdminUsersHandler
	Turnstile TurnstileGuard
}

// Module manages user registration, separate user sessions, /me portal, invites, and recovery codes.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the accounts module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string        { return "accounts" }
func (m *Module) Version() string   { return "1.0.0" }
func (m *Module) Deps() []string    { return []string{"core", "rbac"} }
func (m *Module) Migrations() fs.FS { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: "user.manage", LabelKey: "perm.user_manage", Roles: []string{"admin"}},
	}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{
			Key:      accountspkg.SettingRegistrationMode,
			ModuleID: "accounts",
			Type:     module.SettingSelect,
			Default:  "closed",
			Options:  []string{"closed", "invite", "open"},
			LabelKey: "admin.users.reg_mode",
		},
		{Key: accountspkg.SettingSMTPEnabled, ModuleID: "accounts", Type: module.SettingBool, Default: "false", LabelKey: "admin.users.smtp_enabled"},
		{Key: accountspkg.SettingSMTPHost, ModuleID: "accounts", Type: module.SettingString, Default: "", LabelKey: "admin.users.smtp_host"},
		{Key: accountspkg.SettingSMTPPort, ModuleID: "accounts", Type: module.SettingInt, Default: "587", LabelKey: "admin.users.smtp_port"},
		{Key: accountspkg.SettingSMTPUser, ModuleID: "accounts", Type: module.SettingString, Default: "", LabelKey: "admin.users.smtp_user"},
		{Key: accountspkg.SettingSMTPPassEnc, ModuleID: "accounts", Type: module.SettingSecret, Default: "", LabelKey: "admin.users.smtp_pass", Sensitive: true},
		{Key: accountspkg.SettingSMTPFrom, ModuleID: "accounts", Type: module.SettingString, Default: "", LabelKey: "admin.users.smtp_from"},
	}
}

func (m *Module) Routes(r module.Router) {
	pub := m.deps.PublicH
	if pub == nil {
		return
	}
	authLimiter := auth.NewRateLimiter(1.0, 15)

	var postLogin http.Handler = http.HandlerFunc(pub.HandleLoginPost)
	var postRegister http.Handler = http.HandlerFunc(pub.HandleRegisterPost)
	if m.deps.Turnstile != nil {
		postLogin = m.deps.Turnstile.RequireTurnstile("login", postLogin)
		postRegister = m.deps.Turnstile.RequireTurnstile("register", postRegister)
	}

	r.HandleFunc("GET /login", pub.HandleLoginGet)
	r.Handle("POST /login", authLimiter.Middleware(postLogin))
	r.Handle("POST /logout", pub.RequireUserAuth(pub.RequireUserCSRF(http.HandlerFunc(pub.HandleLogout))))

	r.HandleFunc("GET /register", pub.HandleRegisterGet)
	r.Handle("POST /register", authLimiter.Middleware(postRegister))

	r.HandleFunc("GET /recover", pub.HandleRecoverGet)
	r.Handle("POST /recover", authLimiter.Middleware(http.HandlerFunc(pub.HandleRecoverPost)))

	r.Handle("GET /me", pub.RequireUserAuth(http.HandlerFunc(pub.HandleMe)))
	r.Handle("POST /me/profile", pub.RequireUserAuth(pub.RequireUserCSRF(http.HandlerFunc(pub.HandleProfileSave))))
	r.Handle("POST /me/avatar", pub.RequireUserAuth(pub.RequireUserCSRF(http.HandlerFunc(pub.HandleAvatarUpload))))
	r.Handle("POST /me/password", pub.RequireUserAuth(pub.RequireUserCSRF(http.HandlerFunc(pub.HandlePasswordChange))))
	r.Handle("POST /me/privacy", pub.RequireUserAuth(pub.RequireUserCSRF(http.HandlerFunc(pub.HandlePrivacySave))))
	r.Handle("POST /me/recovery/regenerate", pub.RequireUserAuth(pub.RequireUserCSRF(http.HandlerFunc(pub.HandleRecoveryRegenerate))))
	r.Handle("POST /me/sessions/{id}/revoke", pub.RequireUserAuth(pub.RequireUserCSRF(http.HandlerFunc(pub.HandleSessionRevoke))))
	r.Handle("POST /me/sessions/revoke-all", pub.RequireUserAuth(pub.RequireUserCSRF(http.HandlerFunc(pub.HandleSessionRevokeAll))))
	r.Handle("GET /me/export", pub.RequireUserAuth(http.HandlerFunc(pub.HandleExportJSON)))
	r.Handle("POST /me/delete", pub.RequireUserAuth(pub.RequireUserCSRF(http.HandlerFunc(pub.HandleDeleteAccount))))

	r.HandleFunc("GET /u/{username}", pub.HandlePublicProfile)
}

func (m *Module) AdminRoutes(r module.Router) {
	if m.deps.Guard == nil || m.deps.AdminH == nil {
		return
	}
	g := m.deps.Guard
	ah := m.deps.AdminH
	limiter := auth.NewRateLimiter(2.0, 20)

	r.Handle("GET /users", g.RequireAuth(g.RequirePermission("user.manage", http.HandlerFunc(ah.HandlePage))))
	r.Handle("POST /users/settings", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("user.manage", http.HandlerFunc(ah.HandleSettingsSave))))))
	r.Handle("POST /users/{id}/status", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("user.manage", http.HandlerFunc(ah.HandleUserStatus))))))
	r.Handle("POST /invites/create", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("user.manage", http.HandlerFunc(ah.HandleInviteCreate))))))
	r.Handle("POST /invites/{id}/revoke", limiter.Middleware(g.RequireAuth(g.RequireCSRF(g.RequirePermission("user.manage", http.HandlerFunc(ah.HandleInviteRevoke))))))
}

func (m *Module) NavItems() []module.NavItem {
	return []module.NavItem{
		{ID: "me", ModuleID: "accounts", Scope: module.NavScopePublic, LabelKey: "nav.account", Path: "/me", Order: 85},
		{ID: "users", ModuleID: "accounts", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.users", Path: "/users", Order: 78},
	}
}

func (m *Module) Jobs() []module.Job {
	if m.deps.Service == nil {
		return nil
	}
	return []module.Job{{
		Name: "accounts-session-cleanup",
		Run: func(ctx context.Context) error {
			ticker := time.NewTicker(30 * time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-ticker.C:
					_, _ = m.deps.Service.CleanupExpired(ctx)
				}
			}
		},
	}}
}
