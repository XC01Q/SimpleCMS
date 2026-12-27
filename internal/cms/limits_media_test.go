package cms_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/simplecms/simplecms/internal/accounts"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/comments"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/moderation"
	accountsmod "github.com/simplecms/simplecms/internal/modules/accounts"
	commentsmod "github.com/simplecms/simplecms/internal/modules/comments"
	constructsmod "github.com/simplecms/simplecms/internal/modules/constructs"
	coremod "github.com/simplecms/simplecms/internal/modules/core"
	datalogsmod "github.com/simplecms/simplecms/internal/modules/datalogs"
	moderationmod "github.com/simplecms/simplecms/internal/modules/moderation"
	rbacmod "github.com/simplecms/simplecms/internal/modules/rbac"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
	"github.com/simplecms/simplecms/internal/turnstile"
)

// repeatRunes builds a valid Unicode string of exactly n runes mixing Cyrillic and emoji.
func repeatRunes(n int, unit string) string {
	var b strings.Builder
	uRunes := []rune(unit)
	for i := 0; i < n; i++ {
		b.WriteRune(uRunes[i%len(uRunes)])
	}
	return b.String()
}

func assertFieldValidationErr(t *testing.T, err error, wantField, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected FieldValidationError(field=%q, code=%q), got nil", wantField, wantCode)
	}
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected error to wrap domain.ErrValidation, got %T: %v", err, err)
	}
	var fve *domain.FieldValidationError
	if !errors.As(err, &fve) {
		t.Fatalf("expected *domain.FieldValidationError, got %T: %v", err, err)
	}
	if fve.Field != wantField {
		t.Fatalf("expected field %q, got %q (err=%v)", wantField, fve.Field, fve)
	}
	if wantCode != "" && fve.Code != wantCode {
		t.Fatalf("expected code %q for field %q, got %q (err=%v)", wantCode, wantField, fve.Code, fve)
	}
}

func makeTestPNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8((x * 13) % 255), G: uint8((y * 17) % 255), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func openLimitsTestEnv(t *testing.T) (context.Context, *sqlite.DB, *cms.PostService, *cms.ConstructService, *cms.MediaService, *accounts.Service, *comments.Service, *moderation.Service, *domain.User) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	if err := db.MigrateModule(ctx, "core", (&coremod.Module{}).Migrations()); err != nil {
		t.Fatal(err)
	}
	if err := db.MigrateModule(ctx, "datalogs", (&datalogsmod.Module{}).Migrations()); err != nil {
		t.Fatal(err)
	}
	if err := db.MigrateModule(ctx, "constructs", (&constructsmod.Module{}).Migrations()); err != nil {
		t.Fatal(err)
	}
	if err := db.MigrateModule(ctx, "rbac", (&rbacmod.Module{}).Migrations()); err != nil {
		t.Fatal(err)
	}
	if err := db.MigrateModule(ctx, "accounts", (&accountsmod.Module{}).Migrations()); err != nil {
		t.Fatal(err)
	}
	if err := db.MigrateModule(ctx, "moderation", (&moderationmod.Module{}).Migrations()); err != nil {
		t.Fatal(err)
	}
	if err := db.MigrateModule(ctx, "comments", (&commentsmod.Module{}).Migrations()); err != nil {
		t.Fatal(err)
	}
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	settingsRepo := sqlite.NewSettingsRepo(db)

	postRepo := sqlite.NewPostRepo(db)
	constructRepo := sqlite.NewConstructRepo(db)
	mediaRepo := sqlite.NewMediaRepo(db)
	auditRepo := sqlite.NewAuditRepo(db)
	rbacRepo := sqlite.NewRBACRepo(db)
	accRepo := sqlite.NewAccountsRepo(db)
	modRepo := sqlite.NewModerationRepo(db)
	commentsRepo := sqlite.NewCommentsRepo(db)

	postSvc := cms.NewPostService(postRepo, cms.NewMarkdownRenderer())
	constructSvc := cms.NewConstructService(constructRepo, bus)
	mediaSvc, err := cms.NewMediaService(mediaRepo, t.TempDir())
	if err != nil {
		t.Fatalf("NewMediaService: %v", err)
	}

	rbacSvc := rbac.NewService(rbacRepo, auditRepo, bus, func() bool { return true })
	if err := rbacSvc.EnsureBootstrapAdminRoles(ctx); err != nil {
		t.Fatalf("EnsureBootstrapAdminRoles: %v", err)
	}

	vault, err := security.NewVault("publishing-unit-test-secret-0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	accSvc := accounts.NewService(accRepo, rbacSvc, settingsRepo, vault, auditRepo, bus, nil, false, func() bool { return true })
	tsSvc := turnstile.NewService(config.Config{}, settingsRepo, vault, auditRepo)
	modSvc := moderation.NewService(modRepo, postSvc, constructSvc, mediaSvc, accRepo, rbacSvc, rbacSvc, settingsRepo, auditRepo, bus, func() bool { return true })
	commentsSvc := comments.NewService(commentsRepo, postRepo, constructRepo, modRepo, rbacSvc, settingsRepo, auditRepo, tsSvc, bus, func() bool { return true }, func() bool { return true }, func() bool { return true })

	// Enable guest comments for guest_name boundary test and set premod=0 for clean tests.
	_ = settingsRepo.SetMany(ctx, map[string]string{
		comments.SettingPolicy:                  domain.CommentPolicyAllRegistered,
		comments.SettingGuestEnabled:            "true",
		comments.SettingPremodFirstN:            "0",
		comments.SettingMaxLength:               "2000",
		comments.SettingMaxLinks:                "5",
		comments.SettingMinAccountAgeLinksHours: "0",
	})

	u := &domain.User{
		Username:     "cmsruneuser",
		PasswordHash: "hashed",
		Role:         "reader",
		Status:       domain.UserStatusActive,
		DisplayName:  "Rune User",
		EmailHash:    "hash@example.invalid",
		CreatedAt:    time.Now().UTC().Add(-48 * time.Hour),
	}
	if err := accRepo.CreateAccount(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	if err := rbacRepo.AssignRole(ctx, u.ID, u.Role); err != nil {
		t.Fatal(err)
	}
	return ctx, db, postSvc, constructSvc, mediaSvc, accSvc, commentsSvc, modSvc, u
}

func TestCMSPostServiceUnicodeRuneLimits(t *testing.T) {
	ctx, _, postSvc, _, _, _, _, _, user := openLimitsTestEnv(t)
	badUTF8 := string([]byte{0xff, 0xfe, 'a'})
	unicodeUnit := "Ж🚀"

	basePost := func(slug string) *domain.Post {
		return &domain.Post{
			Title:    "Valid Title",
			Slug:     slug,
			BodyMD:   "body",
			Status:   domain.PostStatusPublished,
			AuthorID: user.ID,
			Lang:     "en",
		}
	}

	// Title exact limit passes & preserves full runes (no silent truncation).
	pTitle := basePost("title-exact")
	pTitle.Title = repeatRunes(domain.MaxPostTitleLen, unicodeUnit)
	if err := postSvc.Create(ctx, pTitle); err != nil {
		t.Fatalf("Title exact limit (%d runes) failed: %v", domain.MaxPostTitleLen, err)
	}
	if got, err := postSvc.GetByID(ctx, pTitle.ID); err != nil || utf8.RuneCountInString(got.Title) != domain.MaxPostTitleLen || got.Title != pTitle.Title {
		t.Fatalf("Title round-trip mismatch or truncated: err=%v runes=%d", err, utf8.RuneCountInString(got.Title))
	}
	pTitleOver := basePost("title-over")
	pTitleOver.Title = repeatRunes(domain.MaxPostTitleLen+1, unicodeUnit)
	assertFieldValidationErr(t, postSvc.Create(ctx, pTitleOver), "title", "too_long")
	pTitleUTF8 := basePost("title-utf8")
	pTitleUTF8.Title = badUTF8
	assertFieldValidationErr(t, postSvc.Create(ctx, pTitleUTF8), "title", "invalid_utf8")

	// Slug exact limit & +1 & invalid UTF-8 (ASCII slug chars to stay valid after Slugify).
	pSlug := basePost(strings.Repeat("a", domain.MaxPostSlugLen))
	if err := postSvc.Create(ctx, pSlug); err != nil {
		t.Fatalf("Slug exact limit failed: %v", err)
	}
	if got, _ := postSvc.GetByID(ctx, pSlug.ID); got.Slug != pSlug.Slug {
		t.Fatalf("Slug truncated or mutated: got %d runes", utf8.RuneCountInString(got.Slug))
	}
	pSlugOver := basePost(strings.Repeat("b", domain.MaxPostSlugLen+1))
	assertFieldValidationErr(t, postSvc.Create(ctx, pSlugOver), "slug", "too_long")
	pSlugUTF8 := basePost(badUTF8)
	assertFieldValidationErr(t, postSvc.Create(ctx, pSlugUTF8), "slug", "invalid_utf8")

	// Summary, Excerpt, BodyMD, SEOTitle, SEODescription, CanonicalURL, TranslationGroup
	type textFieldCase struct {
		name  string
		field string
		max   int
		set   func(*domain.Post, string)
		get   func(*domain.Post) string
		unit  string
	}
	cases := []textFieldCase{
		{"summary", "summary", domain.MaxPostSummaryLen, func(p *domain.Post, s string) { p.Summary = s }, func(p *domain.Post) string { return p.Summary }, unicodeUnit},
		{"excerpt", "excerpt", domain.MaxPostExcerptLen, func(p *domain.Post, s string) { p.Excerpt = s }, func(p *domain.Post) string { return p.Excerpt }, unicodeUnit},
		{"body_md", "body_md", domain.MaxPostBodyLen, func(p *domain.Post, s string) { p.BodyMD = s }, func(p *domain.Post) string { return p.BodyMD }, "Д✨"},
		{"seo_title", "seo_title", domain.MaxSEOTitleLen, func(p *domain.Post, s string) { p.SEOTitle = s }, func(p *domain.Post) string { return p.SEOTitle }, unicodeUnit},
		{"seo_description", "seo_description", domain.MaxSEODescriptionLen, func(p *domain.Post, s string) { p.SEODescription = s }, func(p *domain.Post) string { return p.SEODescription }, unicodeUnit},
		{"canonical_url", "canonical_url", domain.MaxCanonicalURLLen, func(p *domain.Post, s string) { p.CanonicalURL = s }, func(p *domain.Post) string { return p.CanonicalURL }, "https://ex.io/я"},
		{"translation_group", "translation_group", domain.MaxTranslationGroupLen, func(p *domain.Post, s string) { p.TranslationGroup = s }, func(p *domain.Post) string { return p.TranslationGroup }, unicodeUnit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exact := repeatRunes(tc.max, tc.unit)
			if tc.field == "canonical_url" {
				exact = "https://example.com/" + repeatRunes(tc.max-len("https://example.com/"), unicodeUnit)
			}
			pExact := basePost("ok-" + tc.name)
			tc.set(pExact, exact)
			if err := postSvc.Create(ctx, pExact); err != nil {
				t.Fatalf("%s exact (%d runes) failed: %v", tc.name, utf8.RuneCountInString(exact), err)
			}
			got, err := postSvc.GetByID(ctx, pExact.ID)
			if err != nil {
				t.Fatalf("GetByID %s: %v", tc.name, err)
			}
			if tc.get(got) != exact {
				t.Fatalf("%s truncated/mutated: got %d runes want %d", tc.name, utf8.RuneCountInString(tc.get(got)), utf8.RuneCountInString(exact))
			}

			pOver := basePost("over-" + tc.name)
			tc.set(pOver, exact+"я")
			assertFieldValidationErr(t, postSvc.Create(ctx, pOver), tc.field, "too_long")

			pBad := basePost("utf8-" + tc.name)
			tc.set(pBad, badUTF8)
			assertFieldValidationErr(t, postSvc.Create(ctx, pBad), tc.field, "invalid_utf8")
		})
	}

	// Tags count & tag length
	exactTags := make([]string, domain.MaxPostTagsCount)
	for i := range exactTags {
		exactTags[i] = repeatRunes(domain.MaxPostTagLen, "т🔥")
		if i > 0 {
			exactTags[i] = string(rune('а'+i)) + repeatRunes(domain.MaxPostTagLen-1, "т🔥")
		}
	}
	pTagsOK := basePost("tags-ok")
	pTagsOK.Tags = exactTags
	if err := postSvc.Create(ctx, pTagsOK); err != nil {
		t.Fatalf("exact tags count/len failed: %v", err)
	}
	pTagsCountOver := basePost("tags-count-over")
	pTagsCountOver.Tags = append(append([]string(nil), exactTags...), "extra")
	assertFieldValidationErr(t, postSvc.Create(ctx, pTagsCountOver), "tags", "too_many")

	pTagLenOver := basePost("tag-len-over")
	pTagLenOver.Tags = []string{repeatRunes(domain.MaxPostTagLen+1, unicodeUnit)}
	assertFieldValidationErr(t, postSvc.Create(ctx, pTagLenOver), "tag", "too_long")

	pTagUTF8 := basePost("tag-utf8")
	pTagUTF8.Tags = []string{badUTF8}
	assertFieldValidationErr(t, postSvc.Create(ctx, pTagUTF8), "tag", "invalid_utf8")
}

