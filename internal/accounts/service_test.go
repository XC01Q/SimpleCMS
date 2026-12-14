package accounts_test

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/accounts"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	acctmod "github.com/simplecms/simplecms/internal/modules/accounts"
	rbacmod "github.com/simplecms/simplecms/internal/modules/rbac"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
)

func setupAccountsEnv(t *testing.T) (context.Context, *sqlite.DB, *accounts.Service, *rbac.Service, domain.SettingsRepository, *sqlite.PostRepo) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}

	rMod := rbacmod.New(rbacmod.Deps{})
	rSub, _ := fs.Sub(rMod.Migrations(), "migrations")
	if err := db.MigrateModule(ctx, rMod.ID(), rSub); err != nil {
		t.Fatalf("migrate rbac: %v", err)
	}

	aMod := acctmod.New(acctmod.Deps{})
	aSub, _ := fs.Sub(aMod.Migrations(), "migrations")
	if err := db.MigrateModule(ctx, aMod.ID(), aSub); err != nil {
		t.Fatalf("migrate accounts: %v", err)
	}

	settings := sqlite.NewSettingsRepo(db)
	audit := sqlite.NewAuditRepo(db)
	rbacRepo := sqlite.NewRBACRepo(db)
	acctRepo := sqlite.NewAccountsRepo(db)
	postRepo := sqlite.NewPostRepo(db)
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	vault, err := security.NewVault("accounts-test-master-secret-0123456789")
	if err != nil {
		t.Fatalf("vault: %v", err)
	}

	rbacSvc := rbac.NewService(rbacRepo, audit, bus, func() bool { return true })
	limiter := accounts.NewAccountLimiter(20*time.Millisecond, 200*time.Millisecond, 3)
	svc := accounts.NewService(acctRepo, rbacSvc, settings, vault, audit, bus, limiter, false, func() bool { return true })

	return ctx, db, svc, rbacSvc, settings, postRepo
}

