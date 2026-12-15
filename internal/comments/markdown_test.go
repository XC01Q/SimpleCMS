package comments_test

import (
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/comments"
)

func TestCommentMarkdownSanitizationAndRel(t *testing.T) {
	r := comments.NewCommentRenderer()

	payload := "Hello **bold** and *em* and `code`!\n\n> quote line\n\n<script>alert(1)</script>\n\n<img src=x onerror=alert(1)>\n\n![evil](https://evil.example.com/tracker.png)\n\n[badjs](javascript:alert(1))\n\n[safe](https://example.com/guide)"

	out, err := r.Render(payload)
	if err != nil {
		t.Fatalf("render: %v", err)
	}

	for _, forbidden := range []string{"<script", "<img", "onerror", "javascript:", "alert(1)"} {
		if strings.Contains(strings.ToLower(out), forbidden) {
			t.Fatalf("rendered comment leaked forbidden substring %q:\n%s", forbidden, out)
		}
	}
	if !strings.Contains(out, `<strong>bold</strong>`) || !strings.Contains(out, `<em>em</em>`) || !strings.Contains(out, `<code>code</code>`) {
		t.Fatalf("expected inline markdown formatting in %s", out)
	}
	if !strings.Contains(out, `rel="nofollow ugc noopener"`) {
		t.Fatalf("expected rel=\"nofollow ugc noopener\" on safe link, got:\n%s", out)
	}

	if got := comments.CountLinks(payload); got < 1 {
		t.Fatalf("expected CountLinks >= 1, got %d", got)
	}
	if h1, h2 := comments.NormalizeHash("Hello   world"), comments.NormalizeHash("hello world"); h1 != h2 {
		t.Fatalf("expected normalized hashes to match: %s vs %s", h1, h2)
	}
}
