package i18n

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/handler"
	i18npkg "github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/module"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Deps supplies dependencies for the i18n module.
type Deps struct {
	PublicH   *handler.PublicHandler
	IsEnabled func(moduleID string) bool
}

// Module manages 7-language UI localization, language switching, and /{lang}/... SEO routes.
type Module struct {
	module.BaseModule
	deps Deps
}

// New constructs the i18n module.
func New(deps Deps) *Module {
	return &Module{deps: deps}
}

func (m *Module) ID() string             { return "i18n" }
func (m *Module) Version() string        { return "1.0.0" }
func (m *Module) Deps() []string         { return []string{"core"} }
func (m *Module) OptionalDeps() []string { return []string{"datalogs", "constructs"} }
func (m *Module) Migrations() fs.FS      { return migrationsFS }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{Key: "i18n.manage", LabelKey: "perm.i18n_manage", Roles: []string{"admin"}},
	}
}

func (m *Module) Settings() []module.SettingDef {
	langs := make([]string, 0, len(i18npkg.SupportedLanguages))
	for _, opt := range i18npkg.SupportedLanguages {
		langs = append(langs, opt.Code)
	}
	return []module.SettingDef{
		{Key: "site_lang", ModuleID: "i18n", Type: module.SettingSelect, Default: "en", Options: langs, LabelKey: "admin.settings.site_lang"},
		{Key: "admin_lang", ModuleID: "i18n", Type: module.SettingSelect, Default: "en", Options: langs, LabelKey: "admin.settings.admin_lang"},
	}
}

func (m *Module) Routes(r module.Router) {
	pub := m.deps.PublicH
	if pub == nil {
		return
	}
	langLimiter := auth.NewRateLimiter(1.0, 20)
	r.Handle("GET /lang/{code}", http.HandlerFunc(pub.HandleLangSwitch))
	r.Handle("POST /lang/{code}", langLimiter.Middleware(http.HandlerFunc(pub.HandleLangSwitch)))

	guardOptional := func(optMod string, next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			if m.deps.IsEnabled != nil && !m.deps.IsEnabled(optMod) {
				pub.RenderNotFound(w, req)
				return
			}
			next(w, req)
		}
	}

	for _, opt := range i18npkg.SupportedLanguages {
		prefix := "/" + opt.Code
		r.HandleFunc("GET "+prefix, pub.HandleHome)
		r.HandleFunc("GET "+prefix+"/", pub.HandleHome)
		r.HandleFunc("GET "+prefix+"/datalogs", guardOptional("datalogs", pub.HandleDatalogs))
		r.HandleFunc("GET "+prefix+"/datalogs/{slug}", guardOptional("datalogs", pub.HandleDatalogDetail))
		r.HandleFunc("GET "+prefix+"/constructs", guardOptional("constructs", pub.HandleConstructs))
	}
}
