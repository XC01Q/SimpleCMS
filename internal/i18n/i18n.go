package i18n

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/simplecms/simplecms/web"
	"golang.org/x/text/language"
)

// LangOption describes a supported interface/content language.
type LangOption struct {
	Code       string
	NativeName string
	OGLocale   string
}

// SupportedLanguages lists all 7 supported SimpleCMS languages in deterministic UI order.
var SupportedLanguages = []LangOption{
	{Code: "en", NativeName: "English", OGLocale: "en_US"},
	{Code: "ru", NativeName: "Русский", OGLocale: "ru_RU"},
	{Code: "fr", NativeName: "Français", OGLocale: "fr_FR"},
	{Code: "es", NativeName: "Español", OGLocale: "es_ES"},
	{Code: "de", NativeName: "Deutsch", OGLocale: "de_DE"},
	{Code: "uk", NativeName: "Українська", OGLocale: "uk_UA"},
	{Code: "ja", NativeName: "日本語", OGLocale: "ja_JP"},
}

var (
	supportedSet     = map[string]LangOption{}
	supportedMatcher language.Matcher
	supportedTags    []language.Tag
	catalogOnce      sync.Once
	catalogMu        sync.RWMutex
	catalogData      map[string]map[string]string
	catalogErr       error
)

func init() {
	for _, opt := range SupportedLanguages {
		supportedSet[opt.Code] = opt
		tag, err := language.Parse(opt.Code)
		if err == nil {
			supportedTags = append(supportedTags, tag)
		}
	}
	supportedMatcher = language.NewMatcher(supportedTags)
}

func loadCatalog() {
	catalogOnce.Do(func() {
		catalogData = make(map[string]map[string]string, len(SupportedLanguages))
		for _, opt := range SupportedLanguages {
			raw, err := fs.ReadFile(web.FS, "locales/"+opt.Code+".json")
			if err != nil {
				catalogErr = fmt.Errorf("read locale %s: %w", opt.Code, err)
				return
			}
			var m map[string]string
			if err := json.Unmarshal(raw, &m); err != nil {
				catalogErr = fmt.Errorf("parse locale %s: %w", opt.Code, err)
				return
			}
			catalogData[opt.Code] = m
		}
	})
}

// IsSupported reports whether raw maps to one of the 7 supported languages.
func IsSupported(raw string) bool {
	code := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexAny(code, "-_"); idx > 0 {
		code = code[:idx]
	}
	_, ok := supportedSet[code]
	return ok
}

// NormalizeLang normalizes codes such as "RU", "uk-UA", or "ja_JP" to a supported code, defaulting to "en".
func NormalizeLang(raw string) string {
	code := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexAny(code, "-_"); idx > 0 {
		code = code[:idx]
	}
	if _, ok := supportedSet[code]; ok {
		return code
	}
	return "en"
}

// NativeName returns the autonym of a language (e.g. "日本語", "Українська").
func NativeName(code string) string {
	norm := NormalizeLang(code)
	return supportedSet[norm].NativeName
}

// OGLocale returns the OpenGraph locale string (e.g. "ja_JP") for a language code.
func OGLocale(code string) string {
	norm := NormalizeLang(code)
	return supportedSet[norm].OGLocale
}

// AlternateOGLocales returns all other OpenGraph locales besides active.
func AlternateOGLocales(active string) []string {
	norm := NormalizeLang(active)
	out := make([]string, 0, len(SupportedLanguages)-1)
	for _, opt := range SupportedLanguages {
		if opt.Code != norm {
			out = append(out, opt.OGLocale)
		}
	}
	return out
}

// RegisterFS merges module-provided locale JSON files (<lang>.json or locales/<lang>.json) into the catalog.
func RegisterFS(fsys fs.FS) error {
	if fsys == nil {
		return nil
	}
	loadCatalog()
	if catalogErr != nil {
		return catalogErr
	}

	catalogMu.Lock()
	defer catalogMu.Unlock()
	for _, opt := range SupportedLanguages {
		var raw []byte
		var err error
		for _, candidate := range []string{"locales/" + opt.Code + ".json", opt.Code + ".json"} {
			if b, readErr := fs.ReadFile(fsys, candidate); readErr == nil {
				raw = b
				err = nil
				break
			} else {
				err = readErr
			}
		}
		if len(raw) == 0 {
			if err != nil {
				continue
			}
			continue
		}
		var m map[string]string
		if err := json.Unmarshal(raw, &m); err != nil {
			return fmt.Errorf("parse module locale %s: %w", opt.Code, err)
		}
		if catalogData[opt.Code] == nil {
			catalogData[opt.Code] = make(map[string]string, len(m))
		}
		for k, v := range m {
			if _, exists := catalogData[opt.Code][k]; !exists {
				catalogData[opt.Code][k] = v
			}
		}
	}
	return nil
}

