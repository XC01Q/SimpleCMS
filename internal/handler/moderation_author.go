package handler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/moderation"
	"github.com/simplecms/simplecms/internal/rbac"
)

// AuthorEditorViewData holds view state for /me/posts/* and /me/projects/* editors and previews.
type AuthorEditorViewData struct {
	AccountViewData

	EditPost         *domain.Post
	CoverImageURL    string
	EditProject      *domain.Construct
	MediaList        []domain.Media
	ActiveSubmission *domain.ModerationSubmission
	CanPublishDirect bool
	PreviewHTML      template.HTML
	PreviewKind      string
	PreviewTitle     string
	PreviewMeta      string
	PreviewCoverURL  string
	PreviewBodyHTML  template.HTML
	PreviewTags      []string
	PreviewVerified  bool
	PreviewRepoURL   string
	PreviewLiveURL   string
}

// ModerationAuthorHandler registers /me author slots and handles /me/posts/*, /me/projects/*, and /reports.
type ModerationAuthorHandler struct {
	renderer  *TemplateRenderer
	settings  domain.SettingsRepository
	modSvc    *moderation.Service
	posts     *cms.PostService
	construct *cms.ConstructService
	media     *cms.MediaService
	md        *cms.MarkdownRenderer
	authz     domain.Authorizer
	modCheck  func(string) bool
	adminPath string
	notFound  http.HandlerFunc
}

// NewModerationAuthorHandler constructs ModerationAuthorHandler and registers the me.dashboard slot.
func NewModerationAuthorHandler(
	renderer *TemplateRenderer,
	settings domain.SettingsRepository,
	modSvc *moderation.Service,
	posts *cms.PostService,
	construct *cms.ConstructService,
	media *cms.MediaService,
	authz domain.Authorizer,
) *ModerationAuthorHandler {
	h := &ModerationAuthorHandler{
		renderer:  renderer,
		settings:  settings,
		modSvc:    modSvc,
		posts:     posts,
		construct: construct,
		media:     media,
		md:        cms.NewMarkdownRenderer(),
		authz:     authz,
	}
	if renderer != nil {
		renderer.RegisterSlot("me.dashboard", "moderation", 10, h.renderMeDashboardSlot)
	}
	return h
}

// SetAdminPath informs safe redirect checks never to redirect into the hidden admin prefix.
func (h *ModerationAuthorHandler) SetAdminPath(p string) {
	p = strings.TrimRight(strings.TrimSpace(p), "/")
	if p == "" {
		p = "/_sysadmin"
	}
	h.adminPath = p
}

