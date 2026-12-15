package moderation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/simplecms/simplecms/internal/accounts"
	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/moderation"
	accountsmod "github.com/simplecms/simplecms/internal/modules/accounts"
	moderationmod "github.com/simplecms/simplecms/internal/modules/moderation"
	rbacmod "github.com/simplecms/simplecms/internal/modules/rbac"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
)

type modFixture struct {
	ctx        context.Context
	db         *sqlite.DB
	bus        *eventbus.Bus
	rbacSvc    *rbac.Service
	acctRepo   *sqlite.AccountsRepo
	acctSvc    *accounts.Service
	posts      *cms.PostService
	constructs *cms.ConstructService
	modRepo    *sqlite.ModerationRepo
	modSvc     *moderation.Service
	settings   *sqlite.SettingsRepo
	audit      *sqlite.AuditRepo
	author     *domain.User
	otherAuth  *domain.User
	moderator  *domain.User
	admin      *domain.User
	reader     *domain.User
}

func setupModerationFixture(t *testing.T) *modFixture {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("core migrate: %v", err)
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

	bus := eventbus.New()
	t.Cleanup(bus.Close)

	settings := sqlite.NewSettingsRepo(db)
	audit := sqlite.NewAuditRepo(db)
	rbacRepo := sqlite.NewRBACRepo(db)
	rbacSvc := rbac.NewService(rbacRepo, audit, bus, func() bool { return true })
	acctRepo := sqlite.NewAccountsRepo(db)
	vault, _ := security.NewVault("moderation-test-vault-secret-0123456789")
	acctSvc := accounts.NewService(acctRepo, rbacSvc, settings, vault, audit, bus, nil, false, func() bool { return true })

	postRepo := sqlite.NewPostRepo(db)
	postSvc := cms.NewPostService(postRepo, cms.NewMarkdownRenderer())
	constructRepo := sqlite.NewConstructRepo(db)
	constructSvc := cms.NewConstructService(constructRepo, bus)
	mediaSvc, _ := cms.NewMediaService(sqlite.NewMediaRepo(db), t.TempDir())
	modRepo := sqlite.NewModerationRepo(db)
	modSvc := moderation.NewService(modRepo, postSvc, constructSvc, mediaSvc, acctRepo, rbacSvc, rbacSvc, settings, audit, bus, func() bool { return true })

	createUser := func(uname, role string) *domain.User {
		u := &domain.User{Username: uname, PasswordHash: "h", Role: role, Status: domain.UserStatusActive, Lang: "en"}
		if err := acctRepo.CreateAccount(ctx, u); err != nil {
			t.Fatalf("create %s: %v", uname, err)
		}
		if err := rbacRepo.AssignRole(ctx, u.ID, role); err != nil {
			t.Fatalf("assign %s: %v", role, err)
		}
		return u
	}

	return &modFixture{
		ctx:        ctx,
		db:         db,
		bus:        bus,
		rbacSvc:    rbacSvc,
		acctRepo:   acctRepo,
		acctSvc:    acctSvc,
		posts:      postSvc,
		constructs: constructSvc,
		modRepo:    modRepo,
		modSvc:     modSvc,
		settings:   settings,
		audit:      audit,
		admin:      createUser("rootadm", rbac.RoleAdmin),
		moderator:  createUser("moduser", rbac.RoleModerator),
		author:     createUser("author1", rbac.RoleAuthor),
		otherAuth:  createUser("author2", rbac.RoleAuthor),
		reader:     createUser("reader1", rbac.RoleReader),
	}
}

