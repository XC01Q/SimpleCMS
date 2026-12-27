package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/module"
	"github.com/simplecms/simplecms/internal/oauth"
	"github.com/simplecms/simplecms/internal/seo"
	"github.com/simplecms/simplecms/web"
)

type slotEntry struct {
	moduleID string
	order    int
	render   func(data any) template.HTML
}

// TemplateRenderer parses and renders embedded Go html/template pages and partials.
type TemplateRenderer struct {
	mu                 sync.RWMutex
	base               *template.Template
	funcs              template.FuncMap
	pages              map[string]*template.Template
	partials           *template.Template
	assetVer           string
	authz              domain.Authorizer
	modCheck           func(string) bool
	modPendingCounter  func(context.Context) int
	unreadNotifCounter func(context.Context, int64) int
	adminConcealFn     func() bool
	slots              map[string][]slotEntry
}

// NewTemplateRenderer loads all embedded templates from web.FS.
func NewTemplateRenderer() (*TemplateRenderer, error) {
	assetVer := web.StaticVersion()
	tr := &TemplateRenderer{
		slots:    make(map[string][]slotEntry),
		assetVer: assetVer,
	}
	funcs := template.FuncMap{
		"assetVer": func() string { return assetVer },
		"join":     strings.Join,
		"formatDate": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return "-"
			}
			return t.UTC().Format("2006.01.02")
		},
		"formatDateTime": func(t time.Time) string {
			if t.IsZero() {
				return "-"
			}
			return t.UTC().Format("2006-01-02 15:04")
		},
		"safeHTML": func(s string) template.HTML {
			return template.HTML(s) // #nosec G203 -- sanitized by bluemonday.UGCPolicy()
		},
		"T":                  i18n.T,
		"Tn":                 i18n.Tn,
		"t":                  translateCompat,
		"formatDateLang":     i18n.FormatDate,
		"formatDateTimeLang": i18n.FormatDateTime,
		"formatBytesLang":    i18n.FormatBytes,
		"formatNumberLang":   i18n.FormatNumber,
		"nativeLangName":     i18n.NativeName,
		"supportedLanguages": func() []i18n.LangOption { return i18n.SupportedLanguages },
		"langPath":           LangPath,
		"sparklineSVG":       buildSparklineSVG,
		"topologySVG":        buildTopologySVG,
		"analyticsChartSVG":  buildAnalyticsChartSVG,
		"formatBytes":        formatBytes,
		"formatDateInput": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return ""
			}
			return t.UTC().Format("2006-01-02T15:04")
		},
		"strLen": func(s string) int {
			return len([]rune(strings.TrimSpace(s)))
		},
		"can":              tr.evalCan,
		"slot":             tr.renderSlot,
		"modPendingCount":  tr.evalModPendingCount,
		"unreadNotifCount": tr.evalUnreadNotifCount,
		"adminConcealed":   tr.evalAdminConcealed,
	}

	base, err := template.New("base").Funcs(funcs).ParseFS(web.FS,
		"templates/layout.html",
		"templates/partials/*.html",
	)
	if err != nil {
		return nil, fmt.Errorf("parse base templates: %w", err)
	}

	partialTmpl, err := template.New("partials").Funcs(funcs).ParseFS(web.FS, "templates/partials/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse partial templates: %w", err)
	}

	entries, err := fs.ReadDir(web.FS, "templates")
	if err != nil {
		return nil, fmt.Errorf("read templates dir: %w", err)
	}

	pages := make(map[string]*template.Template)
	for _, e := range entries {
		if e.IsDir() || e.Name() == "layout.html" || !strings.HasSuffix(e.Name(), ".html") {
			continue
		}
		cloned, err := base.Clone()
		if err != nil {
			return nil, fmt.Errorf("clone base template for %s: %w", e.Name(), err)
		}
		parsed, err := cloned.ParseFS(web.FS, "templates/"+e.Name())
		if err != nil {
			return nil, fmt.Errorf("parse page template %s: %w", e.Name(), err)
		}
		pages[e.Name()] = parsed
	}

	tr.base = base
	tr.funcs = funcs
	tr.pages = pages
	tr.partials = partialTmpl
	return tr, nil
}

// SetAuthorizer installs the RBAC authorizer used by {{ if can ... }} in templates.
func (tr *TemplateRenderer) SetAuthorizer(authz domain.Authorizer) {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	tr.authz = authz
	tr.mu.Unlock()
}

