package constructs

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"time"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/module"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Deps supplies dependencies for the constructs module.
type Deps struct {
	Constructs          *cms.ConstructService
	Settings            domain.SettingsRepository
	PublicH             *handler.PublicHandler
	AdminH              *handler.AdminHandler
	DisableHealthchecks bool
	HealthcheckInterval time.Duration
}

// Module manages portfolio constructs/projects and optional healthcheck probing.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the constructs module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string             { return "constructs" }
func (m *Module) Version() string        { return "1.0.0" }
func (m *Module) Deps() []string         { return []string{"core"} }
func (m *Module) OptionalDeps() []string { return []string{"seo", "i18n"} }
func (m *Module) Migrations() fs.FS      { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: "constructs.read", LabelKey: "perm.constructs_read", Roles: []string{"admin", "editor"}},
		{Key: "constructs.write", LabelKey: "perm.constructs_write", Roles: []string{"admin", "editor"}},
	}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{Key: "feature_constructs", ModuleID: "constructs", Type: module.SettingBool, Default: "true", LabelKey: "admin.settings.feat_constructs"},
		{Key: "feature_healthchecks", ModuleID: "constructs", Type: module.SettingBool, Default: "true", LabelKey: "admin.settings.feat_healthchecks"},
	}
}

func (m *Module) Routes(r module.Router) {
	if m.deps.PublicH == nil {
		return
	}
	r.HandleFunc("GET /constructs", m.deps.PublicH.HandleConstructs)
}

func (m *Module) AdminRoutes(r module.Router) {
	adm := m.deps.AdminH
	if adm == nil {
		return
	}
	r.Handle("GET /constructs", adm.RequireAuth(adm.RequirePermission("constructs.read", http.HandlerFunc(adm.HandleConstructs))))
	r.Handle("POST /constructs/save", adm.RequireAuth(adm.RequirePermission("constructs.write", adm.RequireCSRF(http.HandlerFunc(adm.HandleConstructSave)))))
	r.Handle("POST /constructs/{id}/probe", adm.RequireAuth(adm.RequirePermission("constructs.write", adm.RequireCSRF(http.HandlerFunc(adm.HandleConstructProbe)))))
	r.Handle("POST /constructs/{id}/delete", adm.RequireAuth(adm.RequirePermission("constructs.write", adm.RequireCSRF(http.HandlerFunc(adm.HandleConstructDelete)))))
}

func (m *Module) NavItems() []module.NavItem {
	return []module.NavItem{
		{ID: "constructs", ModuleID: "constructs", Scope: module.NavScopePublic, LabelKey: "nav.constructs", Path: "/constructs", Order: 30},
		{ID: "constructs", ModuleID: "constructs", Scope: module.NavScopeAdmin, LabelKey: "admin.nav.constructs", Path: "/constructs", Order: 30},
	}
}

func (m *Module) Jobs() []module.Job {
	if m.deps.Constructs == nil || m.deps.DisableHealthchecks {
		return nil
	}
	return []module.Job{{
		Name: "constructs-healthcheck",
		Run: func(ctx context.Context) error {
			if m.deps.Settings != nil {
				if v, err := m.deps.Settings.Get(ctx, "feature_healthchecks"); err == nil && v == "false" {
					return nil
				}
			}
			return m.deps.Constructs.RunHealthcheckWorker(ctx, m.deps.HealthcheckInterval)
		},
	}}
}
