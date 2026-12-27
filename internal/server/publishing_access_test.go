package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/server"
)

func newPublishingServer(t *testing.T, adminPath string, conceal bool) (*sqlite.DB, *server.Server, *httptest.Server, string) {
	t.Helper()
	ctx := context.Background()
	mediaDir := t.TempDir()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		Addr:                ":0",
		MediaDir:            mediaDir,
		BaseURL:             "https://cms.example.com",
		Preset:              "full",
		Secret:              "publishing-functional-secret-key-01234567890",
		AdminPath:           config.NormalizeAdminPath(adminPath),
		AdminConceal:        conceal,
		DisableHealthchecks: true,
	}
	srv := server.New(cfg, db, bus, logger)
	if err := srv.SetupService().CompleteSetup(ctx, cms.SetupInput{
		AdminUser:         "cmsadmin",
		AdminPass:         "CMSAdminStrong!2026",
		SiteName:          "CMSNode",
		SiteDomain:        "https://cms.example.com",
		SiteLang:          "en",
		AdminLang:         "en",
		DefaultTheme:      "gnome-dark",
		Preset:            "full",
		AdminPath:         adminPath,
		AdminConceal:      conceal,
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
	srv.UpdateAdminRoute(config.NormalizeAdminPath(adminPath), conceal)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return db, srv, ts, mediaDir
}

func loginPublishingAdmin(t *testing.T, tsURL, adminPath, user, pass string) (*http.Client, string) {
	t.Helper()
	cl := newNoRedirectCookieClient()
	rGet, err := cl.Get(tsURL + adminPath + "/login")
	if err != nil {
		t.Fatalf("GET %s/login: %v", adminPath, err)
	}
	csrf := extractCSRF(t, readBodyStr(rGet))
	rPost, err := cl.PostForm(tsURL+adminPath+"/login", url.Values{
		"_csrf":    {csrf},
		"username": {user},
		"password": {pass},
	})
	if err != nil {
		t.Fatalf("POST %s/login: %v", adminPath, err)
	}
	_ = rPost.Body.Close()
	if rPost.StatusCode != http.StatusSeeOther {
		t.Fatalf("admin login expected 303, got %d", rPost.StatusCode)
	}
	rDash, err := cl.Get(tsURL + adminPath)
	if err != nil {
		t.Fatalf("GET %s: %v", adminPath, err)
	}
	html := assertOKHTML(t, rDash, http.StatusOK, adminPath)
	return cl, extractCSRF(t, html)
}

func registerInvitedUser(t *testing.T, db *sqlite.DB, tsURL, adminPath string, admCl *http.Client, admCSRF, username, role string) (*http.Client, string, int64) {
	t.Helper()
	ctx := context.Background()
	_, _ = admCl.PostForm(tsURL+adminPath+"/users/settings", url.Values{
		"_csrf":             {admCSRF},
		"registration_mode": {domain.RegModeInvite},
	})
	invRes, err := admCl.PostForm(tsURL+adminPath+"/invites/create", url.Values{
		"_csrf":     {admCSRF},
		"role":      {role},
		"ttl_hours": {"24"},
	})
	if err != nil {
		t.Fatalf("create invite (%s): %v", username, err)
	}
	invHTML := readBodyStr(invRes)
	m := regexp.MustCompile(`<code>([0-9A-F]{5}-[0-9A-F]{5}-[0-9A-F]{5})</code>`).FindStringSubmatch(invHTML)
	if len(m) != 2 {
		t.Fatalf("missing invite code for %s in:\n%s", username, invHTML)
	}
	cl := newNoRedirectCookieClient()
	rgGet, _ := cl.Get(tsURL + "/register")
	rgCSRF := extractCSRF(t, readBodyStr(rgGet))
	rgPost, _ := cl.PostForm(tsURL+"/register", url.Values{
		"_csrf":       {rgCSRF},
		"invite_code": {m[1]},
		"username":    {username},
		"password":    {"CMSUserStrong!2026"},
	})
	_ = rgPost.Body.Close()
	if rgPost.StatusCode != http.StatusOK && rgPost.StatusCode != http.StatusSeeOther {
		t.Fatalf("register %s expected 200/303, got %d", username, rgPost.StatusCode)
	}
	meRes, err := cl.Get(tsURL + "/me")
	if err != nil {
		t.Fatalf("GET /me (%s): %v", username, err)
	}
	meHTML := assertOKHTML(t, meRes, http.StatusOK, username)
	u, err := sqlite.NewUserRepo(db).GetByUsername(ctx, username)
	if err != nil || u == nil {
		t.Fatalf("lookup %s: %v", username, err)
	}
	return cl, extractCSRF(t, meHTML), u.ID
}

func submitMultipartPost(t *testing.T, cl *http.Client, targetURL string, fields map[string]string, fileField, fileName string, fileBytes []byte) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if fileField == "image" && k == "_csrf" {
			continue
		}
		_ = mw.WriteField(k, v)
	}
	if fileField != "" {
		fw, err := mw.CreateFormFile(fileField, fileName)
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		_, _ = fw.Write(fileBytes)
	}
	_ = mw.Close()
	req, err := http.NewRequest(http.MethodPost, targetURL, &buf)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	// Inline uploads send the token in the header, just like post-editor.js.
	if fileField == "image" {
		req.Header.Set("X-CSRF-Token", fields["_csrf"])
	}
	res, err := cl.Do(req)
	if err != nil {
		t.Fatalf("Do multipart POST %s: %v", targetURL, err)
	}
	return res
}

