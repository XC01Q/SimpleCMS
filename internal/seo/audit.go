package seo

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/simplecms/simplecms/internal/domain"
)

// AuditIssue describes a single SEO warning or error on a post or construct.
type AuditIssue struct {
	Kind       string // "post" or "construct"
	ID         int64
	Title      string
	Slug       string
	Severity   string // "HIGH", "MEDIUM", "LOW"
	Message    string
	EditURL    string
}

// AuditReport summarizes overall site SEO health and prioritized fixes.
type AuditReport struct {
	Score         int
	TotalItems    int
	IssueCount    int
	Issues        []AuditIssue
	PriorityFixes []AuditIssue
}

var (
	reMDImage       = regexp.MustCompile(`!\[([^\]]*)\]\([^)]+\)`)
	reHTMLImg       = regexp.MustCompile(`(?i)<img\b[^>]*>`)
	reHTMLImgAlt    = regexp.MustCompile(`(?i)\balt\s*=\s*["'][^"']+["']`)
	reInternalLink  = regexp.MustCompile(`\]\((/datalogs/([a-z0-9-]+)|/constructs|/)\)`)
	reNonASCII      = regexp.MustCompile(`[^\x00-\x7F]`)
)

// RunAudit inspects all posts and constructs for SEO defects and computes an overall 0-100 score.
func RunAudit(posts []domain.Post, constructs []domain.Construct, defaultOGImageID string) AuditReport {
	var issues []AuditIssue
	seenTitles := make(map[string]string)
	seenDescs := make(map[string]string)
	validSlugs := make(map[string]bool, len(posts))
	for _, p := range posts {
		validSlugs[p.Slug] = true
	}

	penalty := 0
	addIssue := func(kind string, id int64, title, slug, sev, msg, editURL string, weight int) {
		penalty += weight
		issues = append(issues, AuditIssue{
			Kind:     kind,
			ID:       id,
			Title:    title,
			Slug:     slug,
			Severity: sev,
			Message:  msg,
			EditURL:  editURL,
		})
	}

	for _, p := range posts {
		editURL := fmt.Sprintf("/_sysadmin/posts?id=%d", p.ID)

		// Title & description checks
		effTitle := strings.TrimSpace(p.SEOTitle)
		if effTitle == "" {
			effTitle = strings.TrimSpace(p.Title)
		}
		if effTitle != "" {
			low := strings.ToLower(effTitle)
			if prev, dup := seenTitles[low]; dup {
				addIssue("post", p.ID, p.Title, p.Slug, "HIGH", "Duplicate SEO title with "+prev, editURL, 8)
			} else {
				seenTitles[low] = p.Slug
			}
		}

		desc := strings.TrimSpace(p.SEODescription)
		if desc == "" {
			desc = strings.TrimSpace(p.Excerpt)
		}
		if desc == "" {
			addIssue("post", p.ID, p.Title, p.Slug, "HIGH", "Missing seo_description / excerpt", editURL, 8)
		} else {
			rLen := utf8.RuneCountInString(desc)
			if rLen < 50 {
				addIssue("post", p.ID, p.Title, p.Slug, "MEDIUM", fmt.Sprintf("Description too short (%d chars < 50)", rLen), editURL, 4)
			} else if rLen > 165 {
				addIssue("post", p.ID, p.Title, p.Slug, "LOW", fmt.Sprintf("Description too long (%d chars > 165)", rLen), editURL, 2)
			}
			lowD := strings.ToLower(desc)
			if prev, dup := seenDescs[lowD]; dup {
				addIssue("post", p.ID, p.Title, p.Slug, "MEDIUM", "Duplicate description with "+prev, editURL, 5)
			} else {
				seenDescs[lowD] = p.Slug
			}
		}

		// Missing OG cover when no global default OG image is set
		if p.OGImageID == "" && defaultOGImageID == "" {
			addIssue("post", p.ID, p.Title, p.Slug, "LOW", "No custom OG cover image (auto-card will be used)", editURL, 1)
		}

		// Non-transliterated Cyrillic slug
		if reNonASCII.MatchString(p.Slug) {
			addIssue("post", p.ID, p.Title, p.Slug, "HIGH", "Slug contains non-ASCII characters", editURL, 6)
		}

		// Accidental noindex on published post
		if p.Status == domain.PostStatusPublished && p.NoIndex {
			addIssue("post", p.ID, p.Title, p.Slug, "HIGH", "Published post is marked noindex", editURL, 7)
		}

		// Thin content check
		plain := StripMarkdown(p.BodyMD)
		if words := len(strings.Fields(plain)); p.Status == domain.PostStatusPublished && words < 150 {
			addIssue("post", p.ID, p.Title, p.Slug, "LOW", fmt.Sprintf("Short article content (%d words < 150)", words), editURL, 2)
		}

		// Images missing alt text
		for _, m := range reMDImage.FindAllStringSubmatch(p.BodyMD, -1) {
			if strings.TrimSpace(m[1]) == "" {
				addIssue("post", p.ID, p.Title, p.Slug, "MEDIUM", "Markdown image missing alt text", editURL, 3)
				break
			}
		}
		for _, imgTag := range reHTMLImg.FindAllString(p.BodyHTML, -1) {
			if !reHTMLImgAlt.MatchString(imgTag) {
				addIssue("post", p.ID, p.Title, p.Slug, "MEDIUM", "HTML <img> tag missing alt attribute", editURL, 3)
				break
			}
		}

		// Internal links & broken internal datalog links
		links := reInternalLink.FindAllStringSubmatch(p.BodyMD, -1)
		if p.Status == domain.PostStatusPublished && len(links) == 0 {
			addIssue("post", p.ID, p.Title, p.Slug, "LOW", "No internal links to other site pages", editURL, 2)
		}
		for _, l := range links {
			if l[2] != "" && !validSlugs[l[2]] {
				addIssue("post", p.ID, p.Title, p.Slug, "HIGH", "Broken internal link to /datalogs/"+l[2], editURL, 7)
			}
		}
	}

	for _, c := range constructs {
		editURL := fmt.Sprintf("/_sysadmin/constructs?id=%d", c.ID)
		desc := strings.TrimSpace(c.SEODescription)
		if desc == "" {
			desc = strings.TrimSpace(c.Description)
		}
		if desc == "" {
			addIssue("construct", c.ID, c.Name, c.Slug, "MEDIUM", "Missing construct description", editURL, 4)
		}
		if c.NoIndex {
			addIssue("construct", c.ID, c.Name, c.Slug, "MEDIUM", "Construct is marked noindex", editURL, 4)
		}
	}

	score := 100 - penalty
	if score < 0 {
		score = 0
	}

	var priority []AuditIssue
	for _, sev := range []string{"HIGH", "MEDIUM", "LOW"} {
		for _, is := range issues {
			if is.Severity == sev {
				priority = append(priority, is)
				if len(priority) >= 8 {
					break
				}
			}
		}
		if len(priority) >= 8 {
			break
		}
	}

	return AuditReport{
		Score:         score,
		TotalItems:    len(posts) + len(constructs),
		IssueCount:    len(issues),
		Issues:        issues,
		PriorityFixes: priority,
	}
}
