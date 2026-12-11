package seo

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

const (
	OGWidth        = 1200
	OGHeight       = 630
	ogCacheVersion = "v1"
	maxOGCacheSize = 256
)

type ogPalette struct {
	bg      color.RGBA
	panel   color.RGBA
	border  color.RGBA
	accent  color.RGBA
	success color.RGBA
	text    color.RGBA
	muted   color.RGBA
	trace   color.RGBA
}

var ogPalettes = map[string]ogPalette{
	"gnome-dark": {
		bg:      color.RGBA{22, 22, 24, 255},
		panel:   color.RGBA{36, 36, 36, 255},
		border:  color.RGBA{56, 56, 58, 255},
		accent:  color.RGBA{53, 132, 228, 255},
		success: color.RGBA{46, 194, 126, 255},
		text:    color.RGBA{235, 235, 235, 255},
		muted:   color.RGBA{154, 153, 150, 255},
		trace:   color.RGBA{42, 72, 110, 255},
	},
	"blueprint-cyan": {
		bg:      color.RGBA{6, 13, 24, 255},
		panel:   color.RGBA{11, 24, 43, 255},
		border:  color.RGBA{27, 59, 102, 255},
		accent:  color.RGBA{0, 229, 255, 255},
		success: color.RGBA{59, 130, 246, 255},
		text:    color.RGBA{226, 241, 255, 255},
		muted:   color.RGBA{126, 166, 214, 255},
		trace:   color.RGBA{16, 75, 115, 255},
	},
	"gits-phosphor": {
		bg:      color.RGBA{7, 11, 10, 255},
		panel:   color.RGBA{13, 20, 18, 255},
		border:  color.RGBA{27, 51, 44, 255},
		accent:  color.RGBA{0, 240, 181, 255},
		success: color.RGBA{20, 184, 166, 255},
		text:    color.RGBA{220, 255, 245, 255},
		muted:   color.RGBA{127, 179, 165, 255},
		trace:   color.RGBA{16, 82, 66, 255},
	},
	"dedsec-crimson": {
		bg:      color.RGBA{9, 9, 11, 255},
		panel:   color.RGBA{18, 18, 22, 255},
		border:  color.RGBA{77, 40, 52, 255},
		accent:  color.RGBA{255, 42, 75, 255},
		success: color.RGBA{34, 197, 94, 255},
		text:    color.RGBA{255, 255, 255, 255},
		muted:   color.RGBA{161, 161, 170, 255},
		trace:   color.RGBA{110, 26, 44, 255},
	},
	"night-city": {
		bg:      color.RGBA{11, 10, 8, 255},
		panel:   color.RGBA{21, 18, 13, 255},
		border:  color.RGBA{61, 52, 26, 255},
		accent:  color.RGBA{252, 238, 10, 255},
		success: color.RGBA{0, 240, 255, 255},
		text:    color.RGBA{250, 246, 232, 255},
		muted:   color.RGBA{191, 180, 143, 255},
		trace:   color.RGBA{110, 98, 18, 255},
	},
}

type ogCacheEntry struct {
	png  []byte
	etag string
}

// OGGenerator renders and caches 1200x630 PNG social preview cards using embedded BSD-licensed fonts.
type OGGenerator struct {
	fontOnce  sync.Once
	boldFont  *opentype.Font
	monoFont  *opentype.Font
	fontErr   error
	cacheMu   sync.RWMutex
	cache     map[string]ogCacheEntry
	cacheKeys []string
}

// NewOGGenerator creates an OGGenerator.
func NewOGGenerator() *OGGenerator {
	return &OGGenerator{
		cache: make(map[string]ogCacheEntry),
	}
}

func (g *OGGenerator) initFonts() error {
	g.fontOnce.Do(func() {
		g.boldFont, g.fontErr = opentype.Parse(gobold.TTF)
		if g.fontErr != nil {
			return
		}
		g.monoFont, g.fontErr = opentype.Parse(gomono.TTF)
	})
	return g.fontErr
}

