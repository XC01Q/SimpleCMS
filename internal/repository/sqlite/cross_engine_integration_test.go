package sqlite

import (
	"context"
	"errors"
	"fmt"

	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/database"
	"github.com/simplecms/simplecms/internal/domain"
)

func TestCrossEngineSuite_SQLite(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "cross_engine.db")
	db, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	runCrossEngineRepositorySuite(t, db)
}

func TestCrossEngineSuite_Postgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SIMPLECMS_TEST_PG_DSN"))
	if dsn == "" {
		t.Skip("SIMPLECMS_TEST_PG_DSN not set")
	}
	cfg, err := parsePostgresTestConfig(dsn)
	if err != nil {
		t.Fatalf("parse SIMPLECMS_TEST_PG_DSN: %v", err)
	}
	ctx := context.Background()
	db, err := OpenWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("open postgres db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	runCrossEngineRepositorySuite(t, db)
}

func TestCrossEngineSuite_MySQL(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("SIMPLECMS_TEST_MYSQL_DSN"))
	if dsn == "" {
		t.Skip("SIMPLECMS_TEST_MYSQL_DSN not set")
	}
	cfg, err := parseMySQLTestConfig(dsn)
	if err != nil {
		t.Fatalf("parse SIMPLECMS_TEST_MYSQL_DSN: %v", err)
	}
	ctx := context.Background()
	db, err := OpenWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("open mysql db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	runCrossEngineRepositorySuite(t, db)
}

func parsePostgresTestConfig(rawDSN string) (database.Config, error) {
	u, err := url.Parse(rawDSN)
	if err != nil {
		return database.Config{}, err
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return database.Config{}, fmt.Errorf("unexpected scheme %q", u.Scheme)
	}
	port := 5432
	if p := u.Port(); p != "" {
		parsed, err := strconv.Atoi(p)
		if err != nil {
			return database.Config{}, err
		}
		port = parsed
	}
	pw, _ := u.User.Password()
	return database.Config{
		Engine:   database.EnginePostgres,
		Host:     u.Hostname(),
		Port:     port,
		Name:     strings.TrimPrefix(u.Path, "/"),
		User:     u.User.Username(),
		Password: pw,
		TLS:      u.Query().Get("sslmode"),
	}, nil
}

func parseMySQLTestConfig(rawDSN string) (database.Config, error) {
	u, err := url.Parse(rawDSN)
	if err != nil || u.Scheme != "mysql" || u.User == nil {
		return database.Config{}, errors.New("expected a mysql URL with a user")
	}
	port := 3306
	if p := u.Port(); p != "" {
		port, err = strconv.Atoi(p)
		if err != nil || port == 0 {
			return database.Config{}, errors.New("invalid mysql port")
		}
	}
	password, _ := u.User.Password()
	cfg := database.Config{
		Engine: database.EngineMySQL, Host: u.Hostname(), Port: port,
		Name: strings.TrimPrefix(u.Path, "/"), User: u.User.Username(),
		Password: password, TLS: u.Query().Get("tls"),
	}
	return cfg, cfg.Validate()
}

func TestParseMySQLTestConfig(t *testing.T) {
	for _, tc := range []struct {
		dsn, password string
		port          int
	}{
		{"mysql://simplecms:simplecms_ci_mysql@127.0.0.1:3306/simplecms_test?tls=false", "simplecms_ci_mysql", 3306},
		{"mysql://simplecms:p%40ss%3A%2F@127.0.0.1/simplecms_test?tls=false", "p@ss:/", 3306},
		{"mysql://simplecms:p@127.0.0.1:3307/simplecms_test?tls=false", "p", 3307},
	} {
		cfg, err := parseMySQLTestConfig(tc.dsn)
		if err != nil || cfg.Engine != database.EngineMySQL || cfg.Host != "127.0.0.1" || cfg.Port != tc.port ||
			cfg.Name != "simplecms_test" || cfg.User != "simplecms" || cfg.Password != tc.password || cfg.TLS != "false" {
			t.Errorf("unexpected config for %s: %+v, %v", tc.dsn, cfg, err)
		}
	}
	for _, dsn := range []string{"postgres://user@localhost/db", "mysql://localhost/db", "mysql://user@localhost/", "mysql://user@localhost:65536/db"} {
		if _, err := parseMySQLTestConfig(dsn); err == nil {
			t.Errorf("accepted %s", dsn)
		}
	}
}

