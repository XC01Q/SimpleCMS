package handler

import (
	"encoding/xml"
	"net/http"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
)

// SEOHandler serves /rss.xml, /sitemap.xml, and /robots.txt.
type SEOHandler struct {
	cfg      config.Config
	settings domain.SettingsRepository
	posts    *cms.PostService
}

// NewSEOHandler creates an SEOHandler.
func NewSEOHandler(cfg config.Config, settings domain.SettingsRepository, posts *cms.PostService) *SEOHandler {
	return &SEOHandler{
		cfg:      cfg,
		settings: settings,
		posts:    posts,
	}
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
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	PubDate     string    `xml:"pubDate"`
	Items       []rssItem `xml:"item"`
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
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	base := h.baseURL(r, sc)

	posts, _ := h.posts.List(r.Context(), domain.PostFilter{
		Status: domain.PostStatusPublished,
		Limit:  30,
	})

	items := make([]rssItem, 0, len(posts))
	for _, p := range posts {
		pub := p.CreatedAt
		if p.PublishedAt != nil {
			pub = *p.PublishedAt
		}
		link := base + "/datalogs/" + p.Slug
		desc := p.Summary
		if desc == "" {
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
		Channel: rssChannel{
			Title:       sc.SiteName,
			Link:        base + "/",
			Description: fallbackStr(sc.SiteSubtitle, sc.SiteName+" Datalogs"),
			PubDate:     time.Now().UTC().Format(time.RFC1123Z),
			Items:       items,
		},
	}

	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(feed)
}

type urlSet struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

// HandleSitemap generates sitemap.xml covering public node pages and published datalogs.
func (h *SEOHandler) HandleSitemap(w http.ResponseWriter, r *http.Request) {
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	base := h.baseURL(r, sc)

	urls := []sitemapURL{
		{Loc: base + "/"},
	}
	if sc.FeatureDatalogs {
		urls = append(urls, sitemapURL{Loc: base + "/datalogs"})
		posts, _ := h.posts.List(r.Context(), domain.PostFilter{
			Status: domain.PostStatusPublished,
			Limit:  200,
		})
		for _, p := range posts {
			urls = append(urls, sitemapURL{
				Loc:     base + "/datalogs/" + p.Slug,
				LastMod: p.UpdatedAt.UTC().Format("2006-01-02"),
			})
		}
	}
	if sc.FeatureConstructs {
		urls = append(urls, sitemapURL{Loc: base + "/constructs"})
	}

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(urlSet{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  urls,
	})
}

// HandleRobots serves robots.txt disallowing admin and setup paths.
func (h *SEOHandler) HandleRobots(w http.ResponseWriter, r *http.Request) {
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	base := strings.NewReplacer("\r", "", "\n", "").Replace(h.baseURL(r, sc))

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	body := "User-agent: *\nAllow: /\nDisallow: /_sysadmin\nDisallow: /setup\nSitemap: " + base + "/sitemap.xml\n"
	_, _ = w.Write([]byte(body)) // #nosec G705 -- text/plain robots.txt with CR/LF stripped
}
