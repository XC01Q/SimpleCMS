package seo

import (
	"bytes"
	"image/png"
	"testing"
)

func TestOGGeneratorMultilingualAndCJKFallback(t *testing.T) {
	gen := NewOGGenerator()

	// Ensure embedded fonts initialize and fallback prevents tofu glyphs on CJK/Ukrainian/Russian/German.
	for _, tc := range []struct {
		name  string
		title string
		slug  string
		theme string
	}{
		{"en", "Zero-Bloat Architecture in Go", "zero-bloat-go", "gnome-dark"},
		{"ru", "Почему Go для быстрой CMS", "pochemu-go-cms", "blueprint-cyan"},
		{"uk", "Архітектура вузла на Go та SQLite", "arkhitektura-vuzla", "gits-phosphor"},
		{"de", "Datenschutzfreundliche Analyse ohne Cookies", "analyse-ohne-cookies", "dedsec-crimson"},
		{"ja", "高速で安全なセルフホストCMS設計", "ja-cms-architecture", "night-city"},
	} {
		data, etag, err := gen.RenderCard("SimpleCMS", tc.title, "2026-12-11", tc.slug, tc.theme)
		if err != nil {
			t.Fatalf("%s RenderCard error: %v", tc.name, err)
		}
		if etag == "" {
			t.Fatalf("%s empty etag", tc.name)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s decode png config: %v", tc.name, err)
		}
		if cfg.Width != OGWidth || cfg.Height != OGHeight {
			t.Fatalf("%s dimensions = %dx%d want %dx%d", tc.name, cfg.Width, cfg.Height, OGWidth, OGHeight)
		}
	}

	if err := gen.initFonts(); err != nil {
		t.Fatalf("initFonts: %v", err)
	}
	safeJA := gen.ensureRenderableText(gen.boldFont, "日本語テスト記事", "JA CMS ARCHITECTURE")
	if !allGlyphsSupported(gen.boldFont, safeJA) {
		t.Fatalf("fallback text %q contains unsupported glyphs (tofu)", safeJA)
	}
	safeRU := gen.ensureRenderableText(gen.boldFont, "Тест кириллицы и іїєґ", "TEST")
	if !allGlyphsSupported(gen.boldFont, safeRU) {
		t.Fatalf("fallback text %q contains unsupported glyphs (tofu)", safeRU)
	}
}
