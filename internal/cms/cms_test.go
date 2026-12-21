package cms_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func TestMarkdownXSSSanitization(t *testing.T) {
	r := cms.NewMarkdownRenderer()
	malicious := "# Title\n\n" +
		`<script>alert('xss')</script>` + "\n\n" +
		`<img src="x" onerror="alert(1)">` + "\n\n" +
		`[click](javascript:alert(2))` + "\n\n" +
		"```go\nfunc main() { println(\"ok\") }\n```"

	htmlOut, err := r.Render(malicious)
	if err != nil {
		t.Fatalf("render markdown: %v", err)
	}

	lower := strings.ToLower(htmlOut)
	for _, forbidden := range []string{"<script", "onerror=", "javascript:"} {
		if strings.Contains(lower, forbidden) {
			t.Fatalf("sanitized HTML still contains %q:\n%s", forbidden, htmlOut)
		}
	}
	if !strings.Contains(htmlOut, "chroma") && !strings.Contains(htmlOut, "<code") {
		t.Fatalf("expected highlighted code block in output:\n%s", htmlOut)
	}
}

func TestMediaMagicBytesValidationAndDithering(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	mediaDir := filepath.Join(t.TempDir(), "media")
	svc, err := cms.NewMediaService(sqlite.NewMediaRepo(db), mediaDir)
	if err != nil {
		t.Fatalf("new media service: %v", err)
	}

	// Fake .png containing HTML
	if _, err := svc.Upload(ctx, "evil.png", strings.NewReader("<html><script>alert(1)</script></html>"), false); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for HTML disguised as PNG, got %v", err)
	}

	// Fake .png containing ELF header
	elfPayload := append([]byte{0x7f, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00}, make([]byte, 64)...)
	if _, err := svc.Upload(ctx, "evil2.png", bytes.NewReader(elfPayload), false); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for ELF disguised as PNG, got %v", err)
	}

	// Valid PNG with dithering enabled
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 16), G: uint8(y * 16), B: 180, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	m, err := svc.Upload(ctx, "avatar.png", &pngBuf, true)
	if err != nil {
		t.Fatalf("upload valid png: %v", err)
	}
	if m.DitheredName == "" {
		t.Fatal("expected dithered variant filename")
	}

	if _, err := os.Stat(filepath.Join(mediaDir, m.StoredName)); err != nil {
		t.Fatalf("expected stored file on disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mediaDir, m.DitheredName)); err != nil {
		t.Fatalf("expected dithered file on disk: %v", err)
	}

	if err := svc.Delete(ctx, m.ID); err != nil {
		t.Fatalf("delete media: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mediaDir, m.StoredName)); !os.IsNotExist(err) {
		t.Fatalf("expected stored file removed after delete")
	}
}

func TestSetupWizardLockAndHeadlessAutoSetup(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	setupSvc := cms.NewSetupService(ctx, sqlite.NewSettingsRepo(db), sqlite.NewUserRepo(db))
	guard := setupSvc.SetupGuardMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Before setup: / redirects to /setup, /api/health passes
	recHome := httptest.NewRecorder()
	guard.ServeHTTP(recHome, httptest.NewRequest(http.MethodGet, "/", nil))
	if recHome.Code != http.StatusFound || recHome.Header().Get("Location") != "/setup" {
		t.Fatalf("expected redirect to /setup, got %d loc=%q", recHome.Code, recHome.Header().Get("Location"))
	}

	recHealth := httptest.NewRecorder()
	guard.ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if recHealth.Code != http.StatusOK {
		t.Fatalf("expected /api/health 200 before setup, got %d", recHealth.Code)
	}

	// Complete setup
	err = setupSvc.CompleteSetup(ctx, cms.SetupInput{
		SiteName:          "CyberNode",
		SiteLang:          "RU",
		DefaultTheme:      "gnome-dark",
		AdminUser:         "sysop",
		AdminPass:         "StrongPass123",
		FeatureDatalogs:   true,
		FeatureConstructs: true,
		FeatureCLI:        true,
	})
	if err != nil {
		t.Fatalf("complete setup: %v", err)
	}

	// Second setup call must fail with ErrLocked
	if err := setupSvc.CompleteSetup(ctx, cms.SetupInput{
		SiteName:  "Hijack",
		AdminUser: "evil",
		AdminPass: "StrongPass123",
	}); !errors.Is(err, domain.ErrLocked) {
		t.Fatalf("expected ErrLocked on second CompleteSetup, got %v", err)
	}

	// /setup must return 404 now
	recSetupAfter := httptest.NewRecorder()
	guard.ServeHTTP(recSetupAfter, httptest.NewRequest(http.MethodGet, "/setup", nil))
	if recSetupAfter.Code != http.StatusNotFound {
		t.Fatalf("expected /setup to return 404 after install, got %d", recSetupAfter.Code)
	}

	// Headless auto-setup on fresh DB
	db2, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	defer db2.Close()
	if err := db2.Migrate(ctx); err != nil {
		t.Fatalf("migrate db2: %v", err)
	}
	setupSvc2 := cms.NewSetupService(ctx, sqlite.NewSettingsRepo(db2), sqlite.NewUserRepo(db2))
	err = setupSvc2.RunHeadlessAutoSetup(ctx, config.Config{
		AutoSetup:     true,
		AutoAdminUser: "autoadmin",
		AutoAdminPass: "AutoPass999",
		AutoSiteName:  "HeadlessNode",
	})
	if err != nil {
		t.Fatalf("headless auto setup: %v", err)
	}
	if ok, err := setupSvc2.IsInstalled(ctx); err != nil || !ok {
		t.Fatalf("expected db2 installed=true, got %v err=%v", ok, err)
	}
}

func TestConstructProbeAndBackups(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "cms.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Mock healthcheck endpoint
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	bus := eventbus.New()
	defer bus.Close()

	constructSvc := cms.NewConstructService(sqlite.NewConstructRepo(db), bus)
	constructSvc.AllowLocalForTest()
	c := &domain.Construct{
		Name:           "GHOST_CMS",
		StackTags:      []string{"Go", "SQLite"},
		HealthcheckURL: target.URL,
	}
	if err := constructSvc.Create(ctx, c); err != nil {
		t.Fatalf("create construct: %v", err)
	}
	chk, err := constructSvc.ProbeConstruct(ctx, c)
	if err != nil || chk.Status != domain.ConstructStatusOnline || chk.StatusCode != 200 {
		t.Fatalf("expected online probe, got %+v err=%v", chk, err)
	}

	// Create a post + media and test both zip exports
	postSvc := cms.NewPostService(sqlite.NewPostRepo(db), nil)
	if err := postSvc.Create(ctx, &domain.Post{
		Title:  "Почему Go для CMS",
		BodyMD: "# Hello\n\nBody text",
		Status: domain.PostStatusPublished,
		Tags:   []string{"go", "cms"},
	}); err != nil {
		t.Fatalf("create post: %v", err)
	}

	mediaDir := filepath.Join(t.TempDir(), "media")
	mediaSvc, err := cms.NewMediaService(sqlite.NewMediaRepo(db), mediaDir)
	if err != nil {
		t.Fatalf("media service: %v", err)
	}
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	m, err := mediaSvc.Upload(ctx, "dot.png", &pngBuf, false)
	if err != nil {
		t.Fatalf("upload media: %v", err)
	}

	backupSvc := cms.NewBackupService(db, sqlite.NewPostRepo(db), sqlite.NewMediaRepo(db), mediaDir)

	// Full backup zip
	var fullZip bytes.Buffer
	if err := backupSvc.WriteFullBackupZip(ctx, &fullZip); err != nil {
		t.Fatalf("write full backup zip: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(fullZip.Bytes()), int64(fullZip.Len()))
	if err != nil {
		t.Fatalf("open backup zip: %v", err)
	}
	var hasDB, hasMedia bool
	for _, f := range zr.File {
		if f.Name == "simplecms.db" && f.UncompressedSize64 > 0 {
			hasDB = true
			rc, _ := f.Open()
			hdr := make([]byte, 16)
			_, _ = io.ReadFull(rc, hdr)
			_ = rc.Close()
			if !strings.HasPrefix(string(hdr), "SQLite format 3") {
				t.Fatalf("simplecms.db inside zip is not a valid SQLite header: %q", string(hdr))
			}
		}
		if f.Name == "media/"+m.StoredName {
			hasMedia = true
		}
	}
	if !hasDB || !hasMedia {
		t.Fatalf("expected simplecms.db (%v) and media (%v) in backup zip", hasDB, hasMedia)
	}

	// Markdown export zip
	var mdZip bytes.Buffer
	if err := backupSvc.WriteMarkdownExportZip(ctx, &mdZip); err != nil {
		t.Fatalf("write markdown export zip: %v", err)
	}
	mzr, err := zip.NewReader(bytes.NewReader(mdZip.Bytes()), int64(mdZip.Len()))
	if err != nil {
		t.Fatalf("open markdown zip: %v", err)
	}
	if len(mzr.File) != 1 {
		t.Fatalf("expected 1 markdown file in export, got %d", len(mzr.File))
	}
	rc, _ := mzr.File[0].Open()
	mdBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !strings.Contains(string(mdBytes), "title: \"Почему Go для CMS\"") || !strings.Contains(string(mdBytes), "revision_sha:") {
		t.Fatalf("unexpected markdown frontmatter:\n%s", string(mdBytes))
	}
}