// RenderCard renders (or fetches from cache) a 1200x630 PNG card for a post/page.
func (g *OGGenerator) RenderCard(siteName, title, dateStr, slug, theme string) ([]byte, string, error) {
	pal, ok := ogPalettes[theme]
	if !ok {
		theme = "gnome-dark"
		pal = ogPalettes[theme]
	}
	siteName = TruncateMeta(siteName, 40)
	title = TruncateMeta(title, 110)
	if title == "" {
		title = siteName
	}

	keyRaw := strings.Join([]string{ogCacheVersion, theme, siteName, dateStr, slug, title}, "|")
	sum := sha256.Sum256([]byte(keyRaw))
	key := hex.EncodeToString(sum[:12])

	g.cacheMu.RLock()
	if ent, exists := g.cache[key]; exists {
		g.cacheMu.RUnlock()
		return ent.png, ent.etag, nil
	}
	g.cacheMu.RUnlock()

	if err := g.initFonts(); err != nil {
		return nil, "", err
	}
	safeSite := g.ensureRenderableText(g.monoFont, siteName, "SIMPLECMS")
	safeTitle := g.ensureRenderableText(g.boldFont, title, humanizeSlug(slug, safeSite))
	safeSlug := g.ensureRenderableText(g.monoFont, slug, "node")

	titleFace, err := opentype.NewFace(g.boldFont, &opentype.FaceOptions{
		Size:    48,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil, "", err
	}
	defer titleFace.Close()

	monoFace, err := opentype.NewFace(g.monoFont, &opentype.FaceOptions{
		Size:    22,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil, "", err
	}
	defer monoFace.Close()

	img := image.NewRGBA(image.Rect(0, 0, OGWidth, OGHeight))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: pal.bg}, image.Point{}, draw.Src)

	// Draw subtle PCB traces on background
	drawHLine(img, 0, 90, 140, 2, pal.trace)
	drawVLine(img, 140, 90, 170, 2, pal.trace)
	drawHLine(img, 1020, 540, 1200, 2, pal.trace)
	drawVLine(img, 1020, 460, 540, 2, pal.trace)

	// Window container
	winRect := image.Rect(64, 56, OGWidth-64, OGHeight-56)
	draw.Draw(img, winRect, &image.Uniform{C: pal.panel}, image.Point{}, draw.Src)
	drawRectOutline(img, winRect, 2, pal.border)

	// Titlebar
	titleBar := image.Rect(66, 58, OGWidth-66, 114)
	draw.Draw(img, titleBar, &image.Uniform{C: pal.bg}, image.Point{}, draw.Src)
	drawHLine(img, 66, 114, OGWidth-66, 2, pal.border)

	// Accent status dot & window dots
	fillCircle(img, 96, 86, 8, pal.success)
	fillCircle(img, OGWidth-140, 86, 7, pal.accent)
	fillCircle(img, OGWidth-116, 86, 7, pal.success)
	fillCircle(img, OGWidth-92, 86, 7, pal.muted)

	headerText := "01 // DATALOG // " + strings.ToUpper(safeSite)
	drawText(img, monoFace, pal.muted, 120, 94, headerText)

	// Wrapped Title
	lines := wrapText(titleFace, safeTitle, OGWidth-200, 4)
	y := 220
	for _, line := range lines {
		drawText(img, titleFace, pal.text, 104, y, line)
		y += 66
	}

	// Bottom metadata bar
	drawHLine(img, 104, OGHeight-132, OGWidth-104, 2, pal.border)
	metaLeft := "/" + safeSlug
	if safeSlug == "" {
		metaLeft = safeSite
	}
	drawText(img, monoFace, pal.accent, 104, OGHeight-88, metaLeft)
	if dateStr != "" {
		w := font.MeasureString(monoFace, dateStr).Ceil()
		drawText(img, monoFace, pal.muted, OGWidth-104-w, OGHeight-88, dateStr)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, "", err
	}
	pngBytes := buf.Bytes()
	etag := `"` + key + `"`

	g.cacheMu.Lock()
	if len(g.cacheKeys) >= maxOGCacheSize {
		oldest := g.cacheKeys[0]
		g.cacheKeys = g.cacheKeys[1:]
		delete(g.cache, oldest)
	}
	if _, exists := g.cache[key]; !exists {
		g.cacheKeys = append(g.cacheKeys, key)
	}
	g.cache[key] = ogCacheEntry{png: pngBytes, etag: etag}
	g.cacheMu.Unlock()

	return pngBytes, etag, nil
}

func wrapText(face font.Face, text string, maxWidthPx, maxLines int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		candidate := cur + " " + w
		if font.MeasureString(face, candidate).Ceil() <= maxWidthPx {
			cur = candidate
			continue
		}
		lines = append(lines, cur)
		if len(lines) == maxLines-1 {
			// Fit remaining words into last line with truncation if needed
			rest := w
			cur = rest
			continue
		}
		cur = w
	}
	if cur != "" && len(lines) < maxLines {
		lines = append(lines, cur)
	}
	return lines
}

