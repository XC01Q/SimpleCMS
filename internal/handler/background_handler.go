package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/security"
)

// BuiltinBackgroundScenes enumerates scene IDs shipped with the background v2 engine.
var BuiltinBackgroundScenes = []string{"calabi-yau", "clifford-attractor", "lorenz", "flow-field", "torus-knot", "superformula", "lissajous-ribbons", "domain-coloring", "mandelbrot-julia", "wave-interference", "rose-spirograph", "de-jong", "aizawa", "pcb-growth"}

// IsValidBackgroundScene reports whether id is a valid known background scene slug.
func IsValidBackgroundScene(id string) bool {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, s := range BuiltinBackgroundScenes {
		if s == norm {
			return true
		}
	}
	return false
}

func allowedScenes(csv string) []string {
	var scenes []string
	seen := map[string]bool{}
	for _, s := range strings.Split(csv, ",") {
		s = strings.ToLower(strings.TrimSpace(s))
		if IsValidBackgroundScene(s) && !seen[s] {
			scenes = append(scenes, s)
			seen[s] = true
		}
	}
	if len(scenes) == 0 {
		return BuiltinBackgroundScenes
	}
	return scenes
}

func sceneAllowed(csv, scene string) bool {
	return IsValidBackgroundScene(scene) && strings.Contains(","+csv+",", ","+scene+",")
}

// NormalizeBackgroundMode normalizes requested background engine mode values cleanly.
func NormalizeBackgroundMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "generative", "scene":
		return "scene"
	case "rotate":
		return "rotate"
	case "static":
		return "static"
	case "off":
		return "off"
	default:
		return "static"
	}
}

// BackgroundHandler serves per-user /me/background preferences, event FX SSE, and renders the /me portal slot.
type BackgroundHandler struct {
	repo     domain.BackgroundPrefsRepository
	settings domain.SettingsRepository
	renderer *TemplateRenderer
	modCheck func(string) bool
	bus      *eventbus.Bus
	userAuth func(*http.Request) (*domain.UserSession, *domain.User)
	sseLimit *security.SSELimiter
}

// NewBackgroundHandler constructs BackgroundHandler and registers the /me dashboard background slot.
func NewBackgroundHandler(renderer *TemplateRenderer, repo domain.BackgroundPrefsRepository, settings domain.SettingsRepository) *BackgroundHandler {
	h := &BackgroundHandler{
		renderer: renderer,
		repo:     repo,
		settings: settings,
		sseLimit: security.NewSSELimiter(5, 200),
	}
	if renderer != nil {
		renderer.RegisterSlot("me.dashboard", "background", 30, h.renderMeBackgroundSlot)
	}
	return h
}

// SetModuleChecker attaches module enablement state.
func (h *BackgroundHandler) SetModuleChecker(fn func(string) bool) {
	h.modCheck = fn
}

// SetEventBus attaches the domain EventBus for live visual feedback cues.
func (h *BackgroundHandler) SetEventBus(bus *eventbus.Bus) {
	h.bus = bus
}

// SetUserAuthenticator attaches optional user session resolution for SSE event filtering.
func (h *BackgroundHandler) SetUserAuthenticator(fn func(*http.Request) (*domain.UserSession, *domain.User)) {
	h.userAuth = fn
}

