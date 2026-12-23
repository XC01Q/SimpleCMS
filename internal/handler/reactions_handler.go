package handler

import (
	"context"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/reactions"
)

// ReactionsAdminViewData holds view state for /_sysadmin/reactions.
type ReactionsAdminViewData struct {
	AdminViewData

	Config     reactions.Config
	TopReacted []domain.ReactionCount
}

// ReactionsHandler manages toggleable reactions, bookmarks, subscriptions, template slots, and /_sysadmin/reactions.
type ReactionsHandler struct {
	renderer  *TemplateRenderer
	settings  domain.SettingsRepository
	svc       *reactions.Service
	modCheck  func(string) bool
	adminPath string
}

// NewReactionsHandler constructs ReactionsHandler and registers article, construct, /me, /u/, and analytics slots.
func NewReactionsHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	svc *reactions.Service,
) *ReactionsHandler {
	h := &ReactionsHandler{
		renderer: renderer,
		settings: settings,
		svc:      svc,
	}
	if renderer != nil {
		renderer.RegisterSlot("datalog.after_article", "reactions", 10, h.renderDatalogReactionsSlot)
		renderer.RegisterSlot("construct.after_card", "reactions", 10, h.renderConstructReactionsSlot)
		renderer.RegisterSlot("me.dashboard", "reactions", 25, h.renderMeDashboardSlot)
		renderer.RegisterSlot("profile.content", "reactions", 15, h.renderProfileSubscribeSlot)
		renderer.RegisterSlot("admin.dashboard.engagement", "reactions", 20, h.renderAdminEngagementSlot)
	}
	return h
}

// SetAdminPath configures the admin route prefix.
func (h *ReactionsHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches module enablement state.
func (h *ReactionsHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

func (h *ReactionsHandler) adminBase() string {
	if h.adminPath == "" {
		return "/_sysadmin"
	}
	return h.adminPath
}

// HandleToggleReaction toggles a user's reaction on a post, project, or comment.
func (h *ReactionsHandler) HandleToggleReaction(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	us, u := currentAccountSession(r)
	if u == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	targetType := strings.TrimSpace(r.FormValue("target_type"))
	targetID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_id")), 10, 64)
	kind := strings.TrimSpace(r.FormValue("kind"))

	summary, err := h.svc.ToggleReaction(ctx, u, targetType, targetID, kind)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if r.Header.Get("HX-Request") != "" {
		sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
		csrfTok := ""
		if us != nil {
			csrfTok = us.CSRFToken
		}
		authorID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("author_id")), 10, 64)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(h.renderReactionBarHTML(ctx, sc.Lang, u, csrfTok, targetType, targetID, authorID, &summary))) // #nosec G705 -- HTML escaped inside helper
		return
	}
	http.Redirect(w, r, safeFixedReturnPath(targetType), http.StatusSeeOther)
}

// HandleToggleBookmark toggles a user's saved bookmark on a post or project.
func (h *ReactionsHandler) HandleToggleBookmark(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	us, u := currentAccountSession(r)
	if u == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	targetType := strings.TrimSpace(r.FormValue("target_type"))
	targetID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_id")), 10, 64)
	authorID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("author_id")), 10, 64)

	if _, err := h.svc.ToggleBookmark(ctx, u, targetType, targetID); err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if r.Header.Get("HX-Request") != "" {
		sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
		csrfTok := ""
		if us != nil {
			csrfTok = us.CSRFToken
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(h.renderReactionBarHTML(ctx, sc.Lang, u, csrfTok, targetType, targetID, authorID, nil))) // #nosec G705 -- HTML escaped inside helper
		return
	}
	http.Redirect(w, r, safeFixedReturnPath(targetType), http.StatusSeeOther)
}