func TestPostModerationLifecycleRevisionAndAutoTrust(t *testing.T) {
	f := setupModerationFixture(t)
	_ = f.settings.Set(f.ctx, moderation.SettingAutoTrustEnabled, "true")
	_ = f.settings.Set(f.ctx, moderation.SettingAutoTrustThreshold, "2")

	// Reader cannot submit a post.
	if _, _, err := f.modSvc.SaveAuthorPost(f.ctx, f.reader, moderation.AuthorPostInput{Title: "NoPerm", BodyMD: "body"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for reader, got %v", err)
	}

	// Author cannot publish directly.
	if _, _, err := f.modSvc.SaveAuthorPost(f.ctx, f.author, moderation.AuthorPostInput{Title: "Direct", BodyMD: "body", PublishDirect: true}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for direct publish by author, got %v", err)
	}

	// Author saves draft and submits for review.
	post, _, err := f.modSvc.SaveAuthorPost(f.ctx, f.author, moderation.AuthorPostInput{
		Title:  "My First Datalog",
		BodyMD: "Original draft content.",
		Tags:   []string{"go", "security"},
	})
	if err != nil {
		t.Fatalf("save author post: %v", err)
	}
	sub, err := f.modSvc.SubmitPostForReview(f.ctx, f.author, post.ID)
	if err != nil {
		t.Fatalf("submit post: %v", err)
	}
	if f.modSvc.CountPending(f.ctx) != 1 {
		t.Fatalf("expected CountPending=1, got %d", f.modSvc.CountPending(f.ctx))
	}

	// IDOR: other author cannot edit or submit this post.
	if _, _, err := f.modSvc.SaveAuthorPost(f.ctx, f.otherAuth, moderation.AuthorPostInput{ID: post.ID, Title: "Hijack", BodyMD: "x"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound IDOR on foreign post edit, got %v", err)
	}

	// RequestChanges requires non-empty comment.
	if err := f.modSvc.RequestChanges(f.ctx, f.moderator, sub.ID, "   "); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on empty RequestChanges comment, got %v", err)
	}
	if err := f.modSvc.RequestChanges(f.ctx, f.moderator, sub.ID, "Add code snippet"); err != nil {
		t.Fatalf("RequestChanges failed: %v", err)
	}

	// Author edits and resubmits, then moderator approves.
	_, _, err = f.modSvc.SaveAuthorPost(f.ctx, f.author, moderation.AuthorPostInput{
		ID:     post.ID,
		Title:  "My First Datalog",
		BodyMD: "Updated draft with snippet.",
	})
	if err != nil {
		t.Fatalf("author edit after changes_requested: %v", err)
	}
	sub, err = f.modSvc.SubmitPostForReview(f.ctx, f.author, post.ID)
	if err != nil {
		t.Fatalf("resubmit post: %v", err)
	}
	if err := f.modSvc.ApproveSubmission(f.ctx, f.moderator, sub.ID, "Looks clean"); err != nil {
		t.Fatalf("approve post: %v", err)
	}

	live, err := f.posts.GetByID(f.ctx, post.ID)
	if err != nil || live.Status != domain.PostStatusPublished || !live.ModeratorVerified {
		t.Fatalf("expected published + verified post, got err=%v post=%+v", err, live)
	}

	// Editing published post by ordinary author keeps live post untouched until approved!
	_, revSub, err := f.modSvc.SaveAuthorPost(f.ctx, f.author, moderation.AuthorPostInput{
		ID:     post.ID,
		Title:  "Pending Edited Title",
		BodyMD: "New staged body v2.",
	})
	if err != nil || revSub == nil || !revSub.IsRevision {
		t.Fatalf("expected pending revision on published edit, got err=%v rev=%+v", err, revSub)
	}
	stillLive, _ := f.posts.GetByID(f.ctx, post.ID)
	if stillLive.Title != "My First Datalog" {
		t.Fatalf("published post mutated prematurely before approval: %q", stillLive.Title)
	}
	_, diff := f.modSvc.BuildSubmissionPreview(revSub)
	if len(diff) == 0 {
		t.Fatal("expected non-empty line diff for staged revision")
	}

	// Approving the second submission reaches auto-trust threshold (2) -> author becomes maintainer!
	if err := f.modSvc.ApproveSubmission(f.ctx, f.moderator, revSub.ID, "LGTM v2"); err != nil {
		t.Fatalf("approve revision: %v", err)
	}
	updatedLive, _ := f.posts.GetByID(f.ctx, post.ID)
	if updatedLive.Title != "Pending Edited Title" {
		t.Fatalf("expected live title updated after revision approval, got %q", updatedLive.Title)
	}
	if !f.rbacSvc.Can(f.ctx, f.author, rbac.PermPostPublishDirect, nil) {
		t.Fatal("expected auto-trust promotion to grant post.publish_direct after threshold=2 approvals")
	}
}

func TestProjectLifecycleWithdrawBulkRejectAndReportsRevert(t *testing.T) {
	f := setupModerationFixture(t)

	// Author submits a project.
	proj, _, err := f.modSvc.SaveAuthorProject(f.ctx, f.author, moderation.AuthorProjectInput{
		Name:        "ModConstruct",
		Description: "Moderation reviewed project",
		StackTags:   []string{"go"},
		RepoURL:     "https://example.com/repo",
	})
	if err != nil {
		t.Fatalf("save author project: %v", err)
	}
	if pub, _ := f.constructs.ListPublic(f.ctx); len(pub) != 0 {
		t.Fatalf("unpublished draft project must not appear in ListPublic")
	}

	sub, err := f.modSvc.SubmitProjectForReview(f.ctx, f.author, proj.ID)
	if err != nil || sub == nil || sub.ID == 0 {
		t.Fatalf("submit project: err=%v sub=%+v", err, sub)
	}
	if err := f.modSvc.WithdrawProject(f.ctx, f.author, proj.ID); err != nil {
		t.Fatalf("withdraw project: %v", err)
	}
	// Resubmit & reject with empty reason rejected, valid reason works.
	sub, _ = f.modSvc.SubmitProjectForReview(f.ctx, f.author, proj.ID)
	if err := f.modSvc.RejectSubmission(f.ctx, f.moderator, sub.ID, ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty reject reason, got %v", err)
	}
	if _, err := f.modSvc.BulkDecide(f.ctx, f.moderator, []int64{sub.ID}, "approve", "Approved bulk"); err != nil {
		t.Fatalf("BulkDecide approve: %v", err)
	}
	if pub, _ := f.constructs.ListPublic(f.ctx); len(pub) != 1 || !pub[0].ModeratorVerified {
		t.Fatalf("expected 1 verified public construct, got %+v", pub)
	}

	// Author 2 creates a project, gets it approved, then editing as author2 stages a project revision.
	pOther, _, err := f.modSvc.SaveAuthorProject(f.ctx, f.otherAuth, moderation.AuthorProjectInput{
		Name: "OtherProject", Description: "Initial project", StackTags: []string{"go"},
	})
	if err != nil {
		t.Fatalf("otherAuth save project: %v", err)
	}
	subOther, _ := f.modSvc.SubmitProjectForReview(f.ctx, f.otherAuth, pOther.ID)
	_ = f.modSvc.ApproveSubmission(f.ctx, f.moderator, subOther.ID, "Approved")
	_, pRev, err := f.modSvc.SaveAuthorProject(f.ctx, f.otherAuth, moderation.AuthorProjectInput{
		ID: pOther.ID, Name: "OtherProject v2", Description: "Updated project", StackTags: []string{"go", "htmx"},
	})
	if err != nil || pRev == nil || !pRev.IsRevision {
		t.Fatalf("expected project revision when ordinary author edits published project, err=%v rev=%+v", err, pRev)
	}
	if err := f.modSvc.ApproveSubmission(f.ctx, f.moderator, pRev.ID, "Merged project rev"); err != nil {
		t.Fatalf("approve project revision: %v", err)
	}

	// File a complaint against the project + ingest external comment report event.
	rep, err := f.modSvc.CreateReport(f.ctx, f.reader, domain.ModTargetProject, proj.ID, "spam", "Looks suspicious")
	if err != nil {
		t.Fatalf("CreateReport: %v", err)
	}
	if err := f.modSvc.IngestExternalReport(f.ctx, eventbus.ReportEventPayload{
		TargetType:  domain.ModTargetComment,
		TargetID:    99,
		TargetLabel: "comment #99",
		ReporterID:  f.reader.ID,
		ReasonCode:  "abuse",
		Details:     "External comment report",
	}); err != nil {
		t.Fatalf("IngestExternalReport: %v", err)
	}

	// Moderator hides project via report action, then reverts it!
	actHide, err := f.modSvc.ApplyModerationAction(f.ctx, f.moderator, &rep.ID, domain.ModTargetProject, proj.ID, domain.ModActionHide, "Temporary review hide", 0)
	if err != nil {
		t.Fatalf("ApplyModerationAction hide: %v", err)
	}
	if pub, _ := f.constructs.ListPublic(f.ctx); len(pub) != 1 {
		t.Fatalf("hidden project must disappear from ListPublic (only pOther expected), got %d", len(pub))
	}
	if err := f.modSvc.RevertAction(f.ctx, f.moderator, actHide.ID, "Cleared after review"); err != nil {
		t.Fatalf("RevertAction hide: %v", err)
	}
	if pub, _ := f.constructs.ListPublic(f.ctx); len(pub) != 2 {
		t.Fatalf("reverted project must return to ListPublic, got %d", len(pub))
	}

	// Delete + revert restores construct completely.
	actDel, err := f.modSvc.ApplyModerationAction(f.ctx, f.moderator, nil, domain.ModTargetProject, proj.ID, domain.ModActionDelete, "Accidentally deleted", 0)
	if err != nil {
		t.Fatalf("ApplyModerationAction delete: %v", err)
	}
	if _, err := f.constructs.GetByID(f.ctx, proj.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted project should return ErrNotFound, got %v", err)
	}
	if err := f.modSvc.RevertAction(f.ctx, f.moderator, actDel.ID, "Restore deleted"); err != nil {
		t.Fatalf("RevertAction delete: %v", err)
	}
	if restored, err := f.constructs.GetByID(f.ctx, proj.ID); err != nil || restored.Slug != proj.Slug {
		t.Fatalf("expected restored project, got err=%v c=%+v", err, restored)
	}

	// Moderator cannot ban admin (requires role.manage).
	if _, err := f.modSvc.ApplyModerationAction(f.ctx, f.moderator, nil, domain.ModTargetUser, f.admin.ID, domain.ModActionBan, "Attempt", 0); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("moderator banning admin expected ErrForbidden, got %v", err)
	}

	// Mute blocks author submissions until reverted; ban updates status until reverted.
	actMute, err := f.modSvc.ApplyModerationAction(f.ctx, f.moderator, nil, domain.ModTargetUser, f.author.ID, domain.ModActionMute, "Cool down", 12)
	if err != nil {
		t.Fatalf("mute author: %v", err)
	}
	if _, _, err := f.modSvc.SaveAuthorPost(f.ctx, f.author, moderation.AuthorPostInput{Title: "WhileMuted", BodyMD: "x"}); !errors.Is(err, moderation.ErrMuted) {
		t.Fatalf("expected ErrMuted during active mute, got %v", err)
	}
	if err := f.modSvc.RevertAction(f.ctx, f.moderator, actMute.ID, "Unmuted"); err != nil {
		t.Fatalf("unmute revert: %v", err)
	}
	if _, _, err := f.modSvc.SaveAuthorPost(f.ctx, f.author, moderation.AuthorPostInput{Title: "AfterUnmute", BodyMD: "ok"}); err != nil {
		t.Fatalf("expected save to succeed after unmute, got %v", err)
	}

	actBan, err := f.modSvc.ApplyModerationAction(f.ctx, f.moderator, nil, domain.ModTargetUser, f.author.ID, domain.ModActionBan, "Serious abuse", 0)
	if err != nil {
		t.Fatalf("ban author: %v", err)
	}
	uBanned, _ := f.acctRepo.GetUserByID(f.ctx, f.author.ID)
	if uBanned.Status != domain.UserStatusBanned {
		t.Fatalf("expected banned user status, got %q", uBanned.Status)
	}
	if err := f.modSvc.RevertAction(f.ctx, f.moderator, actBan.ID, "Unbanned"); err != nil {
		t.Fatalf("revert ban: %v", err)
	}
	uUnbanned, _ := f.acctRepo.GetUserByID(f.ctx, f.author.ID)
	if uUnbanned.Status != domain.UserStatusActive {
		t.Fatalf("expected active status after ban revert, got %q", uUnbanned.Status)
	}

	// Verify listings, previews, post hide/delete+restore, warn, dismiss, withdraw post, and disabled service checks.
	onPubCount := 0
	f.modSvc.SetOnPublish(func(context.Context, *domain.Post) { onPubCount++ })

	p2, _, err := f.modSvc.SaveAuthorPost(f.ctx, f.admin, moderation.AuthorPostInput{
		Title: "Draft Withdrawable", BodyMD: "Body text here", PublishDirect: true,
	})
	if err != nil || onPubCount != 1 {
		t.Fatalf("expected direct post publish by admin with hook, err=%v onPubCount=%d", err, onPubCount)
	}
	pAuthor2, _, err := f.modSvc.SaveAuthorPost(f.ctx, f.author, moderation.AuthorPostInput{
		Title: "Author Withdraw Test", BodyMD: "Body text here",
	})
	if err != nil {
		t.Fatalf("author save draft: %v", err)
	}
	_, _ = f.modSvc.SubmitPostForReview(f.ctx, f.author, pAuthor2.ID)
	if err := f.modSvc.WithdrawPost(f.ctx, f.author, pAuthor2.ID); err != nil {
		t.Fatalf("WithdrawPost: %v", err)
	}

	if err := f.modSvc.CheckPostPreviewAccess(f.ctx, f.author, pAuthor2); err != nil {
		t.Fatalf("author preview access: %v", err)
	}
	if err := f.modSvc.CheckPostPreviewAccess(f.ctx, f.otherAuth, pAuthor2); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected IDOR ErrNotFound on foreign post preview, got %v", err)
	}
	if err := f.modSvc.CheckProjectPreviewAccess(f.ctx, f.moderator, proj); err != nil {
		t.Fatalf("moderator project preview access: %v", err)
	}
	if err := f.modSvc.CheckProjectPreviewAccess(f.ctx, f.otherAuth, proj); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected IDOR ErrNotFound on foreign project preview, got %v", err)
	}

	// Cover draft project update, post rejection, GetSubmission, bulk reject, and report on comment + project warn.
	if _, _, err := f.modSvc.SaveAuthorProject(f.ctx, f.author, moderation.AuthorProjectInput{
		ID: proj.ID, Name: "ModConstruct Updated", Description: "Direct update by admin? No, stage rev", StackTags: []string{"go"},
	}); err != nil {
		t.Fatalf("stage project update: %v", err)
	}
	rejSub, err := f.modSvc.SubmitPostForReview(f.ctx, f.author, pAuthor2.ID)
	if err != nil {
		t.Fatalf("submit pAuthor2: %v", err)
	}
	if loadedSub, err := f.modSvc.GetSubmission(f.ctx, rejSub.ID); err != nil || loadedSub.ID != rejSub.ID {
		t.Fatalf("GetSubmission failed: err=%v sub=%+v", err, loadedSub)
	}
	if err := f.modSvc.RejectSubmission(f.ctx, f.moderator, rejSub.ID, "Off topic"); err != nil {
		t.Fatalf("RejectSubmission valid failed: %v", err)
	}
	rejSub2, _ := f.modSvc.SubmitPostForReview(f.ctx, f.author, pAuthor2.ID)
	if _, err := f.modSvc.BulkDecide(f.ctx, f.moderator, []int64{rejSub2.ID}, "reject", "Bulk reject reason"); err != nil {
		t.Fatalf("BulkDecide reject failed: %v", err)
	}
	if _, err := f.modSvc.CreateReport(f.ctx, f.reader, domain.ModTargetComment, 777, "spam", "Spam comment"); err != nil {
		t.Fatalf("CreateReport comment failed: %v", err)
	}
	if _, err := f.modSvc.ApplyModerationAction(f.ctx, f.moderator, nil, domain.ModTargetProject, proj.ID, domain.ModActionWarn, "Update docs URL", 0); err != nil {
		t.Fatalf("warn project owner failed: %v", err)
	}

	// Hide + revert post, Delete + revert post, Warn author + Dismiss report.
	postRep, err := f.modSvc.CreateReport(f.ctx, f.reader, domain.ModTargetPost, p2.ID, "misinfo", "Needs check")
	if err != nil {
		t.Fatalf("CreateReport post: %v", err)
	}
	actPostHide, err := f.modSvc.ApplyModerationAction(f.ctx, f.moderator, &postRep.ID, domain.ModTargetPost, p2.ID, domain.ModActionHide, "Hide temporarily", 0)
	if err != nil {
		t.Fatalf("hide post: %v", err)
	}
	_ = f.modSvc.RevertAction(f.ctx, f.moderator, actPostHide.ID, "Restore post")
	actPostDel, err := f.modSvc.ApplyModerationAction(f.ctx, f.moderator, nil, domain.ModTargetPost, p2.ID, domain.ModActionDelete, "Delete post", 0)
	if err != nil {
		t.Fatalf("delete post: %v", err)
	}
	if err := f.modSvc.RevertAction(f.ctx, f.moderator, actPostDel.ID, "Restore deleted post"); err != nil {
		t.Fatalf("revert post delete: %v", err)
	}
	if _, err := f.modSvc.ApplyModerationAction(f.ctx, f.moderator, nil, domain.ModTargetPost, p2.ID, domain.ModActionWarn, "Keep tone neutral", 0); err != nil {
		t.Fatalf("warn post author: %v", err)
	}
	if warns, err := f.modSvc.ListActiveWarningsForUser(f.ctx, f.author.ID); err != nil || len(warns) == 0 {
		t.Fatalf("expected active warning, err=%v len=%d", err, len(warns))
	}
	rep2, _ := f.modSvc.CreateReport(f.ctx, f.reader, domain.ModTargetUser, f.author.ID, "other", "Dismissable")
	if err := f.modSvc.DismissReport(f.ctx, f.moderator, rep2.ID, "Not actionable"); err != nil {
		t.Fatalf("DismissReport: %v", err)
	}

	if myPosts, err := f.modSvc.ListMyPosts(f.ctx, f.author); err != nil || len(myPosts) == 0 {
		t.Fatalf("ListMyPosts failed: err=%v len=%d", err, len(myPosts))
	}
	if myProjs, err := f.modSvc.ListMyProjects(f.ctx, f.author); err != nil || len(myProjs) == 0 {
		t.Fatalf("ListMyProjects failed: err=%v len=%d", err, len(myProjs))
	}
	if mySubs, err := f.modSvc.ListMySubmissions(f.ctx, f.author); err != nil || len(mySubs) == 0 {
		t.Fatalf("ListMySubmissions failed: err=%v len=%d", err, len(mySubs))
	}
	if qSubs, err := f.modSvc.ListSubmissions(f.ctx, f.moderator, domain.ModerationSubmissionFilter{}); err != nil || len(qSubs) == 0 {
		t.Fatalf("ListSubmissions failed: err=%v len=%d", err, len(qSubs))
	}
	if qReps, err := f.modSvc.ListReports(f.ctx, f.moderator, domain.ModerationReportFilter{}); err != nil || len(qReps) == 0 {
		t.Fatalf("ListReports failed: err=%v len=%d", err, len(qReps))
	}
	if qActs, err := f.modSvc.ListActions(f.ctx, f.moderator, 20); err != nil || len(qActs) == 0 {
		t.Fatalf("ListActions failed: err=%v len=%d", err, len(qActs))
	}
	if norm := moderation.NormalizeLang("RU", "en"); norm != "ru" {
		t.Fatalf("NormalizeLang expected ru, got %q", norm)
	}

	// Disabled service returns ErrNotFound cleanly.
	disabledSvc := moderation.NewService(f.modRepo, f.posts, f.constructs, nil, f.acctRepo, f.rbacSvc, f.rbacSvc, f.settings, f.audit, f.bus, func() bool { return false })
	if _, _, err := disabledSvc.SaveAuthorPost(f.ctx, f.author, moderation.AuthorPostInput{Title: "X"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled SaveAuthorPost expected ErrNotFound, got %v", err)
	}
	if _, err := disabledSvc.SubmitPostForReview(f.ctx, f.author, pAuthor2.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled SubmitPostForReview expected ErrNotFound, got %v", err)
	}
	if _, _, err := disabledSvc.SaveAuthorProject(f.ctx, f.author, moderation.AuthorProjectInput{Name: "X"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled SaveAuthorProject expected ErrNotFound, got %v", err)
	}
	if err := disabledSvc.ApproveSubmission(f.ctx, f.moderator, rejSub.ID, ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled ApproveSubmission expected ErrNotFound, got %v", err)
	}
	if err := disabledSvc.DismissReport(f.ctx, f.moderator, rep2.ID, ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled DismissReport expected ErrNotFound, got %v", err)
	}
	if _, err := disabledSvc.ApplyModerationAction(f.ctx, f.moderator, nil, domain.ModTargetPost, p2.ID, domain.ModActionHide, "x", 0); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled ApplyModerationAction expected ErrNotFound, got %v", err)
	}
	if err := disabledSvc.RevertAction(f.ctx, f.moderator, actPostHide.ID, "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled RevertAction expected ErrNotFound, got %v", err)
	}
	if disabledSvc.CountPending(f.ctx) != 0 {
		t.Fatal("disabled CountPending expected 0")
	}

	// Draft project update + RequestChanges + RejectSubmission on project + direct project publish by admin.
	pDraft, _, err := f.modSvc.SaveAuthorProject(f.ctx, f.author, moderation.AuthorProjectInput{
		Name: "DraftProj", Description: "v1",
	})
	if err != nil {
		t.Fatalf("create draft project: %v", err)
	}
	if _, _, err := f.modSvc.SaveAuthorProject(f.ctx, f.author, moderation.AuthorProjectInput{
		ID: pDraft.ID, Name: "DraftProj v2", Description: "v2", PublishDirect: false,
	}); err != nil {
		t.Fatalf("update draft project: %v", err)
	}
	subProjDraft, err := f.modSvc.SubmitProjectForReview(f.ctx, f.author, pDraft.ID)
	if err != nil {
		t.Fatalf("submit draft project: %v", err)
	}
	if err := f.modSvc.RequestChanges(f.ctx, f.moderator, subProjDraft.ID, "Needs license"); err != nil {
		t.Fatalf("request changes project: %v", err)
	}
	subProjDraft2, _ := f.modSvc.SubmitProjectForReview(f.ctx, f.author, pDraft.ID)
	if err := f.modSvc.RejectSubmission(f.ctx, f.moderator, subProjDraft2.ID, "Duplicate project"); err != nil {
		t.Fatalf("reject project: %v", err)
	}
	if _, _, err := f.modSvc.SaveAuthorProject(f.ctx, f.admin, moderation.AuthorProjectInput{
		Name: "AdminDirectProj", Description: "Direct", PublishDirect: true,
	}); err != nil {
		t.Fatalf("admin direct publish project: %v", err)
	}

	// Cover conflict double-revert, invalid report inputs, and external report edge cases.
	if err := f.modSvc.RevertAction(f.ctx, f.moderator, actPostHide.ID, "again"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on double revert, got %v", err)
	}
	if _, err := f.modSvc.CreateReport(f.ctx, f.reader, domain.ModTargetPost, p2.ID, "bogus-reason", "x"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on bad report reason, got %v", err)
	}
	if _, err := f.modSvc.CreateReport(f.ctx, nil, domain.ModTargetPost, p2.ID, "spam", "x"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on nil reporter, got %v", err)
	}
	if err := f.modSvc.IngestExternalReport(f.ctx, eventbus.ReportEventPayload{TargetType: domain.ModTargetComment, TargetID: 5, ReasonCode: "unknown"}); err != nil {
		t.Fatalf("expected nil on fallback reason IngestExternalReport, got %v", err)
	}
	if err := f.modSvc.IngestExternalReport(f.ctx, eventbus.ReportEventPayload{TargetType: "bad", TargetID: 5}); err != nil {
		t.Fatalf("expected nil on unknown target IngestExternalReport, got %v", err)
	}
}