func TestRegistrationModesInvitesAndValidation(t *testing.T) {
	ctx, _, svc, rbacSvc, settings, _ := setupAccountsEnv(t)

	// 1. Default registration mode is closed.
	req := httptest.NewRequest(http.MethodPost, "/register", nil)
	req.RemoteAddr = "203.0.113.10:1234"
	if _, _, err := svc.Register(ctx, req, accounts.RegisterInput{
		Username: "alice",
		Password: "UniqueUserPass!2026",
	}); !errors.Is(err, accounts.ErrRegistrationClosed) {
		t.Fatalf("expected ErrRegistrationClosed by default, got %v", err)
	}

	// 2. Invite mode: create invite with author role.
	if err := settings.Set(ctx, accounts.SettingRegistrationMode, domain.RegModeInvite); err != nil {
		t.Fatalf("set reg mode: %v", err)
	}
	rawInvite, inv, err := svc.CreateInvite(ctx, "admin", 0, rbac.RoleAuthor, 24)
	if err != nil || rawInvite == "" || inv.RoleName != rbac.RoleAuthor {
		t.Fatalf("create invite failed: raw=%q inv=%+v err=%v", rawInvite, inv, err)
	}

	// Honeypot submission fails cleanly.
	if _, _, err := svc.Register(ctx, req, accounts.RegisterInput{
		Username:   "botuser",
		Password:   "UniqueUserPass!2026",
		InviteCode: rawInvite,
		Honeypot:   "spam-link",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on honeypot, got %v", err)
	}

	// Common password rejected.
	if _, _, err := svc.Register(ctx, req, accounts.RegisterInput{
		Username:   "alice",
		Password:   "Password123",
		InviteCode: rawInvite,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on common password, got %v", err)
	}

	// Successful registration consumes invite, encrypts optional email, issues 8 recovery codes, grants author role.
	alice, codes, err := svc.Register(ctx, req, accounts.RegisterInput{
		Username:    "AliceUser",
		DisplayName: "Alice",
		Email:       "alice@example.com",
		Password:    "UniqueUserPass!2026",
		InviteCode:  rawInvite,
	})
	if err != nil {
		t.Fatalf("register alice: %v", err)
	}
	if len(codes) != 8 {
		t.Fatalf("expected 8 recovery codes, got %d", len(codes))
	}
	if alice.EmailEnc == "" || alice.EmailEnc == "alice@example.com" {
		t.Fatalf("expected encrypted email ciphertext, got %q", alice.EmailEnc)
	}
	if !rbacSvc.Can(ctx, alice, rbac.PermPostSubmit, nil) || rbacSvc.Can(ctx, alice, rbac.PermPostPublishDirect, nil) {
		t.Fatalf("expected author role permissions for alice")
	}

	// Same invite cannot be reused.
	if _, _, err := svc.Register(ctx, req, accounts.RegisterInput{
		Username:   "bob",
		Password:   "UniqueBobPass!2026",
		InviteCode: rawInvite,
	}); !errors.Is(err, accounts.ErrInvalidInvite) {
		t.Fatalf("expected ErrInvalidInvite on replay, got %v", err)
	}

	// Case-insensitive username collision under open mode.
	_ = settings.Set(ctx, accounts.SettingRegistrationMode, domain.RegModeOpen)
	if _, _, err := svc.Register(ctx, req, accounts.RegisterInput{
		Username: "aliceuser",
		Password: "UniqueBobPass!2026",
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on case-insensitive duplicate username, got %v", err)
	}

	// Open mode creates reader user without invite.
	bob, _, err := svc.Register(ctx, req, accounts.RegisterInput{
		Username: "bob_reader",
		Password: "UniqueBobPass!2026",
	})
	if err != nil {
		t.Fatalf("open registration bob: %v", err)
	}
	if rbacSvc.Can(ctx, bob, rbac.PermPostSubmit, nil) {
		t.Fatal("open user must receive reader role only")
	}
}

func TestSessionsRotationRecoveryRateLimitAndPrivacy(t *testing.T) {
	ctx, db, svc, _, settings, postRepo := setupAccountsEnv(t)
	_ = settings.Set(ctx, accounts.SettingRegistrationMode, domain.RegModeOpen)

	regReq := httptest.NewRequest(http.MethodPost, "/register", nil)
	regReq.RemoteAddr = "203.0.113.20:1000"
	alice, recCodes, err := svc.Register(ctx, regReq, accounts.RegisterInput{
		Username: "alice_sec",
		Email:    "alice.sec@example.com",
		Password: "UniqueAlicePass!2026",
	})
	if err != nil {
		t.Fatalf("register alice_sec: %v", err)
	}

	// 1. Wrong username vs wrong password give uniform ErrInvalidCredentials and trigger rate limiting.
	for i := 0; i < 3; i++ {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/login", nil)
		r.RemoteAddr = "203.0.113.20:1001"
		_, _, lErr := svc.Login(ctx, w, r, "alice_sec", "WrongPass999")
		if !errors.Is(lErr, accounts.ErrInvalidCredentials) {
			t.Fatalf("expected ErrInvalidCredentials on attempt %d, got %v", i+1, lErr)
		}
	}
	// 4th attempt hits progressive cooldown immediately.
	wLimited := httptest.NewRecorder()
	rLimited := httptest.NewRequest(http.MethodPost, "/login", nil)
	rLimited.RemoteAddr = "203.0.113.20:1002"
	if _, _, lErr := svc.Login(ctx, wLimited, rLimited, "alice_sec", "UniqueAlicePass!2026"); !errors.Is(lErr, domain.ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited after repeated failures, got %v", lErr)
	}

	// Unknown username also triggers uniform ErrInvalidCredentials from a fresh IP.
	rFresh := httptest.NewRequest(http.MethodPost, "/login", nil)
	rFresh.RemoteAddr = "203.0.113.55:1002"
	if _, _, uErr := svc.Login(ctx, httptest.NewRecorder(), rFresh, "nobody_exists", "Whatever123"); !errors.Is(uErr, accounts.ErrInvalidCredentials) {
		t.Fatalf("expected uniform ErrInvalidCredentials for missing user, got %v", uErr)
	}

	// Wait for short test cooldown to expire, then login from valid account.
	time.Sleep(35 * time.Millisecond)
	rLogin1 := httptest.NewRequest(http.MethodPost, "/login", nil)
	rLogin1.RemoteAddr = "203.0.113.20:1003"
	rLogin1.Header.Set("User-Agent", "TestBrowser/1.0")
	w1 := httptest.NewRecorder()
	sess1, _, err := svc.Login(ctx, w1, rLogin1, "alice_sec", "UniqueAlicePass!2026")
	if err != nil {
		t.Fatalf("login after cooldown: %v", err)
	}
	cookies1 := w1.Result().Cookies()
	if len(cookies1) == 0 || cookies1[0].Name != accounts.UserSessionCookieName || cookies1[0].SameSite != http.SameSiteLaxMode || !cookies1[0].HttpOnly {
		t.Fatalf("unexpected user cookie attributes: %+v", cookies1)
	}

	// Authenticate request #1 and inspect session list.
	authReq1 := httptest.NewRequest(http.MethodGet, "/me", nil)
	authReq1.AddCookie(cookies1[0])
	if gotSess, gotUser, err := svc.Authenticate(authReq1); err != nil || gotSess.ID != sess1.ID || gotUser.ID != alice.ID {
		t.Fatalf("authenticate failed: %v", err)
	}

	// Create second session (second device).
	w2 := httptest.NewRecorder()
	sess2, _, err := svc.Login(ctx, w2, rFresh, "alice_sec", "UniqueAlicePass!2026")
	if err != nil {
		t.Fatalf("second login: %v", err)
	}
	sessionsList, err := svc.ListSessions(ctx, alice.ID)
	if err != nil || len(sessionsList) != 2 {
		t.Fatalf("expected 2 active sessions, got %d (err=%v)", len(sessionsList), err)
	}

	// IDOR check: bob cannot revoke alice's session.
	bob, _, _ := svc.Register(ctx, rFresh, accounts.RegisterInput{Username: "bob_idor", Password: "UniqueBobPass!2026"})
	if err := svc.RevokeSession(ctx, bob.ID, sess1.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound when revoking another user's session, got %v", err)
	}

	// Password change rotates current session and revokes sess2 cleanly.
	wPass := httptest.NewRecorder()
	sessNew, err := svc.ChangePassword(ctx, wPass, rLogin1, alice, sess1.ID, "UniqueAlicePass!2026", "NewAlicePass!2026")
	if err != nil || sessNew.ID == sess1.ID {
		t.Fatalf("change password failed or did not rotate session: err=%v", err)
	}
	authReq2 := httptest.NewRequest(http.MethodGet, "/me", nil)
	authReq2.AddCookie(w2.Result().Cookies()[0])
	if _, _, err := svc.Authenticate(authReq2); err == nil {
		t.Fatalf("expected old session %s to be invalidated after password change", sess2.ID)
	}

	// Single-use recovery code reset works once and revokes current sessions; replay fails.
	if err := svc.ResetWithRecoveryCode(ctx, rFresh, "alice_sec", recCodes[0], "RecoveredPass!2026"); err != nil {
		t.Fatalf("recovery reset failed: %v", err)
	}
	if err := svc.ResetWithRecoveryCode(ctx, rFresh, "alice_sec", recCodes[0], "AnotherPass!2026"); !errors.Is(err, accounts.ErrInvalidRecoveryCode) {
		t.Fatalf("expected recovery code replay to fail, got %v", err)
	}
	authNewReq := httptest.NewRequest(http.MethodGet, "/me", nil)
	authNewReq.AddCookie(wPass.Result().Cookies()[0])
	if _, _, err := svc.Authenticate(authNewReq); err == nil {
		t.Fatal("expected recovery reset to revoke all existing sessions")
	}

	// Profile, privacy, JSON export, and cascade deletion (keep_posts = true).
	_ = svc.UpdateProfile(ctx, alice.ID, "Alice Display", "Cyber writer", "uk", "blueprint-cyan", "")
	_ = svc.UpdatePrivacy(ctx, alice.ID, true)
	pubUser, roles, err := svc.PublicProfile(ctx, "ALICE_SEC")
	if err != nil || pubUser.DisplayName != "Alice Display" || pubUser.PasswordHash != "" || len(roles) == 0 {
		t.Fatalf("unexpected public profile result: user=%+v roles=%v err=%v", pubUser, roles, err)
	}

	// Create a post authored by alice_sec so export & delete cascade cover authored posts.
	p := &domain.Post{Slug: "alice-post", Title: "Alice Post", BodyMD: "Hello", Status: domain.PostStatusPublished}
	if err := postRepo.Create(ctx, p); err != nil {
		t.Fatalf("create post: %v", err)
	}
	_, _ = db.SQL().ExecContext(ctx, `UPDATE posts SET author_id = ? WHERE id = ?`, alice.ID, p.ID)

	exported, err := svc.ExportUserData(ctx, alice.ID)
	if err != nil || exported.Email != "alice.sec@example.com" || len(exported.Posts) != 1 || exported.RecoveryLeft != 7 {
		t.Fatalf("unexpected export: %+v err=%v", exported, err)
	}

	updatedAlice, _ := svc.GetUserByID(ctx, alice.ID)
	if err := svc.DeleteAccount(ctx, httptest.NewRecorder(), updatedAlice, "RecoveredPass!2026", true); err != nil {
		t.Fatalf("delete account keeping posts failed: %v", err)
	}
	// Post stays preserved with author_id = NULL.
	var authorNull int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM posts WHERE id = ? AND author_id IS NULL`, p.ID).Scan(&authorNull); err != nil || authorNull != 1 {
		t.Fatalf("expected post kept with author_id=NULL, got count=%d err=%v", authorNull, err)
	}

	// Delete bob with keep_posts=false cascade.
	bPost := &domain.Post{Slug: "bob-post", Title: "Bob Post", BodyMD: "Bye", Status: domain.PostStatusPublished}
	_ = postRepo.Create(ctx, bPost)
	_, _ = db.SQL().ExecContext(ctx, `UPDATE posts SET author_id = ? WHERE id = ?`, bob.ID, bPost.ID)
	if err := svc.DeleteAccount(ctx, httptest.NewRecorder(), bob, "UniqueBobPass!2026", false); err != nil {
		t.Fatalf("delete bob cascade failed: %v", err)
	}
	var bobPostCount int
	_ = db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM posts WHERE id = ?`, bPost.ID).Scan(&bobPostCount)
	if bobPostCount != 0 {
		t.Fatalf("expected bob post deleted when keepPosts=false, got %d", bobPostCount)
	}

	// Extra coverage: RegenerateRecoveryCodes, Logout, LogoutAll, ListUsers, UpdateUserStatus, Invites, CleanupExpired, and admin self-lockout.
	carol, _, err := svc.Register(ctx, rFresh, accounts.RegisterInput{Username: "carol", Password: "UniqueCarolPass!2026"})
	if err != nil {
		t.Fatalf("register carol: %v", err)
	}
	newCodes, err := svc.RegenerateRecoveryCodes(ctx, carol, "UniqueCarolPass!2026")
	if err != nil || len(newCodes) != 8 {
		t.Fatalf("regenerate recovery codes failed: len=%d err=%v", len(newCodes), err)
	}
	wCarol := httptest.NewRecorder()
	cSess, _, err := svc.Login(ctx, wCarol, rFresh, "carol", "UniqueCarolPass!2026")
	if err != nil {
		t.Fatalf("login carol: %v", err)
	}
	cReq := httptest.NewRequest(http.MethodGet, "/me", nil)
	cReq.AddCookie(wCarol.Result().Cookies()[0])
	if err := svc.Logout(ctx, httptest.NewRecorder(), cReq); err != nil {
		t.Fatalf("logout carol: %v", err)
	}
	if _, _, err := svc.Authenticate(cReq); err == nil {
		t.Fatal("expected logged-out session to fail authenticate")
	}

	wCarol2 := httptest.NewRecorder()
	_, _, _ = svc.Login(ctx, wCarol2, rFresh, "carol", "UniqueCarolPass!2026")
	_ = svc.LogoutAll(ctx, httptest.NewRecorder(), carol.ID)
	if list, err := svc.ListSessions(ctx, carol.ID); err != nil || len(list) != 0 {
		t.Fatalf("expected 0 sessions after LogoutAll, got %d err=%v", len(list), err)
	}
	_ = cSess

	// Status suspension invalidates sessions and blocks login.
	if err := svc.UpdateUserStatus(ctx, "admin", carol.ID, domain.UserStatusSuspended); err != nil {
		t.Fatalf("suspend carol: %v", err)
	}
	if _, _, err := svc.Login(ctx, httptest.NewRecorder(), rFresh, "carol", "UniqueCarolPass!2026"); err == nil {
		t.Fatal("expected suspended user login to fail")
	}
	if users, err := svc.ListUsers(ctx); err != nil || len(users) == 0 {
		t.Fatalf("list users failed: %d err=%v", len(users), err)
	}

	// Admin self-lockout protection on delete & status change.
	rbacRepo := sqlite.NewRBACRepo(db)
	_ = svc.UpdateUserStatus(ctx, "admin", carol.ID, domain.UserStatusActive)
	_ = rbacRepo.AssignRole(ctx, carol.ID, rbac.RoleAdmin)
	if err := svc.UpdateUserStatus(ctx, "admin", carol.ID, domain.UserStatusBanned); !errors.Is(err, domain.ErrSelfLockout) {
		t.Fatalf("expected ErrSelfLockout banning last admin, got %v", err)
	}
	if err := svc.DeleteAccount(ctx, httptest.NewRecorder(), carol, "UniqueCarolPass!2026", true); !errors.Is(err, domain.ErrSelfLockout) {
		t.Fatalf("expected ErrSelfLockout deleting last admin, got %v", err)
	}

	// Invite list & revoke + CleanupExpired.
	_, invCreated, err := svc.CreateInvite(ctx, "carol", carol.ID, rbac.RoleAuthor, 12)
	if err != nil {
		t.Fatalf("create invite: %v", err)
	}
	if list, err := svc.ListInvites(ctx); err != nil || len(list) == 0 {
		t.Fatalf("list invites failed: %v", err)
	}
	if err := svc.RevokeInvite(ctx, "carol", invCreated.ID); err != nil {
		t.Fatalf("revoke invite failed: %v", err)
	}
	if _, err := svc.CleanupExpired(ctx); err != nil {
		t.Fatalf("cleanup expired failed: %v", err)
	}

	// Extra edge coverage for CheckRateLimit, CountUnusedRecoveryCodes, CreateInvite defaults, Authenticate error cases, UpdateProfile length guard.
	if ok, _ := svc.CheckRateLimit(rFresh, "carol"); !ok {
		t.Fatal("expected CheckRateLimit true on idle account")
	}
	if left, err := svc.CountUnusedRecoveryCodes(ctx, carol.ID); err != nil || left != 8 {
		t.Fatalf("expected 8 unused recovery codes, got %d err=%v", left, err)
	}
	if _, _, err := svc.CreateInvite(ctx, "carol", carol.ID, "", 0); err != nil {
		t.Fatalf("create invite default TTL/role failed: %v", err)
	}
	if err := svc.UpdateProfile(ctx, carol.ID, strings.Repeat("A", 65), "", "", "", ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on oversized display name, got %v", err)
	}
	if _, _, err := svc.Authenticate(httptest.NewRequest(http.MethodGet, "/me", nil)); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on missing cookie, got %v", err)
	}
	badCookieReq := httptest.NewRequest(http.MethodGet, "/me", nil)
	badCookieReq.AddCookie(&http.Cookie{Name: accounts.UserSessionCookieName, Value: "invalid.sig"})
	if _, _, err := svc.Authenticate(badCookieReq); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized on invalid signature, got %v", err)
	}
	defaultLim := accounts.NewAccountLimiter(0, 0, 0)
	if digest := defaultLim.HashClientIP(nil); digest == "" {
		t.Fatal("expected non-empty daily IP digest")
	}
	if _, _, err := svc.PublicProfile(ctx, "carol"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected private profile to return ErrNotFound, got %v", err)
	}
	if err := svc.RevokeInvite(ctx, "carol", 999999); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound revoking missing invite, got %v", err)
	}
	if err := svc.UpdateUserStatus(ctx, "carol", carol.ID, "bogus"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on bogus user status, got %v", err)
	}
	if err := svc.ResetWithRecoveryCode(ctx, rFresh, "nonexistent_user", "0000-0000", "ValidPass!2026"); !errors.Is(err, accounts.ErrInvalidRecoveryCode) {
		t.Fatalf("expected ErrInvalidRecoveryCode for unknown user, got %v", err)
	}
	if err := svc.UpdateProfile(ctx, carol.ID, "Carol", strings.Repeat("B", 501), "", "", ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on oversized bio, got %v", err)
	}
}
