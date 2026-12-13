package cloudflare

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	cfpkg "github.com/simplecms/simplecms/internal/cloudflare"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/module"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Deps supplies dependencies for the cloudflare module.
type Deps struct {
	Manager   *cfpkg.Manager
	CFHandler *handler.CloudflareHandler
	AdminH    *handler.AdminHandler
	Settings  domain.SettingsRepository
	Bus       *eventbus.Bus
	Logger    *slog.Logger
	BaseURL   string
}

// Module manages Cloudflare Origin Lock telemetry, Turnstile, API auto-setup, CIDR refresh, and cache purge.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the cloudflare module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string             { return "cloudflare" }
func (m *Module) Version() string        { return "1.0.0" }
func (m *Module) Deps() []string         { return []string{"core"} }
func (m *Module) OptionalDeps() []string { return []string{"seo"} }
func (m *Module) Migrations() fs.FS      { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: "cloudflare.read", LabelKey: "perm.cloudflare_read", Roles: []string{"admin"}},
		{Key: "cloudflare.manage", LabelKey: "perm.cloudflare_manage", Roles: []string{"admin"}},
	}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{Key: "cf_mode", ModuleID: "cloudflare", Type: module.SettingSelect, Default: "off", Options: []string{"off", "proxy", "tunnel"}, LabelKey: "admin.cf.net.mode"},
		{Key: "cf_origin_lock", ModuleID: "cloudflare", Type: module.SettingBool, Default: "false", LabelKey: "admin.cf.net.origin_lock"},
		{Key: "cf_turnstile_mode", ModuleID: "cloudflare", Type: module.SettingSelect, Default: "off", Options: []string{"off", "login", "login+cli+setup"}, LabelKey: "admin.cf.ts.mode"},
		{Key: "cf_api_token_enc", ModuleID: "cloudflare", Type: module.SettingSecret, Default: "", LabelKey: "admin.cf.token.input_label", Sensitive: true},
		{Key: "cf_turnstile_secret_enc", ModuleID: "cloudflare", Type: module.SettingSecret, Default: "", LabelKey: "admin.cf.ts.secret_label", Sensitive: true},
	}
}

func (m *Module) AdminRoutes(r module.Router) {
	adm := m.deps.AdminH
	cfH := m.deps.CFHandler
	if adm == nil || cfH == nil {
		return
	}
	cfLimiter := auth.NewRateLimiter(2.0, 15)
	r.Handle("GET /cloudflare", adm.RequireAuth(http.HandlerFunc(cfH.HandlePage)))
	r.Handle("POST /cloudflare/network", cfLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(cfH.HandleNetworkUpdate)))))
	r.Handle("POST /cloudflare/refresh-ranges", cfLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(cfH.HandleRefreshRanges)))))
	r.Handle("POST /cloudflare/connect", cfLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(cfH.HandleTokenConnect)))))
	r.Handle("POST /cloudflare/verify", cfLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(cfH.HandleTokenVerify)))))
	r.Handle("POST /cloudflare/disconnect", cfLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(cfH.HandleTokenDisconnect)))))
	r.Handle("POST /cloudflare/turnstile", cfLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(cfH.HandleTurnstileSave)))))
	r.Handle("POST /cloudflare/plan", cfLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(cfH.HandlePlan)))))
	r.Handle("POST /cloudflare/apply", cfLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(cfH.HandleApply)))))
}

func (m *Module) NavItems() []module.NavItem {
	return []module.NavItem{
		{ID: "cloudflare", ModuleID: "cloudflare", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.cloudflare", Path: "/cloudflare", Order: 70},
	}
}

func (m *Module) Jobs() []module.Job {
	var jobs []module.Job
	if m.deps.Manager != nil {
		jobs = append(jobs, module.Job{
			Name: "cloudflare-ranges-refresh",
			Run: func(ctx context.Context) error {
				if m.deps.Manager.Snapshot().Mode != cfpkg.ModeOff {
					_ = m.deps.Manager.RefreshRanges(ctx)
				}
				ticker := time.NewTicker(24 * time.Hour)
				defer ticker.Stop()
				for {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-ticker.C:
						if m.deps.Manager.Snapshot().Mode != cfpkg.ModeOff {
							_ = m.deps.Manager.RefreshRanges(ctx)
						}
					}
				}
			},
		})
	}
	if m.deps.Bus != nil && m.deps.CFHandler != nil {
		jobs = append(jobs, module.Job{
			Name: "cloudflare-eventbus-purge",
			Run: func(ctx context.Context) error {
				purgeForPost := func(evCtx context.Context, p eventbus.PostEventPayload) {
					if p.Slug == "" || !m.deps.CFHandler.IsTokenConnected(evCtx) {
						return
					}
					base := strings.TrimRight(m.deps.BaseURL, "/")
					if m.deps.Settings != nil {
						if dom, err := m.deps.Settings.Get(evCtx, "site_domain"); err == nil && strings.TrimSpace(dom) != "" {
							base = strings.TrimRight(strings.TrimSpace(dom), "/")
						}
					}
					if base == "" {
						return
					}
					pCtx, cancel := context.WithTimeout(evCtx, 5*time.Second)
					defer cancel()
					if err := m.deps.CFHandler.PurgeURLs(pCtx, []string{
						base + "/datalogs/" + p.Slug,
						base + "/",
						base + "/datalogs",
						base + "/sitemap.xml",
					}); err != nil && m.deps.Logger != nil {
						m.deps.Logger.Debug("cloudflare eventbus purge skipped", "error", err)
					}
				}
				stopPub := eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventPostPublished, purgeForPost)
				stopDel := eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventPostDeleted, purgeForPost)
				<-ctx.Done()
				stopPub()
				stopDel()
				return ctx.Err()
			},
		})
	}
	return jobs
}
