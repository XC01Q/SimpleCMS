package core

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/module"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/turnstile"
	"github.com/simplecms/simplecms/web"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Deps bundles the core dependencies wired into the core module.
type Deps struct {
	DB                *sqlite.DB
	MetricsToken      string
	Collector         *metrics.Collector
	SetupH            *handler.SetupHandler
	PublicH           *handler.PublicHandler
	AdminH            *handler.AdminHandler
	ModulesH          *handler.ModulesAdminHandler
	SecurityH         *handler.SecurityAdminHandler
	BackupH           *handler.BackupAdminHandler
	OAuthH            *handler.OAuthHandler
	BackupMgr         *cms.BackupManager
	CLIH              *handler.CLIHandler
	SSEH              *handler.SSEHandler
	Turnstile         *turnstile.Service
	SessionRepo       domain.SessionRepository
	AuthChallengeRepo domain.SecurityAuthRepository
	HealthFn          http.HandlerFunc
	StaticFilter      func(next http.Handler) http.Handler
}

// Module implements core CMS routing, settings, permissions, maintenance jobs, and static assets.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the core module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string        { return "core" }
func (m *Module) Version() string   { return "1.0.0" }
func (m *Module) Migrations() fs.FS { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: "core.admin", LabelKey: "perm.core_admin", Roles: []string{"admin"}},
		{Key: "core.settings", LabelKey: "perm.core_settings", Roles: []string{"admin"}},
		{Key: "core.media", LabelKey: "perm.core_media", Roles: []string{"admin"}},
		{Key: "core.backup", LabelKey: "perm.core_backup", Roles: []string{"admin"}},
		{Key: "module.manage", LabelKey: "perm.module_manage", Roles: []string{"admin"}},
	}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{Key: "site_name", ModuleID: "core", Type: module.SettingString, Default: "SimpleCMS", LabelKey: "admin.settings.site_name"},
		{Key: "site_domain", ModuleID: "core", Type: module.SettingString, Default: "", LabelKey: "admin.settings.domain"},
		{Key: "site_subtitle", ModuleID: "core", Type: module.SettingString, Default: "", LabelKey: "admin.settings.subtitle"},
		{Key: "owner_name", ModuleID: "core", Type: module.SettingString, Default: "Operator", LabelKey: "admin.settings.owner_name"},
		{Key: "owner_role", ModuleID: "core", Type: module.SettingString, Default: "", LabelKey: "admin.settings.owner_role"},
		{Key: "owner_bio", ModuleID: "core", Type: module.SettingString, Default: "", LabelKey: "admin.settings.owner_bio"},
		{Key: "owner_avatar_id", ModuleID: "core", Type: module.SettingString, Default: "", LabelKey: "admin.settings.avatar_id"},
		{Key: "owner_banner_id", ModuleID: "core", Type: module.SettingString, Default: "", LabelKey: "admin.settings.banner_id"},
		{
			Key:      "default_theme",
			ModuleID: "core",
			Type:     module.SettingSelect,
			Default:  "gnome-dark",
			Options:  []string{"gnome-dark", "blueprint-cyan", "gits-phosphor", "dedsec-crimson", "night-city"},
			LabelKey: "admin.settings.default_theme",
		},
		{
			Key:      "default_animations",
			ModuleID: "core",
			Type:     module.SettingSelect,
			Default:  "on",
			Options:  []string{"on", "off"},
			LabelKey: "admin.settings.default_anim",
		},
	}
}

