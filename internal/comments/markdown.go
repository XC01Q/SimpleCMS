package comments

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

var (
	reMDImage       = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	reCommentLinks  = regexp.MustCompile(`\[[^\]]*\]\((https?://[^)\s]+)\)`)
	reRawURL        = regexp.MustCompile(`https?://[^\s<>"')]+`)
	reSanitizedLink = regexp.MustCompile(`<a\b([^>]*)>`)
	reRelAttr       = regexp.MustCompile(`\s+rel="[^"]*"`)
)

// CommentRenderer converts comment Markdown using a strict inline subset (bold, italic, code, links, blockquotes),
// completely disallowing raw HTML, images, and dangerous URI schemes, and forcing rel="nofollow ugc noopener".
type CommentRenderer struct {
	md        goldmark.Markdown
	sanitizer *bluemonday.Policy
}

// NewCommentRenderer constructs a strict XSS-hardened CommentRenderer.
func NewCommentRenderer() *CommentRenderer {
	md := goldmark.New(
		goldmark.WithExtensions(extension.Strikethrough),
	)

	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "strong", "b", "em", "i", "code", "pre", "blockquote", "a", "ul", "ol", "li")
	p.AllowAttrs("href").OnElements("a")
	p.AllowStandardURLs()
	p.AllowURLSchemes("http", "https")
	p.RequireNoFollowOnLinks(true)
	p.RequireNoFollowOnFullyQualifiedLinks(true)

	return &CommentRenderer{
		md:        md,
		sanitizer: p,
	}
}

// Render converts Markdown input into strictly sanitized HTML safe for public rendering.
func (r *CommentRenderer) Render(src string) (string, error) {
	// Strip Markdown image syntax before conversion so remote trackers and img tags are never emitted.
	cleaned := reMDImage.ReplaceAllString(src, "$1")
	var buf bytes.Buffer
	if err := r.md.Convert([]byte(cleaned), &buf); err != nil {
		return "", err
	}
	safe := r.sanitizer.Sanitize(buf.String())
	safe = reSanitizedLink.ReplaceAllStringFunc(safe, func(tag string) string {
		noRel := reRelAttr.ReplaceAllString(tag, "")
		return strings.TrimSuffix(noRel, ">") + ` rel="nofollow ugc noopener">`
	})
	return strings.TrimSpace(safe), nil
}

// CountLinks counts distinct HTTP(S) and Markdown links inside bodyMD.
func CountLinks(bodyMD string) int {
	seen := make(map[string]struct{})
	for _, m := range reCommentLinks.FindAllStringSubmatch(bodyMD, -1) {
		if len(m) > 1 {
			seen[strings.TrimSpace(m[1])] = struct{}{}
		}
	}
	for _, m := range reRawURL.FindAllString(bodyMD, -1) {
		seen[strings.TrimSpace(m)] = struct{}{}
	}
	return len(seen)
}

// NormalizeHash computes a deterministic SHA-256 hash of normalized comment text for duplicate spam detection.
func NormalizeHash(bodyMD string) string {
	norm := strings.ToLower(strings.Join(strings.Fields(bodyMD), " "))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}
