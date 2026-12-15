package moderation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
)

// Settings keys owned by the moderation module.
const (
	SettingAutoTrustEnabled   = "mod_auto_trust_enabled"
	SettingAutoTrustThreshold = "mod_auto_trust_threshold"
	SettingMaxLinks           = "mod_max_links"
	SettingStopWords          = "mod_stop_words" // #nosec G101 -- database setting key name, not a secret
	SettingShowVerifiedBadge  = "mod_show_verified_badge"
	SettingMaxImageKB         = "mod_max_image_kb"
)

// AutoCheckConfig configures pre-queue automated moderation checks.
type AutoCheckConfig struct {
	AutoTrustEnabled   bool
	AutoTrustThreshold int
	MaxLinks           int
	StopWords          []string
	ShowVerifiedBadge  bool
	MaxImageKB         int
}

// DefaultAutoCheckConfig returns conservative defaults matching the moderation spec.
func DefaultAutoCheckConfig() AutoCheckConfig {
	return AutoCheckConfig{
		AutoTrustEnabled:   false,
		AutoTrustThreshold: 5,
		MaxLinks:           10,
		StopWords:          nil,
		ShowVerifiedBadge:  true,
		MaxImageKB:         5120,
	}
}

// LoadAutoCheckConfig parses runtime settings into an AutoCheckConfig.
func LoadAutoCheckConfig(settings map[string]string) AutoCheckConfig {
	cfg := DefaultAutoCheckConfig()
	if settings == nil {
		return cfg
	}
	if strings.EqualFold(strings.TrimSpace(settings[SettingAutoTrustEnabled]), "true") {
		cfg.AutoTrustEnabled = true
	}
	if v, err := strconv.Atoi(strings.TrimSpace(settings[SettingAutoTrustThreshold])); err == nil && v > 0 {
		cfg.AutoTrustThreshold = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(settings[SettingMaxLinks])); err == nil && v >= 0 {
		cfg.MaxLinks = v
	}
	if strings.EqualFold(strings.TrimSpace(settings[SettingShowVerifiedBadge]), "false") {
		cfg.ShowVerifiedBadge = false
	}
	if v, err := strconv.Atoi(strings.TrimSpace(settings[SettingMaxImageKB])); err == nil && v > 0 {
		cfg.MaxImageKB = v
	}
	if raw := strings.TrimSpace(settings[SettingStopWords]); raw != "" {
		parts := strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r' || r == ';'
		})
		for _, w := range parts {
			w = strings.ToLower(strings.TrimSpace(w))
			if w != "" {
				cfg.StopWords = append(cfg.StopWords, w)
			}
		}
	}
	return cfg
}

// AutoCheckInput contains content inspected before entering the moderation queue.
type AutoCheckInput struct {
	TargetType string
	TargetID   int64
	Title      string
	Summary    string
	BodyMD     string
	OGImageID  string
	ExtraURLs  []string
}

var (
	reDangerousMarkup = regexp.MustCompile(`(?i)<\s*(script|iframe|object|embed|svg)\b|javascript\s*:|\bon[a-z]+\s*=`)
	reMarkdownLinks   = regexp.MustCompile(`!?\[[^\]]*\]\(([^)\s]+)`)
	reRawURL          = regexp.MustCompile(`https?://[^\s<>"')]+`)
	reMediaPath       = regexp.MustCompile(`/media/([A-Za-z0-9._-]+)`)
)

