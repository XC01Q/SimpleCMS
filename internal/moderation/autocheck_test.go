package moderation_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/moderation"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

type stubDupFinder struct {
	dupID int64
}

func (s stubDupFinder) FindDuplicateHash(context.Context, string, string, int64) (int64, error) {
	return s.dupID, nil
}

func TestAutoCheckConfigAndFlags(t *testing.T) {
	cfg := moderation.LoadAutoCheckConfig(map[string]string{
		moderation.SettingAutoTrustEnabled:   "true",
		moderation.SettingAutoTrustThreshold: "3",
		moderation.SettingMaxLinks:           "1",
		moderation.SettingStopWords:          "spamword, badsite.example",
		moderation.SettingShowVerifiedBadge:  "false",
		moderation.SettingMaxImageKB:         "1024",
	})
	if !cfg.AutoTrustEnabled || cfg.AutoTrustThreshold != 3 || cfg.MaxLinks != 1 || cfg.ShowVerifiedBadge || len(cfg.StopWords) != 2 {
		t.Fatalf("unexpected loaded config: %+v", cfg)
	}

	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	mediaDir := t.TempDir()
	mediaRepo := sqlite.NewMediaRepo(db)

	// Fake non-image bytes stored in media dir to verify magic byte check.
	fakeName := "forged.png"
	if err := os.WriteFile(filepath.Join(mediaDir, fakeName), []byte("<script>alert(1)</script>"), 0o600); err != nil {
		t.Fatalf("write fake file: %v", err)
	}
	_ = mediaRepo.Create(ctx, &domain.Media{
		ID:           "forged-id",
		OriginalName: "forged.png",
		StoredName:   fakeName,
		MimeType:     "image/png",
		SizeBytes:    25,
	})

	// Also create a real PNG in mediaDir.
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	_ = png.Encode(&pngBuf, img)
	_ = os.WriteFile(filepath.Join(mediaDir, "valid.png"), pngBuf.Bytes(), 0o600)

	flags := moderation.RunAutoChecks(ctx, cfg, cms.NewMarkdownRenderer(), mediaDir, mediaRepo, stubDupFinder{dupID: 42}, moderation.AutoCheckInput{
		TargetType: domain.ModTargetPost,
		TargetID:   7,
		Title:      "Test spamword submission",
		BodyMD:     `<script>xss()</script> [a](https://a.example.com) [b](https://b.example.com) ![ext](https://cdn.example.com/x.png) ![local](/media/valid.png)`,
		OGImageID:  "forged-id",
	})

	gotCodes := make(map[string]bool)
	for _, f := range flags {
		gotCodes[f.Code] = true
	}
	for _, want := range []string{"unsafe_markup_stripped", "too_many_links", "stop_words_matched", "invalid_image_magic", "external_image_ref", "duplicate_content"} {
		if !gotCodes[want] {
			t.Fatalf("expected flag %q, got flags=%+v", want, flags)
		}
	}

	// Verify missing OG image, oversized OG image, and missing inline media path flags.
	_ = mediaRepo.Create(ctx, &domain.Media{
		ID: "big-id", OriginalName: "big.png", StoredName: "valid.png", MimeType: "image/png", SizeBytes: 2048 * 1024,
	})
	flagsMissing := moderation.RunAutoChecks(ctx, cfg, nil, mediaDir, mediaRepo, nil, moderation.AutoCheckInput{
		TargetType: domain.ModTargetPost,
		TargetID:   8,
		Title:      "Clean",
		BodyMD:     "![missing](/media/does-not-exist.png)",
		OGImageID:  "no-such-media",
	})
	flagsBig := moderation.RunAutoChecks(ctx, cfg, nil, mediaDir, mediaRepo, nil, moderation.AutoCheckInput{
		TargetType: domain.ModTargetPost,
		TargetID:   9,
		Title:      "Big OG",
		OGImageID:  "big-id",
	})
	if len(flagsMissing) < 2 || len(flagsBig) != 1 || flagsBig[0].Code != "image_too_large" {
		t.Fatalf("unexpected flagsMissing=%+v flagsBig=%+v", flagsMissing, flagsBig)
	}
}
