package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func extractCSRFFromHTML(t *testing.T, body string) string {
	t.Helper()
	re := regexp.MustCompile(`name="_csrf"\s+value="([^"]+)"`)
	m := re.FindStringSubmatch(body)
	if len(m) < 2 {
		t.Fatalf("csrf_token hidden input not found in HTML")
	}
	return m[1]
}

func newSEOTestServer(t *testing.T) (*Server, *sqlite.DB, func()) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.Migrate(ctx); err != nil {
		db.Close()
		t.Fatalf("migrate: %v", err)
	}
	bus := eventbus.New()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		Addr:     ":0",
		Secret:   "test-secret-key-at-least-32-bytes-long",
		BaseURL:  "https://example.test",
		MediaDir: t.TempDir(),
	}
	srv := New(cfg, db, bus, logger)

	if err := srv.SetupService().CompleteSetup(ctx, cms.SetupInput{
		AdminUser:         "admin",
		AdminPass:         "CorrectHorseBatteryStaple1!",
		SiteName:          "TestNode",
		SiteDomain:        "https://example.test",
		SiteSubtitle:      "Cyber Grid Node",
		SiteLang:          "RU",
		DefaultTheme:      "gnome-dark",
		OwnerName:         "NetRunner",
		FeatureDatalogs:   true,
		FeatureConstructs: true,
		FeatureCLI:        true,
		FeatureTelemetry:  true,
		FeatureAnalytics:  true,
	}); err != nil {
		db.Close()
		bus.Close()
		t.Fatalf("CompleteSetup: %v", err)
	}
	// Refresh RedirectService baseURL now that site_domain is set
	_ = srv.RedirectService().Refresh(ctx)

	return srv, db, func() {
		bus.Close()
		db.Close()
	}
}