// NormalizeContentHash computes a normalized SHA-256 hash for duplicate text detection.
func NormalizeContentHash(title, body string) string {
	norm := strings.ToLower(strings.Join(strings.Fields(title+"\n"+body), " "))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

// DuplicateFinder looks up whether another submission/content shares contentHash.
type DuplicateFinder interface {
	FindDuplicateHash(ctx context.Context, contentHash, targetType string, excludeTargetID int64) (int64, error)
}

// MediaLookup resolves uploaded media metadata by ID.
type MediaLookup interface {
	GetByID(ctx context.Context, id string) (*domain.Media, error)
}

// RunAutoChecks inspects sanitized Markdown, link count, stop-words, media magic bytes/sizes, and duplicates.
func RunAutoChecks(
	ctx context.Context,
	cfg AutoCheckConfig,
	mdRenderer *cms.MarkdownRenderer,
	mediaDir string,
	mediaLookup MediaLookup,
	dupFinder DuplicateFinder,
	in AutoCheckInput,
) []domain.AutoCheckFlag {
	var flags []domain.AutoCheckFlag
	combinedText := strings.TrimSpace(in.Title + "\n" + in.Summary + "\n" + in.BodyMD)

	// 1. Unsafe HTML / XSS payload stripped by bluemonday sanitization
	if reDangerousMarkup.MatchString(combinedText) {
		flags = append(flags, domain.AutoCheckFlag{
			Code:     "unsafe_markup_stripped",
			Severity: "warn",
			Detail:   "Potentially unsafe script, handler, or URI markup detected and neutralized",
		})
	} else if mdRenderer != nil && strings.Contains(in.BodyMD, "<") {
		if rendered, err := mdRenderer.Render(in.BodyMD); err == nil && strings.Contains(in.BodyMD, "onerror=") && !strings.Contains(rendered, "onerror=") {
			flags = append(flags, domain.AutoCheckFlag{
				Code:     "unsafe_markup_stripped",
				Severity: "warn",
				Detail:   "Inline HTML attributes were stripped during sanitization",
			})
		}
	}

	// 2. Link count check
	if cfg.MaxLinks >= 0 {
		linkCount := countDistinctLinks(in.BodyMD, in.ExtraURLs)
		if linkCount > cfg.MaxLinks {
			flags = append(flags, domain.AutoCheckFlag{
				Code:     "too_many_links",
				Severity: "warn",
				Detail:   fmt.Sprintf("%d links found (limit %d)", linkCount, cfg.MaxLinks),
			})
		}
	}

	// 3. Configurable stop-words check
	if len(cfg.StopWords) > 0 {
		low := strings.ToLower(combinedText)
		var matched []string
		for _, sw := range cfg.StopWords {
			if strings.Contains(low, sw) {
				matched = append(matched, sw)
			}
		}
		if len(matched) > 0 {
			flags = append(flags, domain.AutoCheckFlag{
				Code:     "stop_words_matched",
				Severity: "warn",
				Detail:   fmt.Sprintf("Matched %d configured stop-word(s)", len(matched)),
			})
		}
	}

	// 4. Image verification (OG image + inline /media/* assets)
	flags = append(flags, inspectReferencedImages(ctx, cfg, mediaDir, mediaLookup, in)...)

	// 5. Content duplicate hash detection
	hash := NormalizeContentHash(in.Title, in.BodyMD)
	if dupFinder != nil && strings.TrimSpace(combinedText) != "" {
		if dupID, err := dupFinder.FindDuplicateHash(ctx, hash, in.TargetType, in.TargetID); err == nil && dupID > 0 {
			flags = append(flags, domain.AutoCheckFlag{
				Code:     "duplicate_content",
				Severity: "warn",
				Detail:   fmt.Sprintf("Matches normalized text hash of %s #%d", in.TargetType, dupID),
			})
		}
	}

	return flags
}

func countDistinctLinks(bodyMD string, extra []string) int {
	seen := make(map[string]struct{})
	for _, m := range reMarkdownLinks.FindAllStringSubmatch(bodyMD, -1) {
		if len(m) > 1 && !strings.HasPrefix(m[0], "!") {
			u := strings.TrimSpace(m[1])
			if u != "" {
				seen[u] = struct{}{}
			}
		}
	}
	for _, m := range reRawURL.FindAllString(bodyMD, -1) {
		u := strings.TrimSpace(m)
		if u != "" {
			seen[u] = struct{}{}
		}
	}
	for _, u := range extra {
		u = strings.TrimSpace(u)
		if u != "" {
			seen[u] = struct{}{}
		}
	}
	return len(seen)
}

func inspectReferencedImages(
	ctx context.Context,
	cfg AutoCheckConfig,
	mediaDir string,
	mediaRepo MediaLookup,
	in AutoCheckInput,
) []domain.AutoCheckFlag {
	var flags []domain.AutoCheckFlag
	maxBytes := int64(cfg.MaxImageKB) * 1024
	if maxBytes <= 0 {
		maxBytes = cms.MaxUploadBytes
	}

	if id := strings.TrimSpace(in.OGImageID); id != "" && mediaRepo != nil {
		m, err := mediaRepo.GetByID(ctx, id)
		if err != nil {
			flags = append(flags, domain.AutoCheckFlag{
				Code:     "missing_image",
				Severity: "warn",
				Detail:   fmt.Sprintf("Referenced OG image %q was not found in media store", id),
			})
		} else if m.SizeBytes > maxBytes {
			flags = append(flags, domain.AutoCheckFlag{
				Code:     "image_too_large",
				Severity: "warn",
				Detail:   fmt.Sprintf("OG image %q is %d KB (max %d KB)", m.OriginalName, m.SizeBytes/1024, cfg.MaxImageKB),
			})
		} else if mediaDir != "" && !verifyDiskImageMagic(mediaDir, m.StoredName, maxBytes) {
			flags = append(flags, domain.AutoCheckFlag{
				Code:     "invalid_image_magic",
				Severity: "warn",
				Detail:   fmt.Sprintf("OG image %q failed magic-bytes or size verification", m.OriginalName),
			})
		}
	}

	checkedFiles := make(map[string]struct{})
	for _, match := range reMediaPath.FindAllStringSubmatch(in.BodyMD, -1) {
		if len(match) < 2 {
			continue
		}
		fname := filepath.Base(match[1])
		if _, done := checkedFiles[fname]; done {
			continue
		}
		checkedFiles[fname] = struct{}{}
		if mediaDir != "" && !verifyDiskImageMagic(mediaDir, fname, maxBytes) {
			flags = append(flags, domain.AutoCheckFlag{
				Code:     "invalid_image_magic",
				Severity: "warn",
				Detail:   fmt.Sprintf("Inline image %q is missing, oversized, or failed magic-byte check", fname),
			})
		}
	}

	// Flag external markdown images purely as informational review notice
	for _, m := range reMarkdownLinks.FindAllStringSubmatch(in.BodyMD, -1) {
		if len(m) > 1 && strings.HasPrefix(m[0], "!") {
			target := strings.ToLower(strings.TrimSpace(m[1]))
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
				flags = append(flags, domain.AutoCheckFlag{
					Code:     "external_image_ref",
					Severity: "info",
					Detail:   "Article embeds an external image URL (not locally hosted under /media)",
				})
				break
			}
		}
	}
	return flags
}

func verifyDiskImageMagic(mediaDir, storedName string, maxBytes int64) bool {
	base := filepath.Base(strings.TrimSpace(storedName))
	if base == "" || base == "." || base == ".." {
		return false
	}
	fsys := os.DirFS(mediaDir)
	f, err := fsys.Open(base)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxBytes {
		return false
	}

	buf := make([]byte, 512)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return false
	}
	mime := http.DetectContentType(buf[:n])
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}
