package moderation

import (
	"strings"

	"github.com/simplecms/simplecms/internal/domain"
)

const maxDiffLines = 600

// ComputeDiff computes a unified line-by-line LCS diff between oldText and newText.
func ComputeDiff(oldText, newText string) []domain.DiffLine {
	oldLines := splitDiffLines(oldText)
	newLines := splitDiffLines(newText)

	if len(oldLines) == 0 && len(newLines) == 0 {
		return nil
	}

	// Bound LCS memory O(m*n) for huge inputs by switching to linear fallback above maxDiffLines.
	if len(oldLines) > maxDiffLines || len(newLines) > maxDiffLines {
		return fallbackLinearDiff(oldLines, newLines)
	}

	m := len(oldLines)
	n := len(newLines)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	out := make([]domain.DiffLine, 0, m+n)
	i, j := 0, 0
	for i < m && j < n {
		switch {
		case oldLines[i] == newLines[j]:
			out = append(out, domain.DiffLine{
				Kind:   "ctx",
				OldNum: i + 1,
				NewNum: j + 1,
				Text:   oldLines[i],
			})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			out = append(out, domain.DiffLine{
				Kind:   "del",
				OldNum: i + 1,
				Text:   oldLines[i],
			})
			i++
		default:
			out = append(out, domain.DiffLine{
				Kind:   "add",
				NewNum: j + 1,
				Text:   newLines[j],
			})
			j++
		}
	}
	for i < m {
		out = append(out, domain.DiffLine{
			Kind:   "del",
			OldNum: i + 1,
			Text:   oldLines[i],
		})
		i++
	}
	for j < n {
		out = append(out, domain.DiffLine{
			Kind:   "add",
			NewNum: j + 1,
			Text:   newLines[j],
		})
		j++
	}
	return out
}

func splitDiffLines(raw string) []string {
	norm := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	if norm == "" {
		return nil
	}
	return strings.Split(norm, "\n")
}

func fallbackLinearDiff(oldLines, newLines []string) []domain.DiffLine {
	out := make([]domain.DiffLine, 0, len(oldLines)+len(newLines))
	for i, line := range oldLines {
		out = append(out, domain.DiffLine{Kind: "del", OldNum: i + 1, Text: line})
	}
	for j, line := range newLines {
		out = append(out, domain.DiffLine{Kind: "add", NewNum: j + 1, Text: line})
	}
	return out
}