func TestCMSAccessControlMatrix(t *testing.T) {
	const adminPath = "/_cms-admin"
	for _, conceal := range []bool{false, true} {
		name := "non_concealed"
		if conceal {
			name = "concealed"
		}
		t.Run(name, func(t *testing.T) {
			db, srv, ts, _ := newPublishingServer(t, adminPath, conceal)
			ctx := context.Background()
			admCl, admCSRF := loginPublishingAdmin(t, ts.URL, adminPath, "cmsadmin", "CMSAdminStrong!2026")
			readerCl, _, _ := registerInvitedUser(t, db, ts.URL, adminPath, admCl, admCSRF, "cmsreader", "reader")
			authorCl, _, _ := registerInvitedUser(t, db, ts.URL, adminPath, admCl, admCSRF, "cmsauthor", "author")

			anonCl := newNoRedirectCookieClient()

			// 1. Anonymous HTML GET -> 302 to <admin>/login (non-concealed) or 404 (concealed)
			wantAnonHTML := http.StatusFound
			if conceal {
				wantAnonHTML = http.StatusNotFound
			}
			for _, p := range []string{adminPath, adminPath + "/settings", adminPath + "/posts"} {
				res, err := anonCl.Get(ts.URL + p)
				if err != nil {
					t.Fatalf("anon GET %s: %v", p, err)
				}
				_ = res.Body.Close()
				if res.StatusCode != wantAnonHTML {
					t.Fatalf("anon HTML GET %s: got %d want %d", p, res.StatusCode, wantAnonHTML)
				}
				if !conceal && res.Header.Get("Location") != adminPath+"/login" {
					t.Fatalf("anon HTML GET %s: Location=%q want %q", p, res.Header.Get("Location"), adminPath+"/login")
				}
			}

			// 2. Anonymous non-GET, SSE, HX-Request, Accept: application/json, .json/.zip -> 401 or 404
			wantAnonAPI := http.StatusUnauthorized
			if conceal {
				wantAnonAPI = http.StatusNotFound
			}
			apiProbes := []struct {
				method string
				path   string
				hdrs   map[string]string
			}{
				{http.MethodPost, adminPath + "/settings", nil},
				{http.MethodPut, adminPath + "/settings", nil},
				{http.MethodDelete, adminPath + "/posts/1", nil},
				{http.MethodGet, adminPath + "/sse/logs", nil},
				{http.MethodGet, adminPath + "/settings", map[string]string{"HX-Request": "true"}},
				{http.MethodGet, adminPath + "/settings", map[string]string{"Accept": "application/json"}},
				{http.MethodGet, adminPath + "/export.json", nil},
				{http.MethodGet, adminPath + "/backup.zip", nil},
			}
			for _, pr := range apiProbes {
				req, _ := http.NewRequest(pr.method, ts.URL+pr.path, nil)
				for k, v := range pr.hdrs {
					req.Header.Set(k, v)
				}
				res, err := anonCl.Do(req)
				if err != nil {
					t.Fatalf("anon %s %s: %v", pr.method, pr.path, err)
				}
				_ = res.Body.Close()
				if res.StatusCode != wantAnonAPI {
					t.Fatalf("anon %s %s hdrs=%v: got %d want %d", pr.method, pr.path, pr.hdrs, res.StatusCode, wantAnonAPI)
				}
			}

			// 3. Ordinary users (reader, author) hitting all admin routes -> 403 (non-concealed) or 404 (concealed)
			wantUser := http.StatusForbidden
			if conceal {
				wantUser = http.StatusNotFound
			}
			adminRoutes := []struct {
				method string
				path   string
			}{
				{http.MethodGet, adminPath},
				{http.MethodGet, adminPath + "/settings"},
				{http.MethodGet, adminPath + "/posts"},
				{http.MethodGet, adminPath + "/roles"},
				{http.MethodGet, adminPath + "/users"},
				{http.MethodGet, adminPath + "/modules"},
				{http.MethodGet, adminPath + "/security"},
				{http.MethodGet, adminPath + "/backups"},
				{http.MethodGet, adminPath + "/cloudflare"},
				{http.MethodGet, adminPath + "/seo"},
				{http.MethodGet, adminPath + "/login"},
				{http.MethodPost, adminPath + "/posts/upload-image"},
			}
			for _, ucase := range []struct {
				role string
				cl   *http.Client
			}{
				{"reader", readerCl},
				{"author", authorCl},
			} {
				for _, rt := range adminRoutes {
					req, _ := http.NewRequest(rt.method, ts.URL+rt.path, nil)
					res, err := ucase.cl.Do(req)
					if err != nil {
						t.Fatalf("%s %s %s: %v", ucase.role, rt.method, rt.path, err)
					}
					_ = res.Body.Close()
					if res.StatusCode != wantUser {
						t.Fatalf("%s %s %s: got %d want %d (loc=%q)", ucase.role, rt.method, rt.path, res.StatusCode, wantUser, res.Header.Get("Location"))
					}
				}
			}

			// 4. Authorized admin -> 200 on core routes
			for _, p := range []string{adminPath, adminPath + "/settings", adminPath + "/posts", adminPath + "/roles"} {
				res, err := admCl.Get(ts.URL + p)
				if err != nil {
					t.Fatalf("admin GET %s: %v", p, err)
				}
				_ = res.Body.Close()
				if res.StatusCode != http.StatusOK {
					t.Fatalf("admin GET %s: got %d want 200", p, res.StatusCode)
				}
			}

			// 5. Demoted admin session (logged in as admin, then demoted to reader via DB/RBAC) -> revoked (403/404)
			admUser, err := sqlite.NewUserRepo(db).GetByUsername(ctx, "cmsadmin")
			if err != nil || admUser == nil {
				t.Fatalf("lookup cmsadmin: %v", err)
			}
			if _, err := db.SQL().ExecContext(ctx, `UPDATE users SET role = 'reader' WHERE id = ?`, admUser.ID); err != nil {
				t.Fatalf("demote user role: %v", err)
			}
			if _, err := db.SQL().ExecContext(ctx, `DELETE FROM user_roles WHERE user_id = ?`, admUser.ID); err != nil {
				t.Fatalf("clear user_roles: %v", err)
			}
			if err := srv.RBACService().AssignRole(ctx, "test", admUser.ID, "reader"); err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{adminPath, adminPath + "/settings"} {
				res, err := admCl.Get(ts.URL + p)
				if err != nil {
					t.Fatalf("demoted GET %s: %v", p, err)
				}
				_ = res.Body.Close()
				if res.StatusCode != wantUser {
					t.Fatalf("demoted admin GET %s: got %d want %d", p, res.StatusCode, wantUser)
				}
			}
		})
	}
}

func TestCMSNavigationThemeIsolationAndCLI(t *testing.T) {
	const adminPath = "/_cms-nav"
	db, _, ts, _ := newPublishingServer(t, adminPath, false)
	ctx := context.Background()

	admCl, admCSRF := loginPublishingAdmin(t, ts.URL, adminPath, "cmsadmin", "CMSAdminStrong!2026")
	readerCl, readerCSRF, readerID := registerInvitedUser(t, db, ts.URL, adminPath, admCl, admCSRF, "cmsnavreader", "reader")
	anonCl := newNoRedirectCookieClient()

	// Anonymous & ordinary user HTML never leak admin_path, admin button, or theme switcher controls.
	for _, ucase := range []struct {
		name  string
		cl    *http.Client
		paths []string
	}{
		{"anon", anonCl, []string{"/", "/datalogs", "/constructs", "/login"}},
		{"reader", readerCl, []string{"/", "/datalogs", "/constructs", "/me", "/login"}},
	} {
		for _, p := range ucase.paths {
			res, err := ucase.cl.Get(ts.URL + p)
			if err != nil {
				t.Fatalf("%s GET %s: %v", ucase.name, p, err)
			}
			body := readBodyStr(res)
			if res.StatusCode != http.StatusOK {
				t.Fatalf("%s GET %s: got %d want 200", ucase.name, p, res.StatusCode)
			}
			for _, forbidden := range []string{adminPath, `id="theme-switcher"`, `name="theme"`, `me_theme`} {
				if strings.Contains(body, forbidden) {
					t.Fatalf("%s GET %s leaked forbidden substring %q", ucase.name, p, forbidden)
				}
			}
		}
	}

	// Authorized admin HTML DOES contain <admin> nav link.
	admHomeRes, err := admCl.Get(ts.URL + "/")
	if err != nil {
		t.Fatalf("admin GET /: %v", err)
	}
	admHomeHTML := assertOKHTML(t, admHomeRes, http.StatusOK, adminPath)
	if !strings.Contains(admHomeHTML, `href="`+adminPath+`"`) {
		t.Fatalf("expected authorized admin homepage to contain admin nav link %q", adminPath)
	}

	// POST /me/profile ignores submitted theme parameter.
	uBefore, _ := sqlite.NewAccountsRepo(db).GetUserByID(ctx, readerID)
	profRes, _ := readerCl.PostForm(ts.URL+"/me/profile", url.Values{
		"_csrf":        {readerCSRF},
		"display_name": {"Reader Name"},
		"bio":          {"Testing theme lock"},
		"lang":         {"en"},
		"theme":        {"blueprint-cyan"},
	})
	_ = profRes.Body.Close()
	if profRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /me/profile expected 303, got %d", profRes.StatusCode)
	}
	uAfter, _ := sqlite.NewAccountsRepo(db).GetUserByID(ctx, readerID)
	if uAfter.Theme != uBefore.Theme {
		t.Fatalf("POST /me/profile must ignore theme param: before=%q after=%q", uBefore.Theme, uAfter.Theme)
	}

	// CLI theme blueprint-cyan rejected admin-only; status omits db_bytes.
	cliThemeRes, _ := http.Post(ts.URL+"/api/cli", "application/json", strings.NewReader(`{"command":"theme blueprint-cyan"}`))
	var themeResp struct {
		Output string `json:"output"`
		Theme  string `json:"theme"`
	}
	if err := json.NewDecoder(cliThemeRes.Body).Decode(&themeResp); err != nil {
		t.Fatalf("decode cli theme: %v", err)
	}
	_ = cliThemeRes.Body.Close()
	if themeResp.Theme != "" {
		t.Fatalf("CLI theme must be empty, got %q", themeResp.Theme)
	}
	if !strings.Contains(strings.ToLower(themeResp.Output), "admin") {
		t.Fatalf("CLI theme output expected admin-only rejection, got %q", themeResp.Output)
	}

	cliStatusRes, _ := http.Post(ts.URL+"/api/cli", "application/json", strings.NewReader(`{"command":"status"}`))
	statusBody := readBodyStr(cliStatusRes)
	if strings.Contains(statusBody, "db_bytes") {
		t.Fatalf("CLI status must omit db_bytes, got %s", statusBody)
	}

	// Admin changing default_theme immediately reflects in <meta name="default-theme">.
	saveRes, _ := admCl.PostForm(ts.URL+adminPath+"/settings", url.Values{
		"_csrf":              {admCSRF},
		"site_name":          {"CMSNode"},
		"default_theme":      {"blueprint-cyan"},
		"site_lang":          {"en"},
		"admin_lang":         {"en"},
		"feature_datalogs":   {"true"},
		"feature_constructs": {"true"},
		"feature_analytics":  {"true"},
	})
	_ = saveRes.Body.Close()
	if saveRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("admin settings save expected 303, got %d", saveRes.StatusCode)
	}
	pubRes, _ := anonCl.Get(ts.URL + "/")
	pubHTML := assertOKHTML(t, pubRes, http.StatusOK, `<meta name="default-theme" content="blueprint-cyan">`)
	_ = pubHTML
}

