package handler

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/metrics"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/seo"
	"github.com/simplecms/simplecms/internal/turnstile"
)

// PublicHandler serves public pages (/, /datalogs, /constructs, /media/*, /og/*.png).
type PublicHandler struct {
	renderer     *TemplateRenderer
	settings     domain.SettingsRepository
	posts        *cms.PostService
	constructs   *cms.ConstructService
	media        *cms.MediaService
	metrics      *metrics.Collector
	turnstile    *turnstile.Service
	ogGen        *seo.OGGenerator
	notFound     *seo.NotFoundTracker
	seoH         *SEOHandler
	userFn       func(*http.Request) *domain.User
	userSessFn   func(*http.Request) (*domain.UserSession, *domain.User)
	adminSessFn  func(*http.Request) (*domain.Session, *domain.User)
	adminPanelFn func(context.Context, *domain.User) bool
	adminAuth    *auth.Manager
	authorizer   domain.Authorizer
	bgPrefs      domain.BackgroundPrefsRepository
	adminPath    string
	modCheck     func(string) bool
}

// SetCurrentUserResolver attaches a callback to resolve the active end-user account for HUD navigation.
func (h *PublicHandler) SetCurrentUserResolver(fn func(*http.Request) *domain.User) {
	h.userFn = fn
}

// SetUserSessionResolver attaches a callback to resolve end-user session and CSRF token for public report forms.
func (h *PublicHandler) SetUserSessionResolver(fn func(*http.Request) (*domain.UserSession, *domain.User)) {
	h.userSessFn = fn
}

// SetAdminSessionResolver attaches a callback to resolve authenticated admin panel sessions.
func (h *PublicHandler) SetAdminSessionResolver(fn func(*http.Request) (*domain.Session, *domain.User)) {
	h.adminSessFn = fn
}

// SetAdminPanelChecker attaches a callback checking whether a user is authorized to access the admin panel.
func (h *PublicHandler) SetAdminPanelChecker(fn func(context.Context, *domain.User) bool) {
	h.adminPanelFn = fn
}

// SetModerationAuth wires admin session & RBAC authorizer for authenticated ?preview=1 checks.
func (h *PublicHandler) SetModerationAuth(adminAuth *auth.Manager, authz domain.Authorizer) {
	h.adminAuth = adminAuth
	h.authorizer = authz
}