func TestSEOEndToEndFlows(t *testing.T) {
	srv, db, cleanup := newSEOTestServer(t)
	defer cleanup()

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	noRedirectClient := &http.Client{
		Jar: jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1. Admin auth protection on /_sysadmin/seo
	res, err := noRedirectClient.Get(ts.URL + "/_sysadmin/seo")
	if err != nil {
		t.Fatalf("unauth GET /_sysadmin/seo: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound && res.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected redirect to login when unauthenticated, got %d", res.StatusCode)
	}

	// Login as admin via /_sysadmin/login
	loginPage, err := noRedirectClient.Get(ts.URL + "/_sysadmin/login")
	if err != nil {
		t.Fatalf("GET login: %v", err)
	}
	loginHTML, _ := io.ReadAll(loginPage.Body)
	loginPage.Body.Close()
	loginCSRF := extractCSRFFromHTML(t, string(loginHTML))

	loginRes, err := noRedirectClient.PostForm(ts.URL+"/_sysadmin/login", url.Values{
		"_csrf":    {loginCSRF},
		"username": {"admin"},
		"password": {"CorrectHorseBatteryStaple1!"},
	})
	if err != nil {
		t.Fatalf("POST login: %v", err)
	}
	loginRes.Body.Close()
	if loginRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 after login, got %d", loginRes.StatusCode)
	}

	// Authenticated GET /_sysadmin/seo succeeds & yields CSRF token
	seoRes, err := noRedirectClient.Get(ts.URL + "/_sysadmin/seo")
	if err != nil {
		t.Fatalf("auth GET /_sysadmin/seo: %v", err)
	}
	seoBodyBytes, _ := io.ReadAll(seoRes.Body)
	seoRes.Body.Close()
	if seoRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /_sysadmin/seo, got %d", seoRes.StatusCode)
	}
	if xrt := seoRes.Header.Get("X-Robots-Tag"); xrt != "noindex, nofollow" {
		t.Errorf("expected X-Robots-Tag 'noindex, nofollow' on admin SEO page, got %q", xrt)
	}
	adminCSRF := extractCSRFFromHTML(t, string(seoBodyBytes))

	// 2. POST without valid CSRF must fail with 403
	badCSRFRes, err := noRedirectClient.PostForm(ts.URL+"/_sysadmin/seo/verify", url.Values{
		"_csrf":             {"wrong-token"},
		"seo_verify_google": {"abc"},
	})
	if err != nil {
		t.Fatalf("bad CSRF POST: %v", err)
	}
	badCSRFRes.Body.Close()
	if badCSRFRes.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 on bad CSRF, got %d", badCSRFRes.StatusCode)
	}

	// Save verification codes + enable llms.txt + IndexNow key via admin form
	saveRes, err := noRedirectClient.PostForm(ts.URL+"/_sysadmin/seo/settings", url.Values{
		"_csrf":                   {adminCSRF},
		"seo_title_template":      {"%title% — %site%"},
		"seo_default_description": {"Node telemetry and logs"},
		"seo_index_site":          {"true"},
		"seo_llms_txt_enabled":    {"true"},
		"seo_show_generator":      {"true"},
		"seo_security_contact":    {"mailto:sec@example.test"},
		"seo_indexnow_key":        {"0123456789abcdef0123456789abcdef"},
	})
	if err != nil {
		t.Fatalf("POST /_sysadmin/seo/settings: %v", err)
	}
	saveRes.Body.Close()
	if saveRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 after settings save, got %d", saveRes.StatusCode)
	}

	// Create posts: published normal (Cyrillic + </script> breakout test in body/title), published noindex, draft
	ctx := context.Background()
	pubPost := &domain.Post{
		Slug:    "cyrillic-go-cms",
		Title:   "Быстрая CMS на Go </script><script>alert(1)</script>",
		Summary: "Обзор движка SimpleCMS и встроенного SEO",
		BodyMD:  "# Заголовок\n\nТекст статьи про Go и SQLite WAL.",
		Status:  domain.PostStatusPublished,
		Lang:    "ru",
		Tags:    []string{"go", "seo"},
	}
	if err := srv.PostService().Create(ctx, pubPost); err != nil {
		t.Fatalf("create published post: %v", err)
	}

	noIndexPost := &domain.Post{
		Slug:    "hidden-post",
		Title:   "Hidden From Search",
		Summary: "Should have noindex and stay out of sitemap",
		BodyMD:  "Private notes.",
		Status:  domain.PostStatusPublished,
		NoIndex: true,
	}
	if err := srv.PostService().Create(ctx, noIndexPost); err != nil {
		t.Fatalf("create noindex post: %v", err)
	}

	draftPost := &domain.Post{
		Slug:    "secret-draft",
		Title:   "Unpublished Draft",
		Summary: "Should 404 publicly",
		BodyMD:  "Draft body.",
		Status:  domain.PostStatusDraft,
	}
	if err := srv.PostService().Create(ctx, draftPost); err != nil {
		t.Fatalf("create draft post: %v", err)
	}

	// 3. Published page: JSON-LD breakout safety, breadcrumbs, meta tags
	pubReq, _ := noRedirectClient.Get(ts.URL + "/datalogs/cyrillic-go-cms")
	pubHTMLBytes, _ := io.ReadAll(pubReq.Body)
	pubReq.Body.Close()
	pubHTML := string(pubHTMLBytes)
	if pubReq.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for published post, got %d", pubReq.StatusCode)
	}
	if strings.Contains(pubHTML, `</script><script>alert(1)</script>`) {
		t.Fatal("XSS/script breakout found unescaped inside HTML/JSON-LD")
	}
	if !strings.Contains(pubHTML, `application/ld+json`) || !strings.Contains(pubHTML, `aria-label="Breadcrumb"`) {
		t.Errorf("expected JSON-LD and visible breadcrumbs on article page")
	}

	// 4. Draft post returns 404 publicly & noindex post emits robots=noindex, follow
	draftRes, _ := noRedirectClient.Get(ts.URL + "/datalogs/secret-draft")
	draftRes.Body.Close()
	if draftRes.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for draft post, got %d", draftRes.StatusCode)
	}

	niRes, _ := noRedirectClient.Get(ts.URL + "/datalogs/hidden-post")
	niHTMLBytes, _ := io.ReadAll(niRes.Body)
	niRes.Body.Close()
	if niRes.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for noindex published post, got %d", niRes.StatusCode)
	}
	if !strings.Contains(string(niHTMLBytes), `<meta name="robots" content="noindex, follow">`) {
		t.Errorf("expected meta robots noindex, follow on hidden-post")
	}

	// 5. Sitemap includes published indexable post, excludes draft & noindex
	smRes, _ := noRedirectClient.Get(ts.URL + "/sitemap.xml")
	smBytes, _ := io.ReadAll(smRes.Body)
	smRes.Body.Close()
	smXML := string(smBytes)
	if !strings.Contains(smXML, "/datalogs/cyrillic-go-cms") {
		t.Errorf("sitemap.xml missing published post")
	}
	if strings.Contains(smXML, "/datalogs/hidden-post") || strings.Contains(smXML, "/datalogs/secret-draft") {
		t.Errorf("sitemap.xml must exclude noindex and draft posts; got:\n%s", smXML)
	}

	// 6. Search query filter on /datalogs?q=go emits X-Robots-Tag: noindex, nofollow
	qRes, _ := noRedirectClient.Get(ts.URL + "/datalogs?q=go")
	qRes.Body.Close()
	if got := qRes.Header.Get("X-Robots-Tag"); got != "noindex, nofollow" {
		t.Errorf("expected X-Robots-Tag 'noindex, nofollow' on filtered datalogs, got %q", got)
	}

	// 7. Atom, security.txt, llms.txt, and IndexNow key file
	for path, needle := range map[string]string{
		"/atom.xml":                             "<feed",
		"/.well-known/security.txt":             "Contact: mailto:sec@example.test",
		"/llms.txt":                             "cyrillic-go-cms",
		"/0123456789abcdef0123456789abcdef.txt": "0123456789abcdef0123456789abcdef",
	} {
		r, err := noRedirectClient.Get(ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusOK || !strings.Contains(string(b), needle) {
			t.Errorf("GET %s status=%d missing %q; body=%q", path, r.StatusCode, needle, string(b))
		}
	}

	// 8. Dynamic 1200x630 OG PNG with Cyrillic title + ETag / 304 support
	ogRes, err := noRedirectClient.Get(ts.URL + "/og/cyrillic-go-cms.png")
	if err != nil {
		t.Fatalf("GET OG image: %v", err)
	}
	ogBytes, _ := io.ReadAll(ogRes.Body)
	ogRes.Body.Close()
	if ogRes.StatusCode != http.StatusOK || ogRes.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("unexpected OG response status=%d type=%q", ogRes.StatusCode, ogRes.Header.Get("Content-Type"))
	}
	img, err := png.Decode(bytes.NewReader(ogBytes))
	if err != nil {
		t.Fatalf("decode OG PNG: %v", err)
	}
	if img.Bounds().Dx() != 1200 || img.Bounds().Dy() != 630 {
		t.Fatalf("expected 1200x630 PNG, got %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}
	etag := ogRes.Header.Get("ETag")
	if etag == "" {
		t.Fatal("expected ETag header on /og/{slug}.png")
	}
	req304, _ := http.NewRequest(http.MethodGet, ts.URL+"/og/cyrillic-go-cms.png", nil)
	req304.Header.Set("If-None-Match", etag)
	res304, _ := noRedirectClient.Do(req304)
	res304.Body.Close()
	if res304.StatusCode != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified for matching ETag, got %d", res304.StatusCode)
	}

	// 9. Slug change auto-creates 301 redirect and serves 301 on old slug
	updated := *pubPost
	updated.Slug = "fast-go-cms-v2"
	if err := srv.PostService().Update(ctx, &updated); err != nil {
		t.Fatalf("update post slug: %v", err)
	}
	redirRes, _ := noRedirectClient.Get(ts.URL + "/datalogs/cyrillic-go-cms")
	redirRes.Body.Close()
	if redirRes.StatusCode != http.StatusMovedPermanently || redirRes.Header.Get("Location") != "/datalogs/fast-go-cms-v2" {
		t.Fatalf("expected 301 to /datalogs/fast-go-cms-v2, got status=%d loc=%q", redirRes.StatusCode, redirRes.Header.Get("Location"))
	}

	// 10. Unknown path returns styled 404 + noindex and records hit in not_found_log without PII
	nfReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/broken-old-link", nil)
	nfReq.Header.Set("Referer", "https://google.com/search?q=secret")
	nfReq.Header.Set("User-Agent", "SecretUA/9.9")
	nfRes, _ := noRedirectClient.Do(nfReq)
	nfBody, _ := io.ReadAll(nfRes.Body)
	nfRes.Body.Close()
	if nfRes.StatusCode != http.StatusNotFound || !strings.Contains(string(nfBody), `noindex`) {
		t.Fatalf("expected 404 with noindex, got %d", nfRes.StatusCode)
	}
	nfRepo := sqlite.NewNotFoundRepo(db)
	entries, err := nfRepo.ListTop(ctx, 10)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected 404 entry recorded, err=%v entries=%v", err, entries)
	}
	if entries[0].Path != "/broken-old-link" || entries[0].RefererHost != "google.com" {
		t.Errorf("unexpected 404 entry: %+v", entries[0])
	}

	// 11. IndexNow manual ping sends JSON payload to mock endpoint and logs to indexnow_log
	var mu sync.Mutex
	var gotPayload map[string]any
	inMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		mu.Lock()
		gotPayload = p
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer inMock.Close()
	srv.IndexNowService().SetEndpointForTest(inMock.URL)

	pingRes, err := noRedirectClient.PostForm(ts.URL+"/_sysadmin/seo/indexnow/ping", url.Values{
		"_csrf": {adminCSRF},
	})
	if err != nil {
		t.Fatalf("POST /_sysadmin/seo/indexnow/ping: %v", err)
	}
	pingRes.Body.Close()
	if pingRes.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 after IndexNow ping, got %d", pingRes.StatusCode)
	}
	mu.Lock()
	defer mu.Unlock()
	if gotPayload == nil || gotPayload["key"] != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("unexpected IndexNow payload: %+v", gotPayload)
	}

	// 12. HTMX snippet preview endpoint works for post editor
	prevRes, err := noRedirectClient.PostForm(ts.URL+"/_sysadmin/seo/preview", url.Values{
		"_csrf":           {adminCSRF},
		"title":           {"Live Preview Title"},
		"slug":            {"fast-go-cms-v2"},
		"seo_description": {"Custom snippet summary"},
	})
	if err != nil {
		t.Fatalf("POST /_sysadmin/seo/preview: %v", err)
	}
	prevBytes, _ := io.ReadAll(prevRes.Body)
	prevRes.Body.Close()
	if prevRes.StatusCode != http.StatusOK || !strings.Contains(string(prevBytes), "Custom snippet summary") {
		t.Fatalf("unexpected preview response status=%d body=%s", prevRes.StatusCode, string(prevBytes))
	}
	_ = strconv.Itoa(0)
}