// HandleEventFXSSE streams non-PII visual cue triggers from enabled EventBus modules.
func (h *BackgroundHandler) HandleEventFXSSE(w http.ResponseWriter, r *http.Request) {
	if h.settings != nil {
		if v, err := h.settings.Get(r.Context(), "background_event_effects"); err == nil && strings.EqualFold(strings.TrimSpace(v), "off") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported", http.StatusInternalServerError)
		return
	}
	release, ok := h.sseLimit.Acquire(auth.ClientIP(r))
	if !ok {
		http.Error(w, "Too many active streams", http.StatusTooManyRequests)
		return
	}
	defer release()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	_, _ = fmt.Fprint(w, ": ok\n\n")
	flusher.Flush()

	if h.bus == nil {
		<-r.Context().Done()
		return
	}

	var viewerID int64
	_, cu := currentAccountSession(r)
	if cu == nil && h.userAuth != nil {
		_, cu = h.userAuth(r)
	}
	if cu != nil {
		viewerID = cu.ID
	}

	modOn := func(id string) bool {
		return h.modCheck != nil && h.modCheck(id)
	}

	ch, unsub := h.bus.Subscribe("domain", 32)
	defer unsub()

	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			cueName, cueModule, accent := mapEventToBGFXCue(ev, viewerID, modOn)
			if cueName == "" {
				continue
			}
			b, err := json.Marshal(map[string]any{
				"kind":   cueName,
				"module": cueModule,
				"accent": accent,
			})
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", cueName, b)
			flusher.Flush()
		}
	}
}

func mapEventToBGFXCue(ev eventbus.Event, viewerID int64, modOn func(string) bool) (string, string, int) {
	switch ev.Type {
	case eventbus.EventCommentCreated:
		if !modOn("comments") {
			return "", "", 0
		}
		switch p := ev.Payload.(type) {
		case eventbus.CommentEventPayload:
			if p.Status != "approved" {
				return "", "", 0
			}
		case *eventbus.CommentEventPayload:
			if p == nil || p.Status != "approved" {
				return "", "", 0
			}
		default:
			return "", "", 0
		}
		return "comment", "comments", 0
	case eventbus.EventReactionAdded:
		if !modOn("reactions") {
			return "", "", 0
		}
		return "reaction", "reactions", 1
	case eventbus.EventNotificationCreated:
		if !modOn("notifications") || viewerID <= 0 {
			return "", "", 0
		}
		switch p := ev.Payload.(type) {
		case eventbus.NotificationEventPayload:
			if p.UserID != viewerID {
				return "", "", 0
			}
		case *eventbus.NotificationEventPayload:
			if p == nil || p.UserID != viewerID {
				return "", "", 0
			}
		default:
			return "", "", 0
		}
		return "notification", "notifications", 2
	case eventbus.EventPostApproved, eventbus.EventProjectApproved, eventbus.EventPostPublished:
		if !modOn("moderation") {
			return "", "", 0
		}
		return "moderation", "moderation", 1
	default:
		return "", "", 0
	}
}