// LookupRaw returns the raw dictionary template for testing or inspection.
func LookupRaw(lang, key string) (string, bool) {
	loadCatalog()
	if catalogErr != nil {
		return "", false
	}
	catalogMu.RLock()
	defer catalogMu.RUnlock()
	norm := NormalizeLang(lang)
	if m, ok := catalogData[norm]; ok {
		if v, exists := m[key]; exists && v != "" {
			return v, true
		}
	}
	if m, ok := catalogData["en"]; ok {
		if v, exists := m[key]; exists && v != "" {
			return v, true
		}
	}
	return "", false
}

// Keys returns sorted keys for a given locale code.
func Keys(lang string) ([]string, error) {
	loadCatalog()
	if catalogErr != nil {
		return nil, catalogErr
	}
	catalogMu.RLock()
	defer catalogMu.RUnlock()
	norm := NormalizeLang(lang)
	m := catalogData[norm]
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys, nil
}

// T translates key into lang, substituting {name} placeholders from alternating key/value pairs.
func T(lang, key string, kv ...any) string {
	val, ok := LookupRaw(lang, key)
	if !ok {
		return key
	}
	return interpolate(val, kv...)
}

// PluralCategory computes the CLDR plural form ("one", "few", "many", "other") for lang and n.
func PluralCategory(lang string, n int) string {
	norm := NormalizeLang(lang)
	if n < 0 {
		n = -n
	}
	switch norm {
	case "ja":
		return "other"
	case "ru", "uk":
		m10, m100 := n%10, n%100
		if m10 == 1 && m100 != 11 {
			return "one"
		}
		if m10 >= 2 && m10 <= 4 && (m100 < 12 || m100 > 14) {
			return "few"
		}
		return "many"
	case "fr":
		if n == 0 || n == 1 {
			return "one"
		}
		return "other"
	default:
		if n == 1 {
			return "one"
		}
		return "other"
	}
}

// Tn translates a pluralized key family (prefix + "." + category) and populates {count}.
func Tn(lang, keyPrefix string, count int, kv ...any) string {
	cat := PluralCategory(lang, count)
	allArgs := make([]any, 0, len(kv)+2)
	allArgs = append(allArgs, "count", FormatNumber(lang, int64(count)))
	allArgs = append(allArgs, kv...)

	if v, ok := LookupRaw(lang, keyPrefix+"."+cat); ok {
		return interpolate(v, allArgs...)
	}
	if v, ok := LookupRaw(lang, keyPrefix+".other"); ok {
		return interpolate(v, allArgs...)
	}
	return T(lang, keyPrefix, allArgs...)
}

