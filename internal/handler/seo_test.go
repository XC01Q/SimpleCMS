package handler_test

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/handler"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func TestSitemapAtomRobotsSecurityAndLLMs(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	settings := sqlite.NewSettingsRepo(db)
	_ = settings.SetMany(ctx, map[string]string{
		"site_name":             "SEO Node",
		"site_domain":           "https://seo.example.org",
		"seo_index_site":        "true",
		"seo_llms_txt_enabled":  "true",
		"seo_security_contact":  "mailto:sec@example.org",
		"seo_indexnow_key":      "1234567890abcdef1234567890abcdef",
		"seo_feed_full_content": "true",
		"feature_datalogs":      "true",
		"feature_constructs":    "true",
	})

	posts := cms.NewPostService(sqlite.NewPostRepo(db), nil)
	_ = posts.Create(ctx, &domain.Post{
		Title:  "Public Post",
		Slug:   "public-post",
		BodyMD: "Hello SEO world",
		Status: domain.PostStatusPublished,
	})
	_ = posts.Create(ctx, &domain.Post{
		Title:   "Hidden NoIndex Post",
		Slug:    "hidden-noindex",
		BodyMD:  "Should not appear",
		Status:  domain.PostStatusPublished,
		NoIndex: true,
	})
	_ = posts.Create(ctx, &domain.Post{
		Title:  "Draft Post",
		Slug:   "draft-post",
		BodyMD: "Should not appear",
		Status: domain.PostStatusDraft,
	})

	h := handler.NewSEOHandler(config.Config{BaseURL: "https://seo.example.org"}, settings, posts)

	// Sitemap XML must parse cleanly and exclude draft + noindex
	recSM := httptest.NewRecorder()
	h.HandleSitemap(recSM, httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil))
	if recSM.Code != http.StatusOK {
		t.Fatalf("expected 200 sitemap, got %d", recSM.Code)
	}
	var sm struct {
		URLs []struct {
			Loc     string `xml:"loc"`
			LastMod string `xml:"lastmod"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(recSM.Body.Bytes(), &sm); err != nil {
		t.Fatalf("invalid sitemap XML: %v", err)
	}
	bodySM := recSM.Body.String()
	if !strings.Contains(bodySM, "/datalogs/public-post") || strings.Contains(bodySM, "hidden-noindex") || strings.Contains(bodySM, "draft-post") {
		t.Fatalf("unexpected sitemap contents:\n%s", bodySM)
	}

	// ETag 304 support
	etag := recSM.Header().Get("ETag")
	req304 := httptest.NewRequest(http.MethodGet, "/sitemap.xml", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	h.HandleSitemap(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 on matching ETag, got %d", rec304.Code)
	}

	// Atom feed valid XML
	recAtom := httptest.NewRecorder()
	h.HandleAtom(recAtom, httptest.NewRequest(http.MethodGet, "/atom.xml", nil))
	if recAtom.Code != http.StatusOK || !strings.Contains(recAtom.Body.String(), "<feed xmlns=\"http://www.w3.org/2005/Atom\">") {
		t.Fatalf("invalid atom feed: code=%d body=%s", recAtom.Code, recAtom.Body.String())
	}

	// security.txt & llms.txt & IndexNow key file
	recSec := httptest.NewRecorder()
	h.HandleSecurityTxt(recSec, httptest.NewRequest(http.MethodGet, "/.well-known/security.txt", nil))
	if recSec.Code != http.StatusOK || !strings.Contains(recSec.Body.String(), "mailto:sec@example.org") {
		t.Fatalf("unexpected security.txt: code=%d body=%s", recSec.Code, recSec.Body.String())
	}

	recLLM := httptest.NewRecorder()
	h.HandleLLMsTxt(recLLM, httptest.NewRequest(http.MethodGet, "/llms.txt", nil))
	if recLLM.Code != http.StatusOK || !strings.Contains(recLLM.Body.String(), "/datalogs/public-post") {
		t.Fatalf("unexpected llms.txt: code=%d body=%s", recLLM.Code, recLLM.Body.String())
	}

	recKey := httptest.NewRecorder()
	if !h.ServeIndexNowKey(recKey, httptest.NewRequest(http.MethodGet, "/1234567890abcdef1234567890abcdef.txt", nil)) {
		t.Fatal("expected IndexNow key file to be served")
	}

	// When index_site=false -> robots.txt returns Disallow: / and X-Robots-Tag
	_ = settings.Set(ctx, "seo_index_site", "false")
	recRob := httptest.NewRecorder()
	h.HandleRobots(recRob, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	if !strings.Contains(recRob.Body.String(), "Disallow: /\n") || recRob.Header().Get("X-Robots-Tag") == "" {
		t.Fatalf("expected Disallow: / when index_site=false, got:\n%s", recRob.Body.String())
	}
}
