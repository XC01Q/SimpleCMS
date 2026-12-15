package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/i18n"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/server"
	"github.com/simplecms/simplecms/web"
)

func TestBackgroundV2EngineManifestBudgetsPresetsCLIAndProfilePrefs(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := server.New(config.Config{
		Addr:     ":0",
		MediaDir: t.TempDir(),
		BaseURL:  "https://node.example.org",
		Preset:   "full",
		Secret:   "bg-v2-test-secret-key-0123456789",
	}, db, bus, logger)
	if err := srv.SetupService().CompleteSetup(ctx, cms.SetupInput{
		AdminUser:         "admin",
		AdminPass:         "StrongPass!2026",
		SiteName:          "CyberNode",
		SiteLang:          "EN",
		DefaultTheme:      "gnome-dark",
		Preset:            "full",
		FeatureDatalogs:   true,
		FeatureConstructs: true,
		FeatureCLI:        true,
		FeatureTelemetry:  true,
		FeatureAnalytics:  true,
	}); err != nil {
		t.Fatalf("CompleteSetup: %v", err)
	}
	if err := srv.Registry().ApplyPreset(ctx, "full"); err != nil {
		t.Fatalf("ApplyPreset full: %v", err)
	}

	// 1. Strict embedded JS budget verification & zero inline/eval checks.
	budgets := map[string]int{
		"static/js/background.js": 4096,
		"static/js/bg/core.js":    10240,
		"static/js/bg/panel.js":   8192,
		"static/js/bg/effects.js": 4096,
	}
	for p, maxBytes := range budgets {
		b, err := fs.ReadFile(web.FS, p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		if len(b) > maxBytes {
			t.Fatalf("%s size %d exceeds %d-byte budget", p, len(b), maxBytes)
		}
		src := string(b)
		if strings.Contains(src, "eval(") || strings.Contains(src, "new Function") {
			t.Fatalf("%s must not contain eval or new Function", p)
		}
	}

	// 2. Scene manifest schema + 7-locale translation key completeness.
	manRaw, err := fs.ReadFile(web.FS, "static/js/bg/scenes.json")
	if err != nil {
		t.Fatalf("read scenes.json: %v", err)
	}
	var man struct {
		Version int `json:"version"`
		Scenes  []struct {
			ID      string `json:"id"`
			NameKey string `json:"nameKey"`
			File    string `json:"file"`
			Presets []struct {
				ID       string         `json:"id"`
				LabelKey string         `json:"labelKey"`
				Params   map[string]any `json:"params"`
			} `json:"presets"`
		} `json:"scenes"`
	}
	if err := json.Unmarshal(manRaw, &man); err != nil {
		t.Fatalf("parse scenes.json: %v", err)
	}
	if len(man.Scenes) != 14 {
		t.Fatalf("expected 14 scenes in manifest, got %d", len(man.Scenes))
	}
	for _, sc := range man.Scenes {
		sb, err := fs.ReadFile(web.FS, "static/js/bg/scenes/"+sc.File)
		if err != nil {
			t.Fatalf("scene file %s missing from web.FS: %v", sc.File, err)
		}
		if len(sb) > 6144 {
			t.Fatalf("scene %s size %d exceeds 6144-byte budget", sc.File, len(sb))
		}
		if strings.Contains(string(sb), "eval(") || strings.Contains(string(sb), "new Function") {
			t.Fatalf("scene %s must not contain eval or new Function", sc.File)
		}
		if len(sc.Presets) != 3 {
			t.Fatalf("scene %s expected 3 presets, got %d", sc.ID, len(sc.Presets))
		}
		for _, lang := range i18n.SupportedLanguages {
			if v, ok := i18n.LookupRaw(lang.Code, sc.NameKey); !ok || v == "" {
				t.Fatalf("missing scene locale key %q for %s", sc.NameKey, lang.Code)
			}
			for _, pr := range sc.Presets {
				if v, ok := i18n.LookupRaw(lang.Code, pr.LabelKey); !ok || v == "" {
					t.Fatalf("missing preset locale key %q for %s", pr.LabelKey, lang.Code)
				}
			}
		}
	}

	h := srv.Handler()

	// 3. Full preset defaults to default-bg=scene, lazy background.js, strict CSP.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status=%d want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<meta name="default-bg" content="scene">`,
		`<meta name="default-bg-scene" content="calabi-yau">`,
		`<script type="module" src="/static/js/background.js"></script>`,
		`<canvas id="bg-canvas" class="bg-canvas" data-bg-seed="CyberNode"></canvas>`,
		`id="bg-toggle"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("home HTML missing %q", want)
		}
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if strings.Contains(strings.Split(csp, ";")[1], "'unsafe-inline'") {
		t.Fatalf("script-src CSP weakened: %q", csp)
	}

	// Serve all background assets as 200 OK while enabled.
	for _, assetPath := range []string{
		"/static/js/background.js",
		"/static/js/bg/core.js",
		"/static/js/bg/scenes.json",
		"/static/js/bg/scenes/calabi-yau.js",
	} {
		ar := httptest.NewRecorder()
		h.ServeHTTP(ar, httptest.NewRequest(http.MethodGet, assetPath, nil))
		if ar.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d want 200", assetPath, ar.Code)
		}
	}

	// 4. CLI bg & bg scene commands.
	for _, tc := range []struct {
		cmd       string
		wantBG    string
		wantScene string
	}{
		{cmd: "bg static", wantBG: "static"},
		{cmd: "bg rotate", wantBG: "rotate"},
		{cmd: "bg scene lorenz", wantBG: "scene", wantScene: "lorenz"},
		{cmd: "bg scene torus-knot", wantBG: "scene", wantScene: "torus-knot"},
		{cmd: "bg scene domain-coloring", wantBG: "scene", wantScene: "domain-coloring"},
		{cmd: "bg scene pcb-growth", wantBG: "scene", wantScene: "pcb-growth"},
	} {
		cliReq := httptest.NewRequest(http.MethodPost, "/api/cli", bytes.NewBufferString(`{"command":`+strconv.Quote(tc.cmd)+`}`))
		cliReq.Header.Set("Content-Type", "application/json")
		cliRec := httptest.NewRecorder()
		h.ServeHTTP(cliRec, cliReq)
		if cliRec.Code != http.StatusOK {
			t.Fatalf("CLI %q status=%d", tc.cmd, cliRec.Code)
		}
		var out struct {
			Background string `json:"background"`
			BgScene    string `json:"bg_scene"`
		}
		if err := json.Unmarshal(cliRec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode CLI %q json: %v", tc.cmd, err)
		}
		if out.Background != tc.wantBG || out.BgScene != tc.wantScene {
			t.Fatalf("CLI %q got (%q,%q) want (%q,%q)", tc.cmd, out.Background, out.BgScene, tc.wantBG, tc.wantScene)
		}
	}

	// 5. Admin settings save default_background=rotate + blog preset switch -> static.
	ts := httptest.NewServer(h)
	defer ts.Close()
	admClient, admCSRF := loginAdminPanelE2E(t, ts.URL, "admin", "StrongPass!2026")
	saveRes, err := admClient.PostForm(ts.URL+"/_sysadmin/settings", url.Values{
		"_csrf":                                     {admCSRF},
		"site_name":                                 {"CyberNode"},
		"site_lang":                                 {"en"},
		"default_theme":                             {"gnome-dark"},
		"default_animations":                        {"on"},
		"default_background":             {"rotate"},
		"background_default_scene":       {"lorenz"},
		"background_rotate_interval_sec": {"30"},
	})
	if err != nil {
		t.Fatalf("admin settings POST: %v", err)
	}
	_ = saveRes.Body.Close()
	if saveRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("save settings status=%d want 303", saveRes.StatusCode)
	}
	homeRes, _ := http.Get(ts.URL + "/")
	homeHTML := readBodyStr(homeRes)
	if !strings.Contains(homeHTML, `<meta name="default-bg" content="rotate">`) || !strings.Contains(homeHTML, `<meta name="default-bg-scene" content="lorenz">`) {
		t.Fatalf("expected rotate & lorenz meta tags on home page:\n%s", homeHTML)
	}

	// 6. User profile background preference POST /me/background (CSRF enforced).
	uClient := createUserViaInviteE2E(t, ctx, srv, admClient, admCSRF, ts.URL, "bgreader", "BgReader!2026", "reader")
	meRes, _ := uClient.Get(ts.URL + "/me")
	meHTML := assertOKHTML(t, meRes, http.StatusOK, "/me/background")
	uCSRF := extractCSRF(t, meHTML)

	badCSRF, _ := uClient.PostForm(ts.URL+"/me/background", url.Values{"_csrf": {"bad"}, "mode": {"off"}})
	_ = badCSRF.Body.Close()
	if badCSRF.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on bad CSRF for /me/background, got %d", badCSRF.StatusCode)
	}

	okPref, _ := uClient.PostForm(ts.URL+"/me/background", url.Values{
		"_csrf": {uCSRF},
		"mode":  {"scene"},
		"scene": {"flow-field"},
	})
	_ = okPref.Body.Close()
	if okPref.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /me/background expected 303, got %d", okPref.StatusCode)
	}
	uHome, _ := uClient.Get(ts.URL + "/")
	assertOKHTML(t, uHome, http.StatusOK, `<meta name="user-bg" content="scene">`)

	// 7. Blog preset switches default_background=static; disabling module gates all bg assets to 404.
	if err := srv.Registry().ApplyPreset(ctx, "blog"); err != nil {
		t.Fatalf("ApplyPreset blog: %v", err)
	}
	blogHome := httptest.NewRecorder()
	h.ServeHTTP(blogHome, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(blogHome.Body.String(), `<meta name="default-bg" content="static">`) {
		t.Fatalf("blog preset expected default-bg=static")
	}

	if _, err := srv.Registry().Disable(ctx, "background", false); err != nil {
		t.Fatalf("Disable background: %v", err)
	}
	for _, gated := range []string{"/static/js/background.js", "/static/js/bg/core.js", "/static/js/bg/scenes.json", "/api/sse/bg-events"} {
		gr := httptest.NewRecorder()
		h.ServeHTTP(gr, httptest.NewRequest(http.MethodGet, gated, nil))
		if gr.Code != http.StatusNotFound {
			t.Fatalf("disabled background expected 404 on %s, got %d", gated, gr.Code)
		}
	}
}

func readSSEEventsTimeout(t *testing.T, r *bufio.Reader, count int, wait time.Duration) []string {
	t.Helper()
	var lines []string
	deadline := time.Now().Add(wait)
	type lineRes struct {
		s   string
		err error
	}
	for len(lines) < count && time.Now().Before(deadline) {
		ch := make(chan lineRes, 1)
		go func() {
			s, err := r.ReadString('\n')
			ch <- lineRes{s: s, err: err}
		}()
		select {
		case res := <-ch:
			if res.err != nil {
				return lines
			}
			trimmed := strings.TrimSpace(res.s)
			if strings.HasPrefix(trimmed, "event:") || strings.HasPrefix(trimmed, "data:") {
				lines = append(lines, trimmed)
			}
		case <-time.After(time.Until(deadline)):
			return lines
		}
	}
	return lines
}

func TestBackgroundEventEffectsIntegration(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	bus := eventbus.New()
	defer bus.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := server.New(config.Config{
		Addr:     ":0",
		MediaDir: t.TempDir(),
		BaseURL:  "https://node.example.org",
		Preset:   "full",
		Secret:   "bg-fx-integration-secret-0123456789",
	}, db, bus, logger)
	if err := srv.SetupService().CompleteSetup(ctx, cms.SetupInput{
		AdminUser:         "admin",
		AdminPass:         "StrongPass!2026",
		SiteName:          "FXNode",
		SiteLang:          "EN",
		DefaultTheme:      "gnome-dark",
		Preset:            "full",
		FeatureDatalogs:   true,
		FeatureConstructs: true,
		FeatureCLI:        true,
		FeatureTelemetry:  true,
		FeatureAnalytics:  true,
	}); err != nil {
		t.Fatalf("CompleteSetup: %v", err)
	}
	if err := srv.Registry().ApplyPreset(ctx, "full"); err != nil {
		t.Fatalf("ApplyPreset: %v", err)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	admClient, admCSRF := loginAdminPanelE2E(t, ts.URL, "admin", "StrongPass!2026")
	uClientA := createUserViaInviteE2E(t, ctx, srv, admClient, admCSRF, ts.URL, "alicefx", "AlicePass!2026", "reader")
	uClientB := createUserViaInviteE2E(t, ctx, srv, admClient, admCSRF, ts.URL, "bobfx", "BobPass!2026", "reader")
	userA, err := sqlite.NewUserRepo(db).GetByUsername(ctx, "alicefx")
	if err != nil || userA == nil {
		t.Fatalf("lookup alicefx: %v", err)
	}

	// Verify meta tags include enabled FX modules when all 4 modules are active.
	homeRes, _ := http.Get(ts.URL + "/")
	homeHTML := readBodyStr(homeRes)
	if !strings.Contains(homeHTML, `<meta name="bg-event-effects" content="on">`) ||
		!strings.Contains(homeHTML, `<meta name="bg-enabled-fx" content="comments,reactions,notifications,moderation">`) {
		t.Fatalf("expected bg FX meta tags in home HTML:\n%s", homeHTML)
	}

	// Connect SSE streams: user A, user B, and anonymous.
	sseCtx, cancelSSE := context.WithCancel(ctx)
	defer cancelSSE()
	openSSE := func(c *http.Client) (*http.Response, *bufio.Reader) {
		req, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/sse/bg-events", nil)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatalf("GET /api/sse/bg-events: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 SSE status, got %d", resp.StatusCode)
		}
		br := bufio.NewReader(resp.Body)
		// Consume initial ": ok\n\n" comment so subscription is guaranteed live.
		_, _ = br.ReadString('\n')
		return resp, br
	}
	respA, rdA := openSSE(uClientA)
	defer respA.Body.Close()
	respB, rdB := openSSE(uClientB)
	defer respB.Body.Close()
	respAnon, rdAnon := openSSE(&http.Client{})
	defer respAnon.Body.Close()

	// Publish pending comment (should NOT emit), approved comment, reaction, moderation approval, and user A notification.
	eventbus.PublishTyped(bus, eventbus.EventCommentCreated, eventbus.CommentEventPayload{CommentID: 1, Status: "pending", AuthorName: "secretuser"})
	eventbus.PublishTyped(bus, eventbus.EventCommentCreated, eventbus.CommentEventPayload{CommentID: 2, Status: "approved", AuthorName: "secretuser"})
	eventbus.PublishTyped(bus, eventbus.EventReactionAdded, eventbus.ReactionEventPayload{Kind: "like", ActorName: "secretuser"})
	eventbus.PublishTyped(bus, eventbus.EventPostApproved, eventbus.ModerationEventPayload{TargetID: 3, Status: "approved", Slug: "hidden-draft"})
	eventbus.PublishTyped(bus, eventbus.EventNotificationCreated, eventbus.NotificationEventPayload{UserID: userA.ID, NotificationID: 9, Kind: "reply", UnreadCount: 1, Title: "Private"})

	gotA := strings.Join(readSSEEventsTimeout(t, rdA, 8, 900*time.Millisecond), "\n")
	for _, want := range []string{`event: comment`, `event: reaction`, `event: moderation`, `event: notification`} {
		if !strings.Contains(gotA, want) {
			t.Fatalf("user A SSE missing %q:\n%s", want, gotA)
		}
	}
	if strings.Contains(gotA, "secretuser") || strings.Contains(gotA, "hidden-draft") || strings.Contains(gotA, "Private") {
		t.Fatalf("SSE payload leaked PII/content:\n%s", gotA)
	}

	gotB := strings.Join(readSSEEventsTimeout(t, rdB, 8, 250*time.Millisecond), "\n")
	if strings.Contains(gotB, "event: notification") {
		t.Fatalf("user B must NOT receive user A notification:\n%s", gotB)
	}
	gotAnon := strings.Join(readSSEEventsTimeout(t, rdAnon, 8, 250*time.Millisecond), "\n")
	if strings.Contains(gotAnon, "event: notification") {
		t.Fatalf("anonymous must NOT receive user A notification:\n%s", gotAnon)
	}

	// Disable comments and reactions -> removed from bg-enabled-fx and suppressed on SSE without error.
	if _, err := srv.Registry().Disable(ctx, "comments", false); err != nil {
		t.Fatalf("disable comments: %v", err)
	}
	if _, err := srv.Registry().Disable(ctx, "reactions", false); err != nil {
		t.Fatalf("disable reactions: %v", err)
	}
	afterDisRes, _ := http.Get(ts.URL + "/")
	afterDisHTML := readBodyStr(afterDisRes)
	if !strings.Contains(afterDisHTML, `<meta name="bg-enabled-fx" content="notifications,moderation">`) {
		t.Fatalf("expected updated bg-enabled-fx meta without comments/reactions:\n%s", afterDisHTML)
	}

	eventbus.PublishTyped(bus, eventbus.EventCommentCreated, eventbus.CommentEventPayload{CommentID: 4, Status: "approved"})
	eventbus.PublishTyped(bus, eventbus.EventReactionAdded, eventbus.ReactionEventPayload{Kind: "like"})
	suppressed := strings.Join(readSSEEventsTimeout(t, rdA, 2, 180*time.Millisecond), "\n")
	if strings.Contains(suppressed, "event: comment") || strings.Contains(suppressed, "event: reaction") {
		t.Fatalf("disabled module events leaked to SSE:\n%s", suppressed)
	}

	// Setting background_event_effects=off turns /api/sse/bg-events into 204 No Content.
	saveRes, err := admClient.PostForm(ts.URL+"/_sysadmin/settings", url.Values{
		"_csrf":                    {admCSRF},
		"site_name":                {"FXNode"},
		"default_theme":            {"gnome-dark"},
		"default_background":       {"scene"},
		"background_event_effects": {"off"},
	})
	if err != nil {
		t.Fatalf("save settings fx off: %v", err)
	}
	_ = saveRes.Body.Close()
	if saveRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d", saveRes.StatusCode)
	}
	offSSE, _ := http.Get(ts.URL + "/api/sse/bg-events")
	_ = offSSE.Body.Close()
	if offSSE.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 when background_event_effects=off, got %d", offSSE.StatusCode)
	}

	// Silence unused import warning cleanly using domain check if needed.
	_ = domain.ErrNotFound
}
