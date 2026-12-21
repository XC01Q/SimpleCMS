package handler

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/seo"
)

// SEOAdminViewData holds view state for /_sysadmin/seo.
type SEOAdminViewData struct {
	AdminViewData

	GS               seo.GlobalSettings
	Audit            seo.AuditReport
	Redirects        []domain.Redirect
	NotFoundList     []domain.NotFoundEntry
	IndexNowLogs     []domain.IndexNowLog
	RobotsPreview    string
	BaseURL          string
	CFTokenConnected bool
	SiteURLCount     int
}

// SEOAdminHandler manages /_sysadmin/seo control center, redirects, 404 monitor, IndexNow, and snippet previews.
type SEOAdminHandler struct {
	renderer    *TemplateRenderer
	settings    domain.SettingsRepository
	posts       *cms.PostService
	constructs  *cms.ConstructService
	media       *cms.MediaService
	audit       domain.AuditRepository
	redirects   *seo.RedirectService
	notFound    domain.NotFoundRepository
	indexNow    *seo.IndexNowService
	indexNowLog domain.IndexNowRepository
	seoPublic   *SEOHandler
	cfHandler   *CloudflareHandler
	adminPath   string
	modCheck    func(string) bool
}

// NewSEOAdminHandler creates a SEOAdminHandler.
func NewSEOAdminHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	posts *cms.PostService,
	constructs *cms.ConstructService,
	media *cms.MediaService,
	audit domain.AuditRepository,
	redirects *seo.RedirectService,
	notFound domain.NotFoundRepository,
	indexNow *seo.IndexNowService,
	indexNowLog domain.IndexNowRepository,
	seoPublic *SEOHandler,
	cfHandler *CloudflareHandler,
) *SEOAdminHandler {
	return &SEOAdminHandler{
		renderer:    renderer,
		settings:    settings,
		posts:       posts,
		constructs:  constructs,
		media:       media,
		audit:       audit,
		redirects:   redirects,
		notFound:    notFound,
		indexNow:    indexNow,
		indexNowLog: indexNowLog,
		seoPublic:   seoPublic,
		cfHandler:   cfHandler,
	}
}

