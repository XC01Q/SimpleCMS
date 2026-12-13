package seo

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"strings"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/module"
	seopkg "github.com/simplecms/simplecms/internal/seo"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Deps supplies dependencies for the seo module.
type Deps struct {
	SEOH      *handler.SEOHandler
	SEOAdminH *handler.SEOAdminHandler
	PublicH   *handler.PublicHandler
	AdminH    *handler.AdminHandler
	IndexNow  *seopkg.IndexNowService
	Settings  domain.SettingsRepository
	Bus       *eventbus.Bus
	BaseURL   string
}

// Module manages SEO feeds, sitemaps, robots.txt, OG image cards, redirects, 404 tracking, and IndexNow.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the seo module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string             { return "seo" }
func (m *Module) Version() string        { return "1.0.0" }
func (m *Module) Deps() []string         { return []string{"core"} }
func (m *Module) OptionalDeps() []string { return []string{"datalogs", "constructs", "i18n", "cloudflare"} }
func (m *Module) Migrations() fs.FS      { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: "seo.read", LabelKey: "perm.seo_read", Roles: []string{"admin", "editor"}},
		{Key: "seo.write", LabelKey: "perm.seo_write", Roles: []string{"admin"}},
	}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{Key: "seo_title_pattern", ModuleID: "seo", Type: module.SettingString, Default: "%title% — %site%", LabelKey: "admin.seo.title_pattern"},
		{Key: "seo_index_site", ModuleID: "seo", Type: module.SettingBool, Default: "true", LabelKey: "admin.seo.index_site"},
		{Key: "seo_show_generator", ModuleID: "seo", Type: module.SettingBool, Default: "false", LabelKey: "admin.seo.show_generator"},
		{Key: "seo_llms_txt_enabled", ModuleID: "seo", Type: module.SettingBool, Default: "false", LabelKey: "admin.seo.llms_txt"},
		{Key: "seo_security_contact", ModuleID: "seo", Type: module.SettingString, Default: "", LabelKey: "admin.seo.security_contact"},
		{Key: "seo_indexnow_key", ModuleID: "seo", Type: module.SettingString, Default: "", LabelKey: "admin.seo.indexnow_key"},
	}
}

func (m *Module) Routes(r module.Router) {
	if m.deps.SEOH != nil {
		r.HandleFunc("GET /rss.xml", m.deps.SEOH.HandleRSS)
		r.HandleFunc("GET /atom.xml", m.deps.SEOH.HandleAtom)
		r.HandleFunc("GET /sitemap.xml", m.deps.SEOH.HandleSitemap)
		r.HandleFunc("GET /robots.txt", m.deps.SEOH.HandleRobots)
		r.HandleFunc("GET /.well-known/security.txt", m.deps.SEOH.HandleSecurityTxt)
		r.HandleFunc("GET /llms.txt", m.deps.SEOH.HandleLLMsTxt)
	}
	if m.deps.PublicH != nil {
		r.HandleFunc("GET /og/{slug}", m.deps.PublicH.HandleOGImage)
	}
}

func (m *Module) AdminRoutes(r module.Router) {
	adm := m.deps.AdminH
	seoAdm := m.deps.SEOAdminH
	if adm == nil || seoAdm == nil {
		return
	}
	seoLimiter := auth.NewRateLimiter(2.0, 20)
	r.Handle("GET /seo", adm.RequireAuth(http.HandlerFunc(seoAdm.HandlePage)))
	r.Handle("POST /seo/settings", seoLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(seoAdm.HandleSettingsSave)))))
	r.Handle("POST /seo/verify", seoLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(seoAdm.HandleVerifySave)))))
	r.Handle("POST /seo/redirects/save", seoLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(seoAdm.HandleRedirectSave)))))
	r.Handle("POST /seo/redirects/{id}/delete", seoLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(seoAdm.HandleRedirectDelete)))))
	r.Handle("GET /seo/redirects/export", adm.RequireAuth(http.HandlerFunc(seoAdm.HandleRedirectsExport)))
	r.Handle("POST /seo/redirects/import", seoLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(seoAdm.HandleRedirectsImport)))))
	r.Handle("POST /seo/404/dismiss", seoLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(seoAdm.HandleNotFoundDismiss)))))
	r.Handle("POST /seo/404/clear", seoLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(seoAdm.HandleNotFoundClear)))))
	r.Handle("POST /seo/indexnow/ping", seoLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(seoAdm.HandleIndexNowPing)))))
	r.Handle("POST /seo/cf-purge", seoLimiter.Middleware(adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(seoAdm.HandleCFPurge)))))
	r.Handle("POST /seo/preview", adm.RequireAuth(adm.RequireCSRF(http.HandlerFunc(seoAdm.HandlePreview))))
}

func (m *Module) NavItems() []module.NavItem {
	return []module.NavItem{
		{ID: "seo", ModuleID: "seo", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.seo", Path: "/seo", Order: 60},
	}
}

func (m *Module) Jobs() []module.Job {
	if m.deps.IndexNow == nil {
		return nil
	}
	jobs := []module.Job{{
		Name: "seo-indexnow-worker",
		Run: func(ctx context.Context) error {
			m.deps.IndexNow.Run(ctx)
			return ctx.Err()
		},
	}}
	if m.deps.Bus != nil {
		jobs = append(jobs, module.Job{
			Name: "seo-eventbus-indexnow",
			Run: func(ctx context.Context) error {
				enqueue := func(evCtx context.Context, p eventbus.PostEventPayload) {
					if p.Slug == "" || p.NoIndex {
						return
					}
					base := strings.TrimRight(m.deps.BaseURL, "/")
					if m.deps.Settings != nil {
						if dom, err := m.deps.Settings.Get(evCtx, "site_domain"); err == nil && strings.TrimSpace(dom) != "" {
							base = strings.TrimRight(strings.TrimSpace(dom), "/")
						}
					}
					if base != "" {
						m.deps.IndexNow.Enqueue(base + "/datalogs/" + p.Slug)
					}
				}
				stopPub := eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventPostPublished, enqueue)
				stopDel := eventbus.SubscribeTyped(m.deps.Bus, ctx, eventbus.EventPostDeleted, enqueue)
				<-ctx.Done()
				stopPub()
				stopDel()
				return ctx.Err()
			},
		})
	}
	return jobs
}
