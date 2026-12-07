package handler

import (
	"errors"
	"net/http"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/turnstile"
)

// SetupHandler handles the first-run installation wizard (/setup).
type SetupHandler struct {
	renderer  *TemplateRenderer
	setup     *cms.SetupService
	media     *cms.MediaService
	csrf      *auth.CSRFManager
	turnstile *turnstile.Service
}

// NewSetupHandler creates a SetupHandler.
func NewSetupHandler(renderer *TemplateRenderer, setup *cms.SetupService, media *cms.MediaService, csrf *auth.CSRFManager, ts *turnstile.Service) *SetupHandler {
	return &SetupHandler{
		renderer:  renderer,
		setup:     setup,
		media:     media,
		csrf:      csrf,
		turnstile: ts,
	}
}

// HandleGet renders the setup wizard form with a signed CSRF token.
func (h *SetupHandler) HandleGet(w http.ResponseWriter, r *http.Request) {
	tok, err := h.csrf.GenerateToken()
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if err := h.csrf.SetFormCookie(r.Context(), w, tok); err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	sc := SiteContext{
		SiteName:     "SimpleCMS",
		Lang:         "RU",
		DefaultTheme: "gnome-dark",
	}
	if h.turnstile != nil {
		tsCfg := h.turnstile.PublicConfig(r.Context(), "setup")
		sc.TurnstileAnyEnabled = h.turnstile.IsAnyEnabled(r.Context())
		sc.TurnstileEnabled = tsCfg.Enabled
		sc.TurnstileSiteKey = tsCfg.SiteKey
		sc.TurnstileWidgetMode = tsCfg.WidgetMode
	}

	data := PageViewData{
		SiteContext:     sc,
		PageTitle:       "Setup Wizard",
		PageDescription: "Initialize SimpleCMS Node",
		IsSetupPage:     true,
		CSRFToken:       tok,
		Form: cms.SetupInput{
			SiteLang:     "RU",
			DefaultTheme: "gnome-dark",
		},
	}
	h.renderer.RenderPage(w, http.StatusOK, "setup.html", data)
}

// HandlePost validates CSRF, uploads optional media, completes setup, and locks /setup*.
func (h *SetupHandler) HandlePost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
	// #nosec G120 -- request body bounded by MaxBytesReader above
	if err := r.ParseMultipartForm(12 << 20); err != nil {
		h.renderError(w, r, cms.SetupInput{SiteLang: "RU", DefaultTheme: "gnome-dark"}, "Invalid multipart form submission")
		return
	}

	if err := h.csrf.VerifyFormToken(r); err != nil {
		http.Error(w, "Invalid CSRF token", http.StatusForbidden)
		return
	}

	input := cms.SetupInput{
		SiteName:          r.FormValue("site_name"),
		SiteDomain:        r.FormValue("site_domain"),
		SiteSubtitle:      r.FormValue("site_subtitle"),
		SiteLang:          r.FormValue("site_lang"),
		DefaultTheme:      r.FormValue("default_theme"),
		OwnerName:         r.FormValue("owner_name"),
		OwnerRole:         r.FormValue("owner_role"),
		OwnerBio:          r.FormValue("owner_bio"),
		AdminUser:         r.FormValue("admin_user"),
		AdminPass:         r.FormValue("admin_pass"),
		FeatureDatalogs:   r.FormValue("feature_datalogs") == "true",
		FeatureConstructs: r.FormValue("feature_constructs") == "true",
		FeatureCLI:        r.FormValue("feature_cli") == "true",
		FeatureTelemetry:  r.FormValue("feature_telemetry") == "true",
		FeatureAnalytics:  r.FormValue("feature_analytics") == "true",
	}

	// Optional avatar upload with optional Floyd-Steinberg dithering
	if h.media != nil {
		if file, hdr, err := r.FormFile("avatar_file"); err == nil {
			defer file.Close()
			dither := r.FormValue("avatar_dither") == "true"
			m, upErr := h.media.Upload(r.Context(), hdr.Filename, file, dither)
			if upErr != nil {
				h.renderError(w, r, input, "Avatar upload error: "+upErr.Error())
				return
			}
			input.OwnerAvatarID = m.ID
		}
		if file, hdr, err := r.FormFile("banner_file"); err == nil {
			defer file.Close()
			m, upErr := h.media.Upload(r.Context(), hdr.Filename, file, false)
			if upErr != nil {
				h.renderError(w, r, input, "Banner upload error: "+upErr.Error())
				return
			}
			input.OwnerBannerID = m.ID
		}
	}

	if err := h.setup.CompleteSetup(r.Context(), input); err != nil {
		if errors.Is(err, domain.ErrLocked) {
			http.NotFound(w, r)
			return
		}
		h.renderError(w, r, input, err.Error())
		return
	}

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (h *SetupHandler) renderError(w http.ResponseWriter, r *http.Request, form cms.SetupInput, errMsg string) {
	tok, _ := h.csrf.GenerateToken()
	_ = h.csrf.SetFormCookie(r.Context(), w, tok)
	if form.DefaultTheme == "" {
		form.DefaultTheme = "gnome-dark"
	}
	if form.SiteLang == "" {
		form.SiteLang = "RU"
	}

	h.renderer.RenderPage(w, http.StatusUnprocessableEntity, "setup.html", PageViewData{
		SiteContext: SiteContext{
			SiteName:     "SimpleCMS",
			Lang:         form.SiteLang,
			DefaultTheme: form.DefaultTheme,
		},
		PageTitle:   "Setup Wizard",
		IsSetupPage: true,
		CSRFToken:   tok,
		Error:       errMsg,
		Form:        form,
	})
}
