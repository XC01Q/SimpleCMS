package seo_test

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/simplecms/simplecms/internal/seo"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
)

func TestOGGeneratorCyrillicDimensionsAndCache(t *testing.T) {
	// Verify embedded font supports Cyrillic glyphs
	f, err := opentype.Parse(gobold.TTF)
	if err != nil {
		t.Fatalf("parse gobold: %v", err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 24, DPI: 72})
	if err != nil {
		t.Fatalf("NewFace: %v", err)
	}
	defer face.Close()
	if adv, ok := face.GlyphAdvance('Д'); !ok || adv <= 0 {
		t.Fatalf("expected Cyrillic glyph support in gobold, ok=%v adv=%v", ok, adv)
	}

	gen := seo.NewOGGenerator()
	themes := []string{"gnome-dark", "blueprint-cyan", "gits-phosphor", "dedsec-crimson", "night-city"}
	for _, th := range themes {
		pngData, etag, err := gen.RenderCard("SimpleCMS", "Почему Go и SQLite для кибер-терминала", "2026.12.08", "why-go-sqlite", th)
		if err != nil {
			t.Fatalf("RenderCard theme %s: %v", th, err)
		}
		if etag == "" {
			t.Fatalf("expected non-empty ETag for theme %s", th)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(pngData))
		if err != nil {
			t.Fatalf("decode png config: %v", err)
		}
		if cfg.Width != seo.OGWidth || cfg.Height != seo.OGHeight {
			t.Fatalf("expected 1200x630 PNG, got %dx%d", cfg.Width, cfg.Height)
		}
	}

	// Cache hit must return identical ETag and bytes
	b1, e1, _ := gen.RenderCard("SimpleCMS", "Заголовок на кириллице", "2026.12.08", "cyrillic", "gnome-dark")
	b2, e2, _ := gen.RenderCard("SimpleCMS", "Заголовок на кириллице", "2026.12.08", "cyrillic", "gnome-dark")
	if e1 != e2 || !bytes.Equal(b1, b2) {
		t.Fatal("expected OG card cache hit to return identical bytes and ETag")
	}
}