// SetBackgroundPrefs attaches per-user background preference storage.
func (h *PublicHandler) SetBackgroundPrefs(repo domain.BackgroundPrefsRepository) {
	h.bgPrefs = repo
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

// SetSEO attaches optional OG image generator, 404 tracker, and SEO handler (for IndexNow key serving).
func (h *PublicHandler) SetSEO(ogGen *seo.OGGenerator, notFound *seo.NotFoundTracker, seoH *SEOHandler) {
	h.ogGen = ogGen
	h.notFound = notFound
	h.seoH = seoH
}

// SetAdminPath sets the admin route prefix rendered in layout navigation.
func (h *PublicHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches the module enablement callback to filter nav and HUD items.
func (h *PublicHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

func (h *PublicHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

func (h *PublicHandler) siteContextWithSettings(r *http.Request) (SiteContext, seo.GlobalSettings) {
	all, _ := h.settings.GetAll(r.Context())
	forcedLang, _, _ := StripLangPrefix(r.URL.Path)
	sc := LoadSiteContextForRequest(r.Context(), r, h.settings, nil, forcedLang, false)
	sc.AdminPath = h.adminBase()
	ApplyModuleChecker(&sc, h.modCheck)
	if h.userSessFn != nil && sc.ModAccounts {
		if us, u := h.userSessFn(r); u != nil {
			sc.CurrentUser = u
			if us != nil {
				sc.UserCSRFToken = us.CSRFToken
			}
		}
	} else if h.userFn != nil && sc.ModAccounts {
		sc.CurrentUser = h.userFn(r)
	}
	sc.applyAppearance(r.Context(), sc.CurrentUser, h.bgPrefs)
	if h.turnstile != nil {
		cliTS := h.turnstile.PublicConfig(r.Context(), "cli")
		sc.TurnstileAnyEnabled = h.turnstile.IsAnyEnabled(r.Context())
		sc.TurnstileCLIEnabled = cliTS.Enabled
		sc.TurnstileSiteKey = cliTS.SiteKey
		sc.TurnstileWidgetMode = cliTS.WidgetMode
	}
	if h.media != nil {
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
	return sc, seo.LoadGlobalSettings(all)
}

func resolveBaseURL(r *http.Request, domainSetting string) string {
	if b := strings.TrimRight(strings.TrimSpace(domainSetting), "/"); b != "" {
		return b
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	if r.Host != "" {
		return scheme + "://" + r.Host
	}
	return "http://localhost:8080"
}

func (h *PublicHandler) mediaURLByID(r *http.Request, base, mediaID string) string {
	if mediaID == "" || h.media == nil {
		return ""
	}
	m, err := h.media.GetByID(r.Context(), mediaID)
	if err != nil {
		return ""
	}
	return base + "/media/" + m.StoredName
}

func (h *PublicHandler) buildHeadSEO(
	r *http.Request,
	sc SiteContext,
	gs seo.GlobalSettings,
	seoTitle string,
	pageTitle string,
	rawPathWithQuery string,
	canonicalOverride string,
	ogImageID string,
	ogFallbackSlug string,
	ogAlt string,
	pageNoIndex bool,
	post *domain.Post,
) (HeadSEO, string, string) {
	base := resolveBaseURL(r, sc.SiteDomain)
	canonical := seo.BuildCanonicalURL(base, rawPathWithQuery)
	if ov := strings.TrimSpace(canonicalOverride); ov != "" && seo.ValidateSafeURL(ov, base) == nil {
		if strings.HasPrefix(ov, "/") {
			canonical = base + ov
		} else {
			canonical = ov
		}
	}

	robots := "index, follow"
	if !gs.IndexSite {
		robots = "noindex, nofollow"
	} else if pageNoIndex {
		robots = "noindex, follow"
	}

	langCode := sc.Lang
	if post != nil && strings.TrimSpace(post.Lang) != "" {
		langCode = i18n.NormalizeLang(post.Lang)
	}
	locale := i18n.OGLocale(langCode)
	altLocales := i18n.AlternateOGLocales(langCode)

	ogURL := h.mediaURLByID(r, base, ogImageID)
	ogW, ogH := 0, 0
	if ogURL == "" && ogFallbackSlug != "" {
		ogURL = base + "/og/" + ogFallbackSlug + ".png"
		ogW, ogH = 1200, 630
	}
	if ogURL == "" && gs.DefaultOGImageID != "" {
		ogURL = h.mediaURLByID(r, base, gs.DefaultOGImageID)
	}
	if ogURL == "" {
		ogURL = base + "/og/node.png"
		ogW, ogH = 1200, 630
	}

	twitterCard := "summary_large_image"
	if ogURL == "" {
		twitterCard = "summary"
	}

	fullTitle := seo.ResolveTitle(seoTitle, pageTitle, sc.SiteName, gs.TitleTemplate)

	_, strippedPath, _ := StripLangPrefix(strings.SplitN(rawPathWithQuery, "?", 2)[0])
	if strippedPath == "" {
		strippedPath = "/"
	}
	hreflangs := make([]seo.HreflangItem, 0, len(i18n.SupportedLanguages)+1)
	for _, opt := range i18n.SupportedLanguages {
		hreflangs = append(hreflangs, seo.HreflangItem{
			Lang: opt.Code,
			Href: base + LangPath(opt.Code, sc.SiteLang, strippedPath),
		})
	}
	hreflangs = append(hreflangs, seo.HreflangItem{
		Lang: "x-default",
		Href: base + LangPath(sc.SiteLang, sc.SiteLang, strippedPath),
	})

	hs := HeadSEO{
		FullTitle:          fullTitle,
		RobotsMeta:         robots,
		ThemeColor:         seo.ThemeColorHex(sc.DefaultTheme),
		ShowGenerator:      gs.ShowGenerator,
		TwitterHandle:      gs.TwitterHandle,
		TwitterCard:        twitterCard,
		OGImageURL:         ogURL,
		OGImageWidth:       ogW,
		OGImageHeight:      ogH,
		OGImageAlt:         ogAlt,
		OGLocale:           locale,
		OGLocaleAlternates: altLocales,
		VerifyGoogle:       gs.VerifyGoogle,
		VerifyBing:         gs.VerifyBing,
		VerifyYandex:       gs.VerifyYandex,
		HreflangItems:      hreflangs,
	}

	if post != nil {
		if post.PublishedAt != nil && !post.PublishedAt.IsZero() {
			hs.ArticlePublished = post.PublishedAt.UTC().Format(time.RFC3339)
		} else {
			hs.ArticlePublished = post.CreatedAt.UTC().Format(time.RFC3339)
		}
		hs.ArticleModified = post.UpdatedAt.UTC().Format(time.RFC3339)
		hs.ArticleTags = post.Tags
	}

	return hs, canonical, base
}

func appendJSONLD(scripts []template.JS, obj map[string]any) []template.JS {
	if s, err := seo.MarshalScriptJSON(obj); err == nil {
		return append(scripts, s)
	}
	return scripts
}

// RenderErrorStatus renders a styled Cyber-GNOME error page (404 / 410) with noindex and optional 404 tracking.
func (h *PublicHandler) RenderErrorStatus(w http.ResponseWriter, r *http.Request, status int, heading, msg string) {
	if status == http.StatusNotFound && h.notFound != nil {
		h.notFound.Record(r.Context(), r)
	}
	sc, gs := h.siteContextWithSettings(r)
	data := PageViewData{
		SiteContext: sc,
		HeadSEO: HeadSEO{
			FullTitle:     heading + " // " + sc.SiteName,
			RobotsMeta:    "noindex, nofollow",
			ThemeColor:    seo.ThemeColorHex(sc.DefaultTheme),
			ShowGenerator: gs.ShowGenerator,
		},
		PageTitle:       heading,
		PageDescription: msg,
		ErrorStatusCode: status,
		ErrorHeading:    heading,
		ErrorMessage:    msg,
	}
	h.renderer.RenderPage(w, status, "error_status.html", data)
}

// RenderNotFound renders the standard styled 404 page (used both for unknown routes and disabled/locked routes).
func (h *PublicHandler) RenderNotFound(w http.ResponseWriter, r *http.Request) {
	sc, _ := h.siteContextWithSettings(r)
	h.RenderErrorStatus(w, r, http.StatusNotFound, i18n.T(sc.Lang, "err.not_found_heading"), i18n.T(sc.Lang, "err.not_found_msg"))
}

// HandleLangSwitch persists the explicit non-PII lang cookie and redirects to the target localized path.
func (h *PublicHandler) HandleLangSwitch(w http.ResponseWriter, r *http.Request) {
	code := strings.ToLower(strings.TrimSpace(r.PathValue("code")))
	if !i18n.IsSupported(code) {
		h.RenderNotFound(w, r)
		return
	}
	norm := i18n.NormalizeLang(code)
	sc, _ := h.siteContextWithSettings(r)
	isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")

	// #nosec G124 -- non-PII UI language preference cookie; Secure tracks TLS scheme for localhost compatibility
	http.SetCookie(w, &http.Cookie{
		Name:     "lang",
		Value:    norm,
		Path:     "/",
		MaxAge:   86400 * 365,
		SameSite: http.SameSiteLaxMode,
		HttpOnly: true,
		Secure:   isHTTPS,
	})

	rawNext := r.URL.Query().Get("next")
	if strings.TrimSpace(rawNext) == "" {
		rawNext = r.FormValue("next")
	}
	next := sanitizeLocalPath(rawNext, h.adminBase())
	_, stripped, _ := StripLangPrefix(next)
	stripped = sanitizeLocalPath(stripped, h.adminBase())

	isAdmin := false
	if h.adminAuth != nil {
		if _, u, authErr := h.adminAuth.Authenticate(r); authErr == nil && u != nil {
			isAdmin = true
		}
	}
	if isAdmin && strings.HasPrefix(stripped, h.adminBase()) {
		// #nosec G124 -- non-PII admin UI language preference cookie; Secure tracks TLS scheme for localhost compatibility
		http.SetCookie(w, &http.Cookie{
			Name:     "admin_lang",
			Value:    norm,
			Path:     "/",
			MaxAge:   86400 * 365,
			SameSite: http.SameSiteLaxMode,
			HttpOnly: true,
			Secure:   isHTTPS,
		})
		http.Redirect(w, r, safeRelativeURL(stripped), http.StatusSeeOther) // #nosec G710 -- strictly validated relative path via safeRelativeURL
		return
	}
	target := safeRelativeURL(LangPath(norm, sc.SiteLang, stripped))
	http.Redirect(w, r, target, http.StatusSeeOther) // #nosec G710 -- strictly validated relative path via safeRelativeURL
}

func sanitizeLocalPath(raw, _ string) string {
	return safeRelativeURL(raw)
}

func safeRelativeURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s[0] != '/' || strings.HasPrefix(s, "//") || strings.ContainsAny(s, "\\\r\n") {
		return "/"
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" || u.Path[0] != '/' || strings.HasPrefix(u.Path, "//") {
		return "/"
	}
	if u.RawQuery != "" {
		return u.Path + "?" + u.RawQuery
	}
	return u.Path
}

var langHomePaths = map[string]string{
	"en": "/en/",
	"ru": "/ru/",
	"fr": "/fr/",
	"es": "/es/",
	"de": "/de/",
	"uk": "/uk/",
	"ja": "/ja/",
}

// HandleHome renders 00 // IDENT_NODE (GET / and /{lang}/), /{indexnow-key}.txt, or 404.
func (h *PublicHandler) HandleHome(w http.ResponseWriter, r *http.Request) {
	_, stripped, hasPrefix := StripLangPrefix(r.URL.Path)
	if !hasPrefix && r.URL.Path != "/" {
		if h.seoH != nil {
			if h.seoH.ServeSitemapPagePath(w, r) || h.seoH.ServeIndexNowKey(w, r) {
				return
			}
		}
		h.RenderNotFound(w, r)
		return
	}
	if hasPrefix && stripped != "/" {
		h.RenderNotFound(w, r)
		return
	}

	sc, gs := h.siteContextWithSettings(r)

	// Bot-safe first-visit redirect strictly on GET "/" when no explicit lang cookie is set.
	if r.URL.Path == "/" && !i18n.IsBot(r.UserAgent()) {
		if _, err := r.Cookie("lang"); err != nil {
			if matched, ok := i18n.MatchAcceptLanguage(r.Header.Get("Accept-Language")); ok && matched != sc.SiteLang {
				if redirURL, found := langHomePaths[matched]; found {
					w.Header().Add("Vary", "Accept-Language")
					http.Redirect(w, r, redirURL, http.StatusFound)
					return
				}
			}
		}
	}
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
		constructs, _ = h.constructs.ListPublic(r.Context())
		if len(constructs) > 4 {
			constructs = constructs[:4]
		}
	}

	desc := seo.ResolveDescription("", "", sc.SiteSubtitle, sc.OwnerBio, gs.DefaultDescription)
	if desc == "" {
		desc = sc.SiteName
	}
	homeTitle := sc.SiteSubtitle
	if homeTitle == "" {
		homeTitle = "00 // IDENT_NODE"
	}
	hs, canonical, base := h.buildHeadSEO(r, sc, gs, "", homeTitle, LangPath(sc.Lang, sc.SiteLang, "/"), "", "", "node", sc.SiteName, false, nil)
	if sc.SiteSubtitle == "" {
		hs.FullTitle = sc.SiteName
	}
	hs.JSONLDScripts = appendJSONLD(hs.JSONLDScripts, seo.BuildWebSiteJSONLD(sc.SiteName, base, desc, sc.FeatureDatalogs))
	hs.JSONLDScripts = appendJSONLD(hs.JSONLDScripts, seo.BuildPersonJSONLD(sc.OwnerName, sc.OwnerRole, sc.OwnerBio, base, sc.AvatarURL))

	data := PageViewData{
		SiteContext:     sc,
		HeadSEO:         hs,
		PageTitle:       "00 // IDENT_NODE",
		PageDescription: desc,
		OGType:          "website",
		CanonicalURL:    canonical,
		ActiveNav:       "node",
		Metrics:         snap,
		MemMB:           float64(snap.MemAllocBytes) / (1024 * 1024),
		RecentPosts:     recentPosts,
		Constructs:      constructs,
	}
	setDualResponseVary(w)
	if sc.CurrentUser != nil {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	h.renderer.RenderPageWithETag(w, r, http.StatusOK, "home.html", data)
}

const datalogsPageSize = 20

type datalogTagChip struct {
	Name   string
	Count  int64
	Active bool
	URL    string
}

type datalogPageData struct {
	PageViewData
	SlotData      PageViewData
	CoverImageURL string
	FilterQuery   string
	CurrentPage   int
	HasPrev       bool
	HasNext       bool
	PrevPageURL   string
	NextPageURL   string
	AllTagURL     string
	TagChips      []datalogTagChip
	LangParam     string
}

func setDualResponseVary(w http.ResponseWriter) {
	w.Header().Set("Vary", "HX-Request, HX-Target, Cookie, Accept-Language")
}

func parsePageParam(raw string) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 {
		return 1
	}
	if n > 10000 {
		return 10000
	}
	return n
}

func encodeDatalogQuery(tag, q, langParam string, page int) string {
	vals := url.Values{}
	if tag != "" {
		vals.Set("tag", tag)
	}
	if q != "" {
		vals.Set("q", q)
	}
	if langParam != "" {
		vals.Set("lang", langParam)
	}
	if page > 1 {
		vals.Set("page", strconv.Itoa(page))
	}
	if enc := vals.Encode(); enc != "" {
		return "?" + enc
	}
	return ""
}

func buildTagChips(basePath string, tags []domain.NameCount, activeTag, q, langParam string) (string, []datalogTagChip) {
	allURL := basePath + encodeDatalogQuery("", q, langParam, 1)
	if len(tags) == 0 {
		return allURL, nil
	}
	chips := make([]datalogTagChip, 0, len(tags))
	for _, t := range tags {
		chips = append(chips, datalogTagChip{
			Name:   t.Name,
			Count:  t.Count,
			Active: strings.EqualFold(activeTag, t.Name),
			URL:    basePath + encodeDatalogQuery(t.Name, q, langParam, 1),
		})
	}
	return allURL, chips
}

func (h *PublicHandler) resolveCoverImageURL(ctx context.Context, post *domain.Post) string {
	if post == nil || strings.TrimSpace(post.CoverImageID) == "" || h.media == nil {
		return ""
	}
	m, err := h.media.GetByID(ctx, post.CoverImageID)
	if err != nil || m == nil || strings.TrimSpace(m.StoredName) == "" {
		return ""
	}
	return "/media/" + filepath.Base(m.StoredName)
}

func (h *PublicHandler) isAuthorizedAdminUser(ctx context.Context, user *domain.User) bool {
	if user == nil {
		return false
	}
	if h.adminPanelFn != nil {
		return h.adminPanelFn(ctx, user)
	}
	if h.authorizer != nil {
		return h.authorizer.Can(ctx, user, rbac.PermModerationReview, nil)
	}
	return false
}

func (h *PublicHandler) resolveAdminSession(r *http.Request) (*domain.Session, *domain.User) {
	if r == nil {
		return nil, nil
	}
	if h.adminSessFn != nil {
		if sess, user := h.adminSessFn(r); sess != nil && user != nil && h.isAuthorizedAdminUser(r.Context(), user) {
			return sess, user
		}
	}
	if h.adminAuth != nil {
		if sess, user, err := h.adminAuth.Authenticate(r); err == nil && sess != nil && user != nil && h.isAuthorizedAdminUser(r.Context(), user) {
			return sess, user
		}
	}
	return nil, nil
}

func (h *PublicHandler) buildDatalogViewData(r *http.Request, base PageViewData, tag, q, langParam string, page int, hasNext bool) datalogPageData {
	archivePath := LangPath(base.Lang, base.SiteLang, "/datalogs")
	allTagURL, chips := buildTagChips(archivePath, base.AllTags, tag, q, langParam)
	slotData := base
	if slotData.CurrentUser == nil {
		if admSess, admUser := h.resolveAdminSession(r); admSess != nil && admUser != nil {
			slotData.CurrentUser = admUser
			slotData.UserCSRFToken = admSess.CSRFToken
		}
	}
	hasPrev := page > 1
	prevURL := ""
	if hasPrev {
		prevURL = archivePath + encodeDatalogQuery(tag, q, langParam, page-1)
	}
	nextURL := ""
	if hasNext {
		nextURL = archivePath + encodeDatalogQuery(tag, q, langParam, page+1)
	}
	return datalogPageData{
		PageViewData:  base,
		SlotData:      slotData,
		CoverImageURL: h.resolveCoverImageURL(r.Context(), base.ActivePost),
		FilterQuery:   encodeDatalogQuery(tag, q, langParam, page),
		CurrentPage:   page,
		HasPrev:       hasPrev,
		HasNext:       hasNext,
		PrevPageURL:   prevURL,
		NextPageURL:   nextURL,
		AllTagURL:     allTagURL,
		TagChips:      chips,
		LangParam:     langParam,
	}
}

func (h *PublicHandler) listPublishedDatalogPage(ctx context.Context, tag, q, langParam string, page int) ([]domain.Post, bool, error) {
	offset := (page - 1) * datalogsPageSize
	fetched, err := h.posts.List(ctx, domain.PostFilter{
		Status: domain.PostStatusPublished,
		Tag:    tag,
		Query:  q,
		Lang:   langParam,
		Limit:  datalogsPageSize + 1,
		Offset: offset,
	})
	if err != nil {
		return nil, false, err
	}
	if len(fetched) > datalogsPageSize {
		return fetched[:datalogsPageSize], true, nil
	}
	return fetched, false, nil
}

// HandleDatalogs renders 01 // DATALOGS archive or HTMX workspace/list partial.
func (h *PublicHandler) HandleDatalogs(w http.ResponseWriter, r *http.Request) {
	setDualResponseVary(w)
	sc, gs := h.siteContextWithSettings(r)
	if !sc.FeatureDatalogs {
		h.RenderErrorStatus(w, r, http.StatusNotFound, "404 // DATALOGS_DISABLED", "Datalogs module is disabled on this node.")
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))
	langParam := strings.TrimSpace(r.URL.Query().Get("lang"))
	if langParam != "" && !i18n.IsSupported(langParam) {
		langParam = ""
	}
	page := parsePageParam(r.URL.Query().Get("page"))
	filtered := q != "" || tag != "" || langParam != "" || page > 1
	if filtered {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}

	posts, hasNext, err := h.listPublishedDatalogPage(r.Context(), tag, q, langParam, page)
	if err != nil {
		http.Error(w, "Failed to load datalogs", http.StatusInternalServerError)
		return
	}

	var activePost *domain.Post
	if len(posts) > 0 {
		activePost = &posts[0]
	}

	tags, _ := h.posts.ListAllTags(r.Context())

	desc := seo.ResolveDescription("", "", "Technical datalogs and notes", "", gs.DefaultDescription)
	hs, canonical, base := h.buildHeadSEO(r, sc, gs, "", "Datalogs", LangPath(sc.Lang, sc.SiteLang, "/datalogs"), "", "", "node", sc.SiteName+" Datalogs", filtered, nil)

	var crumbs []seo.BreadcrumbItem
	if activePost != nil {
		crumbs = []seo.BreadcrumbItem{
			{Name: sc.SiteName, URL: base + LangPath(sc.Lang, sc.SiteLang, "/")},
			{Name: "DATALOGS", URL: base + LangPath(sc.Lang, sc.SiteLang, "/datalogs")},
			{Name: activePost.Title, URL: base + LangPath(sc.Lang, sc.SiteLang, "/datalogs/"+activePost.Slug)},
		}
	}

	pv := PageViewData{
		SiteContext:     sc,
		HeadSEO:         hs,
		PageTitle:       "01 // DATALOGS",
		PageDescription: desc,
		OGType:          "website",
		CanonicalURL:    canonical,
		ActiveNav:       "datalogs",
		Posts:           posts,
		ActivePost:      activePost,
		AllTags:         tags,
		ActiveTag:       tag,
		Query:           q,
		Breadcrumbs:     crumbs,
	}
	data := h.buildDatalogViewData(r, pv, tag, q, langParam, page, hasNext)

	if r.Header.Get("HX-Request") == "true" {
		target := r.Header.Get("HX-Target")
		if target == "datalogs-workspace" {
			w.Header().Set("Cache-Control", "no-store")
			h.renderer.RenderPartial(w, http.StatusOK, "datalogs_workspace", data)
			return
		}
		if target == "datalog-list-container" {
			w.Header().Set("Cache-Control", "no-store")
			h.renderer.RenderPartial(w, http.StatusOK, "datalog_list", data)
			return
		}
	}

	if data.SlotData.CurrentUser != nil {
		w.Header().Set("Cache-Control", "private, no-store")
		h.renderer.RenderPage(w, http.StatusOK, "datalogs.html", data)
		return
	}
	h.renderer.RenderPageWithETag(w, r, http.StatusOK, "datalogs.html", data)
}

// HandleDatalogDetail renders a specific published datalog entry or its HTMX workspace/article partial.
func (h *PublicHandler) HandleDatalogDetail(w http.ResponseWriter, r *http.Request) {
	setDualResponseVary(w)
	sc, gs := h.siteContextWithSettings(r)
	if !sc.FeatureDatalogs {
		h.RenderErrorStatus(w, r, http.StatusNotFound, "404 // DATALOGS_DISABLED", "Datalogs module is disabled on this node.")
		return
	}

	slug := r.PathValue("slug")
	post, err := h.posts.GetBySlug(r.Context(), slug)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			h.RenderErrorStatus(w, r, http.StatusNotFound, "404 // DATALOG_NOT_FOUND", "Datalog entry not found.")
			return
		}
		http.Error(w, "Failed to load datalog", http.StatusInternalServerError)
		return
	}
	isPreview := false
	if post.Status != domain.PostStatusPublished {
		if r.URL.Query().Get("preview") != "1" || !h.canPreviewUnpublishedPost(r, post) {
			h.RenderErrorStatus(w, r, http.StatusNotFound, "404 // DATALOG_NOT_FOUND", "Datalog entry not found.")
			return
		}
		isPreview = true
	}

	postLang := i18n.NormalizeLang(fallbackStr(post.Lang, sc.SiteLang))
	desc := seo.ResolveDescription(post.SEODescription, post.Excerpt, post.Summary, post.BodyMD, gs.DefaultDescription)
	hs, canonical, base := h.buildHeadSEO(
		r, sc, gs,
		post.SEOTitle, post.Title,
		LangPath(sc.Lang, sc.SiteLang, "/datalogs/"+post.Slug), post.CanonicalURL,
		post.OGImageID, post.Slug, post.Title,
		post.NoIndex || isPreview, post,
	)
	if isPreview {
		hs.RobotsMeta = "noindex, nofollow"
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Cache-Control", "no-store")
	}

	var transLinks []PostTranslationLink
	hasCurrentTranslation := postLang == sc.Lang
	if post.TranslationGroup != "" {
		if siblings, err := h.posts.ListByTranslationGroup(r.Context(), post.TranslationGroup); err == nil && len(siblings) > 0 {
			var postHreflangs []seo.HreflangItem
			var defaultHref string
			for _, sib := range siblings {
				sl := i18n.NormalizeLang(fallbackStr(sib.Lang, sc.SiteLang))
				sh := LangPath(sl, sc.SiteLang, "/datalogs/"+sib.Slug)
				if sl == sc.Lang {
					hasCurrentTranslation = true
				}
				transLinks = append(transLinks, PostTranslationLink{
					Lang:       sl,
					NativeName: i18n.NativeName(sl),
					Slug:       sib.Slug,
					Href:       sh,
					IsCurrent:  sib.ID == post.ID,
				})
				postHreflangs = append(postHreflangs, seo.HreflangItem{Lang: sl, Href: base + sh})
				if sl == sc.SiteLang || defaultHref == "" {
					defaultHref = base + sh
				}
			}
			postHreflangs = append(postHreflangs, seo.HreflangItem{Lang: "x-default", Href: defaultHref})
			hs.HreflangItems = postHreflangs
		}
	}
	origURL := LangPath(postLang, sc.SiteLang, "/datalogs/"+post.Slug)

	crumbs := []seo.BreadcrumbItem{
		{Name: sc.SiteName, URL: base + LangPath(sc.Lang, sc.SiteLang, "/")},
		{Name: "DATALOGS", URL: base + LangPath(sc.Lang, sc.SiteLang, "/datalogs")},
		{Name: post.Title, URL: canonical},
	}

	pubAt := post.CreatedAt
	if post.PublishedAt != nil && !post.PublishedAt.IsZero() {
		pubAt = *post.PublishedAt
	}
	hs.JSONLDScripts = appendJSONLD(hs.JSONLDScripts, seo.BuildBlogPostingJSONLD(
		post.Title, desc, canonical, hs.OGImageURL, sc.OwnerName, sc.SiteName, postLang, pubAt, post.UpdatedAt, post.Tags,
	))
	hs.JSONLDScripts = appendJSONLD(hs.JSONLDScripts, seo.BuildBreadcrumbJSONLD(crumbs))

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))
	langParam := strings.TrimSpace(r.URL.Query().Get("lang"))
	if langParam != "" && !i18n.IsSupported(langParam) {
		langParam = ""
	}
	page := parsePageParam(r.URL.Query().Get("page"))

	pv := PageViewData{
		SiteContext:        sc,
		HeadSEO:            hs,
		PageTitle:          post.Title,
		PageDescription:    desc,
		OGType:             "article",
		CanonicalURL:       canonical,
		ActiveNav:          "datalogs",
		ActivePost:         post,
		ActiveTag:          tag,
		Query:              q,
		IsPreview:          isPreview,
		Breadcrumbs:        crumbs,
		TranslationLinks:   transLinks,
		TranslationMissing: !hasCurrentTranslation,
		OriginalPostURL:    origURL,
		OriginalPostLang:   i18n.NativeName(postLang),
	}

	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "datalog-article-container" {
		w.Header().Set("Cache-Control", "no-store")
		data := h.buildDatalogViewData(r, pv, tag, q, langParam, page, false)
		h.renderer.RenderPartial(w, http.StatusOK, "datalog_article", data)
		return
	}

	posts, hasNext, _ := h.listPublishedDatalogPage(r.Context(), tag, q, langParam, page)
	tags, _ := h.posts.ListAllTags(r.Context())
	pv.Posts = posts
	pv.AllTags = tags
	data := h.buildDatalogViewData(r, pv, tag, q, langParam, page, hasNext)

	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Target") == "datalogs-workspace" {
		w.Header().Set("Cache-Control", "no-store")
		h.renderer.RenderPartial(w, http.StatusOK, "datalogs_workspace", data)
		return
	}

	if isPreview {
		h.renderer.RenderPage(w, http.StatusOK, "datalogs.html", data)
		return
	}
	if data.SlotData.CurrentUser != nil {
		w.Header().Set("Cache-Control", "private, no-store")
		h.renderer.RenderPage(w, http.StatusOK, "datalogs.html", data)
		return
	}
	h.renderer.RenderPageWithETag(w, r, http.StatusOK, "datalogs.html", data)
}