// HandleSaveUserPref persists the active logged-in account's personal background preferences.
func (h *BackgroundHandler) HandleSaveUserPref(w http.ResponseWriter, r *http.Request) {
	_, user := currentAccountSession(r)
	if user == nil || h.repo == nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	var mode, scene, preset, seed string
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var in struct {
			Mode   string `json:"mode"`
			Scene  string `json:"scene"`
			Preset string `json:"preset"`
			Seed   string `json:"seed"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}
		mode, scene, preset, seed = in.Mode, in.Scene, in.Preset, in.Seed
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Bad request", http.StatusBadRequest)
			return
		}
		mode = r.FormValue("mode")
		scene = r.FormValue("scene")
		preset = r.FormValue("preset")
		seed = r.FormValue("seed")
	}

	normMode := ""
	if strings.TrimSpace(mode) != "" {
		raw := strings.ToLower(strings.TrimSpace(mode))
		normMode = NormalizeBackgroundMode(raw)
		if raw != normMode && raw != "generative" {
			http.Error(w, "Invalid mode", http.StatusUnprocessableEntity)
			return
		}
	}
	normScene := strings.ToLower(strings.TrimSpace(scene))
	all, err := h.settings.GetAll(r.Context())
	if err != nil {
		http.Error(w, "Settings unavailable", http.StatusInternalServerError)
		return
	}
	if normScene != "" && !sceneAllowed(strings.Join(allowedScenes(all["background_allowed_scenes"]), ","), normScene) {
		http.Error(w, "Invalid scene", http.StatusUnprocessableEntity)
		return
	}
	normPreset, perr := domain.ValidateOptionalText("preset", preset, 32)
	normSeed, serr := domain.ValidateOptionalText("seed", seed, 64)
	if perr != nil || serr != nil {
		http.Error(w, "Invalid background options", http.StatusUnprocessableEntity)
		return
	}
	err = h.repo.Upsert(r.Context(), &domain.UserBackgroundPref{
		UserID: user.ID,
		Mode:   normMode,
		Scene:  normScene,
		Preset: normPreset,
		Seed:   normSeed,
	})
	if err != nil {
		if strings.Contains(r.Header.Get("Accept"), "application/json") {
			http.Error(w, "Save failed", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/me?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}

	if strings.Contains(r.Header.Get("Content-Type"), "application/json") || strings.Contains(r.Header.Get("Accept"), "application/json") {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":     true,
			"mode":   normMode,
			"scene":  normScene,
			"preset": normPreset,
			"seed":   normSeed,
		})
		return
	}
	http.Redirect(w, r, "/me?msg=profile", http.StatusSeeOther)
}

func (h *BackgroundHandler) renderMeBackgroundSlot(data any) template.HTML {
	av, ok := data.(AccountViewData)
	if !ok || av.AccountUser == nil || h.repo == nil || !av.ModBackground {
		return ""
	}
	curMode, curScene := "", ""
	if pref, err := h.repo.GetByUser(context.Background(), av.AccountUser.ID); err == nil && pref != nil {
		curMode = pref.Mode
		curScene = pref.Scene
	}

	var b strings.Builder
	b.WriteString(`<section class="subpanel" style="margin-bottom:1rem;">`)
	fmt.Fprintf(&b, `<div class="subpanel-header mono">%s</div>`, html.EscapeString(i18n.T(av.Lang, "bg.me_heading")))
	b.WriteString(`<div class="subpanel-body"><form method="POST" action="/me/background" class="form-grid">`)
	fmt.Fprintf(&b, `<input type="hidden" name="_csrf" value="%s">`, html.EscapeString(av.CSRFToken))

	fmt.Fprintf(&b, `<div class="field"><label for="me_bg_mode">%s</label><select id="me_bg_mode" name="mode">`, html.EscapeString(i18n.T(av.Lang, "bg.label.mode")))
	fmt.Fprintf(&b, `<option value="">—</option>`)
	for _, opt := range []string{"scene", "rotate", "static", "off"} {
		sel := ""
		if curMode == opt {
			sel = " selected"
		}
		fmt.Fprintf(&b, `<option value="%s"%s>%s</option>`, opt, sel, html.EscapeString(i18n.T(av.Lang, "bg.mode."+opt)))
	}
	b.WriteString(`</select></div>`)

	fmt.Fprintf(&b, `<div class="field"><label for="me_bg_scene">%s</label><select id="me_bg_scene" name="scene">`, html.EscapeString(i18n.T(av.Lang, "bg.label.scene")))
	fmt.Fprintf(&b, `<option value="">—</option>`)
	for _, sID := range allowedScenes(av.AllowedBgScenes) {
		sel := ""
		if curScene == sID {
			sel = " selected"
		}
		fmt.Fprintf(&b, `<option value="%s"%s>%s</option>`, sID, sel, html.EscapeString(i18n.T(av.Lang, "bg.scene."+sID)))
	}
	b.WriteString(`</select></div>`)

	fmt.Fprintf(&b, `<div class="field full" style="display:flex; justify-content:flex-end;"><button type="submit" class="btn btn-secondary mono">%s</button></div>`, html.EscapeString(i18n.T(av.Lang, "acct.me.save_profile_btn")))
	b.WriteString(`</form></div></section>`)
	// #nosec G203 -- HTML escaped inside slot builder
	return template.HTML(b.String())
}