func TestCMSSetupPresetRBACImmediatePermissions(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	srv := server.New(config.Config{
		Addr:                ":0",
		MediaDir:            t.TempDir(),
		BaseURL:             "https://fresh.example.com",
		Secret:              "fresh-setup-rbac-secret-0123456789abcdef",
		AdminPath:           "/_fresh-admin",
		DisableHealthchecks: true,
	}, db, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	cl := newNoRedirectCookieClient()
	rGet, _ := cl.Get(ts.URL + "/setup")
	csrf := extractCSRF(t, readBodyStr(rGet))
	rPost := submitMultipartPost(t, cl, ts.URL+"/setup", map[string]string{
		"_csrf":              csrf,
		"site_name":          "Fresh Full",
		"site_lang":          "en",
		"admin_lang":         "en",
		"default_theme":      "gnome-dark",
		"preset":             "full",
		"admin_user":         "freshroot",
		"admin_pass":         "FreshRootPass!2026",
		"admin_path":         "/_fresh-admin",
		"feature_datalogs":   "true",
		"feature_constructs": "true",
		"feature_cli":        "true",
		"feature_telemetry":  "true",
		"feature_analytics":  "true",
	}, "", "", nil)
	_ = rPost.Body.Close()
	if rPost.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /setup expected 303, got %d", rPost.StatusCode)
	}

	admCl, _ := loginPublishingAdmin(t, ts.URL, "/_fresh-admin", "freshroot", "FreshRootPass!2026")
	for _, p := range []string{"/_fresh-admin/roles", "/_fresh-admin/moderation", "/_fresh-admin/comments"} {
		res, err := admCl.Get(ts.URL + p)
		if err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		_ = res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("expected immediate module permission (200) on %s after /setup full preset, got %d", p, res.StatusCode)
		}
	}
}

func TestCMSCatalogHTMXPaginationAndLegacyConstruct(t *testing.T) {
	const adminPath = "/_cms-cat"
	db, srv, ts, _ := newPublishingServer(t, adminPath, false)
	ctx := context.Background()

	admUser, _ := sqlite.NewUserRepo(db).GetByUsername(ctx, "cmsadmin")
	for i := 1; i <= 25; i++ {
		if err := srv.PostService().Create(ctx, &domain.Post{
			Title:    fmt.Sprintf("CMS Post %02d", i),
			Slug:     fmt.Sprintf("cms-post-%02d", i),
			BodyMD:   "alpha beta querymatch",
			Status:   domain.PostStatusPublished,
			AuthorID: admUser.ID,
			Lang:     "en",
			Tags:     []string{"cmstag"},
		}); err != nil {
			t.Fatalf("seed post %d: %v", i, err)
		}
	}

	// Legacy construct with empty publish_status = ''.
	legacyC := &domain.Construct{Name: "LegacyConstruct", Slug: "legacy-construct", Status: domain.ConstructStatusSleeping, PublishStatus: domain.PublishStatusPublished}
	if err := srv.ConstructService().Create(ctx, legacyC); err != nil {
		t.Fatalf("create legacy construct: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, `UPDATE constructs SET publish_status = '' WHERE id = ?`, legacyC.ID); err != nil {
		t.Fatalf("clear publish_status: %v", err)
	}

	// Vary headers on /datalogs and /datalogs/{slug}
	for _, p := range []string{"/datalogs", "/datalogs/cms-post-01"} {
		res, _ := http.Get(ts.URL + p)
		_ = res.Body.Close()
		vary := res.Header.Get("Vary")
		for _, tok := range []string{"HX-Request", "HX-Target", "Cookie", "Accept-Language"} {
			if !strings.Contains(vary, tok) {
				t.Fatalf("GET %s Vary=%q missing %q", p, vary, tok)
			}
		}
	}

	// HTMX partial response
	reqH, _ := http.NewRequest(http.MethodGet, ts.URL+"/datalogs?tag=cmstag&q=querymatch&page=2", nil)
	reqH.Header.Set("HX-Request", "true")
	reqH.Header.Set("HX-Target", "datalogs-workspace")
	resH, err := http.DefaultClient.Do(reqH)
	if err != nil {
		t.Fatalf("HTMX GET /datalogs: %v", err)
	}
	bodyH := readBodyStr(resH)
	if resH.StatusCode != http.StatusOK {
		t.Fatalf("HTMX GET /datalogs: got %d want 200", resH.StatusCode)
	}
	if cc := resH.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("HTMX GET /datalogs expected Cache-Control no-store, got %q", cc)
	}
	if !strings.Contains(bodyH, `id="datalogs-workspace"`) {
		t.Fatalf("HTMX GET /datalogs missing #datalogs-workspace")
	}

	// Full page pagination preserves active tag/q
	resP1, _ := http.Get(ts.URL + "/datalogs?tag=cmstag&q=querymatch")
	bodyP1 := assertOKHTML(t, resP1, http.StatusOK, "page=2")
	if !strings.Contains(bodyP1, "tag=cmstag") || !strings.Contains(bodyP1, "q=querymatch") {
		t.Fatalf("pagination link missing preserved tag/q params")
	}

	// Legacy empty publish_status construct is publicly visible on /constructs
	resC, _ := http.Get(ts.URL + "/constructs")
	assertOKHTML(t, resC, http.StatusOK, "LegacyConstruct")
}