func TestCMSConstructSetupAccountsCommentsModerationLimits(t *testing.T) {
	ctx, db, postSvc, constructSvc, _, accSvc, commentsSvc, modSvc, user := openLimitsTestEnv(t)
	badUTF8 := string([]byte{0xff, 0xfe, 'x'})
	unicodeUnit := "Я⚡"

	// 1. ConstructService limits
	baseC := func(slug string) *domain.Construct {
		return &domain.Construct{Name: "Valid Construct", Slug: slug, Status: domain.ConstructStatusSleeping}
	}
	cExact := baseC(strings.Repeat("c", domain.MaxConstructSlugLen))
	cExact.Name = repeatRunes(domain.MaxConstructNameLen, unicodeUnit)
	cExact.Description = repeatRunes(domain.MaxConstructDescLen, unicodeUnit)
	cExact.SEOTitle = repeatRunes(domain.MaxSEOTitleLen, unicodeUnit)
	cExact.SEODescription = repeatRunes(domain.MaxSEODescriptionLen, unicodeUnit)
	cExact.TranslationGroup = repeatRunes(domain.MaxTranslationGroupLen, unicodeUnit)
	cExact.RepoURL = "https://example.com/" + strings.Repeat("r", domain.MaxConstructURLLen-len("https://example.com/"))
	cExact.LiveURL = "https://example.com/" + strings.Repeat("l", domain.MaxConstructURLLen-len("https://example.com/"))
	if err := constructSvc.Create(ctx, cExact); err != nil {
		t.Fatalf("Construct exact limits failed: %v", err)
	}
	if got, err := constructSvc.GetByID(ctx, cExact.ID); err != nil || got.Name != cExact.Name || got.Description != cExact.Description {
		t.Fatalf("Construct round-trip truncated or failed: err=%v", err)
	}

	cNameOver := baseC("c-name-over")
	cNameOver.Name = repeatRunes(domain.MaxConstructNameLen+1, unicodeUnit)
	assertFieldValidationErr(t, constructSvc.Create(ctx, cNameOver), "name", "too_long")

	cSlugOver := baseC(strings.Repeat("s", domain.MaxConstructSlugLen+1))
	assertFieldValidationErr(t, constructSvc.Create(ctx, cSlugOver), "slug", "too_long")

	cDescOver := baseC("c-desc-over")
	cDescOver.Description = repeatRunes(domain.MaxConstructDescLen+1, unicodeUnit)
	assertFieldValidationErr(t, constructSvc.Create(ctx, cDescOver), "description", "too_long")

	cRepoOver := baseC("c-repo-over")
	cRepoOver.RepoURL = "https://example.com/" + strings.Repeat("x", domain.MaxConstructURLLen)
	assertFieldValidationErr(t, constructSvc.Create(ctx, cRepoOver), "repo_url", "too_long")

	cLiveUTF8 := baseC("c-live-utf8")
	cLiveUTF8.LiveURL = badUTF8
	assertFieldValidationErr(t, constructSvc.Create(ctx, cLiveUTF8), "live_url", "invalid_utf8")

	// 2. SetupService limits
	setupErr := func(mut func(*cms.SetupInput)) error {
		sDB, err := sqlite.Open(ctx, ":memory:")
		if err != nil {
			t.Fatalf("open setup sqlite: %v", err)
		}
		defer sDB.Close()
		if err := sDB.Migrate(ctx); err != nil {
			t.Fatalf("migrate setup sqlite: %v", err)
		}
		ss := cms.NewSetupService(ctx, sqlite.NewSettingsRepo(sDB), sqlite.NewUserRepo(sDB))
		in := cms.SetupInput{
			SiteName:     "Valid Site",
			SiteDomain:   "https://example.com",
			SiteSubtitle: "Subtitle",
			OwnerName:    "Owner",
			OwnerRole:    "Admin",
			OwnerBio:     "Bio",
			AdminUser:    "rootadm",
			AdminPass:    "RootStrongPass!2026",
			Preset:       "minimal",
		}
		mut(&in)
		return ss.CompleteSetup(ctx, in)
	}
	if err := setupErr(func(in *cms.SetupInput) {
		in.SiteName = repeatRunes(domain.MaxSiteNameLen, unicodeUnit)
		in.SiteDomain = "https://ex.io/" + strings.Repeat("d", domain.MaxSiteDomainLen-len("https://ex.io/"))
		in.SiteSubtitle = repeatRunes(domain.MaxSiteSubtitleLen, unicodeUnit)
		in.OwnerName = repeatRunes(domain.MaxOwnerNameLen, unicodeUnit)
		in.OwnerRole = repeatRunes(domain.MaxOwnerRoleLen, unicodeUnit)
		in.OwnerBio = repeatRunes(domain.MaxOwnerBioLen, unicodeUnit)
	}); err != nil {
		t.Fatalf("SetupService exact limits failed: %v", err)
	}
	assertFieldValidationErr(t, setupErr(func(in *cms.SetupInput) { in.SiteName = repeatRunes(domain.MaxSiteNameLen+1, unicodeUnit) }), "site_name", "too_long")
	assertFieldValidationErr(t, setupErr(func(in *cms.SetupInput) { in.SiteDomain = strings.Repeat("d", domain.MaxSiteDomainLen+1) }), "site_domain", "too_long")
	assertFieldValidationErr(t, setupErr(func(in *cms.SetupInput) { in.SiteSubtitle = repeatRunes(domain.MaxSiteSubtitleLen+1, unicodeUnit) }), "site_subtitle", "too_long")
	assertFieldValidationErr(t, setupErr(func(in *cms.SetupInput) { in.OwnerName = repeatRunes(domain.MaxOwnerNameLen+1, unicodeUnit) }), "owner_name", "too_long")
	assertFieldValidationErr(t, setupErr(func(in *cms.SetupInput) { in.OwnerRole = repeatRunes(domain.MaxOwnerRoleLen+1, unicodeUnit) }), "owner_role", "too_long")
	assertFieldValidationErr(t, setupErr(func(in *cms.SetupInput) { in.OwnerBio = repeatRunes(domain.MaxOwnerBioLen+1, unicodeUnit) }), "owner_bio", "too_long")
	assertFieldValidationErr(t, setupErr(func(in *cms.SetupInput) { in.OwnerBio = badUTF8 }), "owner_bio", "invalid_utf8")

	// 3. accounts.Service limits (DisplayName, Bio)
	exactDN := repeatRunes(domain.MaxUserDisplayNameLen, unicodeUnit)
	exactBio := repeatRunes(domain.MaxUserBioLen, unicodeUnit)
	if err := accSvc.UpdateProfile(ctx, user.ID, exactDN, exactBio, "en", "gnome-dark", ""); err != nil {
		t.Fatalf("accounts.UpdateProfile exact limits failed: %v", err)
	}
	if uAfter, err := sqlite.NewAccountsRepo(db).GetUserByID(ctx, user.ID); err != nil || uAfter.DisplayName != exactDN || uAfter.Bio != exactBio {
		t.Fatalf("accounts.UpdateProfile truncated or failed: err=%v", err)
	}
	assertFieldValidationErr(t, accSvc.UpdateProfile(ctx, user.ID, repeatRunes(domain.MaxUserDisplayNameLen+1, unicodeUnit), "", "en", "", ""), "display_name", "too_long")
	assertFieldValidationErr(t, accSvc.UpdateProfile(ctx, user.ID, "", repeatRunes(domain.MaxUserBioLen+1, unicodeUnit), "en", "", ""), "bio", "too_long")
	assertFieldValidationErr(t, accSvc.UpdateProfile(ctx, user.ID, badUTF8, "", "en", "", ""), "display_name", "invalid_utf8")

	// 4. comments.Service limits (BodyMD, GuestName)
	targetPost := &domain.Post{Title: "Cmt Target", Slug: "cmt-target", BodyMD: "hello", Status: domain.PostStatusPublished, AuthorID: user.ID, Lang: "en"}
	if err := postSvc.Create(ctx, targetPost); err != nil {
		t.Fatalf("create target post: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/comments", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	exactBody := repeatRunes(domain.MaxCommentBodyLen, unicodeUnit)
	c, err := commentsSvc.Create(ctx, req, user, comments.CreateInput{TargetType: "post", TargetID: targetPost.ID, BodyMD: exactBody})
	if err != nil {
		t.Fatalf("comments.Create exact BodyMD failed: %v", err)
	}
	if c.BodyMD != exactBody {
		t.Fatalf("comment BodyMD truncated: got %d want %d", utf8.RuneCountInString(c.BodyMD), domain.MaxCommentBodyLen)
	}
	_, err = commentsSvc.Create(ctx, req, user, comments.CreateInput{TargetType: "post", TargetID: targetPost.ID, BodyMD: repeatRunes(domain.MaxCommentBodyLen+1, unicodeUnit)})
	assertFieldValidationErr(t, err, "body_md", "too_long")
	_, err = commentsSvc.Create(ctx, req, user, comments.CreateInput{TargetType: "post", TargetID: targetPost.ID, BodyMD: badUTF8})
	assertFieldValidationErr(t, err, "body_md", "invalid_utf8")

	// GuestName (exact, +1, invalid UTF-8)
	reqGuest := httptest.NewRequest(http.MethodPost, "/comments", nil)
	reqGuest.RemoteAddr = "198.51.100.10:12345"
	_, err = commentsSvc.Create(ctx, reqGuest, nil, comments.CreateInput{
		TargetType:     "post",
		TargetID:       targetPost.ID,
		GuestName:      repeatRunes(domain.MaxGuestNameLen, unicodeUnit),
		BodyMD:         "guest ok",
		TurnstileToken: "pass-token",
	})
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("valid guest name must reach Turnstile check, got %v", err)
	}
	reqGuest2 := httptest.NewRequest(http.MethodPost, "/comments", nil)
	reqGuest2.RemoteAddr = "198.51.100.11:12345"
	_, err = commentsSvc.Create(ctx, reqGuest2, nil, comments.CreateInput{
		TargetType:     "post",
		TargetID:       targetPost.ID,
		GuestName:      repeatRunes(domain.MaxGuestNameLen+1, unicodeUnit),
		BodyMD:         "guest too long",
		TurnstileToken: "pass-token",
	})
	assertFieldValidationErr(t, err, "guest_name", "too_long")
	reqGuest3 := httptest.NewRequest(http.MethodPost, "/comments", nil)
	reqGuest3.RemoteAddr = "198.51.100.12:12345"
	_, err = commentsSvc.Create(ctx, reqGuest3, nil, comments.CreateInput{
		TargetType:     "post",
		TargetID:       targetPost.ID,
		GuestName:      badUTF8,
		BodyMD:         "guest bad utf8",
		TurnstileToken: "pass-token",
	})
	assertFieldValidationErr(t, err, "guest_name", "invalid_utf8")

	// 5. moderation.Service report Details limits
	exactDet := repeatRunes(domain.MaxReportDetailsLen, unicodeUnit)
	rep, err := modSvc.CreateReport(ctx, user, domain.ModTargetPost, targetPost.ID, "spam", exactDet)
	if err != nil {
		t.Fatalf("CreateReport exact details failed: %v", err)
	}
	if rep.Details != exactDet {
		t.Fatalf("report details truncated: got %d want %d", utf8.RuneCountInString(rep.Details), domain.MaxReportDetailsLen)
	}
	_, err = modSvc.CreateReport(ctx, user, domain.ModTargetPost, targetPost.ID, "spam", repeatRunes(domain.MaxReportDetailsLen+1, unicodeUnit))
	assertFieldValidationErr(t, err, "details", "too_long")
	_, err = modSvc.CreateReport(ctx, user, domain.ModTargetPost, targetPost.ID, "spam", badUTF8)
	assertFieldValidationErr(t, err, "details", "invalid_utf8")
}

func TestCMSMediaServiceLimitsMagicBytesAndDeleteIfUnreferenced(t *testing.T) {
	ctx, _, postSvc, _, mediaSvc, _, _, _, user := openLimitsTestEnv(t)

	// SetMaxUploadBytes clamping [64 KiB, 50 MiB]
	mediaSvc.SetMaxUploadBytes(1024)
	if got := mediaSvc.MaxUploadBytes(); got != 64<<10 {
		t.Fatalf("expected lower clamp 65536, got %d", got)
	}
	mediaSvc.SetMaxUploadBytes(500 << 20)
	if got := mediaSvc.MaxUploadBytes(); got != 50<<20 {
		t.Fatalf("expected upper clamp %d, got %d", 50<<20, got)
	}

	// Enforce limit on Upload
	mediaSvc.SetMaxUploadBytes(64 << 10)
	oversized := append(makeTestPNGBytes(t, 4, 4), bytes.Repeat([]byte{0}, 65<<10)...)
	if _, err := mediaSvc.Upload(ctx, "huge.png", bytes.NewReader(oversized), false); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for oversized upload, got %v", err)
	}

	// Reject spoofed magic bytes (HTML renamed .png)
	if _, err := mediaSvc.Upload(ctx, "evil.png", strings.NewReader("<html><script>alert(1)</script></html>"), false); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for spoofed PNG, got %v", err)
	}

	// DeleteIfUnreferenced: keeps referenced media intact, deletes unreferenced metadata + disk files.
	validPNG := makeTestPNGBytes(t, 8, 8)
	refMedia, err := mediaSvc.Upload(ctx, "ref.png", bytes.NewReader(validPNG), true)
	if err != nil {
		t.Fatalf("upload ref media: %v", err)
	}
	unrefMedia, err := mediaSvc.Upload(ctx, "unref.png", bytes.NewReader(validPNG), true)
	if err != nil {
		t.Fatalf("upload unref media: %v", err)
	}
	p := &domain.Post{
		Title:        "Cover Ref",
		Slug:         "cover-ref",
		BodyMD:       "text",
		Status:       domain.PostStatusPublished,
		AuthorID:     user.ID,
		Lang:         "en",
		CoverImageID: refMedia.ID,
	}
	if err := postSvc.Create(ctx, p); err != nil {
		t.Fatalf("create post with cover: %v", err)
	}

	if err := mediaSvc.DeleteIfUnreferenced(ctx, refMedia.ID); err != nil {
		t.Fatalf("DeleteIfUnreferenced(ref): %v", err)
	}
	if _, err := mediaSvc.GetByID(ctx, refMedia.ID); err != nil {
		t.Fatalf("expected referenced media to stay intact, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(mediaSvc.MediaDir(), refMedia.StoredName)); err != nil {
		t.Fatalf("expected referenced media file on disk, got %v", err)
	}

	if err := mediaSvc.DeleteIfUnreferenced(ctx, unrefMedia.ID); err != nil {
		t.Fatalf("DeleteIfUnreferenced(unref): %v", err)
	}
	if _, err := mediaSvc.GetByID(ctx, unrefMedia.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected unreferenced media DB row deleted (ErrNotFound), got %v", err)
	}
	if _, err := os.Stat(filepath.Join(mediaSvc.MediaDir(), unrefMedia.StoredName)); !os.IsNotExist(err) {
		t.Fatalf("expected unreferenced stored file deleted, got err=%v", err)
	}
	if unrefMedia.DitheredName != "" {
		if _, err := os.Stat(filepath.Join(mediaSvc.MediaDir(), unrefMedia.DitheredName)); !os.IsNotExist(err) {
			t.Fatalf("expected unreferenced dithered file deleted, got err=%v", err)
		}
	}
}
