package datalogs

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"time"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/module"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Deps supplies dependencies for the datalogs module.
type Deps struct {
	Posts   *cms.PostService
	PublicH *handler.PublicHandler
	AdminH  *handler.AdminHandler
}

// Module manages datalog posts (publishing, scheduled posts, and Markdown rendering).
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the datalogs module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string             { return "datalogs" }
func (m *Module) Version() string        { return "1.0.0" }
func (m *Module) Deps() []string         { return []string{"core"} }
func (m *Module) OptionalDeps() []string { return []string{"seo", "i18n", "cloudflare"} }
func (m *Module) Migrations() fs.FS      { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: "datalogs.read", LabelKey: "perm.datalogs_read", Roles: []string{"admin", "editor"}},
		{Key: "datalogs.write", LabelKey: "perm.datalogs_write", Roles: []string{"admin", "editor"}},
	}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{
			Key:      "feature_datalogs",
			ModuleID: "datalogs",
			Type:     module.SettingBool,
			Default:  "true",
			LabelKey: "admin.settings.feat_datalogs",
		},
	}
}

func (m *Module) Routes(r module.Router) {
	if m.deps.PublicH == nil {
		return
	}
	r.HandleFunc("GET /datalogs", m.deps.PublicH.HandleDatalogs)
	r.HandleFunc("GET /datalogs/{slug}", m.deps.PublicH.HandleDatalogDetail)
}

func (m *Module) AdminRoutes(r module.Router) {
	adm := m.deps.AdminH
	if adm == nil {
		return
	}
	r.Handle("GET /posts", adm.RequireAuth(adm.RequirePermission("datalogs.read", http.HandlerFunc(adm.HandlePosts))))
	r.Handle("POST /posts/save", adm.RequireAuth(adm.RequirePermission("datalogs.write", adm.RequireCSRF(http.HandlerFunc(adm.HandlePostSave)))))
	r.Handle("POST /posts/upload-image", adm.RequireAuth(adm.RequirePermission("datalogs.write", adm.RequireCSRF(http.HandlerFunc(adm.HandlePostImageUpload)))))
	r.Handle("POST /posts/{id}/delete", adm.RequireAuth(adm.RequirePermission("datalogs.write", adm.RequireCSRF(http.HandlerFunc(adm.HandlePostDelete)))))
}

func (m *Module) NavItems() []module.NavItem {
	return []module.NavItem{
		{ID: "datalogs", ModuleID: "datalogs", Scope: module.NavScopePublic, LabelKey: "nav.datalogs", Path: "/datalogs", Order: 20},
		{ID: "posts", ModuleID: "datalogs", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.datalogs", Path: "/posts", Order: 20},
	}
}

func (m *Module) Jobs() []module.Job {
	if m.deps.Posts == nil {
		return nil
	}
	return []module.Job{{
		Name: "datalogs-scheduled-publisher",
		Run: func(ctx context.Context) error {
			ticker := time.NewTicker(1 * time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-ticker.C:
					_, _ = m.deps.Posts.PublishScheduled(ctx)
				}
			}
		},
	}}
}