func drawText(img *image.RGBA, face font.Face, col color.Color, x, y int, text string) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.P(x, y),
	}
	d.DrawString(text)
}

func drawHLine(img *image.RGBA, x1, y, x2, thickness int, col color.Color) {
	draw.Draw(img, image.Rect(x1, y, x2, y+thickness), &image.Uniform{C: col}, image.Point{}, draw.Src)
}

func drawVLine(img *image.RGBA, x, y1, y2, thickness int, col color.Color) {
	draw.Draw(img, image.Rect(x, y1, x+thickness, y2), &image.Uniform{C: col}, image.Point{}, draw.Src)
}

func drawRectOutline(img *image.RGBA, r image.Rectangle, thickness int, col color.Color) {
	drawHLine(img, r.Min.X, r.Min.Y, r.Max.X, thickness, col)
	drawHLine(img, r.Min.X, r.Max.Y-thickness, r.Max.X, thickness, col)
	drawVLine(img, r.Min.X, r.Min.Y, r.Max.Y, thickness, col)
	drawVLine(img, r.Max.X-thickness, r.Min.Y, r.Max.Y, thickness, col)
}

func fillCircle(img *image.RGBA, cx, cy, r int, col color.Color) {
	r2 := r * r
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r2 {
				img.Set(cx+dx, cy+dy, col)
			}
		}
	}
}

// ensureRenderableText verifies every glyph is covered by f (to prevent missing-glyph tofu boxes
// on CJK or non-WGL4 runes), transliterating Cyrillic and falling back to ASCII/slug when needed.
func (g *OGGenerator) ensureRenderableText(f *opentype.Font, text, fallback string) string {
	if strings.TrimSpace(text) == "" {
		return fallback
	}
	if allGlyphsSupported(f, text) {
		return text
	}
	translit := transliterateToASCII(text)
	if strings.TrimSpace(translit) != "" && allGlyphsSupported(f, translit) {
		return translit
	}
	var asciiBuf strings.Builder
	for _, r := range translit {
		if r >= 0x20 && r <= 0x7e {
			asciiBuf.WriteRune(r)
		}
	}
	cleaned := strings.TrimSpace(reSpaces.ReplaceAllString(asciiBuf.String(), " "))
	if len([]rune(cleaned)) >= 3 {
		return cleaned
	}
	if allGlyphsSupported(f, fallback) {
		return fallback
	}
	return "SIMPLECMS NODE"
}

func allGlyphsSupported(f *opentype.Font, text string) bool {
	if f == nil {
		return false
	}
	var buf sfnt.Buffer
	for _, r := range text {
		if r <= ' ' {
			continue
		}
		idx, err := f.GlyphIndex(&buf, r)
		if err != nil || idx == 0 {
			return false
		}
	}
	return true
}

func humanizeSlug(slug, fallback string) string {
	s := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(slug, "-", " "), "_", " "))
	if s == "" {
		return fallback
	}
	return strings.ToUpper(s)
}

func transliterateToASCII(s string) string {
	repl := map[rune]string{
		'а': "a", 'б': "b", 'в': "v", 'г': "g", 'ґ': "g", 'д': "d", 'е': "e", 'є': "ye",
		'ё': "yo", 'ж': "zh", 'з': "z", 'и': "i", 'і': "i", 'ї': "yi", 'й': "y", 'к': "k",
		'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t",
		'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch",
		'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
		'А': "A", 'Б': "B", 'В': "V", 'Г': "G", 'Ґ': "G", 'Д': "D", 'Е': "E", 'Є': "Ye",
		'Ё': "Yo", 'Ж': "Zh", 'З': "Z", 'И': "I", 'І': "I", 'Ї': "Yi", 'Й': "Y", 'К': "K",
		'Л': "L", 'М': "M", 'Н': "N", 'О': "O", 'П': "P", 'Р': "R", 'С': "S", 'Т': "T",
		'У': "U", 'Ф': "F", 'Х': "Kh", 'Ц': "Ts", 'Ч': "Ch", 'Ш': "Sh", 'Щ': "Shch",
		'Ъ': "", 'Ы': "Y", 'Ь': "", 'Э': "E", 'Ю': "Yu", 'Я': "Ya",
		'—': "-", '–': "-", '«': "\"", '»': "\"", '’': "'", '…': "...",
	}
	var b strings.Builder
	for _, r := range s {
		if sub, ok := repl[r]; ok {
			b.WriteString(sub)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
