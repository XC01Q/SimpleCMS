package reactions_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/simplecms/simplecms/internal/cms"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	accountsmod "github.com/simplecms/simplecms/internal/modules/accounts"
	commentsmod "github.com/simplecms/simplecms/internal/modules/comments"
	rbacmod "github.com/simplecms/simplecms/internal/modules/rbac"
	reactionsmod "github.com/simplecms/simplecms/internal/modules/reactions"
	"github.com/simplecms/simplecms/internal/reactions"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func TestReactionsAtomicIdempotentConcurrencyBookmarksAndSubscriptions(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	_ = db.MigrateModule(ctx, "rbac", (&rbacmod.Module{}).Migrations())
	_ = db.MigrateModule(ctx, "accounts", (&accountsmod.Module{}).Migrations())
	_ = db.MigrateModule(ctx, "comments", commentsmod.MigrationsFS())
	if err := db.MigrateModule(ctx, "reactions", reactionsmod.MigrationsFS()); err != nil {
		t.Fatalf("reactions migrate: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()
	settings := sqlite.NewSettingsRepo(db)
	acctRepo := sqlite.NewAccountsRepo(db)
	postRepo := sqlite.NewPostRepo(db)
	postSvc := cms.NewPostService(postRepo, cms.NewMarkdownRenderer())
	constructRepo := sqlite.NewConstructRepo(db)
	commentsRepo := sqlite.NewCommentsRepo(db)
	rxRepo := sqlite.NewReactionsRepo(db)

	svc := reactions.NewService(rxRepo, postRepo, constructRepo, commentsRepo, acctRepo, settings, bus, func() bool { return true })

	var users []*domain.User
	for i := 0; i < 12; i++ {
		u := &domain.User{Username: "u" + string(rune('a'+i)), PasswordHash: "x", Role: "reader", Status: domain.UserStatusActive}
		if err := acctRepo.CreateAccount(ctx, u); err != nil {
			t.Fatalf("create user %d: %v", i, err)
		}
		users = append(users, u)
	}

	p := &domain.Post{Slug: "rx-post", Title: "RxPost", BodyMD: "Body", Status: domain.PostStatusPublished, AuthorID: users[0].ID}
	if err := postSvc.Create(ctx, p); err != nil {
		t.Fatalf("create post: %v", err)
	}

	// Guest cannot vote/bookmark/subscribe.
	if _, err := svc.ToggleReaction(ctx, nil, domain.ModTargetPost, p.ID, domain.ReactionLike); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("guest ToggleReaction expected ErrUnauthorized, got %v", err)
	}
	if _, err := svc.ToggleBookmark(ctx, nil, domain.ModTargetPost, p.ID); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("guest ToggleBookmark expected ErrUnauthorized, got %v", err)
	}
	if _, err := svc.ToggleSubscription(ctx, nil, "author", users[0].ID); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("guest ToggleSubscription expected ErrUnauthorized, got %v", err)
	}

	// Dislike blocked unless enabled; enabled when reactions_enable_dislike=true.
	if _, err := svc.ToggleReaction(ctx, users[1], domain.ModTargetPost, p.ID, domain.ReactionDislike); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("dislike when disabled expected ErrValidation, got %v", err)
	}
	_ = settings.Set(ctx, reactions.SettingEnableDislike, "true")

	// Toggle on, switch kind, toggle off -> counter always accurate (one vote per user).
	sum, err := svc.ToggleReaction(ctx, users[1], domain.ModTargetPost, p.ID, domain.ReactionLike)
	if err != nil || sum.Total != 1 || sum.Counts[domain.ReactionLike] != 1 || sum.UserKind != domain.ReactionLike {
		t.Fatalf("first like failed: err=%v sum=%+v", err, sum)
	}
	sum, err = svc.ToggleReaction(ctx, users[1], domain.ModTargetPost, p.ID, domain.ReactionFire)
	if err != nil || sum.Total != 1 || sum.Counts[domain.ReactionLike] != 0 || sum.Counts[domain.ReactionFire] != 1 {
		t.Fatalf("switch kind failed: err=%v sum=%+v", err, sum)
	}
	sum, err = svc.ToggleReaction(ctx, users[1], domain.ModTargetPost, p.ID, domain.ReactionFire)
	if err != nil || sum.Total != 0 || sum.UserKind != "" {
		t.Fatalf("toggle off failed: err=%v sum=%+v", err, sum)
	}

	// Concurrent hammer from 10 distinct users + repeated toggles on same target.
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, _ = svc.ToggleReaction(ctx, users[idx], domain.ModTargetPost, p.ID, domain.ReactionHeart)
			_, _ = svc.ToggleReaction(ctx, users[idx], domain.ModTargetPost, p.ID, domain.ReactionRocket)
		}(i)
	}
	wg.Wait()

	finalSum, err := svc.GetSummary(ctx, domain.ModTargetPost, p.ID, users[0].ID)
	if err != nil || finalSum.Total != 10 || finalSum.Counts[domain.ReactionRocket] != 10 || finalSum.Counts[domain.ReactionHeart] != 0 {
		t.Fatalf("concurrent atomic counter mismatch: err=%v sum=%+v", err, finalSum)
	}

	// Bookmarks + Subscriptions + ExportJSON.
	saved, err := svc.ToggleBookmark(ctx, users[1], domain.ModTargetPost, p.ID)
	if err != nil || !saved || !svc.IsBookmarked(ctx, users[1].ID, domain.ModTargetPost, p.ID) {
		t.Fatalf("bookmark save failed: saved=%v err=%v", saved, err)
	}
	if bms, err := svc.ListBookmarks(ctx, users[1].ID); err != nil || len(bms) != 1 || bms[0].Slug != p.Slug {
		t.Fatalf("ListBookmarks failed: err=%v bms=%+v", err, bms)
	}
	subOn, err := svc.ToggleSubscription(ctx, users[2], "author", users[0].ID)
	if err != nil || !subOn || !svc.IsSubscribed(ctx, users[2].ID, "author", users[0].ID) {
		t.Fatalf("subscription failed: subOn=%v err=%v", subOn, err)
	}
	if subs, err := svc.ListSubscriptions(ctx, users[2].ID); err != nil || len(subs) != 1 {
		t.Fatalf("ListSubscriptions failed: err=%v subs=%+v", err, subs)
	}
	if subsIds, err := svc.ListSubscribers(ctx, "author", users[0].ID); err != nil || len(subsIds) != 1 || subsIds[0] != users[2].ID {
		t.Fatalf("ListSubscribers failed: err=%v ids=%+v", err, subsIds)
	}
	if raw, err := svc.ExportJSON(ctx); err != nil || len(raw) == 0 {
		t.Fatalf("ExportJSON failed: err=%v", err)
	}
	if sym := reactions.EmojiFor(domain.ReactionRocket); sym != "🚀" {
		t.Fatalf("unexpected emoji: %q", sym)
	}
	if sym := reactions.EmojiFor("unknown-emoji"); sym != "★" {
		t.Fatalf("unexpected fallback emoji: %q", sym)
	}

	// Custom allowed kinds setting, project & comment target resolution, and disabled module error paths.
	_ = settings.SetMany(ctx, map[string]string{
		reactions.SettingAllowedKinds:  "like, fire, bogus",
		reactions.SettingEnableDislike: "false",
	})
	cfg := svc.LoadConfig(ctx)
	if len(cfg.AllowedKinds) != 2 || cfg.EnableDislike {
		t.Fatalf("unexpected custom LoadConfig: %+v", cfg)
	}
	proj := &domain.Construct{Slug: "rx-proj", Name: "RxProj", Description: "d", PublishStatus: domain.PublishStatusPublished, AuthorID: users[0].ID}
	if err := constructRepo.Create(ctx, proj); err != nil {
		t.Fatalf("create project: %v", err)
	}
	if sumProj, err := svc.ToggleReaction(ctx, users[1], domain.ModTargetProject, proj.ID, domain.ReactionLike); err != nil || sumProj.Total != 1 {
		t.Fatalf("project reaction failed: err=%v sum=%+v", err, sumProj)
	}
	cm := &domain.Comment{TargetType: domain.ModTargetPost, TargetID: p.ID, AuthorID: &users[0].ID, BodyMD: "hi", BodyHTML: "<p>hi</p>", Status: domain.CommentStatusPublished}
	if err := commentsRepo.Create(ctx, cm); err != nil {
		t.Fatalf("create comment: %v", err)
	}
	if sumCm, err := svc.ToggleReaction(ctx, users[2], domain.ModTargetComment, cm.ID, domain.ReactionFire); err != nil || sumCm.Total != 1 {
		t.Fatalf("comment reaction failed: err=%v sum=%+v", err, sumCm)
	}
	if _, err := svc.ToggleReaction(ctx, users[1], "bad-type", 1, domain.ReactionLike); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("bad target type expected ErrValidation, got %v", err)
	}

	offSvc := reactions.NewService(rxRepo, postRepo, constructRepo, commentsRepo, acctRepo, settings, bus, func() bool { return false })
	if _, err := offSvc.ToggleReaction(ctx, users[1], domain.ModTargetPost, p.ID, domain.ReactionLike); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled ToggleReaction expected ErrNotFound, got %v", err)
	}
	if _, err := offSvc.ToggleBookmark(ctx, users[1], domain.ModTargetPost, p.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled ToggleBookmark expected ErrNotFound, got %v", err)
	}
	if _, err := offSvc.ToggleSubscription(ctx, users[1], "author", users[0].ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled ToggleSubscription expected ErrNotFound, got %v", err)
	}
	if _, err := offSvc.GetSummary(ctx, domain.ModTargetPost, p.ID, 0); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled GetSummary expected ErrNotFound, got %v", err)
	}
}
