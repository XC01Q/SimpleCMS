package notifications_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/i18n"
	accountsmod "github.com/simplecms/simplecms/internal/modules/accounts"
	notificationsmod "github.com/simplecms/simplecms/internal/modules/notifications"
	rbacmod "github.com/simplecms/simplecms/internal/modules/rbac"
	"github.com/simplecms/simplecms/internal/notifications"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
)

func TestNotificationsAggregationRetentionPrefsSSEScopeAndSafeEmail(t *testing.T) {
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
	if err := db.MigrateModule(ctx, "notifications", notificationsmod.MigrationsFS()); err != nil {
		t.Fatalf("notifications migrate: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()
	settings := sqlite.NewSettingsRepo(db)
	acctRepo := sqlite.NewAccountsRepo(db)
	postRepo := sqlite.NewPostRepo(db)
	notifRepo := sqlite.NewNotificationsRepo(db)
	vault, _ := security.NewVault("notifications-test-secret-key-012345")

	subMap := map[int64][]int64{}
	svc := notifications.NewService(
		notifRepo,
		acctRepo,
		postRepo,
		settings,
		vault,
		bus,
		func(_ context.Context, targetType string, targetID int64) ([]int64, error) {
			if targetType == "author" {
				return subMap[targetID], nil
			}
			return nil, nil
		},
		"https://community.example.com",
		"/_secret-admin",
		func() bool { return true },
	)

	createUser := func(name string) *domain.User {
		u := &domain.User{Username: name, PasswordHash: "x", Role: "reader", Status: domain.UserStatusActive, Lang: "en"}
		if err := acctRepo.CreateAccount(ctx, u); err != nil {
			t.Fatalf("create user %s: %v", name, err)
		}
		return u
	}
	author := createUser("authoru")
	u1 := createUser("reader1")
	u2 := createUser("reader2")
	u3 := createUser("reader3")
	subMap[author.ID] = []int64{u1.ID}

	// Subscribe to SSE notification topic for author.
	sseCh, unsub := bus.Subscribe("notif:user:1", 16)
	defer unsub()

	// 1. Reaction notifications aggregate ("and N more") when unread.
	svc.HandleReactionAdded(ctx, eventbus.ReactionEventPayload{
		TargetType: domain.ModTargetPost, TargetID: 10, Kind: domain.ReactionLike,
		ActorID: u1.ID, ActorName: u1.Username, TargetOwnerID: author.ID, Delta: 1, TargetTitle: "Guide", TargetURL: "/datalogs/guide",
	})
	svc.HandleReactionAdded(ctx, eventbus.ReactionEventPayload{
		TargetType: domain.ModTargetPost, TargetID: 10, Kind: domain.ReactionLike,
		ActorID: u2.ID, ActorName: u2.Username, TargetOwnerID: author.ID, Delta: 1, TargetTitle: "Guide", TargetURL: "/datalogs/guide",
	})
	svc.HandleReactionAdded(ctx, eventbus.ReactionEventPayload{
		TargetType: domain.ModTargetPost, TargetID: 10, Kind: domain.ReactionLike,
		ActorID: u3.ID, ActorName: u3.Username, TargetOwnerID: author.ID, Delta: 1, TargetTitle: "Guide", TargetURL: "/datalogs/guide",
	})

	list, err := svc.ListForUser(ctx, author.ID, 20)
	if err != nil || len(list) != 1 || list[0].ExtraCount != 2 {
		t.Fatalf("expected 1 aggregated reaction notification with ExtraCount=2, err=%v list=%+v", err, list)
	}
	if actorTxt := notifications.FormatActorText("en", list[0]); !strings.Contains(actorTxt, "reader1") || !strings.Contains(actorTxt, "2") {
		t.Fatalf("unexpected FormatActorText: %q", actorTxt)
	}
	if svc.CountUnread(ctx, author.ID) != 1 {
		t.Fatalf("expected unread=1, got %d", svc.CountUnread(ctx, author.ID))
	}

	// SSE received notifications.
	select {
	case ev := <-sseCh:
		if ev.Type != eventbus.EventNotificationCreated {
			t.Fatalf("unexpected SSE event type: %q", ev.Type)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("expected SSE event on notif:user:1")
	}

	// 2. Comment reply, moderation decision, and subscribed-author new post notifications.
	svc.HandleCommentCreated(ctx, eventbus.CommentEventPayload{
		CommentID: 1, PostID: 10, TargetType: domain.ModTargetPost, TargetID: 10,
		ParentAuthorID: u2.ID, TargetAuthorID: author.ID, TargetSlug: "guide", TargetTitle: "Guide",
		AuthorID: u1.ID, AuthorName: u1.Username, Status: domain.CommentStatusPublished, Excerpt: "Nice!",
	})
	if svc.CountUnread(ctx, u2.ID) != 1 || svc.CountUnread(ctx, author.ID) != 2 {
		t.Fatalf("expected u2 unread=1 and author unread=2, got u2=%d author=%d", svc.CountUnread(ctx, u2.ID), svc.CountUnread(ctx, author.ID))
	}

	svc.HandleModerationDecision(ctx, eventbus.ModerationEventPayload{
		TargetType: domain.ModTargetPost, TargetID: 10, AuthorID: author.ID, ReviewerID: u3.ID,
		Status: domain.ModStatusApproved, Slug: "guide", Title: "Guide", Comment: "LGTM",
	})
	svc.HandlePostPublished(ctx, eventbus.PostEventPayload{
		PostID: 10, AuthorID: author.ID, Slug: "guide", Title: "Guide", Status: string(domain.PostStatusPublished),
	})
	if svc.CountUnread(ctx, u1.ID) != 1 {
		t.Fatalf("expected subscriber u1 unread=1, got %d", svc.CountUnread(ctx, u1.ID))
	}

	// 3. MarkRead & MarkAllRead & SavePrefs.
	if err := svc.MarkRead(ctx, author.ID, list[0].ID); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	if err := svc.MarkAllRead(ctx, author.ID); err != nil || svc.CountUnread(ctx, author.ID) != 0 {
		t.Fatalf("MarkAllRead failed: err=%v unread=%d", err, svc.CountUnread(ctx, author.ID))
	}
	if err := svc.SavePrefs(ctx, domain.NotificationPrefs{
		UserID: author.ID, InAppEnabled: true, EmailEnabled: false, NotifyReplies: false, NotifyModeration: true, NotifyNewPosts: true, NotifyReactions: false,
	}); err != nil {
		t.Fatalf("SavePrefs: %v", err)
	}
	// Disabled reply pref skips notification cleanly.
	svc.HandleCommentCreated(ctx, eventbus.CommentEventPayload{
		CommentID: 2, PostID: 10, TargetType: domain.ModTargetPost, TargetID: 10,
		TargetAuthorID: author.ID, TargetSlug: "guide", TargetTitle: "Guide", AuthorID: u2.ID, AuthorName: u2.Username, Status: domain.CommentStatusPublished,
	})
	if svc.CountUnread(ctx, author.ID) != 0 {
		t.Fatalf("expected disabled NotifyReplies to keep unread=0, got %d", svc.CountUnread(ctx, author.ID))
	}

	// 4. Retention cap pruning.
	_ = settings.Set(ctx, notifications.SettingMaxPerUser, "10")
	for i := 0; i < 15; i++ {
		svc.HandleModerationDecision(ctx, eventbus.ModerationEventPayload{
			TargetType: domain.ModTargetPost, TargetID: int64(100 + i), AuthorID: author.ID, ReviewerID: u3.ID,
			Status: domain.ModStatusApproved, Slug: "guide", Title: "Item",
		})
	}
	capped, _ := svc.ListForUser(ctx, author.ID, 50)
	if len(capped) > 10 {
		t.Fatalf("expected retention cap <= 10, got %d", len(capped))
	}

	// 5. Email safety checks: reject loopback/private hosts & internal admin URLs across all 7 languages.
	for _, internalHost := range []string{"http://127.0.0.1:8080", "http://localhost:8080", "http://192.168.1.10", "http://10.0.0.5", "http://simplecms.internal"} {
		if got := notifications.SafePublicBaseURL(internalHost); got != "" {
			t.Fatalf("SafePublicBaseURL leaked internal host %q -> %q", internalHost, got)
		}
	}
	if got := notifications.SafePublicTargetPath("/_secret-admin/moderation", "/_secret-admin"); got != "" {
		t.Fatalf("SafePublicTargetPath leaked adminPath -> %q", got)
	}
	for _, opt := range i18n.SupportedLanguages {
		subj, body := notifications.BuildLocalizedEmail(opt.Code, "NodeX", "http://127.0.0.1:8080", "/_secret-admin", domain.Notification{
			Kind:      domain.NotifKindModeration,
			Title:     "Post Approved",
			Body:      "Published cleanly",
			TargetURL: "/datalogs/guide",
		})
		if subj == "" || strings.Contains(body, "127.0.0.1") || strings.Contains(body, "_secret-admin") {
			t.Fatalf("email for %s leaked internal address or failed: subj=%q body=%q", opt.Code, subj, body)
		}
	}

	// SMTP config with loopback host is refused safely.
	_ = settings.SetMany(ctx, map[string]string{
		"smtp_enabled": "true",
		"smtp_host":    "127.0.0.1",
		"smtp_from":    "noreply@example.com",
	})
	if svc.IsExternalSMTPReady(ctx) {
		t.Fatal("expected loopback SMTP host to fail IsExternalSMTPReady")
	}
}

func TestNotificationsDisabledSMTPAndEdgeBranches(t *testing.T) {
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
	if err := db.MigrateModule(ctx, "notifications", notificationsmod.MigrationsFS()); err != nil {
		t.Fatalf("notifications migrate: %v", err)
	}

	bus := eventbus.New()
	defer bus.Close()
	settings := sqlite.NewSettingsRepo(db)
	acctRepo := sqlite.NewAccountsRepo(db)
	postRepo := sqlite.NewPostRepo(db)
	notifRepo := sqlite.NewNotificationsRepo(db)
	vault, _ := security.NewVault("notifications-edge-secret-key-0123")

	enabled := false
	svc := notifications.NewService(notifRepo, acctRepo, postRepo, settings, vault, bus, nil, "https://example.com", "/_adm", func() bool {
		return enabled
	})

	// Disabled state returns safe zero values / ErrNotFound.
	if svc.CountUnread(ctx, 1) != 0 {
		t.Fatal("expected 0 unread when disabled")
	}
	if _, err := svc.ListForUser(ctx, 1, 10); err == nil {
		t.Fatal("expected error when disabled")
	}
	if err := svc.MarkRead(ctx, 1, 1); err == nil {
		t.Fatal("expected MarkRead error when disabled")
	}
	if err := svc.MarkAllRead(ctx, 1); err == nil {
		t.Fatal("expected MarkAllRead error when disabled")
	}
	if _, err := svc.GetPrefs(ctx, 1); err == nil {
		t.Fatal("expected GetPrefs error when disabled")
	}
	if err := svc.SavePrefs(ctx, domain.NotificationPrefs{UserID: 1}); err == nil {
		t.Fatal("expected SavePrefs error when disabled")
	}
	svc.HandleCommentCreated(ctx, eventbus.CommentEventPayload{Status: domain.CommentStatusPublished, TargetAuthorID: 1})
	svc.HandleModerationDecision(ctx, eventbus.ModerationEventPayload{AuthorID: 1, ReviewerID: 2})
	svc.HandlePostPublished(ctx, eventbus.PostEventPayload{AuthorID: 1, Status: string(domain.PostStatusPublished)})
	svc.HandleReactionAdded(ctx, eventbus.ReactionEventPayload{Delta: 1, TargetOwnerID: 1, ActorID: 2})

	enabled = true
	if _, err := svc.GetPrefs(ctx, 1); err != nil {
		t.Fatalf("GetPrefs enabled: %v", err)
	}

	createUser := func(name, email string) *domain.User {
		enc, _ := vault.Encrypt(email)
		u := &domain.User{Username: name, PasswordHash: "x", Role: "reader", Status: domain.UserStatusActive, Lang: "ru", EmailEnc: enc}
		if err := acctRepo.CreateAccount(ctx, u); err != nil {
			t.Fatalf("create user %s: %v", name, err)
		}
		return u
	}
	u3 := createUser("sub3", "sub3@example.com")
	u4 := createUser("sub4", "sub4@example.com")
	author5 := createUser("author5", "author5@example.com")

	// Wire SetSubscribersResolver for post-level comment subscribers & author subscribers.
	svc.SetSubscribersResolver(func(_ context.Context, targetType string, targetID int64) ([]int64, error) {
		if targetType == domain.ModTargetPost && targetID == 77 {
			return []int64{u3.ID, u4.ID}, nil
		}
		if targetType == "author" && targetID == author5.ID {
			return []int64{u3.ID, author5.ID}, nil
		}
		return nil, nil
	})

	// Post subscriber comment notification & project target URL.
	svc.HandleCommentCreated(ctx, eventbus.CommentEventPayload{
		TargetType: domain.ModTargetPost, TargetID: 77, TargetSlug: "post-77", TargetTitle: "P77",
		AuthorID: author5.ID, AuthorName: "", Status: domain.CommentStatusPublished, Excerpt: "Hi",
	})
	svc.HandleCommentCreated(ctx, eventbus.CommentEventPayload{
		TargetType: domain.ModTargetProject, TargetID: 88, TargetTitle: "Proj",
		TargetAuthorID: u4.ID, AuthorID: author5.ID, AuthorName: "tester", Status: domain.CommentStatusPublished,
	})
	if svc.CountUnread(ctx, u3.ID) == 0 || svc.CountUnread(ctx, u4.ID) == 0 {
		t.Fatalf("expected post subscribers u3/u4 notified, u3=%d u4=%d", svc.CountUnread(ctx, u3.ID), svc.CountUnread(ctx, u4.ID))
	}
	svc.HandlePostPublished(ctx, eventbus.PostEventPayload{
		PostID: 77, AuthorID: author5.ID, Slug: "post-77", Title: "P77", Status: string(domain.PostStatusPublished),
	})

	// External SMTP config parsing & trySendEmail execution path (short timeout stops actual TCP dial fast).
	passEnc, _ := vault.Encrypt("relay-pass")
	_ = settings.SetMany(ctx, map[string]string{
		"site_name":           "DemoNode",
		"site_domain":         "https://demo.example.com",
		"smtp_enabled":        "true",
		"smtp_host":           "smtp.example.com",
		"smtp_port":           "587",
		"smtp_user":           "bot",
		"smtp_pass_enc":       passEnc,
		"smtp_from":           "noreply@example.com",
		"notif.email_enabled": "true",
	})
	if !svc.IsExternalSMTPReady(ctx) {
		t.Fatal("expected external SMTP config to pass validation")
	}
	_ = svc.SavePrefs(ctx, domain.NotificationPrefs{
		UserID: u3.ID, InAppEnabled: true, EmailEnabled: true,
		NotifyReplies: true, NotifyModeration: true, NotifyNewPosts: true, NotifyReactions: true,
	})
	dialCtx, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	svc.HandleReactionAdded(dialCtx, eventbus.ReactionEventPayload{
		TargetType: domain.ModTargetPost, TargetID: 77, Kind: domain.ReactionFire,
		ActorID: author5.ID, ActorName: "", TargetOwnerID: u3.ID, Delta: 1, TargetTitle: "P77", TargetURL: "/datalogs/post-77",
	})

	// Helper formatting & URL sanitization edge cases.
	if got := notifications.FormatActorText("en", domain.Notification{Title: "System Notice"}); got != "System Notice" {
		t.Fatalf("unexpected FormatActorText empty actor: %q", got)
	}
	if got := notifications.FormatActorText("en", domain.Notification{ActorName: "alice", ExtraCount: 0}); got != "@alice" {
		t.Fatalf("unexpected FormatActorText single actor: %q", got)
	}
	if got := notifications.SafePublicTargetPath("//evil.example.com/x", "/_adm"); got != "" {
		t.Fatalf("expected protocol-relative target blocked, got %q", got)
	}
	if got := notifications.SafePublicBaseURL("ftp://example.com"); got != "" {
		t.Fatalf("expected non-http scheme blocked, got %q", got)
	}
	if got := notifications.SafePublicBaseURL("   "); got != "" {
		t.Fatalf("expected empty base url -> empty, got %q", got)
	}
	subj, body := notifications.BuildLocalizedEmail("en", "", "https://example.com", "/_adm", domain.Notification{
		Kind: "custom", Title: "Notice\r\nHeader", Body: "", TargetURL: "/datalogs/ok",
	})
	if !strings.Contains(subj, "[SimpleCMS]") || !strings.Contains(body, "https://example.com/datalogs/ok") {
		t.Fatalf("unexpected BuildLocalizedEmail output: subj=%q body=%q", subj, body)
	}
}
