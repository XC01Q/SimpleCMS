package comments_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/comments"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	accountsmod "github.com/simplecms/simplecms/internal/modules/accounts"
	commentsmod "github.com/simplecms/simplecms/internal/modules/comments"
	moderationmod "github.com/simplecms/simplecms/internal/modules/moderation"
	rbacmod "github.com/simplecms/simplecms/internal/modules/rbac"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
	"github.com/simplecms/simplecms/internal/turnstile"
)

type commentFixture struct {
	ctx       context.Context
	db        *sqlite.DB
	bus       *eventbus.Bus
	settings  *sqlite.SettingsRepo
	posts     *cms.PostService
	post      *domain.Post
	svc       *comments.Service
	acctRepo  *sqlite.AccountsRepo
	ts        *turnstile.Service
	modOn     bool
	readerA   *domain.User
	readerB   *domain.User
	moderator *domain.User
	newUser   *domain.User
}

func setupCommentsFixture(t *testing.T) *commentFixture {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.MigrateModule(ctx, "rbac", (&rbacmod.Module{}).Migrations()); err != nil {
		t.Fatalf("rbac migrate: %v", err)
	}
	if err := db.MigrateModule(ctx, "accounts", (&accountsmod.Module{}).Migrations()); err != nil {
		t.Fatalf("accounts migrate: %v", err)
	}
	if err := db.MigrateModule(ctx, "moderation", moderationmod.MigrationsFS()); err != nil {
		t.Fatalf("moderation migrate: %v", err)
	}
	if err := db.MigrateModule(ctx, "comments", commentsmod.MigrationsFS()); err != nil {
		t.Fatalf("comments migrate: %v", err)
	}

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	settings := sqlite.NewSettingsRepo(db)
	audit := sqlite.NewAuditRepo(db)
	rbacRepo := sqlite.NewRBACRepo(db)
	rbacSvc := rbac.NewService(rbacRepo, audit, bus, func() bool { return true })
	acctRepo := sqlite.NewAccountsRepo(db)
	postRepo := sqlite.NewPostRepo(db)
	postSvc := cms.NewPostService(postRepo, cms.NewMarkdownRenderer())
	constructRepo := sqlite.NewConstructRepo(db)
	modRepo := sqlite.NewModerationRepo(db)
	commentsRepo := sqlite.NewCommentsRepo(db)

	tsVerifySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Response string `json:"response"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": strings.HasPrefix(body.Response, "pass-")})
	}))
	t.Cleanup(tsVerifySrv.Close)

	vault, _ := security.NewVault("comments-test-master-secret-01234567")
	tsSvc := turnstile.NewService(config.Config{
		TurnstileSiteKey: "site-key",
		TurnstileSecret:  "secret-key",
	}, settings, vault, audit)
	tsSvc.SetVerifyURLForTest(tsVerifySrv.URL)

	f := &commentFixture{
		ctx:      ctx,
		db:       db,
		bus:      bus,
		settings: settings,
		posts:    postSvc,
		acctRepo: acctRepo,
		ts:       tsSvc,
		modOn:    false,
	}
	f.svc = comments.NewService(
		commentsRepo,
		postRepo,
		constructRepo,
		modRepo,
		rbacSvc,
		settings,
		audit,
		tsSvc,
		bus,
		func() bool { return true },
		func() bool { return f.modOn },
		func() bool { return true },
	)

	makeUser := func(uname, role, emailHash string, createdAt time.Time) *domain.User {
		u := &domain.User{Username: uname, EmailHash: emailHash, PasswordHash: "x", Role: role, Status: domain.UserStatusActive}
		if err := acctRepo.CreateAccount(ctx, u); err != nil {
			t.Fatalf("create %s: %v", uname, err)
		}
		_ = rbacRepo.AssignRole(ctx, u.ID, role)
		u.CreatedAt = createdAt
		return u
	}

	old := time.Now().UTC().Add(-72 * time.Hour)
	f.readerA = makeUser("readera", rbac.RoleReader, "ehash-a", old)
	f.readerB = makeUser("readerb", rbac.RoleReader, "ehash-b", old)
	f.moderator = makeUser("modc", rbac.RoleModerator, "ehash-m", old)
	f.newUser = makeUser("newbie", rbac.RoleReader, "", time.Now().UTC().Add(-10*time.Minute))

	p := &domain.Post{
		Slug:     "commented-post",
		Title:    "Commented Post",
		BodyMD:   "Post body",
		Status:   domain.PostStatusPublished,
		AuthorID: f.moderator.ID,
	}
	if err := postSvc.Create(ctx, p); err != nil {
		t.Fatalf("create post: %v", err)
	}
	f.post = p
	return f
}

func TestCommentsLifecycleDepthIDORAntiSpamPremodAndReports(t *testing.T) {
	f := setupCommentsFixture(t)
	_ = f.settings.SetMany(f.ctx, map[string]string{
		comments.SettingMaxDepth:                "2",
		comments.SettingEditWindowMin:           "15",
		comments.SettingPremodFirstN:            "1",
		comments.SettingAutohideReports:         "2",
		comments.SettingMinAccountAgeLinksHours: "24",
		comments.SettingMaxLinks:                "1",
		comments.SettingStopWords:               "viagra, casino",
	})
	req := httptest.NewRequest(http.MethodPost, "/comments", nil)
	req.RemoteAddr = "203.0.113.50:12345"

	// 1. Honeypot, empty, stop-word, link limit, and new account link checks
	if _, err := f.svc.Create(f.ctx, req, f.readerA, comments.CreateInput{TargetType: domain.ModTargetPost, TargetID: f.post.ID, BodyMD: "hi", Honeypot: "bot"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("honeypot expected ErrValidation, got %v", err)
	}
	if _, err := f.svc.Create(f.ctx, req, f.readerA, comments.CreateInput{TargetType: domain.ModTargetPost, TargetID: f.post.ID, BodyMD: "visit casino now"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("stop-word expected ErrValidation, got %v", err)
	}
	if _, err := f.svc.Create(f.ctx, req, f.newUser, comments.CreateInput{TargetType: domain.ModTargetPost, TargetID: f.post.ID, BodyMD: "see https://example.com"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("young account links expected ErrForbidden, got %v", err)
	}

	// 2. Premod first N=1 -> first comment from readerA enters pending; moderator approves; second comment auto-publishes.
	c1, err := f.svc.Create(f.ctx, req, f.readerA, comments.CreateInput{
		TargetType: domain.ModTargetPost, TargetID: f.post.ID, BodyMD: "First comment with **bold**!",
	})
	if err != nil || c1.Status != domain.CommentStatusPending {
		t.Fatalf("expected first comment pending premod, err=%v status=%v", err, c1)
	}
	if err := f.svc.AdminSetStatus(f.ctx, f.moderator, c1.ID, domain.CommentStatusPublished); err != nil {
		t.Fatalf("approve c1: %v", err)
	}

	c2, err := f.svc.Create(f.ctx, req, f.readerA, comments.CreateInput{
		TargetType: domain.ModTargetPost, TargetID: f.post.ID, BodyMD: "Second comment auto-published",
	})
	if err != nil || c2.Status != domain.CommentStatusPublished {
		t.Fatalf("expected second comment published, err=%v status=%v", err, c2)
	}

	// Duplicate body text blocked.
	if _, err := f.svc.Create(f.ctx, req, f.readerB, comments.CreateInput{
		TargetType: domain.ModTargetPost, TargetID: f.post.ID, BodyMD: "Second comment   auto-published",
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected duplicate comment ErrConflict, got %v", err)
	}

	// 3. Threading & depth limit (MaxDepth=2 allows depth 0 and depth 1, blocks depth 2).
	if err := f.svc.AdminSetStatus(f.ctx, f.moderator, c2.ID, domain.CommentStatusPublished); err != nil {
		t.Fatalf("ensure published: %v", err)
	}
	reply1, err := f.svc.Create(f.ctx, req, f.moderator, comments.CreateInput{
		TargetType: domain.ModTargetPost, TargetID: f.post.ID, ParentID: c1.ID, BodyMD: "Reply at depth 1",
	})
	if err != nil || reply1.Depth != 1 {
		t.Fatalf("expected reply1 depth=1, err=%v c=%+v", err, reply1)
	}
	if _, err := f.svc.Create(f.ctx, req, f.readerA, comments.CreateInput{
		TargetType: domain.ModTargetPost, TargetID: f.post.ID, ParentID: reply1.ID, BodyMD: "Depth 2 exceeds limit",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected max depth ErrValidation, got %v", err)
	}

	// 4. IDOR edit / delete & valid edit within window.
	if _, err := f.svc.Edit(f.ctx, f.readerB, c1.ID, "Hijacked"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("IDOR edit expected ErrNotFound, got %v", err)
	}
	if err := f.svc.SoftDelete(f.ctx, f.readerB, c1.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("IDOR delete expected ErrNotFound, got %v", err)
	}
	edited, err := f.svc.Edit(f.ctx, f.readerA, c1.ID, "Edited *nicely*")
	if err != nil || edited.EditedAt == nil || !strings.Contains(edited.BodyHTML, "<em>nicely</em>") {
		t.Fatalf("valid edit failed: err=%v c=%+v", err, edited)
	}

	// 5. Guest comments require explicit toggle + Turnstile -> forced pending.
	if _, err := f.svc.Create(f.ctx, req, nil, comments.CreateInput{TargetType: domain.ModTargetPost, TargetID: f.post.ID, GuestName: "Anon", BodyMD: "Guest"}); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("disabled guest comment expected ErrUnauthorized, got %v", err)
	}
	_ = f.settings.Set(f.ctx, comments.SettingGuestEnabled, "true")
	if _, err := f.svc.Create(f.ctx, req, nil, comments.CreateInput{TargetType: domain.ModTargetPost, TargetID: f.post.ID, GuestName: "Anon", BodyMD: "Guest bad ts", TurnstileToken: "fail-tok"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("guest invalid turnstile expected ErrForbidden, got %v", err)
	}
	gCom, err := f.svc.Create(f.ctx, req, nil, comments.CreateInput{TargetType: domain.ModTargetPost, TargetID: f.post.ID, GuestName: "VisitorOne", BodyMD: "Guest valid ts", TurnstileToken: "pass-guest"})
	if err != nil || gCom.Status != domain.CommentStatusPending {
		t.Fatalf("guest valid comment expected pending, err=%v c=%+v", err, gCom)
	}

	// 6. Reporting: local queue without moderation + auto-hide at threshold=2 + moderation EventBus forward when moderation is enabled.
	if hidden, err := f.svc.Report(f.ctx, f.readerB, c2.ID, "spam", "report 1"); err != nil || hidden {
		t.Fatalf("first report expected non-hidden, hidden=%v err=%v", hidden, err)
	}
	if reps, err := f.svc.ListLocalReports(f.ctx, f.moderator); err != nil || len(reps) != 1 {
		t.Fatalf("expected 1 local report, err=%v reps=%+v", err, reps)
	} else {
		_ = f.svc.ResolveLocalReport(f.ctx, f.moderator, reps[0].ID)
	}

	f.modOn = true
	ch, unsub := f.bus.Subscribe(eventbus.EventReportCreated, 4)
	defer unsub()
	hidden, err := f.svc.Report(f.ctx, f.newUser, c2.ID, "abuse", "report 2 triggers autohide")
	if err != nil || !hidden {
		t.Fatalf("second report expected autoHide=true, hidden=%v err=%v", hidden, err)
	}
	select {
	case ev := <-ch:
		p, ok := ev.Payload.(eventbus.ReportEventPayload)
		if !ok || p.TargetType != domain.ModTargetComment || p.TargetID != c2.ID {
			t.Fatalf("unexpected report event payload: %+v", ev.Payload)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected report.created EventBus event when moderation enabled")
	}

	// 7. Likes delta, sorting, soft delete, target disable, and engagement stats.
	f.svc.HandleReactionDelta(f.ctx, eventbus.ReactionEventPayload{TargetType: domain.ModTargetComment, TargetID: c1.ID, Kind: domain.ReactionLike, Delta: 1})
	list, total, err := f.svc.ListThread(f.ctx, domain.ModTargetPost, f.post.ID, domain.CommentSortPopular, 10, 0)
	if err != nil || total == 0 || len(list) == 0 || list[0].LikesCount != 1 {
		t.Fatalf("popular list failed: err=%v total=%d list=%+v", err, total, list)
	}
	if err := f.svc.SoftDelete(f.ctx, f.readerA, c1.ID); err != nil {
		t.Fatalf("soft delete: %v", err)
	}
	_ = f.svc.SetTargetDisabled(f.ctx, f.moderator, domain.ModTargetPost, f.post.ID, true)
	if _, err := f.svc.Create(f.ctx, req, f.moderator, comments.CreateInput{TargetType: domain.ModTargetPost, TargetID: f.post.ID, BodyMD: "Locked"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("disabled post comments expected ErrForbidden, got %v", err)
	}
	if stats, err := f.svc.EngagementStats(f.ctx, 10); err != nil || len(stats) == 0 {
		t.Fatalf("EngagementStats failed: err=%v stats=%+v", err, stats)
	}

	// Cover AdminList, IsTargetDisabled, verified_only policy, edit window expiry, project target comments, and disabled service.
	if !f.svc.IsTargetDisabled(f.ctx, domain.ModTargetPost, f.post.ID) {
		t.Fatal("expected IsTargetDisabled=true after lock")
	}
	if allList, err := f.svc.AdminList(f.ctx, f.moderator, "", 50); err != nil || len(allList) == 0 {
		t.Fatalf("AdminList failed: err=%v len=%d", err, len(allList))
	}
	if _, err := f.svc.AdminList(f.ctx, f.readerA, "", 10); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("non-moderator AdminList expected ErrForbidden, got %v", err)
	}

	_ = f.settings.Set(f.ctx, comments.SettingPolicy, domain.CommentPolicyVerifiedOnly)
	_ = f.svc.SetTargetDisabled(f.ctx, f.moderator, domain.ModTargetPost, f.post.ID, false)
	if _, err := f.svc.Create(f.ctx, req, f.newUser, comments.CreateInput{TargetType: domain.ModTargetPost, TargetID: f.post.ID, BodyMD: "Unverified user"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("verified_only policy expected ErrForbidden for unverified user, got %v", err)
	}

	_ = f.settings.Set(f.ctx, comments.SettingPolicy, domain.CommentPolicyDisabled)
	if _, err := f.svc.Create(f.ctx, req, f.moderator, comments.CreateInput{TargetType: domain.ModTargetPost, TargetID: f.post.ID, BodyMD: "Disabled globally"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("disabled policy expected ErrForbidden, got %v", err)
	}

	// Comment on a published project target + edit window expiry check.
	_ = f.settings.SetMany(f.ctx, map[string]string{
		comments.SettingPolicy:        domain.CommentPolicyAllRegistered,
		comments.SettingEditWindowMin: "0",
	})
	projRepo := sqlite.NewConstructRepo(f.db)
	proj := &domain.Construct{Slug: "c-proj", Name: "CProj", Description: "d", PublishStatus: domain.PublishStatusPublished, AuthorID: f.moderator.ID}
	if err := projRepo.Create(f.ctx, proj); err != nil {
		t.Fatalf("create project: %v", err)
	}
	pc, err := f.svc.Create(f.ctx, req, f.readerB, comments.CreateInput{TargetType: domain.ModTargetProject, TargetID: proj.ID, BodyMD: "Nice project!"})
	if err != nil {
		t.Fatalf("project comment failed: %v", err)
	}
	time.Sleep(15 * time.Millisecond)
	if _, err := f.svc.Edit(f.ctx, f.readerB, pc.ID, "Too late edit"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expired edit window expected ErrForbidden, got %v", err)
	}

	disSvc := comments.NewService(sqlite.NewCommentsRepo(f.db), sqlite.NewPostRepo(f.db), projRepo, nil, nil, f.settings, nil, nil, nil, func() bool { return false }, nil, nil)
	if _, err := disSvc.Create(f.ctx, req, f.readerA, comments.CreateInput{TargetType: domain.ModTargetPost, TargetID: f.post.ID, BodyMD: "Off"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled module Create expected ErrNotFound, got %v", err)
	}
	if _, _, err := disSvc.ListThread(f.ctx, domain.ModTargetPost, f.post.ID, domain.CommentSortNewest, 10, 0); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled module ListThread expected ErrNotFound, got %v", err)
	}
}