func runCrossEngineRepositorySuite(t *testing.T, db *DB) {
	t.Helper()
	ctx := context.Background()
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano())

	// 1. Migrate + idempotent re-Migrate (core + modules exercised below).
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("Migrate (first): %v", err)
	}
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("Migrate (idempotent): %v", err)
	}
	for _, modID := range []string{"core", "rbac", "accounts", "comments", "constructs", "analytics", "datalogs", "i18n", "seo"} {
		modDir := filepath.Join("..", "..", "modules", modID, "migrations")
		if err := db.MigrateModule(ctx, modID, os.DirFS(modDir)); err != nil {
			t.Fatalf("MigrateModule(%s) (first): %v", modID, err)
		}
		if err := db.MigrateModule(ctx, modID, os.DirFS(modDir)); err != nil {
			t.Fatalf("MigrateModule(%s) (idempotent): %v", modID, err)
		}
	}

	// 2. SettingsRepo (Set, SetMany, Get, GetAll, IsInstalled — reserved "key").
	settingsRepo := NewSettingsRepo(db)
	settingKey := "cross_engine_key_" + suffix
	if err := settingsRepo.Set(ctx, settingKey, "val1"); err != nil {
		t.Fatalf("SettingsRepo.Set: %v", err)
	}
	if err := settingsRepo.Set(ctx, settingKey, "val2"); err != nil {
		t.Fatalf("SettingsRepo.Set upsert: %v", err)
	}
	gotVal, err := settingsRepo.Get(ctx, settingKey)
	if err != nil || gotVal != "val2" {
		t.Fatalf("SettingsRepo.Get = %q, %v; want val2", gotVal, err)
	}
	if err := settingsRepo.SetMany(ctx, map[string]string{
		"is_installed": "true",
		"key":          "reserved-col-value",
	}); err != nil {
		t.Fatalf("SettingsRepo.SetMany: %v", err)
	}
	allSettings, err := settingsRepo.GetAll(ctx)
	if err != nil || allSettings["key"] != "reserved-col-value" || allSettings[settingKey] != "val2" {
		t.Fatalf("SettingsRepo.GetAll mismatch: err=%v key=%q setting=%q", err, allSettings["key"], allSettings[settingKey])
	}
	installed, err := settingsRepo.IsInstalled(ctx)
	if err != nil || !installed {
		t.Fatalf("SettingsRepo.IsInstalled = %v, %v; want true", installed, err)
	}

	// 3. UserRepo + SessionRepo.
	userRepo := NewUserRepo(db)
	sessionRepo := NewSessionRepo(db)
	user := &domain.User{
		Username:     "ce_user_" + suffix,
		PasswordHash: "hashed-pw-placeholder",
		Role:         "admin",
		Status:       domain.UserStatusActive,
	}
	if err := userRepo.Create(ctx, user); err != nil {
		t.Fatalf("UserRepo.Create: %v", err)
	}
	if user.ID <= 0 {
		t.Fatalf("expected positive user ID, got %d", user.ID)
	}

	now := time.Now().UTC()
	activeSess := &domain.Session{
		ID:        "sess_active_" + suffix,
		UserID:    user.ID,
		CSRFToken: "csrf-active",
		ExpiresAt: now.Add(time.Hour),
		CreatedAt: now,
	}
	expiredSess := &domain.Session{
		ID:        "sess_expired_" + suffix,
		UserID:    user.ID,
		CSRFToken: "csrf-expired",
		ExpiresAt: now.Add(-time.Hour),
		CreatedAt: now.Add(-2 * time.Hour),
	}
	if err := sessionRepo.Create(ctx, activeSess); err != nil {
		t.Fatalf("SessionRepo.Create active: %v", err)
	}
	if err := sessionRepo.Create(ctx, expiredSess); err != nil {
		t.Fatalf("SessionRepo.Create expired: %v", err)
	}
	gotSess, err := sessionRepo.Get(ctx, activeSess.ID)
	if err != nil || gotSess.ID != activeSess.ID || gotSess.UserID != user.ID {
		t.Fatalf("SessionRepo.Get mismatch: %+v err=%v", gotSess, err)
	}
	activeCount, err := sessionRepo.CountActive(ctx, now)
	if err != nil || activeCount < 1 {
		t.Fatalf("SessionRepo.CountActive = %d, %v; want >= 1", activeCount, err)
	}
	userActiveCount, err := sessionRepo.CountActiveByUser(ctx, user.ID, now)
	if err != nil || userActiveCount != 1 {
		t.Fatalf("SessionRepo.CountActiveByUser = %d, %v; want 1", userActiveCount, err)
	}
	deletedExpired, err := sessionRepo.DeleteExpired(ctx)
	if err != nil || deletedExpired < 1 {
		t.Fatalf("SessionRepo.DeleteExpired = %d, %v; want >= 1", deletedExpired, err)
	}
	if err := sessionRepo.DeleteByUserID(ctx, user.ID); err != nil {
		t.Fatalf("SessionRepo.DeleteByUserID: %v", err)
	}
	if cnt, err := sessionRepo.CountActiveByUser(ctx, user.ID, now); err != nil || cnt != 0 {
		t.Fatalf("SessionRepo.CountActiveByUser after DeleteByUserID = %d, %v; want 0", cnt, err)
	}

	// 4. SecurityAuthRepo.
	secRepo := NewSecurityAuthRepo(db)
	verifiedAt := now.UTC()
	if err := secRepo.UpsertTOTP(ctx, &domain.UserTOTP{
		UserID:       user.ID,
		SecretEnc:    "enc-secret",
		Enabled:      true,
		VerifiedAt:   &verifiedAt,
		LastUsedStep: 100,
	}); err != nil {
		t.Fatalf("SecurityAuthRepo.UpsertTOTP: %v", err)
	}
	gotTOTP, err := secRepo.GetTOTP(ctx, user.ID)
	if err != nil || !gotTOTP.Enabled || gotTOTP.LastUsedStep != 100 {
		t.Fatalf("SecurityAuthRepo.GetTOTP mismatch: %+v err=%v", gotTOTP, err)
	}

	chID := "ch_" + suffix
	if err := secRepo.CreateAuthChallenge(ctx, &domain.AuthChallenge{
		ID:        chID,
		UserID:    user.ID,
		Flow:      "admin_login",
		ExpiresAt: now.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("SecurityAuthRepo.CreateAuthChallenge: %v", err)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		ch, err := secRepo.ReserveAuthChallengeAttempt(ctx, chID, 2, now)
		if err != nil {
			t.Fatalf("ReserveAuthChallengeAttempt %d: %v", attempt, err)
		}
		if ch.Attempts != attempt {
			t.Fatalf("ReserveAuthChallengeAttempt %d got attempts=%d", attempt, ch.Attempts)
		}
	}
	if _, err := secRepo.ReserveAuthChallengeAttempt(ctx, chID, 2, now); err == nil {
		t.Fatalf("expected ReserveAuthChallengeAttempt to lock out after maxAttempts")
	}

	expChID := "ch_exp_" + suffix
	if err := secRepo.CreateAuthChallenge(ctx, &domain.AuthChallenge{
		ID:        expChID,
		UserID:    user.ID,
		Flow:      "admin_login",
		ExpiresAt: now.Add(-time.Minute),
	}); err != nil {
		t.Fatalf("CreateAuthChallenge expired: %v", err)
	}
	if pruned, err := secRepo.PruneExpiredAuthChallenges(ctx, now); err != nil || pruned < 1 {
		t.Fatalf("PruneExpiredAuthChallenges = %d, %v; want >= 1", pruned, err)
	}

	stVal := "oauth_state_" + suffix
	if err := secRepo.CreateOAuthState(ctx, &domain.OAuthState{
		State:        stVal,
		Provider:     "oidc",
		Purpose:      "login",
		UserID:       user.ID,
		CodeVerifier: "verifier",
		Nonce:        "nonce",
		ReturnTo:     "/",
		ExpiresAt:    now.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("CreateOAuthState: %v", err)
	}
	consumed, err := secRepo.ConsumeOAuthState(ctx, stVal, now)
	if err != nil || consumed.State != stVal {
		t.Fatalf("ConsumeOAuthState (first) = %+v, %v", consumed, err)
	}
	if _, err := secRepo.ConsumeOAuthState(ctx, stVal, now); err == nil {
		t.Fatalf("expected second ConsumeOAuthState to fail (single-use)")
	}

	// 5. RBACRepo (reserved "key").
	rbacRepo := NewRBACRepo(db)
	if err := rbacRepo.EnsureBootstrapAdminRoles(ctx); err != nil {
		t.Fatalf("RBACRepo.EnsureBootstrapAdminRoles: %v", err)
	}
	permKey := "ce.test_" + suffix
	if err := rbacRepo.UpsertPermissions(ctx, []domain.PermissionInfo{
		{Key: permKey, ModuleID: "core", Description: "Cross-engine test perm"},
	}); err != nil {
		t.Fatalf("RBACRepo.UpsertPermissions: %v", err)
	}
	roleName := "ce_role_" + suffix
	if _, err := rbacRepo.CreateRole(ctx, roleName, "Cross-engine role", []string{permKey}); err != nil {
		t.Fatalf("RBACRepo.CreateRole: %v", err)
	}
	if err := rbacRepo.AssignRole(ctx, user.ID, roleName); err != nil {
		t.Fatalf("RBACRepo.AssignRole: %v", err)
	}
	userPerms, err := rbacRepo.GetUserPermissions(ctx, user.ID)
	if err != nil || !userPerms[permKey] {
		t.Fatalf("RBACRepo.GetUserPermissions missing %s: %v err=%v", permKey, userPerms, err)
	}

	// 6. PostRepo (Create, GetBySlug, List with offset, AddRevision).
	postRepo := NewPostRepo(db)
	pubAt := now.UTC()
	p1 := &domain.Post{
		Slug:        "ce-post-1-" + suffix,
		Title:       "CE Post 1",
		Summary:     "Summary 1",
		BodyMD:      "# Hello 1",
		BodyHTML:    "<h1>Hello 1</h1>",
		Status:      domain.PostStatusPublished,
		Tags:        []string{"ce", "test"},
		RevisionSHA: "sha1",
		PublishedAt: &pubAt,
		AuthorID:    user.ID,
	}
	p2 := &domain.Post{
		Slug:        "ce-post-2-" + suffix,
		Title:       "CE Post 2",
		Summary:     "Summary 2",
		BodyMD:      "# Hello 2",
		BodyHTML:    "<h1>Hello 2</h1>",
		Status:      domain.PostStatusPublished,
		Tags:        []string{"ce"},
		RevisionSHA: "sha2",
		PublishedAt: &pubAt,
		AuthorID:    user.ID,
	}
	if err := postRepo.Create(ctx, p1); err != nil {
		t.Fatalf("PostRepo.Create p1: %v", err)
	}
	if err := postRepo.Create(ctx, p2); err != nil {
		t.Fatalf("PostRepo.Create p2: %v", err)
	}
	gotPost, err := postRepo.GetBySlug(ctx, p1.Slug)
	if err != nil || gotPost.ID != p1.ID {
		t.Fatalf("PostRepo.GetBySlug mismatch: %+v err=%v", gotPost, err)
	}
	listedPosts, err := postRepo.List(ctx, domain.PostFilter{
		Status: domain.PostStatusPublished,
		Limit:  1,
		Offset: 1,
	})
	if err != nil || len(listedPosts) != 1 {
		t.Fatalf("PostRepo.List with offset: got %d posts, err=%v", len(listedPosts), err)
	}
	if err := postRepo.AddRevision(ctx, &domain.PostRevision{
		PostID:      p1.ID,
		RevisionSHA: "sha1-rev2",
		Title:       "CE Post 1 Rev2",
		BodyMD:      "# Hello 1 v2",
	}); err != nil {
		t.Fatalf("PostRepo.AddRevision: %v", err)
	}

	// 7. ConstructRepo (Create, RecordHealthCheck, ListHealthChecks).
	constructRepo := NewConstructRepo(db)
	c := &domain.Construct{
		Slug:           "ce-construct-" + suffix,
		Name:           "CE Daemon",
		Description:    "Cross-engine construct",
		StackTags:      []string{"go"},
		HealthcheckURL: "https://example.com/health",
		Status:         domain.ConstructStatusOnline,
	}
	if err := constructRepo.Create(ctx, c); err != nil {
		t.Fatalf("ConstructRepo.Create: %v", err)
	}
	if err := constructRepo.RecordHealthCheck(ctx, &domain.ConstructHealthCheck{
		ConstructID: c.ID,
		Status:      domain.ConstructStatusOnline,
		LatencyMS:   42,
		StatusCode:  200,
		CheckedAt:   now,
	}); err != nil {
		t.Fatalf("ConstructRepo.RecordHealthCheck: %v", err)
	}
	checks, err := constructRepo.ListHealthChecks(ctx, c.ID, 5)
	if err != nil || len(checks) != 1 || checks[0].LatencyMS != 42 {
		t.Fatalf("ConstructRepo.ListHealthChecks mismatch: %+v err=%v", checks, err)
	}

	// 8. MediaRepo (Create, GetByID, List, Delete).
	mediaRepo := NewMediaRepo(db)
	m := &domain.Media{
		ID:           "ce_media_" + suffix,
		OriginalName: "test.png",
		StoredName:   "test_" + suffix + ".png",
		MimeType:     "image/png",
		SizeBytes:    128,
		Width:        8,
		Height:       8,
		CreatedAt:    now,
	}
	if err := mediaRepo.Create(ctx, m); err != nil {
		t.Fatalf("MediaRepo.Create: %v", err)
	}
	gotMedia, err := mediaRepo.GetByID(ctx, m.ID)
	if err != nil || gotMedia.StoredName != m.StoredName {
		t.Fatalf("MediaRepo.GetByID mismatch: %+v err=%v", gotMedia, err)
	}
	mediaList, err := mediaRepo.List(ctx)
	if err != nil || len(mediaList) < 1 {
		t.Fatalf("MediaRepo.List: got %d err=%v", len(mediaList), err)
	}
	if err := mediaRepo.Delete(ctx, m.ID); err != nil {
		t.Fatalf("MediaRepo.Delete: %v", err)
	}

	// 9. CommentsRepo (Create, CreateLocalReport duplicate-reporter guard).
	commentsRepo := NewCommentsRepo(db)
	comment := &domain.Comment{
		TargetType: "post",
		TargetID:   p1.ID,
		AuthorID:   &user.ID,
		GuestName:  "",
		BodyMD:     "Nice post!",
		BodyHTML:   "<p>Nice post!</p>",
		BodyHash:   "hash_" + suffix,
		Status:     "published",
	}
	if err := commentsRepo.Create(ctx, comment); err != nil {
		t.Fatalf("CommentsRepo.Create: %v", err)
	}
	if err := commentsRepo.CreateLocalReport(ctx, &domain.CommentReport{
		CommentID:  comment.ID,
		ReporterID: user.ID,
		ReasonCode: "spam",
		Details:    "first report",
	}); err != nil {
		t.Fatalf("CommentsRepo.CreateLocalReport (first): %v", err)
	}
	dupErr := commentsRepo.CreateLocalReport(ctx, &domain.CommentReport{
		CommentID:  comment.ID,
		ReporterID: user.ID,
		ReasonCode: "spam",
		Details:    "duplicate report",
	})
	if !errors.Is(dupErr, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate reporter comment report, got %v", dupErr)
	}

	// 10. AnalyticsRepo (InsertBatch, GetSummary verifying DatePrefixExpr).
	analyticsRepo := NewAnalyticsRepo(db)
	if err := analyticsRepo.InsertBatch(ctx, []domain.AnalyticsEvent{
		{
			Path:        "/datalogs/" + p1.Slug,
			VisitorHash: "vis1_" + suffix,
			Referrer:    "https://example.com",
			OS:          "Linux",
			Browser:     "Firefox",
			IsUnique:    true,
			CreatedAt:   now,
		},
		{
			Path:        "/datalogs/" + p1.Slug,
			VisitorHash: "vis1_" + suffix,
			Referrer:    "https://example.com",
			OS:          "Linux",
			Browser:     "Firefox",
			IsUnique:    false,
			CreatedAt:   now,
		},
	}); err != nil {
		t.Fatalf("AnalyticsRepo.InsertBatch: %v", err)
	}
	summary, err := analyticsRepo.GetSummary(ctx, now.Add(-24*time.Hour))
	if err != nil || summary.TotalViews < 2 || len(summary.DailySeries) == 0 {
		t.Fatalf("AnalyticsRepo.GetSummary mismatch: %+v err=%v", summary, err)
	}
	wantDate := now.UTC().Format("2006-01-02")
	foundDate := false
	for _, pt := range summary.DailySeries {
		if pt.Date == wantDate {
			foundDate = true
		}
	}
	if !foundDate {
		t.Fatalf("AnalyticsRepo.GetSummary daily series missing UTC date %s: %+v", wantDate, summary.DailySeries)
	}

	// 11. RedirectRepo + NotFoundRepo (Upsert, Record, eviction).
	redirRepo := NewRedirectRepo(db)
	fromPath := "/old-" + suffix
	if err := redirRepo.Upsert(ctx, &domain.Redirect{FromPath: fromPath, ToURL: "/new-a", Code: 301}); err != nil {
		t.Fatalf("RedirectRepo.Upsert (1): %v", err)
	}
	if err := redirRepo.Upsert(ctx, &domain.Redirect{FromPath: fromPath, ToURL: "/new-b", Code: 302}); err != nil {
		t.Fatalf("RedirectRepo.Upsert (2): %v", err)
	}
	redirs, err := redirRepo.List(ctx)
	if err != nil {
		t.Fatalf("RedirectRepo.List: %v", err)
	}
	foundRedir := false
	for _, red := range redirs {
		if red.FromPath == fromPath && red.ToURL == "/new-b" && red.Code == 302 {
			foundRedir = true
		}
	}
	if !foundRedir {
		t.Fatalf("RedirectRepo.Upsert did not update row: %+v", redirs)
	}

	nfRepo := NewNotFoundRepo(db)
	for i := 0; i < 4; i++ {
		if err := nfRepo.Record(ctx, fmt.Sprintf("/missing-%s-%d", suffix, i), "example.com", 2); err != nil {
			t.Fatalf("NotFoundRepo.Record %d: %v", i, err)
		}
	}
	topNF, err := nfRepo.ListTop(ctx, 10)
	if err != nil || len(topNF) > 2 {
		t.Fatalf("NotFoundRepo eviction failed: got %d rows (want <= 2), err=%v", len(topNF), err)
	}

	// 12. Transaction rollback leaves zero partial writes.
	rbKey := "ce_rollback_" + suffix
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	upsert := db.Dialect().UpsertClause([]string{`"key"`}, []string{"value", "updated_at"})
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings ("key", value, updated_at) VALUES (?, ?, ?) `+upsert, rbKey, "ghost", db.FormatTime(now)); err != nil {
		_ = tx.Rollback()
		t.Fatalf("tx insert: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("tx rollback: %v", err)
	}
	if _, err := settingsRepo.Get(ctx, rbKey); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected rolled-back setting to be absent, got err=%v", err)
	}

	// 13. DBSizeBytes > 0.
	sizeBytes, err := db.DBSizeBytes(ctx)
	if err != nil || sizeBytes <= 0 {
		t.Fatalf("DBSizeBytes = %d, %v; want > 0", sizeBytes, err)
	}
}