// HandleToggleSubscription toggles subscription to an author or post thread.
func (h *ReactionsHandler) HandleToggleSubscription(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	us, u := currentAccountSession(r)
	if u == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	subType := strings.TrimSpace(r.FormValue("sub_type"))
	targetID, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_id")), 10, 64)
	active, err := h.svc.ToggleSubscription(ctx, u, subType, targetID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if r.Header.Get("HX-Request") != "" {
		sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
		csrfTok := ""
		if us != nil {
			csrfTok = us.CSRFToken
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(h.renderSubscribeButtonHTML(sc.Lang, csrfTok, subType, targetID, active))) // #nosec G705 -- HTML escaped inside helper
		return
	}
	http.Redirect(w, r, safeFixedReturnPath(subType), http.StatusSeeOther)
}

// HandleAdminPage renders /_sysadmin/reactions configuration & top-reacted analytics.
func (h *ReactionsHandler) HandleAdminPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", true)
	sc.AdminPath = h.adminBase()
	ApplyModuleChecker(&sc, h.modCheck)
	sess, user := currentSession(r)
	sc.CurrentUser = user
	var csrfTok, username string
	if sess != nil {
		csrfTok = sess.CSRFToken
	}
	if user != nil {
		username = user.Username
	}
	top, _ := h.svc.ListTopReacted(ctx, 25)
	data := ReactionsAdminViewData{
		AdminViewData: AdminViewData{
			SiteContext: sc,
			PageTitle:   i18n.T(sc.Lang, "reactions.admin_title"),
			ActiveNav:   "admin",
			AdminNav:    "reactions",
			CSRFToken:   csrfTok,
			Username:    username,
			Error:       strings.TrimSpace(r.URL.Query().Get("err")),
			Success:     strings.TrimSpace(r.URL.Query().Get("ok")),
		},
		Config:     h.svc.LoadConfig(ctx),
		TopReacted: top,
	}
	h.renderer.RenderPage(w, http.StatusOK, "admin_reactions.html", data)
}