func TestCMSCommentPremoderationAndAdminComment(t *testing.T) {
	const adminPath = "/_cms-cmt"
	db, srv, ts, _ := newPublishingServer(t, adminPath, false)
	ctx := context.Background()

	admCl, admCSRF := loginPublishingAdmin(t, ts.URL, adminPath, "cmsadmin", "CMSAdminStrong!2026")
	aliceCl, aliceCSRF, _ := registerInvitedUser(t, db, ts.URL, adminPath, admCl, admCSRF, "cmsalice", "reader")
	bobCl, _, _ := registerInvitedUser(t, db, ts.URL, adminPath, admCl, admCSRF, "cmsbob", "reader")
	admUser, _ := sqlite.NewUserRepo(db).GetByUsername(ctx, "cmsadmin")

	_, _ = admCl.PostForm(ts.URL+adminPath+"/comments/settings", url.Values{
		"_csrf":                                {admCSRF},
		"comments_policy":                      {"all_registered"},
		"comments_premod_first_n":              {"1"},
		"comments_max_length":                  {"2000"},
		"comments_min_account_age_links_hours": {"0"},
		"comments_max_links":                   {"3"},
	})

	post := &domain.Post{Title: "Premod Post", Slug: "premod-post", BodyMD: "hello", Status: domain.PostStatusPublished, AuthorID: admUser.ID, Lang: "en"}
	if err := srv.PostService().Create(ctx, post); err != nil {
		t.Fatalf("create post: %v", err)
	}

	// 1. Alice submits first comment -> pending
	const pendingText = "ALICE_PENDING_UNIQUE_MARKER"
	resA, _ := aliceCl.PostForm(ts.URL+"/comments", url.Values{
		"_csrf":       {aliceCSRF},
		"target_type": {"post"},
		"target_id":   {strconv.FormatInt(post.ID, 10)},
		"body_md":     {pendingText},
	})
	_ = resA.Body.Close()
	wantRedir := fmt.Sprintf("/datalogs/premod-post#comments-thread-post-%d", post.ID)
	if resA.StatusCode != http.StatusSeeOther || resA.Header.Get("Location") != wantRedir {
		t.Fatalf("non-HTMX comment POST expected 303 -> %q, got %d (%q)", wantRedir, resA.StatusCode, resA.Header.Get("Location"))
	}

	// Invisible to anonymous & Bob; public total stays 0.
	anonCl := newNoRedirectCookieClient()
	for _, vc := range []struct {
		name string
		cl   *http.Client
	}{{"anon", anonCl}, {"bob", bobCl}} {
		r, _ := vc.cl.Get(ts.URL + "/datalogs/premod-post")
		html := assertOKHTML(t, r, http.StatusOK, "Premod Post")
		if strings.Contains(html, pendingText) {
			t.Fatalf("%s must NOT see Alice's pending comment", vc.name)
		}
		if strings.Contains(html, "(1)") {
			t.Fatalf("%s public comment count appears inflated by pending comment", vc.name)
		}
	}

	// Visible to Alice and Admin with pending status marker.
	for _, vc := range []struct {
		name string
		cl   *http.Client
	}{{"alice", aliceCl}, {"admin", admCl}} {
		r, _ := vc.cl.Get(ts.URL + "/datalogs/premod-post")
		html := assertOKHTML(t, r, http.StatusOK, pendingText)
		if !strings.Contains(strings.ToLower(html), "pending") {
			t.Fatalf("%s expected pending badge on comment", vc.name)
		}
	}

	// 2. HTMX invalid comment -> 4xx with .flash-err
	hxForm := url.Values{
		"_csrf":       {aliceCSRF},
		"target_type": {"post"},
		"target_id":   {strconv.FormatInt(post.ID, 10)},
		"body_md":     {""},
	}
	hxReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/comments", strings.NewReader(hxForm.Encode()))
	hxReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	hxReq.Header.Set("HX-Request", "true")
	hxRes, _ := aliceCl.Do(hxReq)
	hxBody := readBodyStr(hxRes)
	if hxRes.StatusCode < 400 || hxRes.StatusCode >= 500 || !strings.Contains(hxBody, "flash-err") {
		t.Fatalf("HTMX invalid comment expected 4xx with flash-err, got %d body=%s", hxRes.StatusCode, hxBody)
	}

	// 3. Logged-in admin (simplecms_session) can post a comment with valid CSRF.
	const adminCmtText = "ADMIN_SESSION_COMMENT_OK"
	admPostGet, _ := admCl.Get(ts.URL + "/datalogs/premod-post")
	admPageCSRF := extractCSRF(t, readBodyStr(admPostGet))
	admCmtRes, _ := admCl.PostForm(ts.URL+"/comments", url.Values{
		"_csrf":       {admPageCSRF},
		"target_type": {"post"},
		"target_id":   {strconv.FormatInt(post.ID, 10)},
		"body_md":     {adminCmtText},
	})
	_ = admCmtRes.Body.Close()
	if admCmtRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("admin comment POST expected 303, got %d", admCmtRes.StatusCode)
	}
	admCheck, _ := admCl.Get(ts.URL + "/datalogs/premod-post")
	assertOKHTML(t, admCheck, http.StatusOK, adminCmtText)
}