func (m *Module) Routes(r module.Router) {
	if m.deps.HealthFn != nil {
		r.HandleFunc("GET /api/health", m.deps.HealthFn)
	}
	if m.deps.Collector != nil {
		r.Handle("GET /metrics", m.deps.Collector.PrometheusHandler(m.deps.MetricsToken))
	}
	if staticSub, err := fs.Sub(web.FS, "static"); err == nil {
		etag := web.StaticETag()
		h := withStaticCacheHeaders(staticSub, http.StripPrefix("/static/", http.FileServerFS(staticSub)), etag)
		if m.deps.StaticFilter != nil {
			h = m.deps.StaticFilter(h)
		}
		r.Handle("GET /static/", h)
	}

	if m.deps.SetupH != nil {
		setupLimiter := auth.NewRateLimiter(1.0, 10)
		var postSetup http.Handler = http.HandlerFunc(m.deps.SetupH.HandlePost)
		if m.deps.Turnstile != nil {
			postSetup = m.deps.Turnstile.RequireTurnstile("setup", postSetup)
		}
		r.HandleFunc("GET /setup", m.deps.SetupH.HandleGet)
		r.Handle("POST /setup", setupLimiter.Middleware(postSetup))
		r.Handle("POST /setup/test-db", setupLimiter.Middleware(http.HandlerFunc(m.deps.SetupH.HandleTestDB)))
	}

	if m.deps.OAuthH != nil {
		oauthLimiter := auth.NewRateLimiter(1.0, 15)
		r.Handle("GET /auth/{provider}/login", oauthLimiter.Middleware(http.HandlerFunc(m.deps.OAuthH.HandleLogin)))
		r.Handle("GET /auth/{provider}/callback", oauthLimiter.Middleware(http.HandlerFunc(m.deps.OAuthH.HandleCallback)))
	}

	if m.deps.PublicH != nil {
		r.HandleFunc("GET /", m.deps.PublicH.HandleHome)
		r.HandleFunc("GET /media/{filename}", m.deps.PublicH.HandleMedia)
		r.HandleFunc("GET /favicon.ico", m.deps.PublicH.HandleFavicon)
	}

	if m.deps.CLIH != nil {
		cliLimiter := auth.NewRateLimiter(4.0, 20)
		var postCLI http.Handler = http.HandlerFunc(m.deps.CLIH.Handle)
		if m.deps.Turnstile != nil {
			postCLI = m.deps.Turnstile.RequireTurnstile("cli", postCLI)
		}
		r.Handle("POST /api/cli", cliLimiter.Middleware(postCLI))
	}

	if m.deps.SSEH != nil {
		r.HandleFunc("GET /api/sse/metrics", m.deps.SSEH.HandlePublicMetrics)
	}
}

