package seo

import (
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// GlobalSettings holds site-wide SEO settings stored in the settings table.
type GlobalSettings struct {
	TitleTemplate      string
	DefaultDescription string
	DefaultOGImageID   string
	TwitterHandle      string
	VerifyGoogle       string
	VerifyBing         string
	VerifyYandex       string
	RobotsExtra        string
	IndexSite          bool
	IndexNowKey        string
	LLMsTxtEnabled     bool
	SecurityContact    string
	ShowGenerator      bool
	FeedFullContent    bool
	MediaNoIndex       bool
}

// DefaultGlobalSettings returns safe defaults for a fresh SimpleCMS node.
func DefaultGlobalSettings() GlobalSettings {
	return GlobalSettings{
		TitleTemplate: "%title% — %site%",
		IndexSite:     true,
		ShowGenerator: false,
	}
}

// LoadGlobalSettings parses SEO global settings from a settings map.
func LoadGlobalSettings(all map[string]string) GlobalSettings {
	gs := DefaultGlobalSettings()
	if v := strings.TrimSpace(all["seo_title_template"]); v != "" {
		gs.TitleTemplate = v
	}
	gs.DefaultDescription = strings.TrimSpace(all["seo_default_description"])
	gs.DefaultOGImageID = strings.TrimSpace(all["seo_default_og_image_id"])
	gs.TwitterHandle = strings.TrimSpace(all["seo_twitter_handle"])
	gs.VerifyGoogle = strings.TrimSpace(all["seo_verify_google"])
	gs.VerifyBing = strings.TrimSpace(all["seo_verify_bing"])
	gs.VerifyYandex = strings.TrimSpace(all["seo_verify_yandex"])
	gs.RobotsExtra = strings.TrimSpace(all["seo_robots_extra"])
	if all["seo_index_site"] == "false" {
		gs.IndexSite = false
	}
	gs.IndexNowKey = strings.TrimSpace(all["seo_indexnow_key"])
	gs.LLMsTxtEnabled = all["seo_llms_txt_enabled"] == "true"
	gs.SecurityContact = strings.TrimSpace(all["seo_security_contact"])
	if all["seo_show_generator"] == "true" {
		gs.ShowGenerator = true
	}
	gs.FeedFullContent = all["seo_feed_full_content"] == "true"
	gs.MediaNoIndex = all["seo_media_noindex"] == "true"
	return gs
}

var (
	reCodeFence  = regexp.MustCompile("(?s)```.*?```")
	reInlineCode = regexp.MustCompile("`([^`]*)`")
	reImage      = regexp.MustCompile(`!\[([^\]]*)\]\([^)]+\)`)
	reLink       = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	reHTMLTag    = regexp.MustCompile(`<[^>]+>`)
	reHeading    = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	reMarkdown   = regexp.MustCompile(`[*_~>]+`)
	reSpaces     = regexp.MustCompile(`\s+`)
)

// StripMarkdown removes Markdown syntax and HTML tags, returning clean plain prose.
func StripMarkdown(md string) string {
	s := reCodeFence.ReplaceAllString(md, " ")
	s = reImage.ReplaceAllString(s, " $1 ")
	s = reLink.ReplaceAllString(s, "$1")
	s = reInlineCode.ReplaceAllString(s, "$1")
	s = reHTMLTag.ReplaceAllString(s, " ")
	s = reHeading.ReplaceAllString(s, "")
	s = reMarkdown.ReplaceAllString(s, "")
	s = reSpaces.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

// TruncateMeta trims text on a word boundary to at most maxRunes runes.
func TruncateMeta(s string, maxRunes int) string {
	s = strings.TrimSpace(reSpaces.ReplaceAllString(s, " "))
	if maxRunes <= 0 {
		maxRunes = 155
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	cut := runes[:maxRunes-1]
	// Try to break at last whitespace to avoid cutting words in half
	for i := len(cut) - 1; i > maxRunes/2; i-- {
		if cut[i] == ' ' {
			cut = cut[:i]
			break
		}
	}
	return strings.TrimSpace(string(cut)) + "…"
}

// ResolveTitle formats the final <title> according to seo_title -> postTitle -> siteName and template.
func ResolveTitle(seoTitle, pageTitle, siteName, tmpl string) string {
	t := strings.TrimSpace(seoTitle)
	if t == "" {
		t = strings.TrimSpace(pageTitle)
	}
	if t == "" {
		return strings.TrimSpace(siteName)
	}
	if strings.TrimSpace(tmpl) == "" {
		tmpl = "%title% — %site%"
	}
	out := strings.ReplaceAll(tmpl, "%title%", t)
	out = strings.ReplaceAll(out, "%site%", strings.TrimSpace(siteName))
	return strings.TrimSpace(out)
}

// ResolveDescription resolves description in priority: seo_description -> excerpt/summary -> stripped Markdown -> global default.
func ResolveDescription(seoDesc, excerpt, summary, bodyMD, globalDefault string) string {
	for _, candidate := range []string{seoDesc, excerpt, summary} {
		clean := strings.TrimSpace(StripMarkdown(candidate))
		if clean != "" {
			return TruncateMeta(clean, 160)
		}
	}
	if plain := StripMarkdown(bodyMD); plain != "" {
		return TruncateMeta(plain, 155)
	}
	return TruncateMeta(globalDefault, 160)
}

var trackingParams = map[string]bool{
	"fbclid": true,
	"gclid":  true,
	"yclid":  true,
	"mc_cid": true,
	"mc_eid": true,
	"ref":    true,
}

// BuildCanonicalURL constructs an absolute canonical URL from baseURL and path, stripping tracking query params.
func BuildCanonicalURL(baseURL, rawPathWithQuery string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "http://localhost:8080"
	}
	u, err := url.Parse(rawPathWithQuery)
	if err != nil {
		return base + "/"
	}
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "utm_") || trackingParams[lk] {
			q.Del(k)
		}
	}
	path := u.Path
	if path == "" {
		path = "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if encoded := q.Encode(); encoded != "" {
		return base + path + "?" + encoded
	}
	return base + path
}