// SetModuleChecker attaches module enablement state for optional constructs checks.
func (h *ModerationAuthorHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

// SetNotFound attaches the unified public 404 renderer.
func (h *ModerationAuthorHandler) SetNotFound(fn http.HandlerFunc) {
	h.notFound = fn
}

func (h *ModerationAuthorHandler) constructsEnabled() bool {
	return h.modCheck == nil || h.modCheck("constructs")
}

func (h *ModerationAuthorHandler) renderNotFound(w http.ResponseWriter, r *http.Request) {
	if h.notFound != nil {
		h.notFound(w, r)
		return
	}
	http.NotFound(w, r)
}

func (h *ModerationAuthorHandler) renderMeDashboardSlot(raw any) template.HTML {
	av, ok := raw.(AccountViewData)
	if !ok || av.AccountUser == nil || h.modSvc == nil {
		return ""
	}
	ctx := context.Background()
	lang := av.Lang
	csrfTok := av.CSRFToken

	canPost := h.authz == nil || h.authz.Can(ctx, av.AccountUser, rbac.PermPostSubmit, nil)
	canProject := h.constructsEnabled() && (h.authz == nil || h.authz.Can(ctx, av.AccountUser, rbac.PermProjectSubmit, nil))

	var b strings.Builder
	warns, _ := h.modSvc.ListActiveWarningsForUser(ctx, av.AccountUser.ID)
	if len(warns) > 0 {
		b.WriteString(`<div class="alert mono" style="margin-bottom:1rem;"><strong>`)
		b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.warnings_heading")))
		b.WriteString(`</strong><ul>`)
		for _, wItem := range warns {
			b.WriteString(`<li>[`)
			b.WriteString(html.EscapeString(wItem.ActionType))
			b.WriteString(`] `)
			b.WriteString(html.EscapeString(wItem.Reason))
			if wItem.ExpiresAt != nil {
				b.WriteString(` (`)
				b.WriteString(html.EscapeString(wItem.ExpiresAt.UTC().Format("2006-01-02 15:04 UTC")))
				b.WriteString(`)`)
			}
			b.WriteString(`</li>`)
		}
		b.WriteString(`</ul></div>`)
	}

	subs, _ := h.modSvc.ListMySubmissions(ctx, av.AccountUser)
	latestPostSub := make(map[int64]domain.ModerationSubmission)
	latestProjSub := make(map[int64]domain.ModerationSubmission)
	for _, s := range subs {
		switch s.TargetType {
		case domain.ModTargetPost:
			if _, exists := latestPostSub[s.TargetID]; !exists {
				latestPostSub[s.TargetID] = s
			}
		case domain.ModTargetProject:
			if _, exists := latestProjSub[s.TargetID]; !exists {
				latestProjSub[s.TargetID] = s
			}
		}
	}

	if canPost {
		myPosts, _ := h.modSvc.ListMyPosts(ctx, av.AccountUser)
		b.WriteString(`<div class="subpanel" style="margin-bottom:1rem;">`)
		b.WriteString(`<div class="subpanel-header mono" style="display:flex; justify-content:space-between; align-items:center;"><span>`)
		b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.my_posts")))
		b.WriteString(`</span><a class="btn btn-success mono" style="padding:0.22rem 0.55rem; font-size:0.76rem;" href="/me/posts/new">`)
		b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.new_post")))
		b.WriteString(`</a></div><div class="subpanel-body">`)
		if len(myPosts) == 0 {
			b.WriteString(`<div class="kv-key mono">`)
			b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.no_posts")))
			b.WriteString(`</div>`)
		} else {
			b.WriteString(`<div style="overflow-x:auto;"><table class="data-table mono"><thead><tr><th>`)
			b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.col_title")))
			b.WriteString(`</th><th>`)
			b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.col_status")))
			b.WriteString(`</th><th>`)
			b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.col_feedback")))
			b.WriteString(`</th><th>`)
			b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.col_actions")))
			b.WriteString(`</th></tr></thead><tbody>`)
			for _, p := range myPosts {
				statusLabel := string(p.Status)
				if p.Status != domain.PostStatusPublished && p.ModerationStatus != "" {
					statusLabel = p.ModerationStatus
				}
				sub, hasSub := latestPostSub[p.ID]
				if p.Status == domain.PostStatusPublished && hasSub && sub.IsRevision && (sub.Status == domain.ModStatusPending || sub.Status == domain.ModStatusChangesRequested || sub.Status == domain.ModStatusRejected) {
					statusLabel = "published + rev:" + sub.Status
				}
				b.WriteString(`<tr><td><strong>`)
				b.WriteString(html.EscapeString(p.Title))
				b.WriteString(`</strong><div class="kv-key">/datalogs/`)
				b.WriteString(html.EscapeString(p.Slug))
				b.WriteString(`</div></td><td><span class="badge">`)
				b.WriteString(html.EscapeString(statusLabel))
				b.WriteString(`</span></td><td>`)
				if hasSub && sub.ReviewComment != "" {
					b.WriteString(html.EscapeString(sub.ReviewComment))
				} else {
					b.WriteString(`—`)
				}
				b.WriteString(`</td><td style="display:flex; gap:0.35rem; flex-wrap:wrap;">`)
				fmt.Fprintf(&b, `<a class="btn btn-secondary mono" style="padding:0.2rem 0.45rem; font-size:0.74rem;" href="/me/posts/%d/edit">%s</a>`, p.ID, html.EscapeString(i18n.T(lang, "mod.me.btn_edit")))
				fmt.Fprintf(&b, `<a class="btn btn-secondary mono" style="padding:0.2rem 0.45rem; font-size:0.74rem;" href="/me/posts/%d/preview">%s</a>`, p.ID, html.EscapeString(i18n.T(lang, "mod.me.btn_preview")))
				isPending := (hasSub && sub.Status == domain.ModStatusPending) || p.ModerationStatus == domain.ModStatusPending
				if isPending {
					fmt.Fprintf(&b, `<form method="POST" action="/me/posts/%d/withdraw" style="margin:0;"><input type="hidden" name="_csrf" value="%s"><button type="submit" class="btn btn-secondary mono" style="padding:0.2rem 0.45rem; font-size:0.74rem;">%s</button></form>`, p.ID, html.EscapeString(csrfTok), html.EscapeString(i18n.T(lang, "mod.me.btn_withdraw")))
				} else if p.Status != domain.PostStatusPublished {
					fmt.Fprintf(&b, `<form method="POST" action="/me/posts/%d/submit" style="margin:0;"><input type="hidden" name="_csrf" value="%s"><button type="submit" class="btn btn-success mono" style="padding:0.2rem 0.45rem; font-size:0.74rem;">%s</button></form>`, p.ID, html.EscapeString(csrfTok), html.EscapeString(i18n.T(lang, "mod.me.btn_submit")))
				}
				b.WriteString(`</td></tr>`)
			}
			b.WriteString(`</tbody></table></div>`)
		}
		b.WriteString(`</div></div>`)
	}

	if canProject {
		myProjs, _ := h.modSvc.ListMyProjects(ctx, av.AccountUser)
		b.WriteString(`<div class="subpanel" style="margin-bottom:1rem;">`)
		b.WriteString(`<div class="subpanel-header mono" style="display:flex; justify-content:space-between; align-items:center;"><span>`)
		b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.my_projects")))
		b.WriteString(`</span><a class="btn btn-success mono" style="padding:0.22rem 0.55rem; font-size:0.76rem;" href="/me/projects/new">`)
		b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.new_project")))
		b.WriteString(`</a></div><div class="subpanel-body">`)
		if len(myProjs) == 0 {
			b.WriteString(`<div class="kv-key mono">`)
			b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.no_projects")))
			b.WriteString(`</div>`)
		} else {
			b.WriteString(`<div style="overflow-x:auto;"><table class="data-table mono"><thead><tr><th>`)
			b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.col_title")))
			b.WriteString(`</th><th>`)
			b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.col_status")))
			b.WriteString(`</th><th>`)
			b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.col_feedback")))
			b.WriteString(`</th><th>`)
			b.WriteString(html.EscapeString(i18n.T(lang, "mod.me.col_actions")))
			b.WriteString(`</th></tr></thead><tbody>`)
			for _, pr := range myProjs {
				statusLabel := pr.PublishStatus
				if statusLabel == "" {
					statusLabel = domain.PublishStatusDraft
				}
				sub, hasSub := latestProjSub[pr.ID]
				if pr.PublishStatus == domain.PublishStatusPublished && hasSub && sub.IsRevision && (sub.Status == domain.ModStatusPending || sub.Status == domain.ModStatusChangesRequested || sub.Status == domain.ModStatusRejected) {
					statusLabel = "published + rev:" + sub.Status
				}
				b.WriteString(`<tr><td><strong>`)
				b.WriteString(html.EscapeString(pr.Name))
				b.WriteString(`</strong></td><td><span class="badge">`)
				b.WriteString(html.EscapeString(statusLabel))
				b.WriteString(`</span></td><td>`)
				if hasSub && sub.ReviewComment != "" {
					b.WriteString(html.EscapeString(sub.ReviewComment))
				} else {
					b.WriteString(`—`)
				}
				b.WriteString(`</td><td style="display:flex; gap:0.35rem; flex-wrap:wrap;">`)
				fmt.Fprintf(&b, `<a class="btn btn-secondary mono" style="padding:0.2rem 0.45rem; font-size:0.74rem;" href="/me/projects/%d/edit">%s</a>`, pr.ID, html.EscapeString(i18n.T(lang, "mod.me.btn_edit")))
				fmt.Fprintf(&b, `<a class="btn btn-secondary mono" style="padding:0.2rem 0.45rem; font-size:0.74rem;" href="/me/projects/%d/preview">%s</a>`, pr.ID, html.EscapeString(i18n.T(lang, "mod.me.btn_preview")))
				isPending := (hasSub && sub.Status == domain.ModStatusPending) || pr.PublishStatus == domain.PublishStatusPending
				if isPending {
					fmt.Fprintf(&b, `<form method="POST" action="/me/projects/%d/withdraw" style="margin:0;"><input type="hidden" name="_csrf" value="%s"><button type="submit" class="btn btn-secondary mono" style="padding:0.2rem 0.45rem; font-size:0.74rem;">%s</button></form>`, pr.ID, html.EscapeString(csrfTok), html.EscapeString(i18n.T(lang, "mod.me.btn_withdraw")))
				} else if pr.PublishStatus != domain.PublishStatusPublished {
					fmt.Fprintf(&b, `<form method="POST" action="/me/projects/%d/submit" style="margin:0;"><input type="hidden" name="_csrf" value="%s"><button type="submit" class="btn btn-success mono" style="padding:0.2rem 0.45rem; font-size:0.74rem;">%s</button></form>`, pr.ID, html.EscapeString(csrfTok), html.EscapeString(i18n.T(lang, "mod.me.btn_submit")))
				}
				b.WriteString(`</td></tr>`)
			}
			b.WriteString(`</tbody></table></div>`)
		}
		b.WriteString(`</div></div>`)
	}

	// #nosec G203 -- every dynamic value above was escaped with html.EscapeString
	return template.HTML(b.String())
}

func (h *ModerationAuthorHandler) baseAccountData(r *http.Request, titleKey string) AuthorEditorViewData {
	ctx := r.Context()
	sc := LoadSiteContextForRequest(ctx, r, h.settings, nil, "", false)
	ApplyModuleChecker(&sc, h.modCheck)
	sc.AdminPath = "/me"

	sess, user := currentAccountSession(r)
	sc.CurrentUser = user
	var csrfTok string
	if sess != nil {
		csrfTok = sess.CSRFToken
	}

	var mediaList []domain.Media
	if h.media != nil && user != nil {
		mediaList, _ = h.media.ListByUploader(ctx, user.ID)
	}

	return AuthorEditorViewData{
		AccountViewData: AccountViewData{
			SiteContext: sc,
			HeadSEO:     HeadSEO{RobotsMeta: "noindex, nofollow"},
			PageTitle:   i18n.T(sc.Lang, titleKey),
			ActiveNav:   "account",
			CSRFToken:   csrfTok,
			AccountUser: user,
		},
		MediaList:        mediaList,
		CanPublishDirect: h.authz != nil && user != nil && h.authz.Can(ctx, user, rbac.PermPostPublishDirect, nil),
	}
}

// Keep the current selection when editing a post that predates uploader tracking.
func (h *ModerationAuthorHandler) includeSelectedMedia(ctx context.Context, data *AuthorEditorViewData, id string) {
	if id == "" || h.media == nil {
		return
	}
	for _, m := range data.MediaList {
		if m.ID == id {
			return
		}
	}
	if m, err := h.media.GetByID(ctx, id); err == nil {
		data.MediaList = append(data.MediaList, *m)
	}
}

// HandlePostNewGet renders GET /me/posts/new.
func (h *ModerationAuthorHandler) HandlePostNewGet(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if h.authz != nil && !h.authz.Can(r.Context(), user, rbac.PermPostSubmit, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	data := h.baseAccountData(r, "mod.me.new_post")
	h.renderer.RenderPage(w, http.StatusOK, "author_post_editor.html", data)
}

// HandlePostEditGet renders GET /me/posts/{id}/edit with strict IDOR ownership enforcement.
func (h *ModerationAuthorHandler) HandlePostEditGet(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if h.authz != nil && !h.authz.Can(r.Context(), user, rbac.PermPostSubmit, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderNotFound(w, r)
		return
	}
	post, err := h.posts.GetByID(r.Context(), id)
	if err != nil || post.AuthorID != user.ID {
		h.renderNotFound(w, r)
		return
	}

	data := h.baseAccountData(r, "mod.me.edit_post")
	data.EditPost = post
	h.includeSelectedMedia(r.Context(), &data, post.OGImageID)
	data.CoverImageURL = h.mediaURL(r.Context(), post.CoverImageID)
	subs, _ := h.modSvc.ListMySubmissions(r.Context(), user)
	for i := range subs {
		if subs[i].TargetType == domain.ModTargetPost && subs[i].TargetID == post.ID {
			data.ActiveSubmission = &subs[i]
			break
		}
	}
	if r.URL.Query().Get("saved") == "1" {
		data.Success = i18n.T(data.Lang, "mod.me.msg_post_saved")
	}
	if r.URL.Query().Get("staged") == "1" {
		data.Success = i18n.T(data.Lang, "mod.me.msg_revision_staged")
	}
	h.renderer.RenderPage(w, http.StatusOK, "author_post_editor.html", data)
}

func (h *ModerationAuthorHandler) mediaURL(ctx context.Context, mediaID string) string {
	mediaID = strings.TrimSpace(mediaID)
	if mediaID == "" || h.media == nil {
		return ""
	}
	m, err := h.media.GetByID(ctx, mediaID)
	if err != nil || m == nil || m.StoredName == "" {
		return ""
	}
	return "/media/" + m.StoredName
}

func (h *ModerationAuthorHandler) uploadLimit() int64 {
	if h.media != nil {
		return h.media.MaxUploadBytes()
	}
	return cms.MaxUploadBytes
}

// HandlePostSave handles POST /me/posts/save (draft save, submit-for-review, or publish_direct when permitted).
// Supports multipart cover image upload (`cover_image`), retention (`cover_image_id`), and removal (`remove_cover`).
func (h *ModerationAuthorHandler) HandlePostSave(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if isMultipartRequest(r) {
		limit := h.uploadLimit()
		r.Body = http.MaxBytesReader(w, r.Body, limit+(2<<20))
		// #nosec G120 -- request body bounded by MaxBytesReader above
		if err := r.ParseMultipartForm(limit + (1 << 20)); err != nil {
			data := h.baseAccountData(r, "mod.me.edit_post")
			data.Error = "Invalid multipart upload: " + err.Error()
			h.renderer.RenderPage(w, uploadHTTPStatus(err), "author_post_editor.html", data)
			return
		}
	}
	var postID int64
	if rawID := strings.TrimSpace(r.FormValue("id")); rawID != "" {
		parsed, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || parsed <= 0 {
			h.renderNotFound(w, r)
			return
		}
		postID = parsed
	}
	var tags []string
	for _, t := range strings.Split(r.FormValue("tags"), ",") {
		t = strings.TrimSpace(t)
		if t != "" {
			tags = append(tags, t)
		}
	}

	removeCover := r.FormValue("remove_cover") == "true" || r.FormValue("remove_cover") == "on" || r.FormValue("remove_cover") == "1"
	submittedCoverID := strings.TrimSpace(r.FormValue("cover_image_id"))
	_, coverFieldPresent := r.Form["cover_image_id"]

	var oldCoverID, uploadedCoverID string
	var existingPost *domain.Post
	if postID > 0 && h.posts != nil {
		if ex, gErr := h.posts.GetByID(r.Context(), postID); gErr == nil && ex != nil {
			if ex.AuthorID == user.ID || (h.authz != nil && h.authz.Can(r.Context(), user, rbac.PermPostPublishDirect, nil)) {
				existingPost = ex
				oldCoverID = ex.CoverImageID
			}
		}
	}

	if postID > 0 && existingPost == nil {
		h.renderNotFound(w, r)
		return
	}
	if submittedCoverID != "" && submittedCoverID != oldCoverID {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	intent := strings.TrimSpace(r.FormValue("intent"))
	in := moderation.AuthorPostInput{
		ID:             postID,
		Slug:           r.FormValue("slug"),
		Title:          r.FormValue("title"),
		Summary:        r.FormValue("summary"),
		BodyMD:         r.FormValue("body_md"),
		Tags:           tags,
		SEOTitle:       r.FormValue("seo_title"),
		SEODescription: r.FormValue("seo_description"),
		OGImageID:      r.FormValue("og_image_id"),
		CoverImageID:   submittedCoverID,
		PublishDirect:  intent == "publish",
	}

	newCoverID := submittedCoverID
	if removeCover {
		newCoverID = ""
	} else if isMultipartRequest(r) && h.media != nil {
		file, hdr, fErr := r.FormFile("cover_image")
		if fErr == nil {
			defer file.Close()
			if hdr.Size > 0 {
				m, upErr := h.media.UploadForUser(r.Context(), hdr.Filename, file, false, user.ID)
				if upErr != nil {
					data := h.baseAccountData(r, "mod.me.edit_post")
					data.Error = upErr.Error()
					data.EditPost = &domain.Post{
						ID:             postID,
						Slug:           in.Slug,
						Title:          in.Title,
						Summary:        in.Summary,
						BodyMD:         in.BodyMD,
						Tags:           tags,
						SEOTitle:       in.SEOTitle,
						SEODescription: in.SEODescription,
						OGImageID:      in.OGImageID,
						CoverImageID:   oldCoverID,
					}
					data.CoverImageURL = h.mediaURL(r.Context(), oldCoverID)
					h.renderer.RenderPage(w, uploadHTTPStatus(upErr), "author_post_editor.html", data)
					return
				}
				uploadedCoverID = m.ID
				newCoverID = m.ID
			}
		} else if !errors.Is(fErr, http.ErrMissingFile) {
			data := h.baseAccountData(r, "mod.me.edit_post")
			data.Error = "Invalid cover image upload"
			h.renderer.RenderPage(w, http.StatusBadRequest, "author_post_editor.html", data)
			return
		}
	}
	if !removeCover && uploadedCoverID == "" && existingPost != nil && submittedCoverID == "" && !coverFieldPresent {
		newCoverID = existingPost.CoverImageID
	}
	in.CoverImageID = newCoverID

	post, revSub, err := h.modSvc.SaveAuthorPost(r.Context(), user, in)
	if err != nil {
		if uploadedCoverID != "" && h.media != nil {
			_ = h.media.DeleteIfUnreferenced(r.Context(), uploadedCoverID)
		}
		if err == domain.ErrNotFound {
			h.renderNotFound(w, r)
			return
		}
		data := h.baseAccountData(r, "mod.me.edit_post")
		data.Error = err.Error()
		data.EditPost = &domain.Post{
			ID:             postID,
			Slug:           in.Slug,
			Title:          in.Title,
			Summary:        in.Summary,
			BodyMD:         in.BodyMD,
			Tags:           tags,
			SEOTitle:       in.SEOTitle,
			SEODescription: in.SEODescription,
			OGImageID:      in.OGImageID,
			CoverImageID:   oldCoverID,
		}
		data.CoverImageURL = h.mediaURL(r.Context(), oldCoverID)
		status := http.StatusUnprocessableEntity
		if err == domain.ErrForbidden {
			status = http.StatusForbidden
		}
		h.renderer.RenderPage(w, status, "author_post_editor.html", data)
		return
	}

	if revSub != nil {
		// Staged revision stores CoverImageID in submission metadata; keep newly uploaded file until review.
		redirectModeration(w, r, fmt.Sprintf("/me/posts/%d/edit?staged=1", post.ID))
		return
	}

	if oldCoverID != "" && oldCoverID != post.CoverImageID && h.media != nil {
		_ = h.media.DeleteIfUnreferenced(r.Context(), oldCoverID)
	}

	if intent == "submit" && post.Status != domain.PostStatusPublished {
		if _, sErr := h.modSvc.SubmitPostForReview(r.Context(), user, post.ID); sErr != nil {
			redirectModeration(w, r, fmt.Sprintf("/me/posts/%d/edit?err=%s", post.ID, url.QueryEscape(sErr.Error())))
			return
		}
	}
	redirectModeration(w, r, fmt.Sprintf("/me/posts/%d/edit?saved=1", post.ID))
}

// HandlePostImageUpload handles POST /me/posts/upload-image for inline Markdown image insertion.
func (h *ModerationAuthorHandler) HandlePostImageUpload(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if user == nil {
		writeJSONError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	if h.authz == nil || !h.authz.Can(r.Context(), user, rbac.PermPostSubmit, nil) {
		writeJSONError(w, http.StatusForbidden, "Forbidden")
		return
	}
	if h.modSvc != nil {
		if warns, err := h.modSvc.ListActiveWarningsForUser(r.Context(), user.ID); err == nil {
			for _, act := range warns {
				if act.ActionType == domain.ModActionMute || act.ActionType == domain.ModActionBan {
					writeJSONError(w, http.StatusForbidden, "Account is restricted from uploading images")
					return
				}
			}
		}
	}
	handleInlineImageUpload(w, r, h.media, user.ID)
}

// HandlePostSubmit handles POST /me/posts/{id}/submit.
func (h *ModerationAuthorHandler) HandlePostSubmit(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderNotFound(w, r)
		return
	}
	if _, err := h.modSvc.SubmitPostForReview(r.Context(), user, id); err != nil {
		if err == domain.ErrNotFound {
			h.renderNotFound(w, r)
			return
		}
		if err == domain.ErrForbidden {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		redirectModeration(w, r, "/me?err="+url.QueryEscape(err.Error()))
		return
	}
	redirectModeration(w, r, "/me")
}

// HandlePostWithdraw handles POST /me/posts/{id}/withdraw.
func (h *ModerationAuthorHandler) HandlePostWithdraw(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderNotFound(w, r)
		return
	}
	if err := h.modSvc.WithdrawPost(r.Context(), user, id); err != nil {
		if err == domain.ErrNotFound {
			h.renderNotFound(w, r)
			return
		}
		redirectModeration(w, r, "/me?err="+url.QueryEscape(err.Error()))
		return
	}
	redirectModeration(w, r, "/me")
}

// HandlePostPreview renders GET /me/posts/{id}/preview with noindex headers.
func (h *ModerationAuthorHandler) HandlePostPreview(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderNotFound(w, r)
		return
	}
	post, err := h.posts.GetByID(r.Context(), id)
	if err != nil {
		h.renderNotFound(w, r)
		return
	}
	if err := h.modSvc.CheckPostPreviewAccess(r.Context(), user, post); err != nil {
		h.renderNotFound(w, r)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Cache-Control", "no-store")
	data := h.baseAccountData(r, "mod.me.btn_preview")
	data.PreviewKind = domain.ModTargetPost
	data.PreviewTitle = post.Title
	data.PreviewMeta = fmt.Sprintf("/datalogs/%s · %s", post.Slug, fallbackStr(post.ModerationStatus, string(post.Status)))
	data.PreviewCoverURL = h.mediaURL(r.Context(), post.CoverImageID)
	data.CoverImageURL = data.PreviewCoverURL
	// #nosec G203 -- sanitized with bluemonday.UGCPolicy()
	data.PreviewBodyHTML = template.HTML(post.BodyHTML)
	data.PreviewTags = post.Tags
	data.PreviewVerified = post.ModeratorVerified
	h.renderer.RenderPage(w, http.StatusOK, "author_preview.html", data)
}

// HandlePostMarkdownPreview renders HTMX sanitized Markdown live preview for POST /me/posts/preview-md.
func (h *ModerationAuthorHandler) HandlePostMarkdownPreview(w http.ResponseWriter, r *http.Request) {
	rendered, err := h.md.Render(r.FormValue("body_md"))
	if err != nil {
		http.Error(w, "Render error", http.StatusBadRequest)
		return
	}
	var buf bytes.Buffer
	buf.WriteString(`<div class="article-body markdown-content">`)
	buf.WriteString(rendered)
	buf.WriteString(`</div>`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buf.Bytes()) // #nosec G705 -- sanitized HTML from bluemonday
}

// HandleProjectNewGet renders GET /me/projects/new (404 when constructs disabled).
func (h *ModerationAuthorHandler) HandleProjectNewGet(w http.ResponseWriter, r *http.Request) {
	if !h.constructsEnabled() || h.construct == nil {
		h.renderNotFound(w, r)
		return
	}
	_, user := currentAccountSession(r)
	if h.authz != nil && !h.authz.Can(r.Context(), user, rbac.PermProjectSubmit, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	data := h.baseAccountData(r, "mod.me.new_project")
	data.CanPublishDirect = h.authz != nil && h.authz.Can(r.Context(), user, rbac.PermProjectPublishDirect, nil)
	h.renderer.RenderPage(w, http.StatusOK, "author_project_editor.html", data)
}

// HandleProjectEditGet renders GET /me/projects/{id}/edit with strict IDOR ownership check.
func (h *ModerationAuthorHandler) HandleProjectEditGet(w http.ResponseWriter, r *http.Request) {
	if !h.constructsEnabled() || h.construct == nil {
		h.renderNotFound(w, r)
		return
	}
	_, user := currentAccountSession(r)
	if h.authz != nil && !h.authz.Can(r.Context(), user, rbac.PermProjectSubmit, nil) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderNotFound(w, r)
		return
	}
	proj, err := h.construct.GetByID(r.Context(), id)
	if err != nil || proj.AuthorID != user.ID {
		h.renderNotFound(w, r)
		return
	}
	data := h.baseAccountData(r, "mod.me.edit_project")
	data.EditProject = proj
	h.includeSelectedMedia(r.Context(), &data, proj.OGImageID)
	data.CanPublishDirect = h.authz != nil && h.authz.Can(r.Context(), user, rbac.PermProjectPublishDirect, nil)
	subs, _ := h.modSvc.ListMySubmissions(r.Context(), user)
	for i := range subs {
		if subs[i].TargetType == domain.ModTargetProject && subs[i].TargetID == proj.ID {
			data.ActiveSubmission = &subs[i]
			break
		}
	}
	if r.URL.Query().Get("saved") == "1" {
		data.Success = i18n.T(data.Lang, "mod.me.msg_project_saved")
	}
	if r.URL.Query().Get("staged") == "1" {
		data.Success = i18n.T(data.Lang, "mod.me.msg_revision_staged")
	}
	h.renderer.RenderPage(w, http.StatusOK, "author_project_editor.html", data)
}

// HandleProjectSave handles POST /me/projects/save.
func (h *ModerationAuthorHandler) HandleProjectSave(w http.ResponseWriter, r *http.Request) {
	if !h.constructsEnabled() || h.construct == nil {
		h.renderNotFound(w, r)
		return
	}
	_, user := currentAccountSession(r)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	var projID int64
	if rawID := strings.TrimSpace(r.FormValue("id")); rawID != "" {
		parsed, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || parsed <= 0 {
			h.renderNotFound(w, r)
			return
		}
		projID = parsed
	}
	var stack []string
	for _, t := range strings.Split(r.FormValue("stack_tags"), ",") {
		t = strings.TrimSpace(t)
		if t != "" {
			stack = append(stack, t)
		}
	}
	intent := strings.TrimSpace(r.FormValue("intent"))
	in := moderation.AuthorProjectInput{
		ID:             projID,
		Slug:           r.FormValue("slug"),
		Name:           r.FormValue("name"),
		Description:    r.FormValue("description"),
		StackTags:      stack,
		RepoURL:        r.FormValue("repo_url"),
		LiveURL:        r.FormValue("live_url"),
		SEOTitle:       r.FormValue("seo_title"),
		SEODescription: r.FormValue("seo_description"),
		OGImageID:      r.FormValue("og_image_id"),
		PublishDirect:  intent == "publish",
	}

	proj, revSub, err := h.modSvc.SaveAuthorProject(r.Context(), user, in)
	if err != nil {
		if err == domain.ErrNotFound {
			h.renderNotFound(w, r)
			return
		}
		data := h.baseAccountData(r, "mod.me.edit_project")
		data.Error = err.Error()
		data.EditProject = &domain.Construct{
			ID:             projID,
			Slug:           in.Slug,
			Name:           in.Name,
			Description:    in.Description,
			StackTags:      stack,
			RepoURL:        in.RepoURL,
			LiveURL:        in.LiveURL,
			SEOTitle:       in.SEOTitle,
			SEODescription: in.SEODescription,
			OGImageID:      in.OGImageID,
		}
		status := http.StatusUnprocessableEntity
		if err == domain.ErrForbidden {
			status = http.StatusForbidden
		}
		h.renderer.RenderPage(w, status, "author_project_editor.html", data)
		return
	}

	if revSub != nil {
		redirectModeration(w, r, fmt.Sprintf("/me/projects/%d/edit?staged=1", proj.ID))
		return
	}
	if intent == "submit" && proj.PublishStatus != domain.PublishStatusPublished {
		if _, sErr := h.modSvc.SubmitProjectForReview(r.Context(), user, proj.ID); sErr != nil {
			redirectModeration(w, r, fmt.Sprintf("/me/projects/%d/edit?err=%s", proj.ID, url.QueryEscape(sErr.Error())))
			return
		}
	}
	redirectModeration(w, r, fmt.Sprintf("/me/projects/%d/edit?saved=1", proj.ID))
}

// HandleProjectSubmit handles POST /me/projects/{id}/submit.
func (h *ModerationAuthorHandler) HandleProjectSubmit(w http.ResponseWriter, r *http.Request) {
	if !h.constructsEnabled() || h.construct == nil {
		h.renderNotFound(w, r)
		return
	}
	_, user := currentAccountSession(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderNotFound(w, r)
		return
	}
	if _, err := h.modSvc.SubmitProjectForReview(r.Context(), user, id); err != nil {
		if err == domain.ErrNotFound {
			h.renderNotFound(w, r)
			return
		}
		if err == domain.ErrForbidden {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		redirectModeration(w, r, "/me?err="+url.QueryEscape(err.Error()))
		return
	}
	redirectModeration(w, r, "/me")
}

// HandleProjectWithdraw handles POST /me/projects/{id}/withdraw.
func (h *ModerationAuthorHandler) HandleProjectWithdraw(w http.ResponseWriter, r *http.Request) {
	if !h.constructsEnabled() || h.construct == nil {
		h.renderNotFound(w, r)
		return
	}
	_, user := currentAccountSession(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderNotFound(w, r)
		return
	}
	if err := h.modSvc.WithdrawProject(r.Context(), user, id); err != nil {
		if err == domain.ErrNotFound {
			h.renderNotFound(w, r)
			return
		}
		redirectModeration(w, r, "/me?err="+url.QueryEscape(err.Error()))
		return
	}
	redirectModeration(w, r, "/me")
}

// HandleProjectPreview renders GET /me/projects/{id}/preview with noindex headers.
func (h *ModerationAuthorHandler) HandleProjectPreview(w http.ResponseWriter, r *http.Request) {
	if !h.constructsEnabled() || h.construct == nil {
		h.renderNotFound(w, r)
		return
	}
	_, user := currentAccountSession(r)
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderNotFound(w, r)
		return
	}
	proj, err := h.construct.GetByID(r.Context(), id)
	if err != nil {
		h.renderNotFound(w, r)
		return
	}
	if err := h.modSvc.CheckProjectPreviewAccess(r.Context(), user, proj); err != nil {
		h.renderNotFound(w, r)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Cache-Control", "no-store")
	data := h.baseAccountData(r, "mod.me.btn_preview")
	data.PreviewKind = domain.ModTargetProject
	data.PreviewTitle = proj.Name
	data.PreviewMeta = fmt.Sprintf("/constructs · %s", proj.PublishStatus)
	rendered, _ := h.md.Render(proj.Description)
	// #nosec G203 -- sanitized with bluemonday.UGCPolicy()
	data.PreviewBodyHTML = template.HTML(rendered)
	data.PreviewTags = proj.StackTags
	data.PreviewVerified = proj.ModeratorVerified
	data.PreviewRepoURL = proj.RepoURL
	data.PreviewLiveURL = proj.LiveURL
	h.renderer.RenderPage(w, http.StatusOK, "author_preview.html", data)
}

// HandleReportCreate handles authenticated user complaints submitted via POST /reports.
func (h *ModerationAuthorHandler) HandleReportCreate(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if user == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	targetType := strings.TrimSpace(r.FormValue("target_type"))
	targetID, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("target_id")), 10, 64)
	if err != nil || targetID <= 0 {
		http.Error(w, "Invalid target", http.StatusBadRequest)
		return
	}
	reasonCode := strings.TrimSpace(r.FormValue("reason_code"))
	details := strings.TrimSpace(r.FormValue("details"))
	returnTo := safeAccountRedirect(r.FormValue("return_to"), h.adminPath)
	if returnTo == "/me" && strings.TrimSpace(r.FormValue("return_to")) == "" {
		returnTo = "/"
	}

	u, parseErr := url.Parse(returnTo)
	if parseErr != nil {
		u = &url.URL{Path: "/"}
	}
	q := u.Query()
	if _, err := h.modSvc.CreateReport(r.Context(), user, targetType, targetID, reasonCode, details); err != nil {
		q.Set("report_err", err.Error())
		u.RawQuery = q.Encode()
		redirectModeration(w, r, u.String())
		return
	}
	q.Set("reported", "1")
	u.RawQuery = q.Encode()
	redirectModeration(w, r, u.String())
}
