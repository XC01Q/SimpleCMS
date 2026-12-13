package module

import (
	"html/template"
	"io/fs"
)

// BaseModule provides safe empty defaults for optional Module contract methods.
type BaseModule struct{}

func (BaseModule) Deps() []string              { return nil }
func (BaseModule) OptionalDeps() []string      { return nil }
func (BaseModule) Migrations() fs.FS           { return nil }
func (BaseModule) Permissions() []Permission   { return nil }
func (BaseModule) Settings() []SettingDef      { return nil }
func (BaseModule) Routes(Router)               {}
func (BaseModule) AdminRoutes(Router)          {}
func (BaseModule) NavItems() []NavItem         { return nil }
func (BaseModule) Jobs() []Job                 { return nil }
func (BaseModule) Templates() fs.FS            { return nil }
func (BaseModule) Funcs() template.FuncMap     { return nil }
func (BaseModule) Assets() fs.FS               { return nil }
func (BaseModule) Locales() fs.FS              { return nil }
func (BaseModule) Health() error               { return nil }