func TestCMSCoverImageInlineUploadAndPrivacy(t *testing.T) {
	const adminPath = "/_cms-med"
	db, srv, ts, mediaDir := newPublishingServer(t, adminPath, false)
	ctx := context.Background()

	admCl, admCSRF := loginPublishingAdmin(t, ts.URL, adminPath, "cmsadmin", "CMSAdminStrong!2026")
	authorCl, authorCSRF, _ := registerInvitedUser(t, db, ts.URL, adminPath, admCl, admCSRF, "cmsmedauthor", "author")
	readerCl, _, _ := registerInvitedUser(t, db, ts.URL, adminPath, admCl, admCSRF, "cmsmedreader", "reader")
	anonCl := newNoRedirectCookieClient()

	png1 := makeTinyPNG(t)

	// 1. Admin creates published post with cover PNG
	save1 := submitMultipartPost(t, admCl, ts.URL+adminPath+"/posts/save", map[string]string{
		"_csrf":   admCSRF,
		"title":   "Cover Post",
		"slug":    "cover-post",
		"body_md": "Hello cover",
		"status":  "published",
		"lang":    "en",
	}, "cover_image", "cover1.png", png1)
	_ = save1.Body.Close()
	if save1.StatusCode != http.StatusSeeOther {
		t.Fatalf("create post with cover expected 303, got %d", save1.StatusCode)
	}
	post1, err := srv.PostService().GetBySlug(ctx, "cover-post")
	if err != nil || post1.CoverImageID == "" {
		t.Fatalf("expected saved post with CoverImageID, err=%v post=%+v", err, post1)
	}
	cov1, err := srv.MediaService().GetByID(ctx, post1.CoverImageID)
	if err != nil {
		t.Fatalf("GetByID cov1: %v", err)
	}
	pubRes, _ := anonCl.Get(ts.URL + "/datalogs/cover-post")
	coverHTML := assertOKHTML(t, pubRes, http.StatusOK, `<figure class="datalog-cover">`)
	if !strings.Contains(coverHTML, `<img src="/media/`+cov1.StoredName+`"`) {
		t.Fatal("saved cover missing from article")
	}

	// 2. Replace cover -> old orphan deleted from disk
	save2 := submitMultipartPost(t, admCl, ts.URL+adminPath+"/posts/save", map[string]string{
		"_csrf":          admCSRF,
		"id":             strconv.FormatInt(post1.ID, 10),
		"title":          "Cover Post",
		"slug":           "cover-post",
		"body_md":        "Hello cover 2",
		"status":         "published",
		"lang":           "en",
		"cover_image_id": cov1.ID,
	}, "cover_image", "cover2.png", png1)
	_ = save2.Body.Close()
	if save2.StatusCode != http.StatusSeeOther {
		t.Fatalf("replace cover expected 303, got %d", save2.StatusCode)
	}
	post2, _ := srv.PostService().GetByID(ctx, post1.ID)
	if post2.CoverImageID == "" || post2.CoverImageID == cov1.ID {
		t.Fatalf("expected new cover ID after replacement, got %q (old %q)", post2.CoverImageID, cov1.ID)
	}
	if _, err := os.Stat(filepath.Join(mediaDir, cov1.StoredName)); !os.IsNotExist(err) {
		t.Fatalf("expected replaced orphan file %s deleted from disk, err=%v", cov1.StoredName, err)
	}
	cov2, _ := srv.MediaService().GetByID(ctx, post2.CoverImageID)

	// 3. Remove cover (remove_cover=true) -> orphan deleted
	save3 := submitMultipartPost(t, admCl, ts.URL+adminPath+"/posts/save", map[string]string{
		"_csrf":          admCSRF,
		"id":             strconv.FormatInt(post1.ID, 10),
		"title":          "Cover Post",
		"slug":           "cover-post",
		"body_md":        "Hello no cover",
		"status":         "published",
		"lang":           "en",
		"cover_image_id": cov2.ID,
		"remove_cover":   "true",
	}, "", "", nil)
	_ = save3.Body.Close()
	if save3.StatusCode != http.StatusSeeOther {
		t.Fatalf("remove cover expected 303, got %d", save3.StatusCode)
	}
	post3, _ := srv.PostService().GetByID(ctx, post1.ID)
	if post3.CoverImageID != "" {
		t.Fatalf("expected empty CoverImageID after remove_cover=true, got %q", post3.CoverImageID)
	}
	if _, err := os.Stat(filepath.Join(mediaDir, cov2.StoredName)); !os.IsNotExist(err) {
		t.Fatalf("expected removed orphan file %s deleted from disk, err=%v", cov2.StoredName, err)
	}

	// 4. Draft-only cover privacy + post delete orphan cleanup
	saveDraft := submitMultipartPost(t, admCl, ts.URL+adminPath+"/posts/save", map[string]string{
		"_csrf":   admCSRF,
		"title":   "Secret Draft",
		"slug":    "secret-draft",
		"body_md": "private",
		"status":  "draft",
		"lang":    "en",
	}, "cover_image", "secret.png", png1)
	_ = saveDraft.Body.Close()
	draftPost, _ := srv.PostService().GetBySlug(ctx, "secret-draft")
	draftCov, _ := srv.MediaService().GetByID(ctx, draftPost.CoverImageID)

	for _, vc := range []struct {
		name string
		cl   *http.Client
	}{{"anon", anonCl}, {"reader", readerCl}} {
		r, _ := vc.cl.Get(ts.URL + "/media/" + draftCov.StoredName)
		_ = r.Body.Close()
		if r.StatusCode != http.StatusNotFound {
			t.Fatalf("%s GET draft-only cover expected 404, got %d", vc.name, r.StatusCode)
		}
	}
	rAdmCov, _ := admCl.Get(ts.URL + "/media/" + draftCov.StoredName)
	_ = rAdmCov.Body.Close()
	if rAdmCov.StatusCode != http.StatusOK || rAdmCov.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("admin GET draft-only cover expected 200 private, no-store; got %d (%q)", rAdmCov.StatusCode, rAdmCov.Header.Get("Cache-Control"))
	}

	// Author creates own draft with cover -> owner gets 200 private, no-store; unrelated reader gets 404.
	saveAuthDraft := submitMultipartPost(t, authorCl, ts.URL+"/me/posts/save", map[string]string{
		"_csrf":   authorCSRF,
		"title":   "Author Draft",
		"slug":    "author-draft",
		"body_md": "author private",
		"action":  "save_draft",
	}, "cover_image", "authdraft.png", png1)
	_ = saveAuthDraft.Body.Close()
	authPost, err := srv.PostService().GetBySlug(ctx, "author-draft")
	if err != nil || authPost.CoverImageID == "" {
		t.Fatalf("author draft missing cover: err=%v post=%+v", err, authPost)
	}
	authCov, _ := srv.MediaService().GetByID(ctx, authPost.CoverImageID)
	rOwn, _ := authorCl.Get(ts.URL + "/media/" + authCov.StoredName)
	_ = rOwn.Body.Close()
	if rOwn.StatusCode != http.StatusOK || rOwn.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("owner GET own draft cover expected 200 private, no-store; got %d (%q)", rOwn.StatusCode, rOwn.Header.Get("Cache-Control"))
	}
	rOther, _ := readerCl.Get(ts.URL + "/media/" + authCov.StoredName)
	_ = rOther.Body.Close()
	if rOther.StatusCode != http.StatusNotFound {
		t.Fatalf("unrelated reader GET author draft cover expected 404, got %d", rOther.StatusCode)
	}

	editor, err := authorCl.Get(ts.URL + "/me/posts/new")
	if err != nil {
		t.Fatal(err)
	}
	picker := assertOKHTML(t, editor, http.StatusOK, authCov.ID)
	if strings.Contains(picker, draftCov.ID) {
		t.Fatal("private draft listed in another author's media picker")
	}
	for field, value := range map[string]string{"cover_image_id": draftCov.ID, "og_image_id": draftCov.ID, "body_md": "![private](/media/" + draftCov.StoredName + ")"} {
		form := url.Values{"_csrf": {authorCSRF}, "title": {"Media ownership"}, "body_md": {"Draft"}, "intent": {"draft"}}
		form.Set(field, value)
		denied, err := authorCl.PostForm(ts.URL+"/me/posts/save", form)
		if err != nil {
			t.Fatal(err)
		}
		denied.Body.Close()
		if denied.StatusCode != http.StatusForbidden {
			t.Fatalf("foreign media via %s: got %d", field, denied.StatusCode)
		}
	}
	// Delete admin draft -> cleans up orphan file
	delRes, _ := admCl.PostForm(ts.URL+adminPath+"/posts/"+strconv.FormatInt(draftPost.ID, 10)+"/delete", url.Values{"_csrf": {admCSRF}})
	_ = delRes.Body.Close()
	if _, err := os.Stat(filepath.Join(mediaDir, draftCov.StoredName)); !os.IsNotExist(err) {
		t.Fatalf("expected deleted post cover orphan %s removed, err=%v", draftCov.StoredName, err)
	}

	// 5. Inline image uploads (author & admin), CSRF, spoofed MIME, oversized, path traversal
	for _, ep := range []struct {
		name string
		cl   *http.Client
		path string
		csrf string
	}{
		{"admin", admCl, adminPath + "/posts/upload-image", admCSRF},
		{"author", authorCl, "/me/posts/upload-image", authorCSRF},
	} {
		// Valid upload
		rOK := submitMultipartPost(t, ep.cl, ts.URL+ep.path, map[string]string{"_csrf": ep.csrf}, "image", "inline.png", png1)
		var up map[string]string
		if err := json.NewDecoder(rOK.Body).Decode(&up); err != nil {
			t.Fatalf("%s inline upload decode: %v", ep.name, err)
		}
		_ = rOK.Body.Close()
		if rOK.StatusCode != http.StatusOK || up["id"] == "" || up["url"] == "" || up["markdown"] == "" {
			t.Fatalf("%s inline upload unexpected: code=%d body=%+v", ep.name, rOK.StatusCode, up)
		}
		// Missing CSRF -> 403
		rNoCSRF := submitMultipartPost(t, ep.cl, ts.URL+ep.path, nil, "image", "inline.png", png1)
		_ = rNoCSRF.Body.Close()
		if rNoCSRF.StatusCode != http.StatusForbidden {
			t.Fatalf("%s inline upload missing CSRF expected 403, got %d", ep.name, rNoCSRF.StatusCode)
		}
		// Spoofed MIME -> 400/415
		rSpoof := submitMultipartPost(t, ep.cl, ts.URL+ep.path, map[string]string{"_csrf": ep.csrf}, "image", "bad.png", []byte("<html>not png</html>"))
		_ = rSpoof.Body.Close()
		if rSpoof.StatusCode != http.StatusBadRequest && rSpoof.StatusCode != http.StatusUnsupportedMediaType {
			t.Fatalf("%s spoofed upload expected 400/415, got %d", ep.name, rSpoof.StatusCode)
		}
		// Oversized -> 413
		srv.MediaService().SetMaxUploadBytes(64 << 10)
		big := append(append([]byte(nil), png1...), bytes.Repeat([]byte{0}, 80<<10)...)
		rBig := submitMultipartPost(t, ep.cl, ts.URL+ep.path, map[string]string{"_csrf": ep.csrf}, "image", "big.png", big)
		_ = rBig.Body.Close()
		if rBig.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("%s oversized upload expected 413, got %d", ep.name, rBig.StatusCode)
		}
	}

	// Path traversal
	rTrav, _ := anonCl.Get(ts.URL + "/media/..%2f..%2fetc%2fpasswd")
	_ = rTrav.Body.Close()
	if rTrav.StatusCode != http.StatusBadRequest && rTrav.StatusCode != http.StatusNotFound {
		t.Fatalf("path traversal expected 400/404, got %d", rTrav.StatusCode)
	}
}