// SetModuleChecker attaches the module enablement predicate used to gate template slots.
func (tr *TemplateRenderer) SetModuleChecker(fn func(string) bool) {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	tr.modCheck = fn
	tr.mu.Unlock()
}

// SetModerationPendingCounter attaches a live pending queue + open report counter for admin navigation badges.
func (tr *TemplateRenderer) SetModerationPendingCounter(fn func(context.Context) int) {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	tr.modPendingCounter = fn
	tr.mu.Unlock()
}

// SetUnreadNotifCounter attaches a live unread notification counter for the HUD bell badge.
func (tr *TemplateRenderer) SetUnreadNotifCounter(fn func(context.Context, int64) int) {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	tr.unreadNotifCounter = fn
	tr.mu.Unlock()
}

// SetAdminConcealChecker attaches a runtime predicate reporting whether admin_conceal is active.
func (tr *TemplateRenderer) SetAdminConcealChecker(fn func() bool) {
	if tr == nil {
		return
	}
	tr.mu.Lock()
	tr.adminConcealFn = fn
	tr.mu.Unlock()
}

func (tr *TemplateRenderer) evalAdminConcealed() bool {
	if tr == nil {
		return false
	}
	tr.mu.RLock()
	fn := tr.adminConcealFn
	tr.mu.RUnlock()
	if fn == nil {
		return false
	}
	return fn()
}

func (tr *TemplateRenderer) evalUnreadNotifCount(u *domain.User) int {
	if tr == nil || u == nil || u.ID <= 0 {
		return 0
	}
	tr.mu.RLock()
	fn := tr.unreadNotifCounter
	modCheck := tr.modCheck
	tr.mu.RUnlock()
	if fn == nil || (modCheck != nil && !modCheck("notifications")) {
		return 0
	}
	return fn(context.Background(), u.ID)
}

func (tr *TemplateRenderer) evalModPendingCount() int {
	if tr == nil {
		return 0
	}
	tr.mu.RLock()
	fn := tr.modPendingCounter
	modCheck := tr.modCheck
	tr.mu.RUnlock()
	if fn == nil || (modCheck != nil && !modCheck("moderation")) {
		return 0
	}
	return fn(context.Background())
}

// RegisterSlot registers a render callback for an extensible template slot (e.g. "me.dashboard", "profile.content").
func (tr *TemplateRenderer) RegisterSlot(slotName, moduleID string, order int, fn func(data any) template.HTML) {
	if tr == nil || slotName == "" || fn == nil {
		return
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.slots[slotName] = append(tr.slots[slotName], slotEntry{
		moduleID: moduleID,
		order:    order,
		render:   fn,
	})
	sort.SliceStable(tr.slots[slotName], func(i, j int) bool {
		return tr.slots[slotName][i].order < tr.slots[slotName][j].order
	})
}

func (tr *TemplateRenderer) evalCan(user *domain.User, perm string, res ...*domain.Resource) bool {
	if tr == nil || user == nil || strings.TrimSpace(perm) == "" {
		return false
	}
	tr.mu.RLock()
	authz := tr.authz
	tr.mu.RUnlock()
	if authz == nil {
		return false
	}
	var target *domain.Resource
	if len(res) > 0 {
		target = res[0]
	}
	return authz.Can(context.Background(), user, perm, target)
}

func (tr *TemplateRenderer) renderSlot(slotName string, data any) template.HTML {
	if tr == nil || slotName == "" {
		return ""
	}
	tr.mu.RLock()
	entries := append([]slotEntry(nil), tr.slots[slotName]...)
	modCheck := tr.modCheck
	tr.mu.RUnlock()
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	for _, e := range entries {
		if e.moduleID != "" && modCheck != nil && !modCheck(e.moduleID) {
			continue
		}
		b.WriteString(string(e.render(data)))
	}
	// #nosec G203 -- slot callbacks return safe pre-escaped template.HTML
	return template.HTML(b.String())
}

// RegisterModuleTemplates loads optional HTML templates and template functions provided by a module.
func (tr *TemplateRenderer) RegisterModuleTemplates(fsys fs.FS, extraFuncs template.FuncMap) error {
	if tr == nil || (fsys == nil && len(extraFuncs) == 0) {
		return nil
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()

	for name, fn := range extraFuncs {
		if tr.funcs != nil {
			tr.funcs[name] = fn
		}
	}
	if fsys == nil {
		return nil
	}
	return fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".html") {
			return nil
		}
		if strings.Contains(p, "partials/") {
			if _, err := tr.partials.Funcs(tr.funcs).ParseFS(fsys, p); err != nil {
				return fmt.Errorf("parse module partial %s: %w", p, err)
			}
			return nil
		}
		cloned, err := tr.base.Clone()
		if err != nil {
			return fmt.Errorf("clone base template for module page %s: %w", p, err)
		}
		parsed, err := cloned.Funcs(tr.funcs).ParseFS(fsys, p)
		if err != nil {
			return fmt.Errorf("parse module page %s: %w", p, err)
		}
		tr.pages[d.Name()] = parsed
		return nil
	})
}

