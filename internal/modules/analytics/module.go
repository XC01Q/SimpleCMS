package analytics

import (
	"context"
	"embed"
	"io/fs"

	analyticspkg "github.com/simplecms/simplecms/internal/analytics"
	"github.com/simplecms/simplecms/internal/module"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Deps supplies dependencies for the analytics module.
type Deps struct {
	Tracker *analyticspkg.Tracker
}

// Module manages privacy-first cookie-less web analytics collection and aggregation.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the analytics module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string        { return "analytics" }
func (m *Module) Version() string   { return "1.0.0" }
func (m *Module) Deps() []string    { return []string{"core"} }
func (m *Module) Migrations() fs.FS { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: "analytics.read", LabelKey: "perm.analytics_read", Roles: []string{"admin"}},
	}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{Key: "feature_analytics", ModuleID: "analytics", Type: module.SettingBool, Default: "true", LabelKey: "admin.settings.feat_analytics"},
	}
}

func (m *Module) Jobs() []module.Job {
	if m.deps.Tracker == nil {
		return nil
	}
	return []module.Job{{
		Name: "analytics-tracker",
		Run: func(ctx context.Context) error {
			m.deps.Tracker.Run(ctx)
			return ctx.Err()
		},
	}}
}
