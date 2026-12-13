package module

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
)

// Router registers HTTP handlers, honoring module mount prefixes and enabled state guards.
type Router interface {
	Handle(pattern string, handler http.Handler)
	HandleFunc(pattern string, handler http.HandlerFunc)
}

// Permission declares an RBAC/operator permission owned by a module.
type Permission struct {
	Key            string
	LabelKey       string
	DescriptionKey string
	Roles          []string
}

// SettingType defines the UI and validation type of a module setting.
type SettingType string

const (
	SettingString SettingType = "string"
	SettingBool   SettingType = "bool"
	SettingInt    SettingType = "int"
	SettingSelect SettingType = "select"
	SettingSecret SettingType = "secret"
)

// SettingDef describes a runtime setting exposed by a module.
type SettingDef struct {
	Key       string
	ModuleID  string
	Type      SettingType
	Default   string
	Options   []string
	LabelKey  string
	HelpKey   string
	Sensitive bool
	Validate  func(string) error
}

// NavScope targets either public site navigation or the admin control bar.
type NavScope string

const (
	NavScopePublic NavScope = "public"
	NavScopeAdmin  NavScope = "admin"
)

// NavItem describes a module-contributed navigation link.
type NavItem struct {
	ID       string
	ModuleID string
	Scope    NavScope
	LabelKey string
	Path     string
	Order    int
}

// Job describes a background worker managed by a module lifecycle.
type Job struct {
	Name string
	Run  func(ctx context.Context) error
}

// Module is the contract implemented by every SimpleCMS core and opt-in feature module.
type Module interface {
	ID() string
	Version() string
	Deps() []string
	OptionalDeps() []string
	Migrations() fs.FS
	Permissions() []Permission
	Settings() []SettingDef
	Routes(r Router)
	AdminRoutes(r Router)
	NavItems() []NavItem
	Jobs() []Job
	Templates() fs.FS
	Funcs() template.FuncMap
	Assets() fs.FS
	Locales() fs.FS
	Health() error
}

// ModuleStatus summarizes runtime status, dependencies, and schema version for admin UI & diagnostics.
type ModuleStatus struct {
	ID                string
	Version           string
	Enabled           bool
	CoreProtected     bool
	SchemaVersion     int
	Deps              []string
	OptionalDeps      []string
	EnabledDependents []string
	HealthErr         string
	Warnings          []string
}
