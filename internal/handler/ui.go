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
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/seo"
	"github.com/simplecms/simplecms/web"
)

// TemplateRenderer parses and renders embedded Go html/template pages and partials.
type TemplateRenderer struct {
	pages    map[string]*template.Template
	partials *template.Template
}

// NewTemplateRenderer loads all embedded templates from web.FS.
func NewTemplateRenderer() (*TemplateRenderer, error) {
	funcs := template.FuncMap{
		"join": strings.Join,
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
		"t":                 translate,
		"sparklineSVG":      buildSparklineSVG,
		"topologySVG":       buildTopologySVG,
		"analyticsChartSVG": buildAnalyticsChartSVG,
		"formatBytes":       formatBytes,
		"formatDateInput": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return ""
			}
			return t.UTC().Format("2006-01-02T15:04")
		},
		"strLen": func(s string) int {
			return len([]rune(strings.TrimSpace(s)))
		},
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

	return &TemplateRenderer{
		pages:    pages,
		partials: partialTmpl,
	}, nil
}

// RenderPage renders a full page wrapped in layout.html.
func (tr *TemplateRenderer) RenderPage(w http.ResponseWriter, status int, name string, data any) {
	tmpl, ok := tr.pages[name]
	if !ok {
		http.Error(w, "Template not found", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := tmpl.ExecuteTemplate(w, "layout", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// RenderPageWithETag renders a public GET page with a weak ETag and 304 Not Modified support.
func (tr *TemplateRenderer) RenderPageWithETag(w http.ResponseWriter, r *http.Request, status int, name string, data any) {
	tmpl, ok := tr.pages[name]
	if !ok {
		http.Error(w, "Template not found", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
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
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := tr.partials.ExecuteTemplate(w, blockName, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// SiteContext holds site-wide configuration loaded dynamically from settings.
type SiteContext struct {
	SiteName          string
	SiteDomain        string
	SiteSubtitle      string
	Lang              string
	DefaultTheme      string
	DefaultAnimations string
	DefaultBackground string
	OwnerName         string
	OwnerRole         string
	OwnerBio          string
	AvatarURL         string
	BannerURL         string
	FeatureDatalogs     bool
	FeatureConstructs   bool
	FeatureCLI          bool
	FeatureTelemetry    bool
	FeatureAnalytics    bool
	FeatureHealthchecks bool
	AdminPath           string

	TurnstileAnyEnabled bool
	TurnstileEnabled    bool
	TurnstileCLIEnabled bool
	TurnstileSiteKey    string
	TurnstileWidgetMode string
}

// LoadSiteContext loads runtime settings and resolves avatar/banner media URLs.
func LoadSiteContext(ctx context.Context, settingsRepo domain.SettingsRepository, mediaRepo domain.MediaRepository) SiteContext {
	all, _ := settingsRepo.GetAll(ctx)
	sc := SiteContext{
		SiteName:          fallbackStr(all["site_name"], "SimpleCMS"),
		SiteDomain:        all["site_domain"],
		SiteSubtitle:      all["site_subtitle"],
		Lang:              fallbackStr(all["site_lang"], "RU"),
		DefaultTheme:      fallbackStr(all["default_theme"], "gnome-dark"),
		OwnerName:         fallbackStr(all["owner_name"], "Operator"),
		OwnerRole:         all["owner_role"],
		OwnerBio:          all["owner_bio"],
		FeatureDatalogs:   all["feature_datalogs"] != "false",
		FeatureConstructs: all["feature_constructs"] != "false",
		FeatureCLI:          all["feature_cli"] != "false",
		FeatureTelemetry:    all["feature_telemetry"] != "false",
		FeatureAnalytics:    all["feature_analytics"] != "false",
		FeatureHealthchecks: all["feature_healthchecks"] != "false",
		AdminPath:           "/_sysadmin",
	}
	if !cms.IsValidTheme(sc.DefaultTheme) {
		sc.DefaultTheme = "gnome-dark"
	}
	sc.DefaultAnimations = "on"
	if strings.EqualFold(strings.TrimSpace(all["default_animations"]), "off") {
		sc.DefaultAnimations = "off"
	}
	sc.DefaultBackground = strings.ToLower(strings.TrimSpace(all["default_background"]))
	if sc.DefaultBackground != "generative" && sc.DefaultBackground != "static" && sc.DefaultBackground != "off" {
		sc.DefaultBackground = "generative"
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

	return sc
}

func fallbackStr(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// ConstructCard bundles a Construct with its resolved icon URL and latency sparkline values.
type ConstructCard struct {
	Construct   domain.Construct
	IconURL     string
	SparkPoints []int
}

// HeadSEO holds optional SEO, OpenGraph, Twitter, verification, and JSON-LD head tags.
type HeadSEO struct {
	FullTitle        string
	RobotsMeta       string
	ThemeColor       string
	ShowGenerator    bool
	TwitterHandle    string
	TwitterCard      string
	OGImageURL       string
	OGImageWidth     int
	OGImageHeight    int
	OGImageAlt       string
	OGLocale         string
	ArticlePublished string
	ArticleModified  string
	ArticleTags      []string
	VerifyGoogle     string
	VerifyBing       string
	VerifyYandex     string
	HreflangItems    []seo.HreflangItem
	JSONLDScripts    []template.JS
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
	Posts       []domain.Post
	ActivePost  *domain.Post
	AllTags     []domain.NameCount
	ActiveTag   string
	Query       string
	Breadcrumbs []seo.BreadcrumbItem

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

	Posts         []domain.Post
	EditPost      *domain.Post
	Revisions     []domain.PostRevision
	Constructs    []domain.Construct
	EditConstruct *domain.Construct
	MediaList     []domain.Media
	Settings      map[string]string
	AllowedThemes []string
}

var i18nDict = map[string]map[string]string{
	"RU": {
		"identity_sub":       "СЕТЕВОЙ УЗЕЛ",
		"bio_title":          "ОПЕРАТОР // ДАННЫЕ",
		"bio_empty":          "Описание узла ещё не заполнено.",
		"no_posts":           "Записи пока отсутствуют.",
		"no_constructs":      "Проекты пока не добавлены.",
		"archive":            "АРХИВ",
		"search_placeholder": "Поиск по заголовкам и тегам...",
		"select_entry":       "Выберите запись из списка.",
		"daemons":            "ДЕМОНЫ",
	},
	"EN": {
		"identity_sub":       "NETWORK NODE",
		"bio_title":          "OPERATOR // BRIEF",
		"bio_empty":          "Node description is not configured yet.",
		"no_posts":           "No datalog entries found.",
		"no_constructs":      "No constructs registered yet.",
		"archive":            "ARCHIVE",
		"search_placeholder": "Search titles & tags...",
		"select_entry":       "Select an entry from the list.",
		"daemons":            "DAEMONS",
	},
}

func translate(lang, key string) string {
	if m, ok := i18nDict[strings.ToUpper(lang)]; ok {
		if v, ok := m[key]; ok {
			return v
		}
	}
	if v, ok := i18nDict["EN"][key]; ok {
		return v
	}
	return key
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