// ValidateSafeURL restricts canonical_url and redirect targets to relative paths (/...)
// or http(s) URLs matching the site's own host (preventing open redirect and javascript: injection).
func ValidateSafeURL(raw, baseURL string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if strings.ContainsAny(raw, "\\\r\n") {
		return errUnsafeURL("invalid control characters or backslash in URL")
	}
	if strings.HasPrefix(raw, "//") {
		return errUnsafeURL("protocol-relative URLs are disallowed")
	}
	if strings.HasPrefix(raw, "/") {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return errUnsafeURL("invalid URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errUnsafeURL("only http, https, or relative paths are allowed")
	}
	if parsed.Host == "" {
		return errUnsafeURL("missing host")
	}
	if strings.TrimSpace(baseURL) == "" {
		return errUnsafeURL("external URLs are disallowed when base URL is unset")
	}
	if baseParsed, bErr := url.Parse(baseURL); bErr != nil || baseParsed.Host == "" || !strings.EqualFold(parsed.Host, baseParsed.Host) {
		return errUnsafeURL("external hosts are not permitted (open-redirect protection)")
	}
	return nil
}

type errUnsafeURL string

func (e errUnsafeURL) Error() string { return string(e) }

// HreflangItem represents a <link rel="alternate" hreflang="..."> tag.
type HreflangItem struct {
	Lang string
	Href string
}

// ThemeColorHex returns the browser <meta name="theme-color"> hex value matching a SimpleCMS theme.
func ThemeColorHex(theme string) string {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "blueprint-cyan":
		return "#071626"
	case "gits-phosphor":
		return "#08110c"
	case "dedsec-crimson":
		return "#110a0d"
	case "night-city":
		return "#120e1c"
	default:
		return "#1e1e20"
	}
}
