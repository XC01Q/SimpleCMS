package moderation_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/moderation"
)

func TestComputeDiffLCSAndFallback(t *testing.T) {
	if got := moderation.ComputeDiff("", ""); got != nil {
		t.Fatalf("expected nil diff for empty inputs, got %v", got)
	}

	diff := moderation.ComputeDiff("line1\r\nline2\r\nline3", "line1\nline2-edited\nline3\nline4")
	var dels, adds, ctxs int
	for _, d := range diff {
		switch d.Kind {
		case "del":
			dels++
		case "add":
			adds++
		case "ctx":
			ctxs++
		}
	}
	if ctxs != 2 || dels != 1 || adds != 2 {
		t.Fatalf("unexpected LCS counts: ctx=%d del=%d add=%d", ctxs, dels, adds)
	}

	// Test fallback linear diff when exceeding 600 lines.
	var oldB, newB strings.Builder
	for i := 0; i < 650; i++ {
		fmt.Fprintf(&oldB, "old-%d\n", i)
		fmt.Fprintf(&newB, "new-%d\n", i)
	}
	big := moderation.ComputeDiff(oldB.String(), newB.String())
	if len(big) < 1300 {
		t.Fatalf("expected fallback diff for >600 lines, got %d lines", len(big))
	}
}
