package server_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	"github.com/simplecms/simplecms/internal/seo"
	"github.com/simplecms/simplecms/internal/server"
)

func newReleaseAuditServer(t *testing.T, preset, adminPath, secret, tsSecret string) (*sqlite.DB, *server.Server, *httptest.Server) {
	t.Helper()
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
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		Addr:                ":0",
		MediaDir:            t.TempDir(),
		BaseURL:             "https://node.example.com",
		Preset:              preset,
		Secret:              secret,
		TurnstileSecret:     tsSecret,
		AdminPath:           config.NormalizeAdminPath(adminPath),
		DisableHealthchecks: true,
	}
	srv := server.New(cfg, db, bus, logger)
	if err := srv.SetupService().CompleteSetup(ctx, cms.SetupInput{
		AdminUser:         "auditadm",
		AdminPass:         "AuditRootPass!2026",
		SiteName:          "AuditNode",
		SiteDomain:        "https://node.example.com",
		SiteLang:          "EN",
		DefaultTheme:      "gnome-dark",
		Preset:            preset,
		FeatureDatalogs:   true,
		FeatureConstructs: true,
		FeatureCLI:        true,
		FeatureTelemetry:  true,
		FeatureAnalytics:  true,
	}); err != nil {
		t.Fatalf("CompleteSetup(%s): %v", preset, err)
	}
	if err := srv.Registry().ApplyPreset(ctx, preset); err != nil {
		t.Fatalf("ApplyPreset(%s): %v", preset, err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return db, srv, ts
}

func TestAllFourPresetsCleanBootE2E(t *testing.T) {
	cases := []struct {
		preset      string
		want200     []string
		want404     []string
		wantAbsent  []string
		wantPresent []string
	}{
		{
			preset:      "minimal",
			want200:     []string{"/", "/datalogs", "/rss.xml", "/sitemap.xml", "/robots.txt"},
			want404:     []string{"/constructs", "/static/js/background.js", "/api/sse/bg-events", "/login", "/register", "/comments", "/me/notifications"},
			wantAbsent:  []string{`/static/js/background.js`, `href="/login"`, `href="/constructs"`},
			wantPresent: []string{`href="/datalogs"`},
		},
		{
			preset:      "blog",
			want200:     []string{"/", "/datalogs", "/constructs", "/static/js/background.js", "/rss.xml", "/sitemap.xml"},
			want404:     []string{"/login", "/register", "/comments", "/me/notifications", "/_sysadmin/cloudflare"},
			wantAbsent:  []string{`href="/login"`, `href="/me/notifications"`},
			wantPresent: []string{`href="/constructs"`, `<meta name="default-bg" content="static">`},
		},
		{
			preset:      "community",
			want200:     []string{"/", "/datalogs", "/constructs", "/login", "/register", "/static/js/background.js"},
			want404:     []string{"/_sysadmin/cloudflare"},
			wantAbsent:  []string{`/_sysadmin/cloudflare`},
			wantPresent: []string{`href="/login"`, `<meta name="default-bg" content="static">`},
		},
		{
			preset:      "full",
			want200:     []string{"/", "/datalogs", "/constructs", "/login", "/register", "/static/js/background.js", "/static/js/bg/core.js", "/static/js/bg/effects.js"},
			want404:     []string{"/setup"},
			wantPresent: []string{`<meta name="default-bg" content="scene">`, `<meta name="bg-event-effects" content="on">`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.preset, func(t *testing.T) {
			_, _, ts := newReleaseAuditServer(t, tc.preset, "/_sysadmin", "preset-secret-audit-0123456789012", "")
			var homeBody string
			for _, p := range tc.want200 {
				res, err := http.Get(ts.URL + p)
				if err != nil {
					t.Fatalf("GET %s: %v", p, err)
				}
				body := readBodyStr(res)
				if res.StatusCode != http.StatusOK {
					t.Fatalf("preset %s GET %s status=%d want 200", tc.preset, p, res.StatusCode)
				}
				if strings.Contains(body, "html/template:") {
					t.Fatalf("preset %s GET %s leaked template error", tc.preset, p)
				}
				if p == "/" {
					homeBody = body
				}
			}
			for _, p := range tc.want404 {
				res, err := http.Get(ts.URL + p)
				if err != nil {
					t.Fatalf("GET disabled %s: %v", p, err)
				}
				_ = res.Body.Close()
				if res.StatusCode != http.StatusNotFound {
					t.Fatalf("preset %s GET %s status=%d want 404", tc.preset, p, res.StatusCode)
				}
			}
			for _, sub := range tc.wantPresent {
				if !strings.Contains(homeBody, sub) {
					t.Fatalf("preset %s home missing %q", tc.preset, sub)
				}
			}
			for _, sub := range tc.wantAbsent {
				if strings.Contains(homeBody, sub) {
					t.Fatalf("preset %s home leaked disabled link/script %q", tc.preset, sub)
				}
			}
		})
	}
}

func TestSecurityAuditCrossModuleMatrixE2E(t *testing.T) {
	const (
		adminPath      = "/_vault99"
		masterSecret   = "release-audit-master-secret-key-0123456789"
		turnstileSec   = "secret-turnstile-token-never-in-export"
	)
	db, srv, ts := newReleaseAuditServer(t, "full", adminPath, masterSecret, turnstileSec)
	ctx := context.Background()

	// Helper to log in admin at custom adminPath
	admClient := newNoRedirectCookieClient()
	loginPage, err := admClient.Get(ts.URL + adminPath + "/login")
	if err != nil {
		t.Fatalf("GET custom admin login: %v", err)
	}
	admLoginHTML := assertOKHTML(t, loginPage, http.StatusOK, "csrf")
	admLoginCSRF := extractCSRF(t, admLoginHTML)
	loginRes, err := admClient.PostForm(ts.URL+adminPath+"/login", url.Values{
		"_csrf":    {admLoginCSRF},
		"username": {"auditadm"},
		"password": {"AuditRootPass!2026"},
	})
	if err != nil {
		t.Fatalf("POST custom admin login: %v", err)
	}
	_ = loginRes.Body.Close()
	if loginRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("admin login expected 303, got %d", loginRes.StatusCode)
	}
	dashRes, err := admClient.Get(ts.URL + adminPath)
	if err != nil {
		t.Fatalf("GET custom admin dash: %v", err)
	}
	dashHTML := assertOKHTML(t, dashRes, http.StatusOK, adminPath)
	admCSRF := extractCSRF(t, dashHTML)

	// Old default /_sysadmin must be uniformly 404
	oldAdmRes, _ := http.Get(ts.URL + "/_sysadmin/login")
	_ = oldAdmRes.Body.Close()
	if oldAdmRes.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 on old /_sysadmin/login, got %d", oldAdmRes.StatusCode)
	}

	// Create 3 roles via custom adminPath invite flow: reader, author, moderator
	mkUser := func(name, role string) (*http.Client, string, int64) {
		_, _ = admClient.PostForm(ts.URL+adminPath+"/users/settings", url.Values{
			"_csrf":             {admCSRF},
			"registration_mode": {domain.RegModeInvite},
		})
		invRes, err := admClient.PostForm(ts.URL+adminPath+"/invites/create", url.Values{
			"_csrf":     {admCSRF},
			"role":      {role},
			"ttl_hours": {"24"},
		})
		if err != nil {
			t.Fatalf("create invite (%s): %v", name, err)
		}
		invHTML := readBodyStr(invRes)
		m := regexp.MustCompile(`<code>([0-9A-F]{5}-[0-9A-F]{5}-[0-9A-F]{5})</code>`).FindStringSubmatch(invHTML)
		if len(m) != 2 {
			t.Fatalf("missing invite code for %s in:\n%s", name, invHTML)
		}
		cl := newNoRedirectCookieClient()
		rgGet, _ := cl.Get(ts.URL + "/register")
		rgCSRF := extractCSRF(t, readBodyStr(rgGet))
		rgPost, _ := cl.PostForm(ts.URL+"/register", url.Values{
			"_csrf":       {rgCSRF},
			"invite_code": {m[1]},
			"username":    {name},
			"password":    {"StrongUserPass!2026"},
		})
		_ = rgPost.Body.Close()
		meRes, err := cl.Get(ts.URL + "/me")
		if err != nil {
			t.Fatalf("GET /me (%s): %v", name, err)
		}
		meHTML := assertOKHTML(t, meRes, http.StatusOK, name)
		// Dual session isolation: /me, /login, /register must NEVER mention custom adminPath
		if strings.Contains(meHTML, adminPath) {
			t.Fatalf("/me HTML leaked hidden adminPath %q", adminPath)
		}
		u, err := sqlite.NewUserRepo(db).GetByUsername(ctx, name)
		if err != nil || u == nil {
			t.Fatalf("lookup %s: %v", name, err)
		}
		return cl, extractCSRF(t, meHTML), u.ID
	}
	readerCl, readerCSRF, readerID := mkUser("auditreader", "reader")
	authorCl, authorCSRF, authorID := mkUser("auditauthor", "author")
	modCl, _, _ := mkUser("auditmod", "moderator")

	// 1. Role x Route access matrix (including dual-session isolation of user cookies from adminPath)
	type routeExpect struct {
		path   string
		anon   int
		reader int
		author int
		mod    int
		admin  int
	}
	matrix := []routeExpect{
		{path: "/", anon: 200, reader: 200, author: 200, mod: 200, admin: 200},
		{path: "/me", anon: 302, reader: 200, author: 200, mod: 200, admin: 302},
		{path: "/me/export", anon: 302, reader: 200, author: 200, mod: 200, admin: 302},
		{path: "/me/notifications", anon: 302, reader: 200, author: 200, mod: 200, admin: 302},
		{path: adminPath + "/settings", anon: 302, reader: 302, author: 302, mod: 302, admin: 200},
		{path: adminPath + "/moderation", anon: 302, reader: 302, author: 302, mod: 302, admin: 200},
		{path: adminPath + "/comments", anon: 302, reader: 302, author: 302, mod: 302, admin: 200},
	}
	anonCl := newNoRedirectCookieClient()
	for _, row := range matrix {
		checks := []struct {
			role string
			cl   *http.Client
			want int
		}{
			{"anon", anonCl, row.anon},
			{"reader", readerCl, row.reader},
			{"author", authorCl, row.author},
			{"mod", modCl, row.mod},
			{"admin", admClient, row.admin},
		}
		for _, ch := range checks {
			res, err := ch.cl.Get(ts.URL + row.path)
			if err != nil {
				t.Fatalf("matrix GET %s (%s): %v", row.path, ch.role, err)
			}
			_ = res.Body.Close()
			if res.StatusCode != ch.want {
				t.Fatalf("matrix GET %s as %s: status=%d want=%d", row.path, ch.role, res.StatusCode, ch.want)
			}
		}
	}

	// Ensure user-facing /login never exposes adminPath
	uLoginRes, _ := anonCl.Get(ts.URL + "/login")
	uLoginHTML := assertOKHTML(t, uLoginRes, http.StatusOK, "login")
	if strings.Contains(uLoginHTML, adminPath) {
		t.Fatalf("/login exposed hidden adminPath %q", adminPath)
	}

	// 2. XSS sanitization in profile display_name/bio, published post, and comment
	_, _ = authorCl.PostForm(ts.URL+"/me/profile", url.Values{
		"_csrf":        {authorCSRF},
		"display_name": {`Evil<script>alert(1)</script>`},
		"bio":          {`<img src=x onerror=alert(1)>[bad](javascript:alert(1))`},
	})
	pubPost := &domain.Post{
		Slug:     "audit-security-post",
		Title:    "Audit Security Post",
		BodyMD:   "Hello <script>alert(9)</script> <img src=x onerror=alert(9)> [lnk](javascript:alert(9))",
		Status:   domain.PostStatusPublished,
		AuthorID: authorID,
		Lang:     "en",
	}
	if err := srv.PostService().Create(ctx, pubPost); err != nil {
		t.Fatalf("create published post: %v", err)
	}
	_, _ = admClient.PostForm(ts.URL+adminPath+"/comments/settings", url.Values{
		"_csrf":                                {admCSRF},
		"comments_policy":                      {"all_registered"},
		"comments_premod_first_n":              {"0"},
		"comments_max_length":                  {"2000"},
		"comments_min_account_age_links_hours": {"0"},
		"comments_max_links":                   {"3"},
	})
	_, _ = readerCl.PostForm(ts.URL+"/comments", url.Values{
		"_csrf":       {readerCSRF},
		"target_type": {"post"},
		"target_id":   {strconv.FormatInt(pubPost.ID, 10)},
		"body_md":     {`Cmt <script>alert(2)</script> <img src=x onerror=alert(2)>`},
	})

	postRes, _ := anonCl.Get(ts.URL + "/datalogs/audit-security-post")
	postHTML := assertOKHTML(t, postRes, http.StatusOK, "Audit Security Post")
	for _, bad := range []string{"<script>alert(", "onerror=alert(", `href="javascript:`} {
		if strings.Contains(postHTML, bad) {
			t.Fatalf("XSS payload %q survived sanitization on post page", bad)
		}
	}

	// 3. IDOR & CSRF on comments and /me/background
	cmts, _, err := srv.CommentsService().ListThread(ctx, "post", pubPost.ID, "newest", 10, 0)
	if err != nil || len(cmts) == 0 {
		t.Fatalf("expected stored comment, err=%v len=%d", err, len(cmts))
	}
	idorRes, _ := authorCl.PostForm(ts.URL+"/comments/"+strconv.FormatInt(cmts[0].ID, 10)+"/edit", url.Values{
		"_csrf":   {authorCSRF},
		"body_md": {"hijacked"},
	})
	_ = idorRes.Body.Close()
	if idorRes.StatusCode != http.StatusNotFound && idorRes.StatusCode != http.StatusForbidden {
		t.Fatalf("IDOR edit expected 404/403, got %d", idorRes.StatusCode)
	}
	badCSRF, _ := readerCl.PostForm(ts.URL+"/me/background", url.Values{"_csrf": {"wrong"}, "mode": {"off"}})
	_ = badCSRF.Body.Close()
	if badCSRF.StatusCode != http.StatusForbidden {
		t.Fatalf("CSRF bypass expected 403, got %d", badCSRF.StatusCode)
	}

	// 4. Open Redirect protection
	for _, redirPath := range []string{
		"/login?next=https://evil.example/phish",
		"/lang/ru?next=//evil.example/phish",
	} {
		rr, err := anonCl.Get(ts.URL + redirPath)
		if err != nil {
			t.Fatalf("GET %s: %v", redirPath, err)
		}
		_ = rr.Body.Close()
		loc := rr.Header.Get("Location")
		if strings.Contains(loc, "evil.example") {
			t.Fatalf("open redirect leaked external location %q on %s", loc, redirPath)
		}
	}

	// 5. Security headers, strict CSP, X-Robots-Tag, zero fingerprints, uniform hidden vs non-existent
	for _, hPath := range []string{"/", "/datalogs/audit-security-post", "/login"} {
		hr, err := anonCl.Get(ts.URL + hPath)
		if err != nil {
			t.Fatalf("GET %s: %v", hPath, err)
		}
		_ = hr.Body.Close()
		if hr.Header.Get("Server") != "" || hr.Header.Get("X-Powered-By") != "" {
			t.Fatalf("fingerprint headers exposed on %s", hPath)
		}
		if hr.Header.Get("X-Content-Type-Options") != "nosniff" || hr.Header.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("missing baseline security headers on %s", hPath)
		}
		csp := hr.Header.Get("Content-Security-Policy")
		if !strings.Contains(csp, "script-src 'self'") || strings.Contains(strings.Split(csp, ";")[1], "'unsafe-inline'") {
			t.Fatalf("weak CSP on %s: %q", hPath, csp)
		}
	}
	admHdrRes, _ := anonCl.Get(ts.URL + adminPath + "/login")
	_ = admHdrRes.Body.Close()
	if !strings.Contains(admHdrRes.Header.Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("expected X-Robots-Tag noindex on %s/login, got %q", adminPath, admHdrRes.Header.Get("X-Robots-Tag"))
	}
	draftPost := &domain.Post{Slug: "hidden-draft-slug", Title: "Draft", BodyMD: "secret", Status: domain.PostStatusDraft, AuthorID: authorID, Lang: "en"}
	_ = srv.PostService().Create(ctx, draftPost)
	rDraft, _ := anonCl.Get(ts.URL + "/datalogs/hidden-draft-slug")
	rMiss, _ := anonCl.Get(ts.URL + "/datalogs/definitely-missing-slug")
	_ = rDraft.Body.Close()
	_ = rMiss.Body.Close()
	if rDraft.StatusCode != http.StatusNotFound || rMiss.StatusCode != http.StatusNotFound {
		t.Fatalf("draft vs missing post must both return 404, got %d / %d", rDraft.StatusCode, rMiss.StatusCode)
	}

	// 6. Privacy & secret redaction (/me/export, backup.zip, analytics_events, Japanese OG fallback)
	expRes, err := readerCl.Get(ts.URL + "/me/export")
	if err != nil {
		t.Fatalf("GET /me/export: %v", err)
	}
	expJSON := readBodyStr(expRes)
	for _, secretStr := range []string{"StrongUserPass", "$argon2id$", masterSecret, turnstileSec} {
		if strings.Contains(expJSON, secretStr) {
			t.Fatalf("/me/export leaked secret material %q", secretStr)
		}
	}
	var expMap map[string]any
	if err := json.Unmarshal([]byte(expJSON), &expMap); err != nil {
		t.Fatalf("/me/export invalid JSON: %v", err)
	}
	_ = readerID

	zipRes, err := admClient.Get(ts.URL + adminPath + "/backup.zip")
	if err != nil {
		t.Fatalf("GET backup.zip: %v", err)
	}
	zipBytes, _ := io.ReadAll(zipRes.Body)
	_ = zipRes.Body.Close()
	if zipRes.StatusCode != http.StatusOK {
		t.Fatalf("backup.zip status=%d want 200", zipRes.StatusCode)
	}
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("parse backup.zip: %v", err)
	}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err == nil {
			fb, _ := io.ReadAll(rc)
			_ = rc.Close()
			if bytes.Contains(fb, []byte(masterSecret)) || bytes.Contains(fb, []byte(turnstileSec)) {
				t.Fatalf("backup entry %s leaked plaintext secret", f.Name)
			}
		}
	}

	// Zero raw visitor IP persisted in SQLite analytics_events
	time.Sleep(80 * time.Millisecond)
	var rawIPCount int
	_ = db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM analytics_events WHERE visitor_hash LIKE '%127.0.0.1%' OR visitor_hash LIKE '%203.0.113.%'`).Scan(&rawIPCount)
	if rawIPCount != 0 {
		t.Fatalf("expected 0 raw visitor IP rows in analytics_events, got %d", rawIPCount)
	}

	// Japanese OG card renders cleanly without error or panic (safe CJK fallback)
	ogGen := seo.NewOGGenerator()
	pngData, _, err := ogGen.RenderCard("AuditNode", "日本語のタイトルテスト", "2026-12-15", "nihongo-og", "gnome-dark")
	if err != nil || len(pngData) < 1000 || !bytes.HasPrefix(pngData, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatalf("expected valid PNG from Japanese OG fallback, err=%v len=%d", err, len(pngData))
	}
}