func (h *PublicHandler) canPreviewUnpublishedPost(r *http.Request, post *domain.Post) bool {
	if post == nil || r == nil {
		return false
	}
	if h.userSessFn != nil {
		if _, u := h.userSessFn(r); u != nil {
			if post.AuthorID > 0 && u.ID == post.AuthorID {
				return true
			}
			if h.authorizer != nil && h.authorizer.Can(r.Context(), u, rbac.PermModerationReview, nil) {
				return true
			}
		}
	}
	if _, admUser := h.resolveAdminSession(r); admUser != nil {
		return true
	}
	return false
}

// HandleConstructs renders 02 // CONSTRUCTS with SVG sparklines and topology graph.
func (h *PublicHandler) HandleConstructs(w http.ResponseWriter, r *http.Request) {
	sc, gs := h.siteContextWithSettings(r)
	if !sc.FeatureConstructs {
		h.RenderErrorStatus(w, r, http.StatusNotFound, "404 // CONSTRUCTS_DISABLED", "Constructs module is disabled on this node.")
		return
	}

	list, err := h.constructs.ListPublic(r.Context())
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
			Construct:     c,
			IconURL:       iconURL,
			SparkPoints:   pts,
			Lang:          sc.Lang,
			ViewerUser:    sc.CurrentUser,
			UserCSRFToken: sc.UserCSRFToken,
		})
	}

	desc := seo.ResolveDescription("", "", "Active constructs, projects and daemons", "", gs.DefaultDescription)
	hs, canonical, _ := h.buildHeadSEO(r, sc, gs, "", "Constructs", LangPath(sc.Lang, sc.SiteLang, "/constructs"), "", "", "node", sc.SiteName+" Constructs", false, nil)
	for _, c := range list {
		if c.NoIndex {
			continue
		}
		cDesc := seo.ResolveDescription(c.SEODescription, "", c.Description, "", desc)
		hs.JSONLDScripts = appendJSONLD(hs.JSONLDScripts, seo.BuildSoftwareSourceCodeJSONLD(c.Name, cDesc, c.RepoURL, c.LiveURL, c.StackTags))
	}

	data := PageViewData{
		SiteContext:     sc,
		HeadSEO:         hs,
		PageTitle:       "02 // CONSTRUCTS",
		PageDescription: desc,
		OGType:          "website",
		CanonicalURL:    canonical,
		ActiveNav:       "constructs",
		ConstructCards:  cards,
	}
	setDualResponseVary(w)
	if sc.CurrentUser != nil {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	h.renderer.RenderPageWithETag(w, r, http.StatusOK, "constructs.html", data)
}

