// Package hellomodule is a minimal reference implementation of a SimpleCMS opt-in module.
package hellomodule

import (
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/module"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

//go:embed locales/*.json
var localesFS embed.FS

// Deps supplies minimal dependencies required by the reference hello module.
type Deps struct {
	DB       *sql.DB
	Settings domain.SettingsRepository
}

// Module demonstrates migrations, settings, permissions, public/admin routes, navigation, locales, and health checks.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the reference hello module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string        { return "hello" }
func (m *Module) Version() string   { return "1.0.0" }
func (m *Module) Deps() []string    { return []string{"core"} }
func (m *Module) Migrations() fs.FS { return migrationsFS }
func (m *Module) Locales() fs.FS    { return localesFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{
			Key:      "hello.read",
			LabelKey: "mod.hello.perm.read",
			Roles:    []string{"admin", "editor"},
		},
	}
}

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{
			Key:      "hello_greeting",
			ModuleID: "hello",
			Type:     module.SettingString,
			Default:  "Hello from SimpleCMS!",
			LabelKey: "mod.hello.setting.greeting",
			HelpKey:  "mod.hello.setting.greeting_help",
		},
	}
}

func (m *Module) NavItems() []module.NavItem {
	return []module.NavItem{
		{
			ID:       "nav-hello-public",
			ModuleID: "hello",
			Scope:    module.NavScopePublic,
			LabelKey: "mod.hello.nav",
			Path:     "/hello",
			Order:    90,
		},
		{
			ID:       "nav-hello-admin",
			ModuleID: "hello",
			Scope:    module.NavScopeAdmin,
			LabelKey: "mod.hello.nav",
			Path:     "/hello",
			Order:    90,
		},
	}
}

func (m *Module) Routes(r module.Router) {
	r.HandleFunc("GET /hello", m.handleHello)
}

func (m *Module) AdminRoutes(r module.Router) {
	r.HandleFunc("GET /hello", m.handleAdminHello)
}

func (m *Module) Health() error {
	if m.deps.DB == nil {
		return errors.New("hello module: database is not configured")
	}
	return m.deps.DB.Ping()
}

func (m *Module) handleHello(w http.ResponseWriter, r *http.Request) {
	greeting := "Hello from SimpleCMS!"
	if m.deps.Settings != nil {
		if val, err := m.deps.Settings.Get(r.Context(), "hello_greeting"); err == nil && val != "" {
			greeting = val
		}
	}

	notesCount := 0
	if m.deps.DB != nil {
		_ = m.deps.DB.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM mod_hello_notes`).Scan(&notesCount)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"module":      m.ID(),
		"version":     m.Version(),
		"greeting":    greeting,
		"notes_count": notesCount,
	})
}

func (m *Module) handleAdminHello(w http.ResponseWriter, r *http.Request) {
	var messages []string
	if m.deps.DB != nil {
		rows, err := m.deps.DB.QueryContext(r.Context(), `SELECT message FROM mod_hello_notes ORDER BY id ASC`)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var msg string
				if scanErr := rows.Scan(&msg); scanErr == nil {
					messages = append(messages, msg)
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"module":   m.ID(),
		"messages": messages,
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

var _ module.Module = (*Module)(nil)
