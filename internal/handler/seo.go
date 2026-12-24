package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/seo"
)

const sitemapPageSize = 5000

// SEOHandler serves /rss.xml, /atom.xml, /sitemap.xml, /robots.txt, /llms.txt, security.txt, and IndexNow keys.
type SEOHandler struct {
	cfg        config.Config
	settings   domain.SettingsRepository
	posts      *cms.PostService
	constructs *cms.ConstructService
	media        *cms.MediaService
	adminPath    string
	adminConceal atomic.Bool
}

// NewSEOHandler creates an SEOHandler.
func NewSEOHandler(cfg config.Config, settings domain.SettingsRepository, posts *cms.PostService) *SEOHandler {
	return &SEOHandler{
		cfg:      cfg,
		settings: settings,
		posts:    posts,
	}
}

// SetExtras wires optional constructs and media services for richer sitemaps & llms.txt.
func (h *SEOHandler) SetExtras(constructs *cms.ConstructService, media *cms.MediaService) {
	h.constructs = constructs
	h.media = media
}

// SetAdminPath sets the admin route prefix excluded from robots.txt.
func (h *SEOHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetAdminConceal configures whether admin_path is concealed from /robots.txt.
func (h *SEOHandler) SetAdminConceal(conceal bool) {
	h.adminConceal.Store(conceal)
}

func (h *SEOHandler) isAdminConcealed(all map[string]string) bool {
	if h.adminConceal.Load() {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(all["admin_conceal"]), "true")
}

func (h *SEOHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func (h *SEOHandler) baseURL(r *http.Request, sc SiteContext) string {
	if strings.TrimSpace(sc.SiteDomain) != "" {
		return strings.TrimRight(sc.SiteDomain, "/")
	}
	if strings.TrimSpace(h.cfg.BaseURL) != "" {
		return strings.TrimRight(h.cfg.BaseURL, "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	AtomNS  string     `xml:"xmlns:atom,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string       `xml:"title"`
	Link          string       `xml:"link"`
	Description   string       `xml:"description"`
	LastBuildDate string       `xml:"lastBuildDate"`
	AtomLink      rssAtomLink  `xml:"atom:link"`
	Items         []rssItem    `xml:"item"`
}

type rssAtomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
}

// HandleRSS generates RSS 2.0 XML for published datalogs.
func (h *SEOHandler) HandleRSS(w http.ResponseWriter, r *http.Request) {
	all, _ := h.settings.GetAll(r.Context())
	gs := seo.LoadGlobalSettings(all)
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	base := h.baseURL(r, sc)

	posts, _ := h.posts.List(r.Context(), domain.PostFilter{
		Status: domain.PostStatusPublished,
		Limit:  50,
	})

	latest := time.Now().UTC()
	items := make([]rssItem, 0, len(posts))
	for i, p := range posts {
		pub := p.CreatedAt
		if p.PublishedAt != nil {
			pub = *p.PublishedAt
		}
		if i == 0 || p.UpdatedAt.After(latest) {
			latest = p.UpdatedAt
		}
		link := base + "/datalogs/" + p.Slug
		desc := seo.ResolveDescription(p.SEODescription, p.Excerpt, p.Summary, p.BodyMD, "")
		if gs.FeedFullContent && p.BodyHTML != "" {
			desc = p.BodyHTML
		}
		items = append(items, rssItem{
			Title:       p.Title,
			Link:        link,
			GUID:        link,
			PubDate:     pub.UTC().Format(time.RFC1123Z),
			Description: desc,
		})
	}

	feed := rssFeed{
		Version: "2.0",
		AtomNS:  "http://www.w3.org/2005/Atom",
		Channel: rssChannel{
			Title:         sc.SiteName,
			Link:          base + "/",
			Description:   fallbackStr(gs.DefaultDescription, fallbackStr(sc.SiteSubtitle, sc.SiteName+" Datalogs")),
			LastBuildDate: latest.UTC().Format(time.RFC1123Z),
			AtomLink: rssAtomLink{
				Href: base + "/rss.xml",
				Rel:  "self",
				Type: "application/rss+xml",
			},
			Items: items,
		},
	}

	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(feed)
}

type atomFeed struct {
	XMLName xml.Name    `xml:"feed"`
	Xmlns   string      `xml:"xmlns,attr"`
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Updated string      `xml:"updated"`
	Links   []atomLink  `xml:"link"`
	Author  atomAuthor  `xml:"author"`
	Entries []atomEntry `xml:"entry"`
}

type atomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr,omitempty"`
	Type string `xml:"type,attr,omitempty"`
}

type atomAuthor struct {
	Name string `xml:"name"`
}

type atomEntry struct {
	Title   string      `xml:"title"`
	ID      string      `xml:"id"`
	Link    atomLink    `xml:"link"`
	Updated string      `xml:"updated"`
	Summary string      `xml:"summary,omitempty"`
	Content *atomBody   `xml:"content,omitempty"`
}

type atomBody struct {
	Type string `xml:"type,attr"`
	Body string `xml:",chardata"`
}

// HandleAtom generates an Atom 1.0 XML feed for published datalogs.
func (h *SEOHandler) HandleAtom(w http.ResponseWriter, r *http.Request) {
	all, _ := h.settings.GetAll(r.Context())
	gs := seo.LoadGlobalSettings(all)
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	base := h.baseURL(r, sc)

	posts, _ := h.posts.List(r.Context(), domain.PostFilter{
		Status: domain.PostStatusPublished,
		Limit:  50,
	})

	latest := time.Now().UTC()
	entries := make([]atomEntry, 0, len(posts))
	for i, p := range posts {
		if i == 0 || p.UpdatedAt.After(latest) {
			latest = p.UpdatedAt
		}
		link := base + "/datalogs/" + p.Slug
		summary := seo.ResolveDescription(p.SEODescription, p.Excerpt, p.Summary, p.BodyMD, "")
		ent := atomEntry{
			Title:   p.Title,
			ID:      link,
			Link:    atomLink{Href: link, Rel: "alternate"},
			Updated: p.UpdatedAt.UTC().Format(time.RFC3339),
			Summary: summary,
		}
		if gs.FeedFullContent && p.BodyHTML != "" {
			ent.Content = &atomBody{Type: "html", Body: p.BodyHTML}
		}
		entries = append(entries, ent)
	}

	feed := atomFeed{
		Xmlns:   "http://www.w3.org/2005/Atom",
		Title:   sc.SiteName,
		ID:      base + "/",
		Updated: latest.UTC().Format(time.RFC3339),
		Links: []atomLink{
			{Href: base + "/atom.xml", Rel: "self", Type: "application/atom+xml"},
			{Href: base + "/", Rel: "alternate", Type: "text/html"},
		},
		Author:  atomAuthor{Name: sc.OwnerName},
		Entries: entries,
	}

	w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(feed)
}

type urlSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	ImageNS string       `xml:"xmlns:image,attr,omitempty"`
	XHTMLNS string       `xml:"xmlns:xhtml,attr,omitempty"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string        `xml:"loc"`
	LastMod string        `xml:"lastmod,omitempty"`
	Image   *sitemapImage `xml:"image:image,omitempty"`
	Links   []sitemapAlt  `xml:"xhtml:link,omitempty"`
}

type sitemapAlt struct {
	Rel      string `xml:"rel,attr"`
	Hreflang string `xml:"hreflang,attr"`
	Href     string `xml:"href,attr"`
}

type sitemapImage struct {
	Loc   string `xml:"image:loc"`
	Title string `xml:"image:title,omitempty"`
}

type sitemapIndex struct {
	XMLName  xml.Name           `xml:"sitemapindex"`
	Xmlns    string             `xml:"xmlns,attr"`
	Sitemaps []sitemapIndexItem `xml:"sitemap"`
}

type sitemapIndexItem struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

func (h *SEOHandler) collectSitemapURLs(r *http.Request) ([]sitemapURL, time.Time, bool) {
	all, _ := h.settings.GetAll(r.Context())
	gs := seo.LoadGlobalSettings(all)
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	if !gs.IndexSite {
		return nil, time.Now().UTC(), false
	}

	base := h.baseURL(r, sc)
	latest := time.Time{}

	staticAlts := func(rawPath string) []sitemapAlt {
		alts := make([]sitemapAlt, 0, len(i18n.SupportedLanguages)+1)
		for _, opt := range i18n.SupportedLanguages {
			alts = append(alts, sitemapAlt{
				Rel:      "alternate",
				Hreflang: opt.Code,
				Href:     base + LangPath(opt.Code, sc.SiteLang, rawPath),
			})
		}
		alts = append(alts, sitemapAlt{
			Rel:      "alternate",
			Hreflang: "x-default",
			Href:     base + LangPath(sc.SiteLang, sc.SiteLang, rawPath),
		})
		return alts
	}

	urls := []sitemapURL{{Loc: base + "/", Links: staticAlts("/")}}
	for _, opt := range i18n.SupportedLanguages {
		if opt.Code == sc.SiteLang {
			continue
		}
		urls = append(urls, sitemapURL{
			Loc:   base + LangPath(opt.Code, sc.SiteLang, "/"),
			Links: staticAlts("/"),
		})
	}

	if sc.FeatureDatalogs && h.posts != nil {
		urls = append(urls, sitemapURL{Loc: base + "/datalogs", Links: staticAlts("/datalogs")})
		for _, opt := range i18n.SupportedLanguages {
			if opt.Code == sc.SiteLang {
				continue
			}
			urls = append(urls, sitemapURL{
				Loc:   base + LangPath(opt.Code, sc.SiteLang, "/datalogs"),
				Links: staticAlts("/datalogs"),
			})
		}

		posts, _ := h.posts.List(r.Context(), domain.PostFilter{
			Status: domain.PostStatusPublished,
			Limit:  50000,
		})
		groups := make(map[string][]domain.Post)
		for _, p := range posts {
			if !p.NoIndex && p.TranslationGroup != "" {
				groups[p.TranslationGroup] = append(groups[p.TranslationGroup], p)
			}
		}

		for _, p := range posts {
			if p.NoIndex {
				continue
			}
			if p.UpdatedAt.After(latest) {
				latest = p.UpdatedAt
			}
			postLang := i18n.NormalizeLang(fallbackStr(p.Lang, sc.SiteLang))
			loc := base + LangPath(postLang, sc.SiteLang, "/datalogs/"+p.Slug)
			u := sitemapURL{
				Loc:     loc,
				LastMod: p.UpdatedAt.UTC().Format(time.RFC3339),
			}
			if grp := groups[p.TranslationGroup]; len(grp) > 0 {
				var xlinks []sitemapAlt
				var defaultHref string
				for _, tr := range grp {
					tl := i18n.NormalizeLang(fallbackStr(tr.Lang, sc.SiteLang))
					th := base + LangPath(tl, sc.SiteLang, "/datalogs/"+tr.Slug)
					xlinks = append(xlinks, sitemapAlt{Rel: "alternate", Hreflang: tl, Href: th})
					if tl == sc.SiteLang || defaultHref == "" {
						defaultHref = th
					}
				}
				xlinks = append(xlinks, sitemapAlt{Rel: "alternate", Hreflang: "x-default", Href: defaultHref})
				u.Links = xlinks
			} else {
				u.Links = []sitemapAlt{
					{Rel: "alternate", Hreflang: postLang, Href: loc},
					{Rel: "alternate", Hreflang: "x-default", Href: loc},
				}
			}
			if p.OGImageID != "" && h.media != nil {
				if m, err := h.media.GetByID(r.Context(), p.OGImageID); err == nil {
					u.Image = &sitemapImage{
						Loc:   base + "/media/" + m.StoredName,
						Title: p.Title,
					}
				}
			}
			urls = append(urls, u)
			if len(urls) >= 50000 {
				break
			}
		}
	}

	if sc.FeatureConstructs && len(urls) < 50000 {
		urls = append(urls, sitemapURL{Loc: base + "/constructs", Links: staticAlts("/constructs")})
		for _, opt := range i18n.SupportedLanguages {
			if opt.Code == sc.SiteLang || len(urls) >= 50000 {
				continue
			}
			urls = append(urls, sitemapURL{
				Loc:   base + LangPath(opt.Code, sc.SiteLang, "/constructs"),
				Links: staticAlts("/constructs"),
			})
		}
	}

	if latest.IsZero() {
		latest = time.Now().UTC()
	}
	return urls, latest, true
}

// HandleSitemap serves sitemap.xml (or sitemapindex when URLs > 5000) with ETag/Last-Modified.
func (h *SEOHandler) HandleSitemap(w http.ResponseWriter, r *http.Request) {
	urls, latest, indexable := h.collectSitemapURLs(r)
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	base := h.baseURL(r, sc)

	var out []byte
	if !indexable {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		out, _ = xml.Marshal(urlSet{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9"})
	} else if len(urls) > sitemapPageSize {
		pages := (len(urls) + sitemapPageSize - 1) / sitemapPageSize
		items := make([]sitemapIndexItem, 0, pages)
		lm := latest.UTC().Format(time.RFC3339)
		for i := 1; i <= pages; i++ {
			items = append(items, sitemapIndexItem{
				Loc:     fmt.Sprintf("%s/sitemap-%d.xml", base, i),
				LastMod: lm,
			})
		}
		out, _ = xml.Marshal(sitemapIndex{
			Xmlns:    "http://www.sitemaps.org/schemas/sitemap/0.9",
			Sitemaps: items,
		})
	} else {
		out, _ = xml.Marshal(urlSet{
			Xmlns:   "http://www.sitemaps.org/schemas/sitemap/0.9",
			ImageNS: "http://www.google.com/schemas/sitemap-image/1.1",
			XHTMLNS: "http://www.w3.org/1999/xhtml",
			URLs:    urls,
		})
	}

	writeCachedXML(w, r, append([]byte(xml.Header), out...), latest)
}

// ServeSitemapPagePath handles GET /sitemap-{page}.xml requests matched from catch-all routing.
func (h *SEOHandler) ServeSitemapPagePath(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := r.URL.Path
	if !strings.HasPrefix(p, "/sitemap-") || !strings.HasSuffix(p, ".xml") {
		return false
	}
	numStr := strings.TrimSuffix(strings.TrimPrefix(p, "/sitemap-"), ".xml")
	page, err := strconv.Atoi(numStr)
	if err != nil || page < 1 {
		http.NotFound(w, r)
		return true
	}
	h.serveSitemapPageNumber(w, r, page)
	return true
}

// HandleSitemapPage serves paginated sitemap-{page}.xml chunks when > 5000 URLs exist.
func (h *SEOHandler) HandleSitemapPage(w http.ResponseWriter, r *http.Request) {
	page, err := strconv.Atoi(r.PathValue("page"))
	if err != nil || page < 1 {
		http.NotFound(w, r)
		return
	}
	h.serveSitemapPageNumber(w, r, page)
}

func (h *SEOHandler) serveSitemapPageNumber(w http.ResponseWriter, r *http.Request, page int) {
	urls, latest, indexable := h.collectSitemapURLs(r)
	if !indexable {
		http.NotFound(w, r)
		return
	}
	start := (page - 1) * sitemapPageSize
	if start >= len(urls) {
		http.NotFound(w, r)
		return
	}
	end := start + sitemapPageSize
	if end > len(urls) {
		end = len(urls)
	}
	out, _ := xml.Marshal(urlSet{
		Xmlns:   "http://www.sitemaps.org/schemas/sitemap/0.9",
		ImageNS: "http://www.google.com/schemas/sitemap-image/1.1",
		XHTMLNS: "http://www.w3.org/1999/xhtml",
		URLs:    urls[start:end],
	})
	writeCachedXML(w, r, append([]byte(xml.Header), out...), latest)
}

func writeCachedXML(w http.ResponseWriter, r *http.Request, payload []byte, lastMod time.Time) {
	sum := sha256.Sum256(payload)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("ETag", etag)
	w.Header().Set("Last-Modified", lastMod.UTC().Format(http.TimeFormat))
	w.Header().Set("Cache-Control", "public, max-age=300")
	if strings.Contains(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(payload) // #nosec G705 -- encoded XML document
}

// BuildRobotsBody builds dynamic robots.txt content for both HTTP serving and admin preview.
func (h *SEOHandler) BuildRobotsBody(r *http.Request) (string, bool) {
	all, _ := h.settings.GetAll(r.Context())
	gs := seo.LoadGlobalSettings(all)
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	base := strings.NewReplacer("\r", "", "\n", "").Replace(h.baseURL(r, sc))

	if !gs.IndexSite {
		return "User-agent: *\nDisallow: /\n", false
	}

	var b strings.Builder
	b.WriteString("User-agent: *\n")
	b.WriteString("Allow: /\n")
	if !h.isAdminConcealed(all) {
		b.WriteString("Disallow: " + h.adminBase() + "\n")
	}
	b.WriteString("Disallow: /setup\n")
	b.WriteString("Disallow: /api/\n")
	b.WriteString("Disallow: /metrics\n")
	if gs.RobotsExtra != "" {
		for _, line := range strings.Split(strings.ReplaceAll(gs.RobotsExtra, "\r", ""), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				b.WriteString(line)
				b.WriteByte('\n')
			}
		}
	}
	fmt.Fprintf(&b, "Sitemap: %s/sitemap.xml\n", base)
	return b.String(), true
}

// HandleRobots serves dynamic robots.txt.
func (h *SEOHandler) HandleRobots(w http.ResponseWriter, r *http.Request) {
	body, indexable := h.BuildRobotsBody(r)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	if !indexable {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	_, _ = w.Write([]byte(body)) // #nosec G705 -- text/plain robots.txt with CR stripped
}

// HandleSecurityTxt serves /.well-known/security.txt when seo_security_contact is configured.
func (h *SEOHandler) HandleSecurityTxt(w http.ResponseWriter, r *http.Request) {
	all, _ := h.settings.GetAll(r.Context())
	gs := seo.LoadGlobalSettings(all)
	contact := strings.NewReplacer("\r", "", "\n", "").Replace(gs.SecurityContact)
	if contact == "" {
		http.NotFound(w, r)
		return
	}
	expires := time.Now().UTC().AddDate(1, 0, 0).Format(time.RFC3339)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	body := fmt.Sprintf("Contact: %s\nExpires: %s\nPreferred-Languages: ru, en\n", contact, expires)
	_, _ = w.Write([]byte(body)) // #nosec G705 -- plain text RFC 9116 security.txt
}

// HandleLLMsTxt serves /llms.txt when seo_llms_txt_enabled == "true".
func (h *SEOHandler) HandleLLMsTxt(w http.ResponseWriter, r *http.Request) {
	all, _ := h.settings.GetAll(r.Context())
	gs := seo.LoadGlobalSettings(all)
	if !gs.LLMsTxtEnabled {
		http.NotFound(w, r)
		return
	}
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	base := h.baseURL(r, sc)

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", sc.SiteName)
	if gs.DefaultDescription != "" {
		fmt.Fprintf(&b, "> %s\n\n", gs.DefaultDescription)
	} else if sc.SiteSubtitle != "" {
		fmt.Fprintf(&b, "> %s\n\n", sc.SiteSubtitle)
	}
	if sc.FeatureDatalogs && h.posts != nil {
		b.WriteString("## Datalogs\n\n")
		posts, _ := h.posts.List(r.Context(), domain.PostFilter{
			Status: domain.PostStatusPublished,
			Limit:  30,
		})
		for _, p := range posts {
			if p.NoIndex {
				continue
			}
			desc := seo.ResolveDescription(p.SEODescription, p.Excerpt, p.Summary, p.BodyMD, "")
			fmt.Fprintf(&b, "- [%s](%s/datalogs/%s): %s\n", p.Title, base, p.Slug, desc)
		}
		b.WriteByte('\n')
	}
	if sc.FeatureConstructs && h.constructs != nil {
		b.WriteString("## Constructs\n\n")
		list, _ := h.constructs.ListPublic(r.Context())
		for _, c := range list {
			if c.NoIndex {
				continue
			}
			fmt.Fprintf(&b, "- **%s**: %s\n", c.Name, c.Description)
		}
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write([]byte(b.String())) // #nosec G705 -- plain text llms.txt
}

// ServeIndexNowKey serves /{key}.txt if the path matches the active IndexNow key; returns true if handled.
func (h *SEOHandler) ServeIndexNowKey(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	all, _ := h.settings.GetAll(r.Context())
	gs := seo.LoadGlobalSettings(all)
	if gs.IndexNowKey == "" {
		return false
	}
	if r.URL.Path != "/"+gs.IndexNowKey+".txt" {
		return false
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(gs.IndexNowKey)) // #nosec G705 -- plain text IndexNow verification key
	return true
}