func TestCMSSecurityRegressions(t *testing.T) {
	const adminPath = "/_cms-sec"
	db, _, ts, _ := newPublishingServer(t, adminPath, false)
	ctx := context.Background()

	admCl, admCSRF := loginPublishingAdmin(t, ts.URL, adminPath, "cmsadmin", "CMSAdminStrong!2026")
	// Open registration for mass-assignment test
	_, _ = admCl.PostForm(ts.URL+adminPath+"/users/settings", url.Values{
		"_csrf":             {admCSRF},
		"registration_mode": {domain.RegModeOpen},
	})

	// 1. Mass assignment on /register & /me/profile
	uCl := newNoRedirectCookieClient()
	rGet, _ := uCl.Get(ts.URL + "/register")
	rCSRF := extractCSRF(t, readBodyStr(rGet))
	rReg, _ := uCl.PostForm(ts.URL+"/register", url.Values{
		"_csrf":    {rCSRF},
		"username": {"massassign"},
		"password": {"MassAssignPass!2026"},
		"role":     {"admin"},
		"is_admin": {"true"},
	})
	_ = rReg.Body.Close()
	u, err := sqlite.NewUserRepo(db).GetByUsername(ctx, "massassign")
	if err != nil || u == nil {
		t.Fatalf("lookup massassign: %v", err)
	}
	if u.Role == "admin" {
		t.Fatal("mass assignment on /register escalated role to admin")
	}
	meGet, _ := uCl.Get(ts.URL + "/me")
	meCSRF := extractCSRF(t, readBodyStr(meGet))
	_, _ = uCl.PostForm(ts.URL+"/me/profile", url.Values{
		"_csrf":        {meCSRF},
		"display_name": {"Normal"},
		"role":         {"admin"},
		"is_admin":     {"true"},
	})
	u2, _ := sqlite.NewUserRepo(db).GetByID(ctx, u.ID)
	if u2.Role == "admin" {
		t.Fatal("mass assignment on /me/profile escalated role to admin")
	}

	// 2. Missing/invalid CSRF on admin & user POSTs -> 403
	for _, tc := range []struct {
		cl   *http.Client
		path string
	}{
		{admCl, adminPath + "/settings"},
		{uCl, "/me/profile"},
	} {
		res, _ := tc.cl.PostForm(ts.URL+tc.path, url.Values{"_csrf": {"bad-csrf"}})
		_ = res.Body.Close()
		if res.StatusCode != http.StatusForbidden {
			t.Fatalf("bad CSRF POST %s expected 403, got %d", tc.path, res.StatusCode)
		}
	}

	// 3. XSS payloads in post title, comment body, and Markdown image alt
	xssSave := submitMultipartPost(t, admCl, ts.URL+adminPath+"/posts/save", map[string]string{
		"_csrf":   admCSRF,
		"title":   `XSS <script>alert(1)</script>`,
		"slug":    "xss-check-post",
		"body_md": `![alt" onerror="alert(2)](/media/fake.png) <script>alert(3)</script>`,
		"status":  "published",
		"lang":    "en",
	}, "", "", nil)
	_ = xssSave.Body.Close()
	_, _ = admCl.PostForm(ts.URL+adminPath+"/comments/settings", url.Values{
		"_csrf":                   {admCSRF},
		"comments_policy":         {"all_registered"},
		"comments_premod_first_n": {"0"},
		"comments_max_length":     {"2000"},
	})
	postRes, _ := uCl.Get(ts.URL + "/datalogs/xss-check-post")
	postHTML := readBodyStr(postRes)
	mID := regexp.MustCompile(`name="target_id"\s+value="(\d+)"`).FindStringSubmatch(postHTML)
	if len(mID) != 2 {
		t.Fatal("missing comment target")
	}
	{
		commentRes, err := uCl.PostForm(ts.URL+"/comments", url.Values{
			"_csrf":       {extractCSRF(t, postHTML)},
			"target_type": {"post"},
			"target_id":   {mID[1]},
			"body_md":     {`Visible marker <script>alert(4)</script> <img src=x onerror=alert(5)>`},
		})
		if err != nil {
			t.Fatal(err)
		}
		commentRes.Body.Close()
		if commentRes.StatusCode != http.StatusSeeOther {
			t.Fatalf("comment submission: %d", commentRes.StatusCode)
		}
	}
	pubRes, err := http.Get(ts.URL + "/datalogs/xss-check-post")
	if err != nil {
		t.Fatal(err)
	}
	pubHTML := assertOKHTML(t, pubRes, http.StatusOK, "Visible marker")
	for _, bad := range []string{"<script>alert(", `onerror="alert(`, "onerror=alert("} {
		if strings.Contains(pubHTML, bad) {
			t.Fatalf("XSS payload %q survived on post page", bad)
		}
	}

	// 4. Dead duplicate route GET <admin>/security/oauth/link/github must return 404/405
	deadRes, _ := admCl.Get(ts.URL + adminPath + "/security/oauth/link/github")
	_ = deadRes.Body.Close()
	if deadRes.StatusCode != http.StatusNotFound && deadRes.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("dead duplicate route GET %s/security/oauth/link/github expected 404/405, got %d", adminPath, deadRes.StatusCode)
	}
}