// HandleAdminSettingsSave updates allowed reaction kinds and dislike toggle.
func (h *ReactionsHandler) HandleAdminSettingsSave(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	kinds := strings.TrimSpace(r.FormValue("reactions_allowed_kinds"))
	if kinds == "" {
		kinds = "like,heart,fire,rocket,eyes"
	}
	dislike := boolStr(r.FormValue("reactions_enable_dislike") == "on" || r.FormValue("reactions_enable_dislike") == "true")
	if err := h.settings.SetMany(r.Context(), map[string]string{
		reactions.SettingAllowedKinds:  kinds,
		reactions.SettingEnableDislike: dislike,
	}); err != nil {
		http.Redirect(w, r, h.adminBase()+"/reactions?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, h.adminBase()+"/reactions?ok="+url.QueryEscape("settings_saved"), http.StatusSeeOther)
}

// HandleAdminExportJSON downloads top reacted entries as JSON.
func (h *ReactionsHandler) HandleAdminExportJSON(w http.ResponseWriter, r *http.Request) {
	raw, err := h.svc.ExportJSON(r.Context())
	if err != nil {
		http.Error(w, "Export failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="reactions-%s.json"`, time.Now().UTC().Format("20060102")))
	_, _ = w.Write(raw) // #nosec G705 -- application/json attachment
}

func (h *ReactionsHandler) renderDatalogReactionsSlot(data any) template.HTML {
	pv, ok := data.(PageViewData)
	if !ok || pv.ActivePost == nil || pv.ActivePost.ID <= 0 {
		return ""
	}
	// #nosec G203 -- HTML escaped inside helper
	return template.HTML(h.renderReactionBarHTML(context.Background(), pv.Lang, pv.CurrentUser, pv.UserCSRFToken, domain.ModTargetPost, pv.ActivePost.ID, pv.ActivePost.AuthorID, nil))
}

func (h *ReactionsHandler) renderConstructReactionsSlot(data any) template.HTML {
	cc, ok := data.(ConstructCard)
	if !ok || cc.Construct.ID <= 0 {
		return ""
	}
	lang := cc.Lang
	if lang == "" {
		lang = "en"
	}
	// #nosec G203 -- HTML escaped inside helper
	return template.HTML(h.renderReactionBarHTML(context.Background(), lang, cc.ViewerUser, cc.UserCSRFToken, domain.ModTargetProject, cc.Construct.ID, cc.Construct.AuthorID, nil))
}

func (h *ReactionsHandler) renderMeDashboardSlot(data any) template.HTML {
	av, ok := data.(AccountViewData)
	if !ok || av.AccountUser == nil {
		return ""
	}
	ctx := context.Background()
	bms, _ := h.svc.ListBookmarks(ctx, av.AccountUser.ID)
	subs, _ := h.svc.ListSubscriptions(ctx, av.AccountUser.ID)
	var b strings.Builder
	b.WriteString(`<section class="me-card" id="me-saved-bookmarks">`)
	fmt.Fprintf(&b, `<h3>%s</h3>`, html.EscapeString(i18n.T(av.Lang, "reactions.bookmarks_title")))
	if len(bms) == 0 {
		fmt.Fprintf(&b, `<p class="mono kv-key">%s</p>`, html.EscapeString(i18n.T(av.Lang, "reactions.no_bookmarks")))
	} else {
		b.WriteString(`<ul class="simple-list">`)
		for _, bm := range bms {
			href := "/constructs"
			if bm.TargetType == domain.ModTargetPost && bm.Slug != "" {
				href = "/datalogs/" + url.PathEscape(bm.Slug)
			}
			title := bm.Title
			if title == "" {
				title = fmt.Sprintf("%s #%d", bm.TargetType, bm.TargetID)
			}
			fmt.Fprintf(&b, `<li><a href="%s">%s</a></li>`, html.EscapeString(href), html.EscapeString(title))
		}
		b.WriteString(`</ul>`)
	}
	fmt.Fprintf(&b, `<h4>%s</h4>`, html.EscapeString(i18n.T(av.Lang, "reactions.subscriptions_title")))
	if len(subs) == 0 {
		fmt.Fprintf(&b, `<p class="mono kv-key">%s</p>`, html.EscapeString(i18n.T(av.Lang, "reactions.no_subscriptions")))
	} else {
		b.WriteString(`<ul class="simple-list">`)
		for _, s := range subs {
			label := s.Label
			if label == "" {
				label = fmt.Sprintf("%s #%d", s.TargetType, s.TargetID)
			}
			fmt.Fprintf(&b, `<li><span class="badge">%s</span> %s</li>`, html.EscapeString(s.TargetType), html.EscapeString(label))
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</section>`)
	// #nosec G203 -- HTML escaped inside helper
	return template.HTML(b.String())
}

func (h *ReactionsHandler) renderProfileSubscribeSlot(data any) template.HTML {
	av, ok := data.(AccountViewData)
	if !ok || av.ProfileUser == nil || av.CurrentUser == nil || av.CurrentUser.ID == av.ProfileUser.ID {
		return ""
	}
	ctx := context.Background()
	active := h.svc.IsSubscribed(ctx, av.CurrentUser.ID, "author", av.ProfileUser.ID)
	// #nosec G203 -- HTML escaped inside helper
	return template.HTML(h.renderSubscribeButtonHTML(av.Lang, av.UserCSRFToken, "author", av.ProfileUser.ID, active))
}

func (h *ReactionsHandler) renderAdminEngagementSlot(data any) template.HTML {
	av, ok := data.(AdminViewData)
	if !ok || !av.FeatureAnalytics || !av.ModReactions {
		return ""
	}
	top, err := h.svc.ListTopReacted(context.Background(), 10)
	if err != nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<section class="analytics-card engagement-card">`)
	fmt.Fprintf(&b, `<div class="kv-row"><h3>%s</h3><a class="btn btn-sm" href="%s/reactions/export.json">%s</a></div>`,
		html.EscapeString(i18n.T(av.Lang, "reactions.top_reacted_title")),
		html.EscapeString(av.AdminPath),
		html.EscapeString(i18n.T(av.Lang, "reactions.export_json")))
	if len(top) == 0 {
		fmt.Fprintf(&b, `<p class="mono kv-key">%s</p>`, html.EscapeString(i18n.T(av.Lang, "reactions.no_reactions")))
	} else {
		b.WriteString(`<ul class="simple-list">`)
		for _, item := range top {
			fmt.Fprintf(&b, `<li><span>%s #%d [%s]</span> <strong>%d</strong></li>`,
				html.EscapeString(item.TargetType), item.TargetID, html.EscapeString(item.Kind), item.Count)
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</section>`)
	// #nosec G203 -- HTML escaped inside helper
	return template.HTML(b.String())
}

func (h *ReactionsHandler) renderReactionBarHTML(ctx context.Context, lang string, user *domain.User, userCSRF, targetType string, targetID, authorID int64, precomputed *domain.ReactionSummary) string {
	var viewerID int64
	if user != nil {
		viewerID = user.ID
	}
	var sum domain.ReactionSummary
	if precomputed != nil {
		sum = *precomputed
	} else {
		sum, _ = h.svc.GetSummary(ctx, targetType, targetID, viewerID)
	}
	cfg := h.svc.LoadConfig(ctx)
	kinds := cfg.AllowedKinds
	if cfg.EnableDislike {
		hasDislike := false
		for _, k := range kinds {
			if k == domain.ReactionDislike {
				hasDislike = true
				break
			}
		}
		if !hasDislike {
			kinds = append(kinds, domain.ReactionDislike)
		}
	}

	barID := html.EscapeString(fmt.Sprintf("reaction-bar-%s-%d", targetType, targetID))
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="reaction-bar" id="%s">`, barID)
	for _, kind := range kinds {
		cnt := sum.Counts[kind]
		glyph := reactionGlyph(kind)
		activeCls := ""
		if sum.UserKind == kind {
			activeCls = " active"
		}
		if user != nil {
			fmt.Fprintf(&b, `<form method="post" action="/reactions/toggle" hx-post="/reactions/toggle" hx-target="#%s" hx-swap="outerHTML" class="inline-form">`, barID)
			fmt.Fprintf(&b, `<input type="hidden" name="_csrf" value="%s"/><input type="hidden" name="target_type" value="%s"/><input type="hidden" name="target_id" value="%d"/><input type="hidden" name="author_id" value="%d"/><input type="hidden" name="kind" value="%s"/>`,
				html.EscapeString(userCSRF), html.EscapeString(targetType), targetID, authorID, html.EscapeString(kind))
			fmt.Fprintf(&b, `<button type="submit" class="reaction-pill%s" aria-label="%s">%s <span>%d</span></button></form>`,
				activeCls, html.EscapeString(kind), glyph, cnt)
		} else {
			fmt.Fprintf(&b, `<span class="reaction-pill readonly" title="%s">%s <span>%d</span></span>`,
				html.EscapeString(i18n.T(lang, "reactions.login_hint")), glyph, cnt)
		}
	}
	if user != nil && (targetType == domain.ModTargetPost || targetType == domain.ModTargetProject) {
		saved := h.svc.IsBookmarked(ctx, user.ID, targetType, targetID)
		bmCls := ""
		bmKey := "reactions.bookmark"
		if saved {
			bmCls = " active"
			bmKey = "reactions.bookmarked"
		}
		fmt.Fprintf(&b, `<form method="post" action="/bookmarks/toggle" hx-post="/bookmarks/toggle" hx-target="#%s" hx-swap="outerHTML" class="inline-form">`, barID)
		fmt.Fprintf(&b, `<input type="hidden" name="_csrf" value="%s"/><input type="hidden" name="target_type" value="%s"/><input type="hidden" name="target_id" value="%d"/><input type="hidden" name="author_id" value="%d"/>`,
			html.EscapeString(userCSRF), html.EscapeString(targetType), targetID, authorID)
		fmt.Fprintf(&b, `<button type="submit" class="reaction-pill%s">%s</button></form>`, bmCls, html.EscapeString(i18n.T(lang, bmKey)))

		if targetType == domain.ModTargetPost && authorID > 0 && authorID != user.ID {
			subAuthor := h.svc.IsSubscribed(ctx, user.ID, "author", authorID)
			b.WriteString(h.renderSubscribeButtonHTML(lang, userCSRF, "author", authorID, subAuthor))
		}
	}
	b.WriteString(`</div>`)
	return b.String()
}

func (h *ReactionsHandler) renderSubscribeButtonHTML(lang, userCSRF, subType string, targetID int64, active bool) string {
	id := html.EscapeString(fmt.Sprintf("sub-btn-%s-%d", subType, targetID))
	cls := ""
	key := "reactions.subscribe"
	if active {
		cls = " active"
		key = "reactions.subscribed"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<form id="%s" method="post" action="/subscriptions/toggle" hx-post="/subscriptions/toggle" hx-target="#%s" hx-swap="outerHTML" class="inline-form">`, id, id)
	fmt.Fprintf(&b, `<input type="hidden" name="_csrf" value="%s"/><input type="hidden" name="sub_type" value="%s"/><input type="hidden" name="target_id" value="%d"/>`,
		html.EscapeString(userCSRF), html.EscapeString(subType), targetID)
	fmt.Fprintf(&b, `<button type="submit" class="reaction-pill%s">%s</button></form>`, cls, html.EscapeString(i18n.T(lang, key)))
	return b.String()
}

func reactionGlyph(kind string) string {
	switch kind {
	case domain.ReactionLike:
		return "👍"
	case domain.ReactionDislike:
		return "👎"
	case domain.ReactionHeart:
		return "♥"
	case domain.ReactionFire:
		return "🔥"
	case domain.ReactionRocket:
		return "🚀"
	case domain.ReactionEyes:
		return "👀"
	default:
		return "*"
	}
}
