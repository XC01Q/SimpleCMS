package background

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/module"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// UserGuard enforces end-user session authentication and session-bound CSRF validation.
type UserGuard interface {
	RequireUserAuth(next http.Handler) http.Handler
	RequireUserCSRF(next http.Handler) http.Handler
}

// PortalHandler persists per-user background preferences and streams gated app-event FX cues.
type PortalHandler interface {
	HandleSaveUserPref(w http.ResponseWriter, r *http.Request)
	HandleEventFXSSE(w http.ResponseWriter, r *http.Request)
}

// Deps supplies optional dependencies for user background preferences.
type Deps struct {
	UserGuard UserGuard
	Handler   PortalHandler
}

// Module manages the WebGL2 mathematical background engine, scene manifest, and static SVG fallback.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the background module.
func New(deps ...Deps) *Module {
	var d Deps
	if len(deps) > 0 {
		d = deps[0]
	}
	return &Module{deps: d}
}

func (m *Module) ID() string             { return "background" }
func (m *Module) Version() string        { return "2.0.0" }
func (m *Module) Deps() []string         { return []string{"core"} }
func (m *Module) OptionalDeps() []string { return []string{"cloudflare"} }
func (m *Module) Migrations() fs.FS      { return migrationsFS }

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
			Options:  []string{"scene", "rotate", "static", "off"},
			LabelKey: "admin.settings.bg_label",
		},
		{
			Key:      "background_default_scene",
			ModuleID: "background",
			Type:     module.SettingSelect,
			Default:  "calabi-yau",
			Options:  []string{"calabi-yau", "clifford-attractor", "lorenz", "flow-field", "torus-knot", "superformula", "lissajous-ribbons", "domain-coloring", "mandelbrot-julia", "wave-interference", "rose-spirograph", "de-jong", "aizawa", "pcb-growth"},
			LabelKey: "bg.set.default_scene",
		},
		{
			Key:      "background_allowed_scenes",
			ModuleID: "background",
			Type:     module.SettingString,
			Default:  "calabi-yau,clifford-attractor,lorenz,flow-field,torus-knot,superformula,lissajous-ribbons,domain-coloring,mandelbrot-julia,wave-interference,rose-spirograph,de-jong,aizawa,pcb-growth",
			LabelKey: "bg.set.allowed_scenes",
		},
		{
			Key:      "background_rotate_interval_sec",
			ModuleID: "background",
			Type:     module.SettingInt,
			Default:  "45",
			LabelKey: "bg.set.rotate_interval",
		},
		{
			Key:      "background_event_effects",
			ModuleID: "background",
			Type:     module.SettingSelect,
			Default:  "on",
			Options:  []string{"on", "off"},
			LabelKey: "bg.set.event_effects",
		},
	}
}

func (m *Module) Routes(r module.Router) {
	if m.deps.Handler == nil {
		return
	}
	sseLimiter := auth.NewRateLimiter(1.0, 20)
	r.Handle("GET /api/sse/bg-events", sseLimiter.Middleware(http.HandlerFunc(m.deps.Handler.HandleEventFXSSE)))
	if m.deps.UserGuard == nil {
		return
	}
	limiter := auth.NewRateLimiter(1.0, 20)
	r.Handle("POST /me/background", limiter.Middleware(m.deps.UserGuard.RequireUserAuth(m.deps.UserGuard.RequireUserCSRF(http.HandlerFunc(m.deps.Handler.HandleSaveUserPref)))))
}