func interpolate(tmpl string, kv ...any) string {
	if len(kv) < 2 {
		return tmpl
	}
	out := tmpl
	for i := 0; i+1 < len(kv); i += 2 {
		k := fmt.Sprint(kv[i])
		v := fmt.Sprint(kv[i+1])
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	return out
}

// ForJS returns localized client-side UI strings as a compact map safe to JSON-marshal.
func ForJS(lang string) map[string]string {
	loadCatalog()
	keys := []string{
		"js.anim_disabled",
		"js.anim_enabled",
		"js.bg_label_gen",
		"js.bg_label_off",
		"js.bg_label_static",
		"js.boot_ok",
		"js.conn_error",
		"js.theme_toast",
		"hud.anim_on",
		"hud.anim_off",
		"comments.replying_to",
		"bg.panel_title",
		"bg.mode.scene",
		"bg.mode.rotate",
		"bg.mode.static",
		"bg.mode.off",
		"bg.scene.calabi-yau",
		"bg.scene.clifford-attractor",
		"bg.scene.lorenz",
		"bg.scene.flow-field",
		"bg.scene.torus-knot",
		"bg.scene.superformula",
		"bg.scene.lissajous-ribbons",
		"bg.scene.domain-coloring",
		"bg.scene.mandelbrot-julia",
		"bg.scene.wave-interference",
		"bg.scene.rose-spirograph",
		"bg.scene.de-jong",
		"bg.scene.aizawa",
		"bg.scene.pcb-growth",
		"bg.preset.quintic",
		"bg.preset.cubic_wire",
		"bg.preset.sextic_lattice",
		"bg.preset.filament",
		"bg.preset.nebula",
		"bg.preset.crest",
		"bg.preset.classical",
		"bg.preset.tight_orbit",
		"bg.preset.drift_points",
		"bg.preset.curl_stream",
		"bg.preset.ion_mesh",
		"bg.preset.micro_swarm",
		"bg.preset.trefoil",
		"bg.preset.cinquefoil",
		"bg.preset.solenoid",
		"bg.preset.star_shell",
		"bg.preset.coral_torus",
		"bg.preset.hyper_petal",
		"bg.preset.harmonic_3_2",
		"bg.preset.braid_5_4",
		"bg.preset.phase_weave",
		"bg.preset.quintic_roots",
		"bg.preset.mobius_poles",
		"bg.preset.essential_wave",
		"bg.preset.dendrite_orbit",
		"bg.preset.seahorse_julia",
		"bg.preset.douady_rabbit",
		"bg.preset.ripple_tank",
		"bg.preset.standing_lattice",
		"bg.preset.sonar_pulse",
		"bg.preset.maurer_rose",
		"bg.preset.epicycloid_bloom",
		"bg.preset.lissajous_spiro",
		"bg.preset.silk_caustic",
		"bg.preset.crystal_fold",
		"bg.preset.aurora_web",
		"bg.preset.torus_plume",
		"bg.preset.polar_vortex",
		"bg.preset.halo_drift",
		"bg.preset.bus_matrix",
		"bg.preset.signal_pulse",
		"bg.preset.trace_minimal",
		"bg.label.mode",
		"bg.label.scene",
		"bg.label.render_mode",
		"bg.label.blend_mode",
		"bg.label.speed",
		"bg.label.morph",
		"bg.label.opacity",
		"bg.label.bloom",
		"bg.label.autorotate",
		"bg.label.accel",
		"bg.label.event_effects",
		"bg.btn.random",
		"bg.btn.share",
		"bg.btn.copied",
	}
	res := make(map[string]string, len(keys))
	for _, k := range keys {
		res[k] = T(lang, k)
	}
	return res
}

// ForJSJSON marshals ForJS(lang) cleanly for an inert <script type="application/json"> tag.
func ForJSJSON(lang string) string {
	b, err := json.Marshal(ForJS(lang))
	if err != nil {
		return "{}"
	}
	return string(b)
}

// MatchAcceptLanguage matches the best supported language from an HTTP Accept-Language header.
func MatchAcceptLanguage(header string) (string, bool) {
	if strings.TrimSpace(header) == "" {
		return "", false
	}
	tags, _, err := language.ParseAcceptLanguage(header)
	if err != nil || len(tags) == 0 {
		return "", false
	}
	_, idx, conf := supportedMatcher.Match(tags...)
	if conf == language.No || idx < 0 || idx >= len(SupportedLanguages) {
		return "", false
	}
	return SupportedLanguages[idx].Code, true
}

// ResolveLang determines the active UI language: cookie "lang" -> siteDefault -> Accept-Language -> "en".
func ResolveLang(r *http.Request, siteDefault string) string {
	if r != nil {
		if q := strings.TrimSpace(r.URL.Query().Get("lang")); IsSupported(q) {
			return NormalizeLang(q)
		}
		if c, err := r.Cookie("lang"); err == nil && IsSupported(c.Value) {
			return NormalizeLang(c.Value)
		}
	}
	if strings.TrimSpace(siteDefault) != "" && IsSupported(siteDefault) {
		return NormalizeLang(siteDefault)
	}
	if r != nil {
		if matched, ok := MatchAcceptLanguage(r.Header.Get("Accept-Language")); ok {
			return matched
		}
	}
	return "en"
}

// IsBot identifies search engine crawlers and preview fetchers so they are never auto-redirected by Accept-Language.
func IsBot(ua string) bool {
	u := strings.ToLower(strings.TrimSpace(ua))
	if u == "" {
		return false
	}
	signatures := []string{
		"googlebot", "bingbot", "yandex", "baiduspider", "duckduckbot",
		"slurp", "applebot", "facebookexternalhit", "twitterbot",
		"linkedinbot", "telegrambot", "discordbot", "whatsapp",
		"bot/", "crawler", "spider", "headless", "curl/", "wget/",
	}
	for _, s := range signatures {
		if strings.Contains(u, s) {
			return true
		}
	}
	return false
}
