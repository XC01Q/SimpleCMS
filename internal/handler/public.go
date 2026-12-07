package handler

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/turnstile"
)

// PublicHandler serves public pages (/, /datalogs, /constructs, /media/*).
type PublicHandler struct {
	renderer   *TemplateRenderer
	settings   domain.SettingsRepository
	posts      *cms.PostService
	constructs *cms.ConstructService
	media      *cms.MediaService
	metrics    *metrics.Collector
	turnstile  *turnstile.Service
}

// NewPublicHandler creates a PublicHandler.
func NewPublicHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	posts *cms.PostService,
	constructs *cms.ConstructService,
	media *cms.MediaService,
	collector *metrics.Collector,
	ts *turnstile.Service,
) *PublicHandler {
	return &PublicHandler{
		renderer:   renderer,
		settings:   settings,
		posts:      posts,
		constructs: constructs,
		media:      media,
		metrics:    collector,
		turnstile:  ts,
	}
}

func (h *PublicHandler) siteContext(r *http.Request) SiteContext {
	var mediaRepo domain.MediaRepository
	if h.media != nil {
		// LoadSiteContext uses mediaRepo only if passed; let's pass nil or wrap via GetByID?
		// Wait: PublicHandler can hold mediaRepo directly or resolve via MediaService.GetByID!
	}
	_ = mediaRepo
	sc := LoadSiteContext(r.Context(), h.settings, nil)
	if h.turnstile != nil {
		cliTS := h.turnstile.PublicConfig(r.Context(), "cli")
		sc.TurnstileAnyEnabled = h.turnstile.IsAnyEnabled(r.Context())
		sc.TurnstileCLIEnabled = cliTS.Enabled
		sc.TurnstileSiteKey = cliTS.SiteKey
		sc.TurnstileWidgetMode = cliTS.WidgetMode
	}
	if h.media != nil {
		all, _ := h.settings.GetAll(r.Context())
		if id := all["owner_avatar_id"]; id != "" {
			if m, err := h.media.GetByID(r.Context(), id); err == nil {
				if m.DitheredName != "" {
					sc.AvatarURL = "/media/" + m.DitheredName
				} else {
					sc.AvatarURL = "/media/" + m.StoredName
				}
			}
		}
		if id := all["owner_banner_id"]; id != "" {
			if m, err := h.media.GetByID(r.Context(), id); err == nil {
				sc.BannerURL = "/media/" + m.StoredName
			}
		}
	}
	return sc
}

// HandleHome renders 00 // IDENT_NODE (GET /).
func (h *PublicHandler) HandleHome(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	sc := h.siteContext(r)
	var snap metrics.SystemMetrics
	if h.metrics != nil {
		snap = h.metrics.Snapshot(r.Context())
	}

	var recentPosts []domain.Post
	if sc.FeatureDatalogs && h.posts != nil {
		recentPosts, _ = h.posts.List(r.Context(), domain.PostFilter{
			Status: domain.PostStatusPublished,
			Limit:  5,
		})
	}

	var constructs []domain.Construct
	if sc.FeatureConstructs && h.constructs != nil {
		constructs, _ = h.constructs.List(r.Context())
		if len(constructs) > 4 {
			constructs = constructs[:4]
		}
	}

	data := PageViewData{
		SiteContext:     sc,
		PageTitle:       "00 // IDENT_NODE",
		PageDescription: sc.SiteSubtitle,
		CanonicalURL:    strings.TrimRight(sc.SiteDomain, "/") + "/",
		ActiveNav:       "node",
		Metrics:         snap,
		MemMB:           float64(snap.MemAllocBytes) / (1024 * 1024),
		RecentPosts:     recentPosts,
		Constructs:      constructs,
	}
	h.renderer.RenderPage(w, http.StatusOK, "home.html", data)
}

// HandleDatalogs renders 01 // DATALOGS archive or HTMX search/filter partial.
func (h *PublicHandler) HandleDatalogs(w http.ResponseWriter, r *http.Request) {
	sc := h.siteContext(r)
	if !sc.FeatureDatalogs {
		http.NotFound(w, r)
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))

	posts, err := h.posts.List(r.Context(), domain.PostFilter{
		Status: domain.PostStatusPublished,
		Tag:    tag,
		Query:  q,
		Limit:  50,
	})
	if err != nil {
		http.Error(w, "Failed to load datalogs", http.StatusInternalServerError)
		return
	}

	var activePost *domain.Post
	if len(posts) > 0 {
		activePost = &posts[0]
	}

	tags, _ := h.posts.ListAllTags(r.Context())

	data := PageViewData{
		SiteContext:     sc,
		PageTitle:       "01 // DATALOGS",
		PageDescription: "Technical datalogs and notes",
		CanonicalURL:    strings.TrimRight(sc.SiteDomain, "/") + "/datalogs",
		ActiveNav:       "datalogs",
		Posts:           posts,
		ActivePost:      activePost,
		AllTags:         tags,
		ActiveTag:       tag,
		Query:           q,
	}

	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "datalog-list-container" {
		h.renderer.RenderPartial(w, http.StatusOK, "datalog_list", data)
		return
	}

	h.renderer.RenderPage(w, http.StatusOK, "datalogs.html", data)
}