// RenderPage renders a full page wrapped in layout.html.
func (tr *TemplateRenderer) RenderPage(w http.ResponseWriter, status int, name string, data any) {
	tr.mu.RLock()
	tmpl, ok := tr.pages[name]
	tr.mu.RUnlock()
	if !ok {
		http.Error(w, "Template not found", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout", data); err != nil {
		slog.Error("template render failed", "template", name, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes()) // #nosec G705 -- HTML escaped by html/template
}

// RenderPageWithETag renders a public GET page with a weak ETag and 304 Not Modified support.
func (tr *TemplateRenderer) RenderPageWithETag(w http.ResponseWriter, r *http.Request, status int, name string, data any) {
	tr.mu.RLock()
	tmpl, ok := tr.pages[name]
	tr.mu.RUnlock()
	if !ok {
		http.Error(w, "Template not found", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout", data); err != nil {
		slog.Error("template render failed", "template", name, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	sum := sha256.Sum256(buf.Bytes())
	etag := `W/"` + hex.EncodeToString(sum[:12]) + `"`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("ETag", etag)
	if r != nil && r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes()) // #nosec G705 -- HTML escaped by html/template
}

// RenderPartial renders a named HTMX partial without layout chrome.
func (tr *TemplateRenderer) RenderPartial(w http.ResponseWriter, status int, blockName string, data any) {
	tr.mu.RLock()
	partials := tr.partials
	tr.mu.RUnlock()
	var buf bytes.Buffer
	if err := partials.ExecuteTemplate(&buf, blockName, data); err != nil {
		slog.Error("partial render failed", "block", blockName, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes()) // #nosec G705 -- HTML escaped by html/template
}

type adminNavCtxKeyType struct{}

var adminNavCtxKey = adminNavCtxKeyType{}

// WithAdminNav marks ctx as belonging to an authenticated user authorized to access the admin panel.
func WithAdminNav(ctx context.Context, adminPath string) context.Context {
	p := strings.TrimRight(strings.TrimSpace(adminPath), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	return context.WithValue(ctx, adminNavCtxKey, p)
}

func adminNavFromRequest(r *http.Request) (bool, string) {
	if r == nil {
		return false, ""
	}
	p, ok := r.Context().Value(adminNavCtxKey).(string)
	return ok && p != "", p
}

// SiteContext holds site-wide configuration loaded dynamically from settings.
type SiteContext struct {
	SiteName            string
	SiteDomain          string
	SiteSubtitle        string
	SiteLang            string
	AdminLang           string
	Lang                string
	LangUpper           string
	LangNative          string
	LangPrefix          string
	LangSwitchNext      string
	SupportedLanguages  []i18n.LangOption
	JSi18nJSON          template.JS
	DefaultTheme        string
	Themes              []cms.ThemeMeta
	DefaultAnimations   string
	DefaultBackground   string
	DefaultBgScene      string
	AllowedBgScenes     string
	BgRotateInterval    string
	BgEventEffects      string
	BgEnabledFXModules  string
	BackgroundScenes    []string
	UserBgMode          string
	UserBgScene         string
	UserBgPreset        string
	UserBgSeed          string
	OwnerName           string
	OwnerRole           string
	OwnerBio            string
	AvatarURL           string
	BannerURL           string
	FeatureDatalogs     bool
	FeatureConstructs   bool
	FeatureCLI          bool
	FeatureTelemetry    bool
	FeatureAnalytics    bool
	FeatureHealthchecks bool
	ModDatalogs         bool
	ModConstructs       bool
	ModAnalytics        bool
	ModSEO              bool
	ModCloudflare       bool
	ModI18n             bool
	ModBackground       bool
	ModRBAC             bool
	ModAccounts         bool
	ModModeration       bool
	ModComments         bool
	ModReactions        bool
	ModNotifications    bool
	ModBackups          bool
	ShowVerifiedBadge   bool
	CurrentUser         *domain.User
	CurrentUserRoles    []string
	UserCSRFToken       string
	AdminPath           string
	AdminConceal        bool
	HideAdminNav        bool
	ShowAdminNav        bool

	TurnstileAnyEnabled bool
	TurnstileEnabled    bool
	TurnstileCLIEnabled bool
	TurnstileSiteKey    string
	TurnstileWidgetMode string
}

// PostTranslationLink represents an available sibling translation of a post or construct.
type PostTranslationLink struct {
	Lang       string
	NativeName string
	Slug       string
	Href       string
	IsCurrent  bool
}

// LangPath builds a locale-prefixed public path (default site language uses root path unless forced).
func LangPath(lang, defaultLang, rawPath string) string {
	norm := i18n.NormalizeLang(lang)
	def := i18n.NormalizeLang(defaultLang)
	p := rawPath
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if norm == def {
		return p
	}
	if p == "/" {
		return "/" + norm + "/"
	}
	return "/" + norm + p
}

// StripLangPrefix removes any leading /{code} language segment from a path.
func StripLangPrefix(rawPath string) (lang string, stripped string, hasPrefix bool) {
	if rawPath == "" || rawPath[0] != '/' {
		return "", rawPath, false
	}
	rest := rawPath[1:]
	seg := rest
	tail := ""
	if idx := strings.IndexByte(rest, '/'); idx >= 0 {
		seg = rest[:idx]
		tail = rest[idx:]
	}
	if len(seg) == 2 && i18n.IsSupported(seg) {
		if tail == "" {
			tail = "/"
		}
		return i18n.NormalizeLang(seg), tail, true
	}
	return "", rawPath, false
}

// LoadSiteContext loads runtime settings and resolves avatar/banner media URLs.
func LoadSiteContext(ctx context.Context, settingsRepo domain.SettingsRepository, mediaRepo domain.MediaRepository) SiteContext {
	return LoadSiteContextForRequest(ctx, nil, settingsRepo, mediaRepo, "", false)
}

// LoadSiteContextForRequest resolves UI language from URL prefix, cookie, settings, or Accept-Language.
func LoadSiteContextForRequest(
	ctx context.Context,
	r *http.Request,
	settingsRepo domain.SettingsRepository,
	mediaRepo domain.MediaRepository,
	forcedLang string,
	isAdmin bool,
) SiteContext {
	all, _ := settingsRepo.GetAll(ctx)
	siteLang := i18n.NormalizeLang(fallbackStr(all["site_lang"], "en"))
	adminLang := i18n.NormalizeLang(fallbackStr(all["admin_lang"], siteLang))
	var activeLang string
	if isAdmin {
		activeLang = adminLang
		if r != nil {
			if q := strings.TrimSpace(r.URL.Query().Get("lang")); i18n.IsSupported(q) {
				activeLang = i18n.NormalizeLang(q)
			} else if c, err := r.Cookie("admin_lang"); err == nil && i18n.IsSupported(c.Value) {
				activeLang = i18n.NormalizeLang(c.Value)
			}
		}
	} else if forcedLang != "" && i18n.IsSupported(forcedLang) {
		activeLang = i18n.NormalizeLang(forcedLang)
	} else {
		activeLang = i18n.ResolveLang(r, siteLang)
	}

	prefix := ""
	if activeLang != siteLang {
		prefix = "/" + activeLang
	}
	switchNext := "/"
	if r != nil {
		_, basePath, _ := StripLangPrefix(r.URL.Path)
		if basePath == "" {
			basePath = "/"
		}
		switchNext = basePath
	}

	rawJS := i18n.ForJSJSON(activeLang)
	rawJS = strings.ReplaceAll(rawJS, "</", "<\\/")

	sc := SiteContext{
		SiteName:           fallbackStr(all["site_name"], "SimpleCMS"),
		SiteDomain:         all["site_domain"],
		SiteSubtitle:       all["site_subtitle"],
		SiteLang:           siteLang,
		AdminLang:          adminLang,
		Lang:               activeLang,
		LangUpper:          strings.ToUpper(activeLang),
		LangNative:         i18n.NativeName(activeLang),
		LangPrefix:         prefix,
		LangSwitchNext:     switchNext,
		SupportedLanguages: i18n.SupportedLanguages,
		// #nosec G203 -- inert application/json block with </ escaped
		JSi18nJSON:          template.JS(rawJS),
		DefaultTheme:        fallbackStr(all["default_theme"], "gnome-dark"),
		Themes:              cms.Themes(),
		OwnerName:           fallbackStr(all["owner_name"], "Operator"),
		OwnerRole:           all["owner_role"],
		OwnerBio:            all["owner_bio"],
		FeatureDatalogs:     all["feature_datalogs"] != "false",
		FeatureConstructs:   all["feature_constructs"] != "false",
		FeatureCLI:          all["feature_cli"] != "false",
		FeatureTelemetry:    all["feature_telemetry"] != "false",
		FeatureAnalytics:    all["feature_analytics"] != "false",
		FeatureHealthchecks: all["feature_healthchecks"] != "false",
		ModDatalogs:         all["feature_datalogs"] != "false",
		ModConstructs:       all["feature_constructs"] != "false",
		ModAnalytics:        all["feature_analytics"] != "false",
		ModSEO:              true,
		ModCloudflare:       true,
		ModI18n:             true,
		ModBackground:       true,
		ModBackups:          true,
		ShowVerifiedBadge:   all["mod_show_verified_badge"] != "false",
		AdminPath:           "",
		AdminConceal:        strings.EqualFold(strings.TrimSpace(all["admin_conceal"]), "true"),
		HideAdminNav:        true,
		ShowAdminNav:        false,
	}
	if isAdmin {
		sc.ShowAdminNav = true
		sc.HideAdminNav = false
		if ok, p := adminNavFromRequest(r); ok {
			sc.AdminPath = p
		} else {
			sc.AdminPath = "/_sysadmin"
		}
	} else if show, p := adminNavFromRequest(r); show {
		sc.ShowAdminNav = true
		sc.HideAdminNav = false
		sc.AdminPath = p
	}
	if !cms.IsValidTheme(sc.DefaultTheme) {
		sc.DefaultTheme = "gnome-dark"
	}
	sc.DefaultAnimations = "on"
	if strings.EqualFold(strings.TrimSpace(all["default_animations"]), "off") {
		sc.DefaultAnimations = "off"
	}
	sc.DefaultBackground = NormalizeBackgroundMode(all["default_background"])
	sc.DefaultBgScene = strings.ToLower(strings.TrimSpace(all["background_default_scene"]))
	if !IsValidBackgroundScene(sc.DefaultBgScene) {
		sc.DefaultBgScene = "calabi-yau"
	}
	allowed := allowedScenes(all["background_allowed_scenes"])
	sc.AllowedBgScenes = strings.Join(allowed, ",")
	if !sceneAllowed(sc.AllowedBgScenes, sc.DefaultBgScene) {
		sc.DefaultBgScene = allowed[0]
	}
	sc.BackgroundScenes = BuiltinBackgroundScenes
	sc.BgRotateInterval = strings.TrimSpace(all["background_rotate_interval_sec"])
	if sc.BgRotateInterval == "" {
		sc.BgRotateInterval = "45"
	}
	sc.BgEventEffects = "on"
	if strings.EqualFold(strings.TrimSpace(all["background_event_effects"]), "off") {
		sc.BgEventEffects = "off"
	}

	if mediaRepo != nil {
		if avatarID := all["owner_avatar_id"]; avatarID != "" {
			if m, err := mediaRepo.GetByID(ctx, avatarID); err == nil {
				if m.DitheredName != "" {
					sc.AvatarURL = "/media/" + m.DitheredName
				} else {
					sc.AvatarURL = "/media/" + m.StoredName
				}
			}
		}
		if bannerID := all["owner_banner_id"]; bannerID != "" {
			if m, err := mediaRepo.GetByID(ctx, bannerID); err == nil {
				sc.BannerURL = "/media/" + m.StoredName
			}
		}
	}

	if !isAdmin && r != nil {
		_, user := currentAccountSession(r)
		repo, _ := ctx.Value(acctCtxBackgroundKey).(domain.BackgroundPrefsRepository)
		sc.applyAppearance(ctx, user, repo)
	}
	return sc
}

func (sc *SiteContext) applyAppearance(ctx context.Context, user *domain.User, repo domain.BackgroundPrefsRepository) {
	if user == nil {
		return
	}
	if cms.IsValidTheme(user.Theme) {
		sc.DefaultTheme = user.Theme
	}
	if !sc.ModBackground || repo == nil {
		return
	}
	pref, err := repo.GetByUser(ctx, user.ID)
	if err != nil || pref == nil {
		return
	}
	if pref.Mode != "" {
		sc.UserBgMode = NormalizeBackgroundMode(pref.Mode)
	}
	if sceneAllowed(sc.AllowedBgScenes, pref.Scene) {
		sc.UserBgScene = pref.Scene
		sc.UserBgPreset = pref.Preset
		sc.UserBgSeed = pref.Seed
	}
}

func fallbackStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// ApplyModuleChecker synchronizes SiteContext flags against the module registry's runtime state.
func ApplyModuleChecker(sc *SiteContext, check func(string) bool) {
	if sc == nil {
		return
	}
	if check == nil {
		sc.ModDatalogs = sc.FeatureDatalogs
		sc.ModConstructs = sc.FeatureConstructs
		sc.ModAnalytics = sc.FeatureAnalytics
		sc.ModSEO = true
		sc.ModCloudflare = true
		sc.ModI18n = true
		sc.ModBackground = true
		return
	}
	sc.FeatureDatalogs = sc.FeatureDatalogs && check("datalogs")
	sc.ModDatalogs = sc.FeatureDatalogs
	sc.FeatureConstructs = sc.FeatureConstructs && check("constructs")
	sc.ModConstructs = sc.FeatureConstructs
	sc.FeatureAnalytics = sc.FeatureAnalytics && check("analytics")
	sc.ModAnalytics = sc.FeatureAnalytics
	sc.ModSEO = check("seo")
	sc.ModCloudflare = check("cloudflare")
	sc.ModI18n = check("i18n")
	sc.ModBackground = check("background")
	sc.ModRBAC = check("rbac")
	sc.ModAccounts = check("accounts")
	sc.ModModeration = check("moderation")
	sc.ModComments = check("comments")
	sc.ModReactions = check("reactions")
	sc.ModNotifications = check("notifications")
	sc.ModBackups = true
	sc.ShowVerifiedBadge = sc.ShowVerifiedBadge && sc.ModModeration
	if !sc.ModBackground {
		sc.DefaultBackground = "off"
		sc.UserBgMode, sc.UserBgScene, sc.UserBgPreset, sc.UserBgSeed = "", "", "", ""
		sc.BgEventEffects = "off"
		sc.BgEnabledFXModules = ""
		return
	}
	var fxMods []string
	if sc.ModComments {
		fxMods = append(fxMods, "comments")
	}
	if sc.ModReactions {
		fxMods = append(fxMods, "reactions")
	}
	if sc.ModNotifications {
		fxMods = append(fxMods, "notifications")
	}
	if sc.ModModeration {
		fxMods = append(fxMods, "moderation")
	}
	sc.BgEnabledFXModules = strings.Join(fxMods, ",")
}

// ConstructCard bundles a Construct with its resolved icon URL and latency sparkline values.
type ConstructCard struct {
	Construct     domain.Construct
	IconURL       string
	SparkPoints   []int
	Lang          string
	ViewerUser    *domain.User
	UserCSRFToken string
}

// HeadSEO holds optional SEO, OpenGraph, Twitter, verification, and JSON-LD head tags.
type HeadSEO struct {
	FullTitle          string
	RobotsMeta         string
	ThemeColor         string
	ShowGenerator      bool
	TwitterHandle      string
	TwitterCard        string
	OGImageURL         string
	OGImageWidth       int
	OGImageHeight      int
	OGImageAlt         string
	OGLocale           string
	OGLocaleAlternates []string
	ArticlePublished   string
	ArticleModified    string
	ArticleTags        []string
	VerifyGoogle       string
	VerifyBing         string
	VerifyYandex       string
	HreflangItems      []seo.HreflangItem
	JSONLDScripts      []template.JS
}

// PageViewData is the unified template view model for public pages.
type PageViewData struct {
	SiteContext
	HeadSEO
	PageTitle       string
	PageDescription string
	OGType          string
	CanonicalURL    string
	ActiveNav       string
	IsSetupPage     bool
	CSRFToken       string
	Error           string
	Success         string

	// Home & Telemetry
	Metrics     metrics.SystemMetrics
	MemMB       float64
	RecentPosts []domain.Post
	Constructs  []domain.Construct

	// Datalogs
	Posts              []domain.Post
	ActivePost         *domain.Post
	IsPreview          bool
	AllTags            []domain.NameCount
	ActiveTag          string
	Query              string
	Breadcrumbs        []seo.BreadcrumbItem
	TranslationLinks   []PostTranslationLink
	TranslationMissing bool
	OriginalPostURL    string
	OriginalPostLang   string

	// Constructs
	ConstructCards []ConstructCard

	// Setup Form state
	Form cms.SetupInput

	// Custom Error status (404 / 410)
	ErrorStatusCode int
	ErrorHeading    string
	ErrorMessage    string
}

// AdminViewData holds view data for /_sysadmin templates.
type AdminViewData struct {
	SiteContext
	HeadSEO
	PageTitle       string
	PageDescription string
	OGType          string
	CanonicalURL    string
	ActiveNav       string
	AdminNav        string
	IsSetupPage     bool
	CSRFToken       string
	Username        string
	Error           string
	Success         string

	Metrics       metrics.SystemMetrics
	MemMB         float64
	DBSizeStr     string
	Analytics     *domain.AnalyticsSummary
	SearchTraffic *domain.SearchTrafficSummary

	Posts             []domain.Post
	EditPost          *domain.Post
	EditCoverImageURL string
	Revisions         []domain.PostRevision
	Constructs        []domain.Construct
	EditConstruct     *domain.Construct
	MediaList         []domain.Media
	Settings          map[string]string
	AllowedThemes     []string
	Themes            []cms.ThemeMeta
	OAuthProviders    []oauth.ProviderView
	Security          *SecurityCenterViewData
	Backups           *BackupAdminViewData
	TwoFactor         *TwoFactorChallengeViewData

	// Module Control & Presets UI
	ActivePreset        string
	Presets             []module.PresetDef
	ModuleStatuses      []module.ModuleStatus
	ConfirmDisable      string
	ConfirmDependents   []string
	ExtraSettingModules []DynamicSettingGroup
}

// DynamicSettingField represents an extension module setting shown on the grouped Settings page.
type DynamicSettingField struct {
	Def   module.SettingDef
	Value string
}

// DynamicSettingGroup groups non-core extension settings under their module ID.
type DynamicSettingGroup struct {
	ModuleID string
	Fields   []DynamicSettingField
}

func translateCompat(lang, key string) string {
	legacy := map[string]string{
		"identity_sub":       "home.identity_sub",
		"bio_title":          "home.bio_title",
		"bio_empty":          "home.bio_empty",
		"no_posts":           "home.no_posts",
		"no_constructs":      "home.no_constructs",
		"archive":            "datalogs.archive",
		"search_placeholder": "datalogs.search_placeholder",
		"select_entry":       "datalogs.select_entry",
		"daemons":            "constructs.daemons",
	}
	if mapped, ok := legacy[key]; ok {
		return i18n.T(lang, mapped)
	}
	return i18n.T(lang, key)
}

func buildSparklineSVG(points []int) template.HTML {
	const width = 260
	const height = 36
	if len(points) == 0 {
		// #nosec G203 -- constructed from numeric constants
		return template.HTML(fmt.Sprintf(`<svg class="sparkline-svg" viewBox="0 0 %d %d" aria-hidden="true"><line x1="0" y1="18" x2="%d" y2="18" stroke="var(--border-strong)" stroke-dasharray="4 4"/></svg>`, width, height, width))
	}

	maxVal := 1
	for _, v := range points {
		if v > maxVal {
			maxVal = v
		}
	}

	var coords []string
	n := len(points)
	for i, v := range points {
		x := 0.0
		if n > 1 {
			x = float64(i) * float64(width) / float64(n-1)
		} else {
			x = float64(width) / 2.0
		}
		norm := float64(v) / float64(maxVal)
		y := float64(height-4) - norm*float64(height-8)
		coords = append(coords, fmt.Sprintf("%.1f,%.1f", x, y))
	}

	poly := strings.Join(coords, " ")
	svg := fmt.Sprintf(`<svg class="sparkline-svg" viewBox="0 0 %d %d" preserveAspectRatio="none" aria-hidden="true"><polyline fill="none" stroke="var(--accent)" stroke-width="1.75" points="%s"/></svg>`, width, height, poly)
	return template.HTML(svg) // #nosec G203 -- constructed strictly from numeric coordinates
}

func buildTopologySVG(cards []ConstructCard) template.HTML {
	const w = 640
	const h = 210
	cx, cy := float64(w)/2, float64(h)/2

	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="topology-svg" viewBox="0 0 %d %d" role="img" aria-label="Constructs topology">`, w, h)

	n := len(cards)
	radius := 76.0
	type pt struct {
		x, y float64
		name string
		st   domain.ConstructStatus
	}
	var nodes []pt
	for i, c := range cards {
		angle := (2 * math.Pi * float64(i)) / math.Max(1, float64(n))
		nx := cx + radius*1.8*math.Cos(angle)
		ny := cy + radius*math.Sin(angle)
		nodes = append(nodes, pt{x: nx, y: ny, name: c.Construct.Name, st: c.Construct.Status})
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="var(--border-strong)" stroke-width="1.2"/>`, cx, cy, nx, ny)
	}

	// Center hub node
	fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="14" fill="var(--panel-alt)" stroke="var(--accent)" stroke-width="2"/>`, cx, cy)
	fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="middle" fill="var(--text)" font-size="10" font-family="monospace">NODE</text>`, cx, cy+26)

	for _, nd := range nodes {
		stroke := "var(--text-muted)"
		switch nd.st {
		case domain.ConstructStatusOnline:
			stroke = "var(--success)"
		case domain.ConstructStatusDegraded:
			stroke = "var(--warn)"
		case domain.ConstructStatusOffline:
			stroke = "var(--danger)"
		}
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="9" fill="var(--bg)" stroke="%s" stroke-width="2"/>`, nd.x, nd.y, stroke)
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="middle" fill="var(--text)" font-size="10" font-family="monospace">%s</text>`, nd.x, nd.y+20, html.EscapeString(nd.name))
	}

	b.WriteString(`</svg>`)
	return template.HTML(b.String()) // #nosec G203 -- SVG text values escaped with html.EscapeString
}

func formatBytes(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	const unit = 1024
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func buildAnalyticsChartSVG(series []domain.DailyPoint) template.HTML {
	const w = 560
	const h = 165
	if len(series) == 0 {
		// #nosec G203 -- constructed from numeric constants
		return template.HTML(fmt.Sprintf(`<svg class="chart-svg" viewBox="0 0 %d %d" aria-hidden="true"><text x="50%%" y="50%%" text-anchor="middle" fill="var(--text-muted)" font-size="12" font-family="monospace">NO TRAFFIC DATA YET</text></svg>`, w, h))
	}

	maxViews := int64(1)
	for _, pt := range series {
		if pt.Views > maxViews {
			maxViews = pt.Views
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="chart-svg" viewBox="0 0 %d %d" role="img" aria-label="Traffic chart">`, w, h)

	padL, padR, padT, padB := 30.0, 14.0, 14.0, 26.0
	plotW := float64(w) - padL - padR
	plotH := float64(h) - padT - padB
	fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="var(--border-strong)" stroke-width="1"/>`, padL, padT+plotH, padL+plotW, padT+plotH)

	n := len(series)
	slot := plotW / float64(n)
	barW := math.Min(28.0, math.Max(6.0, slot*0.6))

	for i, pt := range series {
		x := padL + float64(i)*slot + (slot-barW)/2
		vh := (float64(pt.Views) / float64(maxViews)) * plotH
		uh := (float64(pt.Unique) / float64(maxViews)) * plotH
		vy := padT + plotH - vh
		uy := padT + plotH - uh

		fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="2" fill="var(--accent)" opacity="0.78"><title>%s: %d views</title></rect>`,
			x, vy, barW, math.Max(2, vh), html.EscapeString(pt.Date), pt.Views)
		if pt.Unique > 0 {
			fmt.Fprintf(&b, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="2" fill="var(--success)"><title>%s: %d unique</title></rect>`,
				x+barW*0.2, uy, math.Max(2, barW*0.6), math.Max(2, uh), html.EscapeString(pt.Date), pt.Unique)
		}
		if n <= 14 || i == 0 || i == n-1 || i%3 == 0 {
			lbl := pt.Date
			if len(lbl) >= 10 {
				lbl = lbl[5:10]
			}
			fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" text-anchor="middle" fill="var(--text-muted)" font-size="9" font-family="monospace">%s</text>`,
				x+barW/2, float64(h)-8, html.EscapeString(lbl))
		}
	}

	b.WriteString(`</svg>`)
	return template.HTML(b.String()) // #nosec G203 -- constructed from numeric coordinates and escaped dates
}