func (h *SEOAdminHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches the module enablement callback for admin nav rendering.
func (h *SEOAdminHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

func (h *SEOAdminHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func (h *SEOAdminHandler) actor(r *http.Request) string {
	if _, u := currentSession(r); u != nil && u.Username != "" {
		return u.Username
	}
	return "admin"
}

func (h *SEOAdminHandler) recordAudit(ctx context.Context, actor, action, target, status, detail string) {
	if h.audit == nil {
		return
	}
	_ = h.audit.Record(ctx, &domain.AuditEntry{
		Actor:  actor,
		Action: action,
		Target: target,
		Status: status,
		Detail: detail,
	})
}

func (h *SEOAdminHandler) buildViewData(r *http.Request) SEOAdminViewData {
	ctx := r.Context()
	sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", true)
	sc.AdminPath = h.adminBase()
	ApplyModuleChecker(&sc, h.modCheck)
	all, _ := h.settings.GetAll(ctx)
	gs := seo.LoadGlobalSettings(all)

	sess, user := currentSession(r)
	sc.CurrentUser = user
	var csrfTok, username string
	if sess != nil {
		csrfTok = sess.CSRFToken
	}
	if user != nil {
		username = user.Username
	}

	var posts []domain.Post
	if h.posts != nil {
		posts, _ = h.posts.List(ctx, domain.PostFilter{Limit: 500})
	}
	var constructs []domain.Construct
	if h.constructs != nil {
		constructs, _ = h.constructs.List(ctx)
	}
	var mediaList []domain.Media
	if h.media != nil {
		mediaList, _ = h.media.List(ctx)
	}
	var redirects []domain.Redirect
	if h.redirects != nil {
		redirects, _ = h.redirects.List(ctx)
	}
	var notFounds []domain.NotFoundEntry
	if h.notFound != nil {
		notFounds, _ = h.notFound.ListTop(ctx, 100)
	}
	var inLogs []domain.IndexNowLog
	if h.indexNowLog != nil {
		inLogs, _ = h.indexNowLog.ListRecent(ctx, 20)
	}

	robotsPreview := ""
	if h.seoPublic != nil {
		robotsPreview, _ = h.seoPublic.BuildRobotsBody(r)
	}

	cfConnected := false
	if h.cfHandler != nil {
		cfConnected = h.cfHandler.IsTokenConnected(ctx)
	}

	urlCount := 3
	for _, p := range posts {
		if p.Status == domain.PostStatusPublished && !p.NoIndex {
			urlCount++
		}
	}

	vd := SEOAdminViewData{
		AdminViewData: AdminViewData{
			SiteContext:   sc,
			HeadSEO:       HeadSEO{RobotsMeta: "noindex, nofollow"},
			PageTitle:     "03 // SEO_CONTROL",
			ActiveNav:     "admin",
			AdminNav:      "seo",
			CSRFToken:     csrfTok,
			Username:      username,
			MediaList:     mediaList,
			AllowedThemes: cms.AllowedThemes,
		},
		GS:               gs,
		Audit:            rewriteAuditAdminPath(seo.RunAudit(posts, constructs, gs.DefaultOGImageID), h.adminBase()),
		Redirects:        redirects,
		NotFoundList:     notFounds,
		IndexNowLogs:     inLogs,
		RobotsPreview:    robotsPreview,
		BaseURL:          resolveBaseURL(r, sc.SiteDomain),
		CFTokenConnected: cfConnected,
		SiteURLCount:     urlCount,
	}

	if msg := r.URL.Query().Get("ok"); msg != "" {
		vd.Success = msg
	}
	return vd
}

// HandlePage renders GET /_sysadmin/seo.
func (h *SEOAdminHandler) HandlePage(w http.ResponseWriter, r *http.Request) {
	vd := h.buildViewData(r)
	h.renderer.RenderPage(w, http.StatusOK, "admin_seo.html", vd)
}

func containsRootDisallow(robotsExtra string) bool {
	for _, rawLine := range strings.Split(strings.ReplaceAll(robotsExtra, "\r", ""), "\n") {
		line := strings.TrimSpace(rawLine)
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if strings.EqualFold(line, "disallow: /") || strings.EqualFold(line, "disallow:/") {
			return true
		}
	}
	return false
}

// HandleSettingsSave persists global SEO preferences (POST /_sysadmin/seo/settings).
func (h *SEOAdminHandler) HandleSettingsSave(w http.ResponseWriter, r *http.Request) {
	robotsExtra := strings.TrimSpace(r.FormValue("seo_robots_extra"))
	if containsRootDisallow(robotsExtra) && r.FormValue("confirm_disallow_root") != "true" {
		vd := h.buildViewData(r)
		vd.Error = "Safety guard: robots_extra contains 'Disallow: /', which blocks all search engines. Check the confirmation box to proceed."
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_seo.html", vd)
		return
	}

	indexSite := "false"
	if r.FormValue("seo_index_site") == "true" {
		indexSite = "true"
	}
	llmsEnabled := "false"
	if r.FormValue("seo_llms_txt_enabled") == "true" {
		llmsEnabled = "true"
	}
	showGen := "false"
	if r.FormValue("seo_show_generator") == "true" {
		showGen = "true"
	}
	feedFull := "false"
	if r.FormValue("seo_feed_full_content") == "true" {
		feedFull = "true"
	}
	mediaNoIndex := "false"
	if r.FormValue("seo_media_noindex") == "true" {
		mediaNoIndex = "true"
	}

	indexNowKey := strings.TrimSpace(r.FormValue("seo_indexnow_key"))
	if r.FormValue("generate_indexnow_key") == "true" {
		if gen, err := seo.GenerateIndexNowKey(); err == nil {
			indexNowKey = gen
		}
	}

	updates := map[string]string{
		"seo_title_template":      strings.TrimSpace(r.FormValue("seo_title_template")),
		"seo_default_description": strings.TrimSpace(r.FormValue("seo_default_description")),
		"seo_default_og_image_id": strings.TrimSpace(r.FormValue("seo_default_og_image_id")),
		"seo_twitter_handle":      strings.TrimSpace(r.FormValue("seo_twitter_handle")),
		"seo_robots_extra":        robotsExtra,
		"seo_index_site":          indexSite,
		"seo_llms_txt_enabled":    llmsEnabled,
		"seo_security_contact":    strings.TrimSpace(r.FormValue("seo_security_contact")),
		"seo_show_generator":      showGen,
		"seo_feed_full_content":   feedFull,
		"seo_media_noindex":       mediaNoIndex,
		"seo_indexnow_key":        indexNowKey,
	}
	if err := h.settings.SetMany(r.Context(), updates); err != nil {
		vd := h.buildViewData(r)
		vd.Error = "Failed to save SEO settings: " + err.Error()
		h.renderer.RenderPage(w, http.StatusInternalServerError, "admin_seo.html", vd)
		return
	}

	h.recordAudit(r.Context(), h.actor(r), "seo_settings_update", "seo", "ok", "index_site="+indexSite)
	http.Redirect(w, r, h.adminBase()+"/seo?ok=SEO+settings+saved.#tab-settings", http.StatusSeeOther)
}

// HandleVerifySave saves search engine verification meta tag codes (POST /_sysadmin/seo/verify).
func (h *SEOAdminHandler) HandleVerifySave(w http.ResponseWriter, r *http.Request) {
	updates := map[string]string{
		"seo_verify_google": strings.TrimSpace(r.FormValue("seo_verify_google")),
		"seo_verify_bing":   strings.TrimSpace(r.FormValue("seo_verify_bing")),
		"seo_verify_yandex": strings.TrimSpace(r.FormValue("seo_verify_yandex")),
	}
	if err := h.settings.SetMany(r.Context(), updates); err != nil {
		vd := h.buildViewData(r)
		vd.Error = "Failed to save verification codes: " + err.Error()
		h.renderer.RenderPage(w, http.StatusInternalServerError, "admin_seo.html", vd)
		return
	}
	h.recordAudit(r.Context(), h.actor(r), "seo_verify_update", "seo", "ok", "updated verification tags")
	http.Redirect(w, r, h.adminBase()+"/seo?ok=Verification+codes+saved.#tab-verify", http.StatusSeeOther)
}

// HandleRedirectSave adds or updates a 301/302/410 redirect rule (POST /_sysadmin/seo/redirects/save).
func (h *SEOAdminHandler) HandleRedirectSave(w http.ResponseWriter, r *http.Request) {
	if h.redirects == nil {
		http.Error(w, "Redirect service unavailable", http.StatusInternalServerError)
		return
	}
	fromPath := strings.TrimSpace(r.FormValue("from_path"))
	toURL := strings.TrimSpace(r.FormValue("to_url"))
	code, err := strconv.Atoi(strings.TrimSpace(r.FormValue("code")))
	if err != nil {
		code = http.StatusMovedPermanently
	}

	if err := h.redirects.Upsert(r.Context(), fromPath, toURL, code); err != nil {
		vd := h.buildViewData(r)
		vd.Error = "Redirect rejected: " + err.Error()
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_seo.html", vd)
		return
	}
	if h.notFound != nil {
		_ = h.notFound.DeleteByPath(r.Context(), fromPath)
	}
	h.recordAudit(r.Context(), h.actor(r), "seo_redirect_upsert", fromPath, "ok", fmt.Sprintf("%d -> %s", code, toURL))
	http.Redirect(w, r, h.adminBase()+"/seo?ok=Redirect+rule+saved.#tab-redirects", http.StatusSeeOther)
}

// HandleRedirectDelete removes a redirect rule (POST /_sysadmin/seo/redirects/{id}/delete).
func (h *SEOAdminHandler) HandleRedirectDelete(w http.ResponseWriter, r *http.Request) {
	if h.redirects == nil {
		http.Error(w, "Redirect service unavailable", http.StatusInternalServerError)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	if err := h.redirects.Delete(r.Context(), id); err != nil {
		http.Error(w, "Failed to delete redirect", http.StatusInternalServerError)
		return
	}
	h.recordAudit(r.Context(), h.actor(r), "seo_redirect_delete", strconv.FormatInt(id, 10), "ok", "deleted")
	http.Redirect(w, r, h.adminBase()+"/seo?ok=Redirect+deleted.#tab-redirects", http.StatusSeeOther)
}

// HandleRedirectsExport exports redirects as CSV (GET /_sysadmin/seo/redirects/export).
func (h *SEOAdminHandler) HandleRedirectsExport(w http.ResponseWriter, r *http.Request) {
	if h.redirects == nil {
		http.Error(w, "Redirect service unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="redirects.csv"`)
	if err := h.redirects.ExportCSV(r.Context(), w); err != nil {
		http.Error(w, "Export failed", http.StatusInternalServerError)
	}
}

// HandleRedirectsImport imports redirects from an uploaded CSV file or pasted CSV text.
func (h *SEOAdminHandler) HandleRedirectsImport(w http.ResponseWriter, r *http.Request) {
	if h.redirects == nil {
		http.Error(w, "Redirect service unavailable", http.StatusInternalServerError)
		return
	}
	var src io.Reader
	if f, _, err := r.FormFile("csv_file"); err == nil {
		defer f.Close()
		src = io.LimitReader(f, 1<<20)
	} else {
		src = strings.NewReader(r.FormValue("csv_text"))
	}

	imported, err := h.redirects.ImportCSV(r.Context(), src)
	vd := h.buildViewData(r)
	if err != nil {
		h.recordAudit(r.Context(), h.actor(r), "seo_redirect_import", "csv", "error", fmt.Sprintf("imported=%d err=%v", imported, err))
		vd.Error = fmt.Sprintf("Imported %d rule(s); error: %v", imported, err)
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_seo.html", vd)
		return
	}
	h.recordAudit(r.Context(), h.actor(r), "seo_redirect_import", "csv", "ok", fmt.Sprintf("imported=%d", imported))
	http.Redirect(w, r, h.adminBase()+"/seo?ok=Redirects+imported.#tab-redirects", http.StatusSeeOther)
}

// HandleNotFoundDismiss removes a single path from 404 monitor.
func (h *SEOAdminHandler) HandleNotFoundDismiss(w http.ResponseWriter, r *http.Request) {
	if h.notFound != nil {
		p := strings.TrimSpace(r.FormValue("path"))
		if p != "" {
			_ = h.notFound.DeleteByPath(r.Context(), p)
			h.recordAudit(r.Context(), h.actor(r), "seo_404_dismiss", p, "ok", "dismissed")
		}
	}
	http.Redirect(w, r, h.adminBase()+"/seo?ok=404+entry+removed.#tab-404", http.StatusSeeOther)
}

// HandleNotFoundClear clears tracked 404 entries.
func (h *SEOAdminHandler) HandleNotFoundClear(w http.ResponseWriter, r *http.Request) {
	if h.notFound != nil {
		entries, _ := h.notFound.ListTop(r.Context(), 1000)
		for _, e := range entries {
			_ = h.notFound.DeleteByPath(r.Context(), e.Path)
		}
		h.recordAudit(r.Context(), h.actor(r), "seo_404_clear", "all", "ok", fmt.Sprintf("cleared %d entries", len(entries)))
	}
	http.Redirect(w, r, h.adminBase()+"/seo?ok=404+monitor+cleared.#tab-404", http.StatusSeeOther)
}

// HandleIndexNowPing submits all published non-noindex URLs immediately to IndexNow.
func (h *SEOAdminHandler) HandleIndexNowPing(w http.ResponseWriter, r *http.Request) {
	if h.indexNow == nil {
		http.Error(w, "IndexNow service unavailable", http.StatusInternalServerError)
		return
	}
	all, _ := h.settings.GetAll(r.Context())
	base := resolveBaseURL(r, all["site_domain"])
	urls := []string{
		base + "/",
		base + "/datalogs",
		base + "/constructs",
	}
	if h.posts != nil {
		posts, _ := h.posts.List(r.Context(), domain.PostFilter{Status: domain.PostStatusPublished, Limit: 500})
		for _, p := range posts {
			if !p.NoIndex {
				urls = append(urls, base+"/datalogs/"+p.Slug)
			}
		}
	}

	statusCode, err := h.indexNow.SubmitNow(r.Context(), urls)
	if err != nil {
		vd := h.buildViewData(r)
		vd.Error = "IndexNow ping failed: " + err.Error()
		h.recordAudit(r.Context(), h.actor(r), "seo_indexnow_ping", "api.indexnow.org", "error", err.Error())
		h.renderer.RenderPage(w, http.StatusBadGateway, "admin_seo.html", vd)
		return
	}
	h.recordAudit(r.Context(), h.actor(r), "seo_indexnow_ping", "api.indexnow.org", "ok", fmt.Sprintf("urls=%d status=%d", len(urls), statusCode))
	http.Redirect(w, r, h.adminBase()+"/seo?ok=IndexNow+ping+submitted.#tab-sitemap", http.StatusSeeOther)
}

// HandleCFPurge purges URLs from Cloudflare CDN cache when a CF token is connected.
func (h *SEOAdminHandler) HandleCFPurge(w http.ResponseWriter, r *http.Request) {
	if h.cfHandler == nil || !h.cfHandler.IsTokenConnected(r.Context()) {
		vd := h.buildViewData(r)
		vd.Error = "Cloudflare API token is not connected."
		h.renderer.RenderPage(w, http.StatusBadRequest, "admin_seo.html", vd)
		return
	}
	all, _ := h.settings.GetAll(r.Context())
	base := resolveBaseURL(r, all["site_domain"])

	var urls []string
	if r.FormValue("purge_scope") == "core" {
		urls = []string{
			base + "/",
			base + "/datalogs",
			base + "/constructs",
			base + "/sitemap.xml",
			base + "/rss.xml",
			base + "/atom.xml",
			base + "/robots.txt",
		}
	} else {
		for _, line := range strings.Split(strings.ReplaceAll(r.FormValue("urls"), "\r", ""), "\n") {
			u := strings.TrimSpace(line)
			if u == "" {
				continue
			}
			if strings.HasPrefix(u, "/") {
				u = base + u
			}
			urls = append(urls, u)
		}
	}

	if len(urls) == 0 {
		vd := h.buildViewData(r)
		vd.Error = "Provide at least one path or URL to purge."
		h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "admin_seo.html", vd)
		return
	}

	if err := h.cfHandler.PurgeURLs(r.Context(), urls); err != nil {
		vd := h.buildViewData(r)
		vd.Error = "Cloudflare cache purge failed: " + err.Error()
		h.recordAudit(r.Context(), h.actor(r), "seo_cf_purge", "cloudflare", "error", err.Error())
		h.renderer.RenderPage(w, http.StatusBadGateway, "admin_seo.html", vd)
		return
	}
	h.recordAudit(r.Context(), h.actor(r), "seo_cf_purge", "cloudflare", "ok", fmt.Sprintf("purged=%d", len(urls)))
	http.Redirect(w, r, h.adminBase()+"/seo?ok=Cloudflare+cache+purged.#tab-cloudflare", http.StatusSeeOther)
}

func rewriteAuditAdminPath(rep seo.AuditReport, adminBase string) seo.AuditReport {
	if adminBase == "/_sysadmin" || adminBase == "" {
		return rep
	}
	for i := range rep.Issues {
		if strings.HasPrefix(rep.Issues[i].EditURL, "/_sysadmin") {
			rep.Issues[i].EditURL = adminBase + strings.TrimPrefix(rep.Issues[i].EditURL, "/_sysadmin")
		}
	}
	for i := range rep.PriorityFixes {
		if strings.HasPrefix(rep.PriorityFixes[i].EditURL, "/_sysadmin") {
			rep.PriorityFixes[i].EditURL = adminBase + strings.TrimPrefix(rep.PriorityFixes[i].EditURL, "/_sysadmin")
		}
	}
	return rep
}

// HandlePreview renders live Google/Twitter/Telegram snippet preview HTML partial for HTMX post editor.
func (h *SEOAdminHandler) HandlePreview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", true)
	sc.AdminPath = h.adminBase()
	ApplyModuleChecker(&sc, h.modCheck)
	all, _ := h.settings.GetAll(ctx)
	gs := seo.LoadGlobalSettings(all)
	base := resolveBaseURL(r, sc.SiteDomain)

	title := strings.TrimSpace(r.FormValue("title"))
	seoTitle := strings.TrimSpace(r.FormValue("seo_title"))
	slug := strings.TrimSpace(r.FormValue("slug"))
	if slug == "" {
		slug = "draft-slug"
	}
	seoDesc := strings.TrimSpace(r.FormValue("seo_description"))
	excerpt := strings.TrimSpace(r.FormValue("excerpt"))
	summary := strings.TrimSpace(r.FormValue("summary"))
	bodyMD := r.FormValue("body_md")
	canonicalOv := strings.TrimSpace(r.FormValue("canonical_url"))
	ogID := strings.TrimSpace(r.FormValue("og_image_id"))

	canonical := base + "/datalogs/" + slug
	if canonicalOv != "" && seo.ValidateSafeURL(canonicalOv, base) == nil {
		if strings.HasPrefix(canonicalOv, "/") {
			canonical = base + canonicalOv
		} else {
			canonical = canonicalOv
		}
	}

	ogURL := base + "/og/" + slug + ".png"
	if ogID != "" && h.media != nil {
		if m, err := h.media.GetByID(ctx, ogID); err == nil {
			ogURL = base + "/media/" + m.StoredName
		}
	}

	data := PageViewData{
		SiteContext: sc,
		HeadSEO: HeadSEO{
			FullTitle:   seo.ResolveTitle(seoTitle, title, sc.SiteName, gs.TitleTemplate),
			OGImageURL:  ogURL,
			TwitterCard: "summary_large_image",
		},
		PageDescription: seo.ResolveDescription(seoDesc, excerpt, summary, bodyMD, gs.DefaultDescription),
		CanonicalURL:    canonical,
	}
	h.renderer.RenderPartial(w, http.StatusOK, "seo_preview", data)
}