// HandleDatalogDetail renders a specific published datalog entry or its HTMX article partial.
func (h *PublicHandler) HandleDatalogDetail(w http.ResponseWriter, r *http.Request) {
	sc := h.siteContext(r)
	if !sc.FeatureDatalogs {
		http.NotFound(w, r)
		return
	}

	slug := r.PathValue("slug")
	post, err := h.posts.GetBySlug(r.Context(), slug)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "Failed to load datalog", http.StatusInternalServerError)
		return
	}
	if post.Status != domain.PostStatusPublished {
		http.NotFound(w, r)
		return
	}

	data := PageViewData{
		SiteContext:     sc,
		PageTitle:       post.Title,
		PageDescription: post.Summary,
		OGType:          "article",
		CanonicalURL:    strings.TrimRight(sc.SiteDomain, "/") + "/datalogs/" + post.Slug,
		ActiveNav:       "datalogs",
		ActivePost:      post,
	}

	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "datalog-article-container" {
		h.renderer.RenderPartial(w, http.StatusOK, "datalog_article", data)
		return
	}

	posts, _ := h.posts.List(r.Context(), domain.PostFilter{
		Status: domain.PostStatusPublished,
		Limit:  50,
	})
	tags, _ := h.posts.ListAllTags(r.Context())
	data.Posts = posts
	data.AllTags = tags

	h.renderer.RenderPage(w, http.StatusOK, "datalogs.html", data)
}

// HandleConstructs renders 02 // CONSTRUCTS with SVG sparklines and topology graph.
func (h *PublicHandler) HandleConstructs(w http.ResponseWriter, r *http.Request) {
	sc := h.siteContext(r)
	if !sc.FeatureConstructs {
		http.NotFound(w, r)
		return
	}

	list, err := h.constructs.List(r.Context())
	if err != nil {
		http.Error(w, "Failed to load constructs", http.StatusInternalServerError)
		return
	}

	cards := make([]ConstructCard, 0, len(list))
	for _, c := range list {
		var iconURL string
		if c.IconMediaID != nil && *c.IconMediaID != "" && h.media != nil {
			if m, err := h.media.GetByID(r.Context(), *c.IconMediaID); err == nil {
				if m.DitheredName != "" {
					iconURL = "/media/" + m.DitheredName
				} else {
					iconURL = "/media/" + m.StoredName
				}
			}
		}
		checks, _ := h.constructs.ListHealthChecks(r.Context(), c.ID, 24)
		pts := make([]int, 0, len(checks))
		for _, chk := range checks {
			pts = append(pts, chk.LatencyMS)
		}
		cards = append(cards, ConstructCard{
			Construct:   c,
			IconURL:     iconURL,
			SparkPoints: pts,
		})
	}

	data := PageViewData{
		SiteContext:     sc,
		PageTitle:       "02 // CONSTRUCTS",
		PageDescription: "Active constructs, projects and daemons",
		CanonicalURL:    strings.TrimRight(sc.SiteDomain, "/") + "/constructs",
		ActiveNav:       "constructs",
		ConstructCards:  cards,
	}
	h.renderer.RenderPage(w, http.StatusOK, "constructs.html", data)
}

// HandleMedia serves stored uploaded media files safely without path traversal.
func (h *PublicHandler) HandleMedia(w http.ResponseWriter, r *http.Request) {
	if h.media == nil {
		http.NotFound(w, r)
		return
	}
	filename := r.PathValue("filename")
	clean := filepath.Base(filename)
	if clean == "." || clean == ".." || clean == "" || clean != filename {
		http.NotFound(w, r)
		return
	}
	fsys := os.DirFS(h.media.MediaDir())
	if _, err := fs.Stat(fsys, clean); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFileFS(w, r, fsys, clean)
}

// HandleFavicon serves a minimal embedded SVG icon to avoid 404 browser noise.
func (h *PublicHandler) HandleFavicon(w http.ResponseWriter, r *http.Request) {
	const icon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="6" fill="#161618"/><rect x="3" y="3" width="26" height="26" rx="4" fill="none" stroke="#3584e4" stroke-width="2"/><path d="M8 21l6-10 4 6 6-8" fill="none" stroke="#2ec27e" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/></svg>`
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write([]byte(icon))
}