func (m *Module) AdminRoutes(r module.Router) {
	adm := m.deps.AdminH
	if adm == nil {
		return
	}
	loginLimiter := auth.NewRateLimiter(0.5, 8)
	var postLogin http.Handler = http.HandlerFunc(adm.HandleLoginPost)
	if m.deps.Turnstile != nil {
		postLogin = m.deps.Turnstile.RequireTurnstile("login", postLogin)
	}

	r.HandleFunc("GET /login", adm.HandleLoginGet)
	r.Handle("POST /login", loginLimiter.Middleware(postLogin))
	r.HandleFunc("GET /login/2fa", adm.HandleLogin2FAGet)
	r.Handle("POST /login/2fa", loginLimiter.Middleware(http.HandlerFunc(adm.HandleLogin2FAPost)))
	r.Handle("POST /logout", adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(adm.HandleLogout))))

	r.Handle("GET /", adm.RequireAuth(http.HandlerFunc(adm.HandleDashboard)))
	r.Handle("GET /media", adm.RequireAuth(adm.RequirePermission("core.media", http.HandlerFunc(adm.HandleMedia))))
	r.Handle("POST /media/upload", adm.RequireAuth(adm.RequireCSRF(adm.RequirePermission("core.media", http.HandlerFunc(adm.HandleMediaUpload)))))
	r.Handle("POST /media/{id}/delete", adm.RequireAuth(adm.RequireCSRF(adm.RequirePermission("core.media", http.HandlerFunc(adm.HandleMediaDelete)))))

	r.Handle("GET /settings", adm.RequireAuth(adm.RequirePermission("core.settings", http.HandlerFunc(adm.HandleSettingsGet))))
	r.Handle("POST /settings", adm.RequireAuth(adm.RequireCSRF(adm.RequirePermission("core.settings", http.HandlerFunc(adm.HandleSettingsPost)))))

	if modH := m.deps.ModulesH; modH != nil {
		modLimiter := auth.NewRateLimiter(2.0, 20)
		r.Handle("GET /modules", adm.RequireAuth(adm.RequirePermission("module.manage", http.HandlerFunc(modH.HandlePage))))
		r.Handle("POST /modules/toggle", modLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(adm.RequirePermission("module.manage", http.HandlerFunc(modH.HandleToggle))))))
		r.Handle("POST /modules/preset", modLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(adm.RequirePermission("module.manage", http.HandlerFunc(modH.HandlePreset))))))
	}

	if secH := m.deps.SecurityH; secH != nil {
		secLimiter := auth.NewRateLimiter(1.0, 15)
		guard := func(h http.HandlerFunc) http.Handler {
			return adm.RequireAuth(adm.RequirePermission("core.admin", h))
		}
		guardMut := func(h http.HandlerFunc) http.Handler {
			return secLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(adm.RequirePermission("core.admin", h))))
		}
		r.Handle("GET /security", guard(secH.HandlePage))
		r.Handle("POST /security/admin-path", guardMut(secH.HandleAdminPathSave))
		r.Handle("POST /security/ip-allowlist", guardMut(secH.HandleIPAllowlistSave))
		r.Handle("POST /security/2fa/begin", guardMut(secH.Handle2FABegin))
		r.Handle("POST /security/2fa/confirm", guardMut(secH.Handle2FAConfirm))
		r.Handle("POST /security/2fa/recovery-regen", guardMut(secH.Handle2FARegenRecovery))
		r.Handle("POST /security/2fa/disable", guardMut(secH.Handle2FADisable))
		r.Handle("POST /security/2fa/policy", guardMut(secH.Handle2FAPolicy))
		r.Handle("POST /security/oauth/save", guardMut(secH.HandleOAuthSave))
		r.Handle("POST /security/oauth/test", guardMut(secH.HandleOAuthTest))
		r.Handle("POST /security/oauth/unlink", guardMut(secH.HandleOAuthUnlink))
		r.Handle("GET /security/oauth/link/{provider}", guard(secH.HandleOAuthLinkRedirect))
	}

	if bakH := m.deps.BackupH; bakH != nil {
		bakLimiter := auth.NewRateLimiter(0.5, 10)
		guard := func(h http.HandlerFunc) http.Handler {
			return adm.RequireAuth(adm.RequirePermission("core.backup", h))
		}
		guardMut := func(h http.HandlerFunc) http.Handler {
			return bakLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(adm.RequirePermission("core.backup", h))))
		}
		r.Handle("GET /backups", guard(bakH.HandlePage))
		r.Handle("POST /backups/create", guardMut(bakH.HandleCreate))
		r.Handle("GET /backups/{id}/download", guard(bakH.HandleDownload))
		r.Handle("POST /backups/{id}/delete", guardMut(bakH.HandleDelete))
		r.Handle("POST /backups/{id}/restore", guardMut(bakH.HandleRestore))
		r.Handle("POST /backups/settings", guardMut(bakH.HandleSettingsSave))
	}

	r.Handle("GET /backup.zip", adm.RequireAuth(adm.RequirePermission("core.backup", http.HandlerFunc(adm.HandleBackupZip))))
	r.Handle("GET /export-md.zip", adm.RequireAuth(adm.RequirePermission("core.backup", http.HandlerFunc(adm.HandleExportMarkdownZip))))
	r.Handle("GET /sse/logs", adm.RequireAuth(adm.RequirePermission("core.admin", http.HandlerFunc(adm.HandleSSELogs))))
}