// HandleOGImage dynamically renders a 1200x630 theme-matched OpenGraph PNG card.
func (h *PublicHandler) HandleOGImage(w http.ResponseWriter, r *http.Request) {
	if h.ogGen == nil {
		http.NotFound(w, r)
		return
	}
	raw := strings.TrimSpace(r.PathValue("slug"))
	if !strings.HasSuffix(raw, ".png") {
		http.NotFound(w, r)
		return
	}
	slug := strings.TrimSuffix(raw, ".png")
	if slug == "" || strings.Contains(slug, "/") || strings.Contains(slug, "..") {
		http.NotFound(w, r)
		return
	}

	sc, _ := h.siteContextWithSettings(r)
	title := sc.SiteName
	dateStr := time.Now().UTC().Format("2006.01.02")
	slugLabel := "node"

	if slug != "node" {
		post, err := h.posts.GetBySlug(r.Context(), slug)
		if err != nil || post.Status != domain.PostStatusPublished {
			http.NotFound(w, r)
			return
		}
		title = post.Title
		slugLabel = post.Slug
		if post.PublishedAt != nil && !post.PublishedAt.IsZero() {
			dateStr = post.PublishedAt.UTC().Format("2006.01.02")
		} else {
			dateStr = post.CreatedAt.UTC().Format("2006.01.02")
		}
	} else if sc.SiteSubtitle != "" {
		title = sc.SiteName + " — " + sc.SiteSubtitle
	}

	pngBytes, etag, err := h.ogGen.RenderCard(sc.SiteName, title, dateStr, slugLabel, sc.DefaultTheme)
	if err != nil {
		http.Error(w, "Failed to render OG image", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(pngBytes) // #nosec G705 -- binary PNG output with fixed image/png Content-Type
}

func (h *PublicHandler) lookupMediaByFilename(ctx context.Context, clean string) *domain.Media {
	if h.media == nil || clean == "" {
		return nil
	}
	base := strings.TrimSuffix(clean, filepath.Ext(clean))
	base = strings.TrimSuffix(base, "_dither")
	if base != "" {
		if m, err := h.media.GetByID(ctx, base); err == nil && m != nil {
			if m.StoredName == clean || m.DitheredName == clean {
				return m
			}
		}
	}
	list, err := h.media.List(ctx)
	if err != nil {
		return nil
	}
	for i := range list {
		if list[i].StoredName == clean || list[i].DitheredName == clean {
			return &list[i]
		}
	}
	return nil
}

func (h *PublicHandler) userOwnsPostWithMedia(ctx context.Context, userID int64, m *domain.Media) bool {
	if h.posts == nil || userID <= 0 || m == nil {
		return false
	}
	posts, err := h.posts.List(ctx, domain.PostFilter{
		AuthorID: userID,
		Limit:    200,
	})
	if err != nil {
		return false
	}
	for _, p := range posts {
		if p.CoverImageID == m.ID || p.OGImageID == m.ID {
			return true
		}
		if m.StoredName != "" && strings.Contains(p.BodyMD, "/media/"+m.StoredName) {
			return true
		}
		if m.DitheredName != "" && strings.Contains(p.BodyMD, "/media/"+m.DitheredName) {
			return true
		}
	}
	return false
}

func (h *PublicHandler) canViewPrivateMedia(r *http.Request, m *domain.Media) bool {
	if r == nil {
		return false
	}
	if _, admUser := h.resolveAdminSession(r); admUser != nil {
		return true
	}
	if h.userSessFn != nil {
		if _, u := h.userSessFn(r); u != nil {
			if h.authorizer != nil && h.authorizer.Can(r.Context(), u, rbac.PermModerationReview, nil) {
				return true
			}
			if m != nil && (u.ID > 0 && m.UploaderID == u.ID || u.AvatarID != "" && u.AvatarID == m.ID) {
				return true
			}
			if m != nil && h.userOwnsPostWithMedia(r.Context(), u.ID, m) {
				return true
			}
		}
	}
	return false
}

// HandleMedia serves stored uploaded media files safely without path traversal, gating non-public assets.
func (h *PublicHandler) HandleMedia(w http.ResponseWriter, r *http.Request) {
	if h.media == nil {
		http.NotFound(w, r)
		return
	}
	filename := r.PathValue("filename")
	clean := filepath.Base(filename)
	if clean == "." || clean == ".." || clean == "" || clean != filename || strings.ContainsAny(filename, "/\\\x00") {
		http.NotFound(w, r)
		return
	}
	fsys := os.DirFS(h.media.MediaDir())
	info, err := fs.Stat(fsys, clean)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	mediaRec := h.lookupMediaByFilename(r.Context(), clean)
	if mediaRec == nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	isPublic, err := h.media.IsMediaPubliclyAccessible(r.Context(), mediaRec.ID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if !isPublic {
		if !h.canViewPrivateMedia(r, mediaRec) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Vary", "Cookie")
		http.ServeFileFS(w, r, fsys, clean)
		return
	}

	all, _ := h.settings.GetAll(r.Context())
	if seo.LoadGlobalSettings(all).MediaNoIndex {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	etag := fmt.Sprintf(`"%x-%x"`, info.Size(), info.ModTime().UnixNano())
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	http.ServeFileFS(w, r, fsys, clean)
}

// HandleFavicon serves a minimal embedded SVG icon to avoid 404 browser noise.
func (h *PublicHandler) HandleFavicon(w http.ResponseWriter, r *http.Request) {
	const icon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="6" fill="#161618"/><rect x="3" y="3" width="26" height="26" rx="4" fill="none" stroke="#3584e4" stroke-width="2"/><path d="M8 21l6-10 4 6 6-8" fill="none" stroke="#2ec27e" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/></svg>`
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write([]byte(icon))
}