func checkCMSResponse(t *testing.T, client *http.Client, method, target string, values url.Values, hxTarget string, status int) string {
	t.Helper()
	req, err := http.NewRequest(method, target, strings.NewReader(values.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	if values != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if hxTarget != "" {
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Target", hxTarget)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readBodyStr(resp)
	if resp.StatusCode != status || strings.Contains(resp.Header.Get("Location"), "err=") {
		t.Fatalf("%s %s: status %d, location %s, body %.160s", method, target, resp.StatusCode, resp.Header.Get("Location"), body)
	}
	return body
}

func TestCMSPersonalAppearance(t *testing.T) {
	const path = "/_office"
	db, _, ts, _ := newPublishingServer(t, path, false)
	admin, token := loginPublishingAdmin(t, ts.URL, path, "cmsadmin", "CMSAdminStrong!2026")
	reader, csrf, _ := registerInvitedUser(t, db, ts.URL, path, admin, token, "testreader", "reader")
	other, _, _ := registerInvitedUser(t, db, ts.URL, path, admin, token, "testother", "reader")
	settings := ts.URL + path + "/settings"
	page := checkCMSResponse(t, admin, "GET", settings, nil, "", 200)
	for _, key := range []string{`name="default_theme"`, `name="default_animations"`, `name="default_background"`, `id="bg-toggle"`} {
		if !strings.Contains(page, key) {
			t.Errorf("missing site setting %s", key)
		}
	}
	form := url.Values{"_csrf": {token}, "site_name": {"Demo"}, "site_lang": {"en"}, "feature_datalogs": {"true"}, "default_theme": {"night-city"}, "default_animations": {"off"}, "default_background": {"scene"}, "background_default_scene": {"lorenz"}, "background_allowed_scenes": {"lorenz,flow-field"}}
	checkCMSResponse(t, admin, "POST", settings, form, "", 303)
	form.Set("_csrf", csrf)
	form.Set("default_theme", "gnome-dark")
	checkCMSResponse(t, reader, "POST", settings, form, "", 403)
	me := ts.URL + "/me"
	profile := checkCMSResponse(t, reader, "GET", me, nil, "", 200)
	for _, key := range []string{`name="personal_theme"`, `action="/me/background"`, `value="flow-field"`} {
		if !strings.Contains(profile, key) {
			t.Fatalf("missing preference %s", key)
		}
	}
	if strings.Contains(profile, `value="pcb-growth"`) {
		t.Error("unavailable scene offered")
	}
	checkCMSResponse(t, reader, "POST", me+"/background", url.Values{"_csrf": {csrf}, "scene": {"pcb-growth"}, "mode": {"scene"}}, "", 422)
	checkCMSResponse(t, reader, "POST", me+"/background", url.Values{"_csrf": {csrf}, "mode": {"invalid"}}, "", 422)
	checkCMSResponse(t, reader, "POST", me+"/profile", url.Values{"_csrf": {csrf}, "personal_theme": {"invalid"}}, "", 422)
	form.Set("personal_theme", "blueprint-cyan")
	form.Set("display_name", "Reader")
	checkCMSResponse(t, reader, "POST", me+"/profile", form, "", 303)
	checkCMSResponse(t, reader, "POST", me+"/background", url.Values{"_csrf": {csrf}, "mode": {"scene"}, "scene": {"flow-field"}, "user_id": {"1"}, "default_background": {"off"}}, "", 303)
	verify := func(cl *http.Client, route, theme string, personal bool) {
		t.Helper()
		html := checkCMSResponse(t, cl, "GET", ts.URL+route, nil, "", 200)
		for _, want := range []string{`data-theme="` + theme + `"`, `name="default-anim" content="off"`, `name="default-bg-scene" content="lorenz"`} {
			if !strings.Contains(html, want) {
				t.Errorf("%s missing %s", route, want)
			}
		}
		if strings.Contains(html, `name="user-bg-scene" content="flow-field"`) != personal {
			t.Errorf("incorrect scene for %s on %s", theme, route)
		}
		for _, bad := range []string{`id="bg-toggle"`, `id="anim-toggle"`, `name="default_background"`, `name="default_theme"`} {
			if strings.Contains(html, bad) {
				t.Errorf("%s leaked %s", route, bad)
			}
		}
	}
	for _, route := range []string{"/", "/me", "/datalogs"} {
		verify(reader, route, "blueprint-cyan", true)
		verify(other, route, "night-city", false)
	}
	verify(newNoRedirectCookieClient(), "/", "night-city", false)
	checkCMSResponse(t, reader, "POST", me+"/profile", url.Values{"_csrf": {csrf}, "personal_theme": {""}}, "", 303)
	checkCMSResponse(t, reader, "POST", me+"/background", url.Values{"_csrf": {csrf}, "mode": {""}, "scene": {""}}, "", 303)
	verify(reader, "/", "night-city", false)
}

func TestCMSPublicationWithImagesAndComments(t *testing.T) {
	const path = "/_office"
	db, srv, ts, _ := newPublishingServer(t, path, false)
	ctx := t.Context()
	admin, token := loginPublishingAdmin(t, ts.URL, path, "cmsadmin", "CMSAdminStrong!2026")
	author, csrf, _ := registerInvitedUser(t, db, ts.URL, path, admin, token, "writer", "author")
	reader, readerToken, _ := registerInvitedUser(t, db, ts.URL, path, admin, token, "viewer", "reader")
	guest := newNoRedirectCookieClient()
	authorProfile := checkCMSResponse(t, author, "GET", ts.URL+"/me", nil, "", 200)
	if !strings.Contains(authorProfile, `href="/me/posts/new"`) {
		t.Fatal("author profile has no new post link")
	}
	readerProfile := checkCMSResponse(t, reader, "GET", ts.URL+"/me", nil, "", 200)
	if strings.Contains(readerProfile, `href="/me/posts/new"`) {
		t.Fatal("reader has an author action")
	}
	checkCMSResponse(t, reader, "GET", ts.URL+"/me/posts/new", nil, "", 403)
	png := makeTinyPNG(t)
	up := submitMultipartPost(t, author, ts.URL+"/me/posts/upload-image", map[string]string{"_csrf": csrf}, "image", "photo.png", png)
	var image map[string]string
	if err := json.NewDecoder(up.Body).Decode(&image); err != nil || image["markdown"] == "" {
		t.Fatalf("inline upload failed %v", err)
	}
	up.Body.Close()
	checkCMSResponse(t, guest, "GET", ts.URL+image["url"], nil, "", 404)
	saved := submitMultipartPost(t, author, ts.URL+"/me/posts/save", map[string]string{"_csrf": csrf, "title": "Тест публикации", "slug": "photo-story", "body_md": "Привет, мир!\n\n" + image["markdown"], "tags": "photo", "intent": "submit"}, "cover_image", "cover.png", png)
	saved.Body.Close()
	if saved.StatusCode != 303 || strings.Contains(saved.Header.Get("Location"), "err=") {
		t.Fatalf("submit: %d %s", saved.StatusCode, saved.Header.Get("Location"))
	}
	post, err := srv.PostService().GetBySlug(ctx, "photo-story")
	if err != nil || post.CoverImageID == "" {
		t.Fatalf("cover unavailable: %v", err)
	}
	cover, err := srv.MediaService().GetByID(ctx, post.CoverImageID)
	if err != nil {
		t.Fatal(err)
	}
	article := ts.URL + "/datalogs/photo-story"
	checkCMSResponse(t, guest, "GET", article, nil, "", 404)
	checkCMSResponse(t, guest, "GET", ts.URL+"/media/"+cover.StoredName, nil, "", 404)
	actor, err := sqlite.NewUserRepo(db).GetByUsername(ctx, "cmsadmin")
	if err != nil {
		t.Fatal(err)
	}
	subs, err := srv.ModerationService().ListSubmissions(ctx, actor, domain.ModerationSubmissionFilter{Status: domain.ModStatusPending})
	if err != nil || len(subs) != 1 {
		t.Fatalf("pending submissions: %v %d", err, len(subs))
	}
	checkCMSResponse(t, admin, "POST", fmt.Sprintf("%s%s/moderation/%d/approve", ts.URL, path, subs[0].ID), url.Values{"_csrf": {token}}, "", 303)
	for _, resource := range []string{image["url"], "/media/" + cover.StoredName} {
		if body := checkCMSResponse(t, guest, "GET", ts.URL+resource, nil, "", 200); !strings.HasPrefix(body, "\x89PNG") {
			t.Fatal("expected PNG")
		}
	}
	for _, route := range []string{article, ts.URL + "/datalogs?tag=photo&q=photo"} {
		html := checkCMSResponse(t, reader, "GET", route, nil, "datalogs-workspace", 200)
		for _, want := range []string{"Тест публикации", "Привет, мир!", `src="` + image["url"] + `"`, `src="/media/` + cover.StoredName + `"`, `action="/comments"`} {
			if !strings.Contains(html, want) {
				t.Errorf("%s missing %s", route, want)
			}
		}
	}
	checkCMSResponse(t, admin, "POST", ts.URL+path+"/comments/settings", url.Values{"_csrf": {token}, "comments_policy": {"all_registered"}, "comments_premod_first_n": {"1"}}, "", 303)
	id := strconv.FormatInt(post.ID, 10)
	form := url.Values{"_csrf": {readerToken}, "target_type": {"post"}, "target_id": {id}, "body_md": {"Тест комментария"}}
	hx := "comments-thread-post-" + id
	thread := checkCMSResponse(t, reader, "POST", ts.URL+"/comments", form, hx, 200)
	if !strings.Contains(thread, "Тест комментария") {
		t.Fatal("author cannot see pending comment")
	}
	if strings.Contains(checkCMSResponse(t, guest, "GET", article, nil, "", 200), "Тест комментария") {
		t.Fatal("unapproved comment exposed")
	}
	pending, _, err := srv.CommentsService().ListThreadForViewer(ctx, actor, true, "post", post.ID, "newest", 20, 0)
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending comment missing: %v", err)
	}
	endpoint := fmt.Sprintf("%s%s/comments/%d/status", ts.URL, path, pending[0].ID)
	checkCMSResponse(t, reader, "POST", endpoint, url.Values{"_csrf": {readerToken}, "status": {"published"}}, "", 403)
	for _, status := range []string{"published", "hidden", "published"} {
		checkCMSResponse(t, admin, "POST", endpoint, url.Values{"_csrf": {token}, "status": {status}}, "", 303)
		for _, route := range []string{article, ts.URL + "/comments?target_type=post&target_id=" + id} {
			html := checkCMSResponse(t, guest, "GET", route, nil, "", 200)
			if strings.Contains(html, "Тест комментария") != (status == "published") {
				t.Fatalf("incorrect visibility for %s on %s", status, route)
			}
		}
	}
	action := fmt.Sprintf("%s/comments/%d", ts.URL, pending[0].ID)
	form.Set("body_md", "Исправленный текст")
	checkCMSResponse(t, reader, "POST", action+"/edit", form, hx, 200)
	if !strings.Contains(checkCMSResponse(t, guest, "GET", article, nil, "", 200), "Исправленный текст") {
		t.Fatal("edit lost")
	}
	checkCMSResponse(t, reader, "POST", action+"/delete", form, hx, 200)
	if strings.Contains(checkCMSResponse(t, guest, "GET", article, nil, "", 200), "Исправленный текст") {
		t.Fatal("deleted text visible")
	}
}

func TestCMSCommentPagination(t *testing.T) {
	db, srv, ts, _ := newPublishingServer(t, "/_office", false)
	ctx := t.Context()
	post := &domain.Post{Title: "Discussion", Slug: "discussion", BodyMD: "Body", Status: domain.PostStatusPublished, Lang: "en"}
	if err := srv.PostService().Create(ctx, post); err != nil {
		t.Fatal(err)
	}
	repo := sqlite.NewCommentsRepo(db)
	for i := 0; i < 43; i++ {
		body := fmt.Sprintf("Message-%03d", i)
		c := &domain.Comment{TargetType: "post", TargetID: post.ID, GuestName: "Visitor", BodyMD: body, BodyHTML: body, BodyHash: body, Status: domain.CommentStatusPublished}
		if i == 42 {
			c.Status = domain.CommentStatusPending
		}
		if err := repo.Create(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	guest := newNoRedirectCookieClient()
	base := fmt.Sprintf("%s/comments?target_type=post&target_id=%d&sort=oldest&limit=20", ts.URL, post.ID)
	for offset := 0; offset < 42; offset += 20 {
		url := base
		if offset > 0 {
			url += fmt.Sprintf("&offset=%d&more=1", offset)
		}
		html := checkCMSResponse(t, guest, "GET", url, nil, "comments", 200)
		if strings.Contains(html, `class="comments-section"`) != (offset == 0) {
			t.Fatalf("unexpected thread wrapper at %d", offset)
		}
		if strings.Contains(html, `hx-target="closest .comments-more"`) != (offset < 40) {
			t.Fatalf("wrong next page at %d", offset)
		}
		for i := 0; i < 43; i++ {
			want := i >= offset && i < offset+20 && i < 42
			if strings.Contains(html, fmt.Sprintf("Message-%03d", i)) != want {
				t.Fatalf("wrong visibility of %d on page at %d", i, offset)
			}
		}
	}
}

func TestAdminAccountSwitch(t *testing.T) {
	const path = "/_office"
	db, _, ts, _ := newPublishingServer(t, path, false)
	base, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	admin, token := loginPublishingAdmin(t, ts.URL, path, "cmsadmin", "CMSAdminStrong!2026")
	registerInvitedUser(t, db, ts.URL, path, admin, token, "switchreader", "reader")
	for _, mode := range []string{"login", "existing cookies", "admin logout", "public logout"} {
		t.Run(mode, func(t *testing.T) {
			cl, csrf := loginPublishingAdmin(t, ts.URL, path, "cmsadmin", "CMSAdminStrong!2026")
			old := newNoRedirectCookieClient()
			old.Jar.SetCookies(base, cl.Jar.Cookies(base))
			switch mode {
			case "login":
				html := checkCMSResponse(t, cl, "GET", ts.URL+"/login", nil, "", 200)
				checkCMSResponse(t, cl, "POST", ts.URL+"/login", url.Values{"_csrf": {extractCSRF(t, html)}, "username": {"switchreader"}, "password": {"CMSUserStrong!2026"}}, "", 303)
			case "admin logout":
				checkCMSResponse(t, cl, "POST", ts.URL+path+"/logout", url.Values{"_csrf": {csrf}}, "", 303)
			default:
				reader, _, _ := registerInvitedUser(t, db, ts.URL, path, admin, token, strings.ReplaceAll(mode, " ", ""), "reader")
				cl.Jar.SetCookies(base, reader.Jar.Cookies(base))
			}
			if mode != "admin logout" {
				if mode != "public logout" {
					checkCMSResponse(t, cl, "GET", ts.URL+path+"/settings", nil, "", 403)
					if strings.Contains(checkCMSResponse(t, cl, "GET", ts.URL+"/", nil, "", 200), path) {
						t.Fatal("admin navigation exposed")
					}
				}
				me := checkCMSResponse(t, cl, "GET", ts.URL+"/me", nil, "", 200)
				checkCMSResponse(t, cl, "POST", ts.URL+"/logout", url.Values{"_csrf": {extractCSRF(t, me)}}, "", 303)
			}
			for _, client := range []*http.Client{cl, old} {
				checkCMSResponse(t, client, "GET", ts.URL+path+"/settings", nil, "", 302)
				checkCMSResponse(t, client, "POST", ts.URL+path+"/settings", url.Values{"_csrf": {csrf}}, "", 401)
			}
		})
	}
}

func TestPublicLogoutEndsSameAccountAdminSession(t *testing.T) {
	const path = "/_office"
	_, _, ts, _ := newPublishingServer(t, path, true)
	cl := newNoRedirectCookieClient()
	for _, prefix := range []string{"", path} {
		endpoint := ts.URL + prefix + "/login"
		html := checkCMSResponse(t, cl, "GET", endpoint, nil, "", 200)
		if strings.Contains(html, "data-admin-check=") {
			t.Fatal("admin navigation on login form")
		}
		checkCMSResponse(t, cl, "POST", endpoint, url.Values{"_csrf": {extractCSRF(t, html)}, "username": {"cmsadmin"}, "password": {"CMSAdminStrong!2026"}}, "", 303)
	}
	checkCMSResponse(t, cl, "HEAD", ts.URL+path+"/session", nil, "", 204)
	me := checkCMSResponse(t, cl, "GET", ts.URL+"/me", nil, "", 200)
	checkCMSResponse(t, cl, "POST", ts.URL+"/logout", url.Values{"_csrf": {extractCSRF(t, me)}}, "", 303)
	checkCMSResponse(t, cl, "HEAD", ts.URL+path+"/session", nil, "", 404)
	checkCMSResponse(t, cl, "GET", ts.URL+path+"/settings", nil, "", 404)
}

func TestAdminLogoutEndsLogStream(t *testing.T) {
	const path = "/_office"
	_, _, ts, _ := newPublishingServer(t, path, true)
	cl, csrf := loginPublishingAdmin(t, ts.URL, path, "cmsadmin", "CMSAdminStrong!2026")
	res, err := cl.Get(ts.URL + path + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	html := readBodyStr(res)
	if !strings.Contains(res.Header.Get("Cache-Control"), "no-store") || !strings.Contains(html, "hx-history=\"false\"") {
		t.Fatal("admin settings can be cached")
	}
	cl.Timeout = 5 * time.Second
	stream, err := cl.Get(ts.URL + path + "/sse/logs")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	if stream.StatusCode != 200 {
		t.Fatalf("logs: %d", stream.StatusCode)
	}
	checkCMSResponse(t, cl, "POST", ts.URL+path+"/logout", url.Values{"_csrf": {csrf}}, "", 303)
	checkCMSResponse(t, cl, "GET", ts.URL+path+"/settings", nil, "", 404)
	if body, err := io.ReadAll(stream.Body); err != nil || len(body) != 0 {
		t.Fatalf("stream after logout: %d bytes, %v", len(body), err)
	}
}