func (m *Module) NavItems() []module.NavItem {
	return []module.NavItem{
		{ID: "node", ModuleID: "core", Scope: module.NavScopePublic, LabelKey: "nav.node", Path: "/", Order: 10},
		{ID: "admin", ModuleID: "core", Scope: module.NavScopePublic, LabelKey: "nav.admin", Path: "", Order: 90},
		{ID: "dashboard", ModuleID: "core", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.dashboard", Path: "", Order: 10},
		{ID: "media", ModuleID: "core", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.media", Path: "/media", Order: 40},
		{ID: "modules", ModuleID: "core", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.modules", Path: "/modules", Order: 45},
		{ID: "backups", ModuleID: "core", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.backups", Path: "/backups", Order: 48},
		{ID: "security", ModuleID: "core", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.security", Path: "/security", Order: 49},
		{ID: "settings", ModuleID: "core", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.settings", Path: "/settings", Order: 50},
	}
}

func (m *Module) Jobs() []module.Job {
	var jobs []module.Job
	if m.deps.SessionRepo != nil || m.deps.AuthChallengeRepo != nil {
		jobs = append(jobs, module.Job{
			Name: "core-session-cleanup",
			Run: func(ctx context.Context) error {
				ticker := time.NewTicker(1 * time.Minute)
				defer ticker.Stop()
				for {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-ticker.C:
						if m.deps.SessionRepo != nil {
							_, _ = m.deps.SessionRepo.DeleteExpired(ctx)
						}
						if m.deps.AuthChallengeRepo != nil {
							now := time.Now().UTC()
							_, _ = m.deps.AuthChallengeRepo.DeleteExpiredAuthChallenges(ctx, now)
							_, _ = m.deps.AuthChallengeRepo.DeleteExpiredOAuthStates(ctx, now)
						}
					}
				}
			},
		})
	}
	if m.deps.BackupMgr != nil {
		jobs = append(jobs, module.Job{
			Name: "core-backup-scheduler",
			Run:  m.deps.BackupMgr.RunScheduler,
		})
	}
	return jobs
}

func (m *Module) Health() error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return m.HealthContext(ctx)
}

func (m *Module) HealthContext(ctx context.Context) error {
	if m.deps.DB == nil {
		return nil
	}
	return m.deps.DB.Ping(ctx)
}

func withStaticCacheHeaders(staticFS fs.FS, next http.Handler, etag string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		rel := path.Clean(strings.TrimPrefix(r.URL.Path, "/static/"))
		if rel == "" || rel == "." || strings.HasPrefix(rel, "..") || strings.HasPrefix(rel, "/") {
			next.ServeHTTP(w, r)
			return
		}
		st, err := fs.Stat(staticFS, rel)
		if err != nil || st.IsDir() {
			next.ServeHTTP(w, r)
			return
		}
		cc := "public, no-cache"
		if v := r.URL.Query().Get("v"); v != "" && v == web.StaticVersion() {
			cc = "public, max-age=3600"
		}
		w.Header().Set("Cache-Control", cc)
		w.Header().Set("ETag", etag)
		if ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ifNoneMatchMatches reports whether header matches etag per RFC 9110 §13.1.2
// using weak comparison (optional W/ prefix stripped, comparing quoted opaque tags)
// or the wildcard "*".
func ifNoneMatchMatches(header, etag string) bool {
	header = strings.TrimSpace(header)
	if header == "" {
		return false
	}
	target := stripWeakPrefix(etag)
	if target == "" {
		return false
	}
	for _, cand := range splitETagList(header) {
		cand = strings.TrimSpace(cand)
		if cand == "" {
			continue
		}
		if cand == "*" {
			return true
		}
		if stripWeakPrefix(cand) == target {
			return true
		}
	}
	return false
}

func stripWeakPrefix(tag string) string {
	tag = strings.TrimSpace(tag)
	tag = strings.TrimPrefix(tag, "W/")
	if len(tag) < 2 || tag[0] != '"' || tag[len(tag)-1] != '"' {
		return ""
	}
	return tag
}

func splitETagList(header string) []string {
	var parts []string
	inQuotes := false
	start := 0
	for i := 0; i < len(header); i++ {
		switch header[i] {
		case '"':
			inQuotes = !inQuotes
		case ',':
			if !inQuotes {
				parts = append(parts, header[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, header[start:])
	return parts
}

// GuardBackgroundAsset returns 404 for background engine static assets if backgroundAllowed is false.
func GuardBackgroundAsset(next http.Handler, backgroundAllowed func() bool, notFound http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimSuffix(r.URL.Path, "/")
		isBgAsset := p == "/static/js/background.js" || strings.HasPrefix(p, "/static/js/bg/") || p == "/static/js/bg"
		if isBgAsset && backgroundAllowed != nil && !backgroundAllowed() {
			if notFound != nil {
				notFound(w, r)
				return
			}
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
