package background

import (
	"embed"
	"io/fs"

	"github.com/simplecms/simplecms/internal/module"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Module manages the procedural Canvas 2D neuro-field background engine and static SVG fallback.
type Module struct {
	module.BaseModule
}

// New constructs the background module.
func New() *Module {
	return &Module{}
}

func (m *Module) ID() string        { return "background" }
func (m *Module) Version() string   { return "1.0.0" }
func (m *Module) Deps() []string    { return []string{"core"} }
func (m *Module) Migrations() fs.FS { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: "background.manage", LabelKey: "perm.background_manage", Roles: []string{"admin"}},
	}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{
			Key:      "default_background",
			ModuleID: "background",
			Type:     module.SettingSelect,
			Default:  "static",
			Options:  []string{"generative", "static", "off"},
			LabelKey: "admin.settings.bg_label",
		},
	}
}
