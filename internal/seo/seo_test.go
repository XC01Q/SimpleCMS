package seo_test

import (
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/seo"
)

func TestMetaPriorityCanonicalAndSafeURL(t *testing.T) {
	if got := seo.ResolveTitle("Custom SEO", "Post Title", "Node", "%title% — %site%"); got != "Custom SEO — Node" {
		t.Fatalf("unexpected resolved title: %q", got)
	}
	if got := seo.ResolveTitle("", "Post Title", "Node", "%title% — %site%"); got != "Post Title — Node" {
		t.Fatalf("unexpected fallback title: %q", got)
	}

	md := "# Heading\n\nCheck [link](https://example.org) and `code` and **bold** text."
	if plain := seo.StripMarkdown(md); strings.Contains(plain, "#") || strings.Contains(plain, "**") || strings.Contains(plain, "https://") {
		t.Fatalf("markdown not cleanly stripped: %q", plain)
	}

	desc := seo.ResolveDescription("", "", "", md, "Global fallback")
	if !strings.Contains(desc, "Heading Check link and code and bold text.") {
		t.Fatalf("unexpected resolved description: %q", desc)
	}

	canon := seo.BuildCanonicalURL("https://example.org/", "/datalogs/test?utm_source=twitter&fbclid=123&tag=go")
	if canon != "https://example.org/datalogs/test?tag=go" {
		t.Fatalf("unexpected canonical URL: %q", canon)
	}

	if err := seo.ValidateSafeURL("/datalogs/new", "https://example.org"); err != nil {
		t.Fatalf("expected relative path valid, got %v", err)
	}
	if err := seo.ValidateSafeURL("https://evil.org/phish", "https://example.org"); err == nil {
		t.Fatal("expected external open redirect URL to be rejected")
	}
	if err := seo.ValidateSafeURL("javascript:alert(1)", "https://example.org"); err == nil {
		t.Fatal("expected javascript: URL to be rejected")
	}
}

func TestJSONLDEscapesScriptBreakout(t *testing.T) {
	obj := seo.BuildBlogPostingJSONLD(
		`Evil </script><script>alert(1)</script>`,
		"Desc",
		"https://example.org/datalogs/evil",
		"",
		"SysOp",
		"Node",
		"EN",
		time.Now(),
		time.Now(),
		[]string{"go"},
	)
	js, err := seo.MarshalScriptJSON(obj)
	if err != nil {
		t.Fatalf("MarshalScriptJSON: %v", err)
	}
	if strings.Contains(strings.ToLower(string(js)), "</script>") {
		t.Fatalf("JSON-LD contains unescaped </script>: %s", js)
	}
}

func TestAuditDetectsIssuesAndScores(t *testing.T) {
	posts := []domain.Post{
		{
			ID:     1,
			Slug:   "плохой-слаг",
			Title:  "Same Title",
			BodyMD: "Short text ![noalt](/img.png) [broken](/datalogs/nonexistent)",
			Status: domain.PostStatusPublished,
		},
		{
			ID:             2,
			Slug:           "good-slug",
			Title:          "Same Title",
			SEODescription: "Too short",
			NoIndex:        true,
			Status:         domain.PostStatusPublished,
		},
	}
	rep := seo.RunAudit(posts, nil, "")
	if rep.Score >= 100 || rep.IssueCount < 5 || len(rep.PriorityFixes) == 0 {
		t.Fatalf("expected audit findings and reduced score, got %+v", rep)
	}
}
