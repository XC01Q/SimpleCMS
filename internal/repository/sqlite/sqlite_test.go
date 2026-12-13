package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func TestMigrateIdempotentAndPragmas(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")

	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	var journalMode string
	if err := db.SQL().QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected WAL journal_mode, got %q", journalMode)
	}

	var fk int
	if err := db.SQL().QueryRowContext(ctx, "PRAGMA foreign_keys;").Scan(&fk); err != nil {
		t.Fatalf("query foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}

	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	// Running migrations again must be a no-op.
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("second migrate (idempotency): %v", err)
	}

	expectedTables := []string{
		"schema_migrations",
		"settings",
		"users",
		"sessions",
		"media",
		"posts",
		"post_revisions",
		"constructs",
		"construct_health_checks",
		"analytics_events",
	}
	for _, tbl := range expectedTables {
		var name string
		err := db.SQL().QueryRowContext(ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name=?", tbl).Scan(&name)
		if err != nil {
			t.Errorf("expected table %q to exist: %v", tbl, err)
		}
	}
}

func TestForeignKeyEnforcement(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	defer db.Close()

	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	sessions := sqlite.NewSessionRepo(db)
	err = sessions.Create(ctx, &domain.Session{
		ID:        "sess-orphan",
		UserID:    99999,
		CSRFToken: "csrf",
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err == nil {
		t.Fatal("expected foreign key error inserting session for nonexistent user")
	}
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation wrapping FK failure, got: %v", err)
	}
}

func TestRepositoriesCRUD(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "crud.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Settings
	settings := sqlite.NewSettingsRepo(db)
	if installed, err := settings.IsInstalled(ctx); err != nil || installed {
		t.Fatalf("expected not installed initially, got installed=%v err=%v", installed, err)
	}
	if err := settings.SetMany(ctx, map[string]string{
		"site_name":    "NodeZero",
		"is_installed": "true",
	}); err != nil {
		t.Fatalf("settings SetMany: %v", err)
	}
	if installed, err := settings.IsInstalled(ctx); err != nil || !installed {
		t.Fatalf("expected installed=true, got %v err=%v", installed, err)
	}

	// Users & Sessions
	users := sqlite.NewUserRepo(db)
	u := &domain.User{Username: "sysop", PasswordHash: "argon2id-hash", Role: "admin"}
	if err := users.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	if cnt, err := users.Count(ctx); err != nil || cnt != 1 {
		t.Fatalf("expected user count 1, got %d err=%v", cnt, err)
	}
	fetchedUser, err := users.GetByUsername(ctx, "sysop")
	if err != nil || fetchedUser.ID != u.ID {
		t.Fatalf("get user by username: %+v err=%v", fetchedUser, err)
	}

	sessions := sqlite.NewSessionRepo(db)
	sess := &domain.Session{
		ID:        "sess-1",
		UserID:    u.ID,
		CSRFToken: "tok-1",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}
	if err := sessions.Create(ctx, sess); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if gotSess, err := sessions.Get(ctx, "sess-1"); err != nil || gotSess.CSRFToken != "tok-1" {
		t.Fatalf("get session: %+v err=%v", gotSess, err)
	}

	// Media
	mediaRepo := sqlite.NewMediaRepo(db)
	m := &domain.Media{
		ID:           "med-1",
		OriginalName: "avatar.png",
		StoredName:   "med-1.png",
		DitheredName: "med-1-dither.png",
		MimeType:     "image/png",
		SizeBytes:    1024,
		Width:        128,
		Height:       128,
	}
	if err := mediaRepo.Create(ctx, m); err != nil {
		t.Fatalf("create media: %v", err)
	}
	if list, err := mediaRepo.List(ctx); err != nil || len(list) != 1 {
		t.Fatalf("list media: len=%d err=%v", len(list), err)
	}

	// Posts & Revisions & Scheduled publish
	posts := sqlite.NewPostRepo(db)
	past := time.Now().UTC().Add(-time.Minute)
	p := &domain.Post{
		Slug:        "hello-go",
		Title:       "Why Go for CMS",
		Summary:     "Zero-bloat architecture",
		BodyMD:      "# Hello",
		BodyHTML:    "<h1>Hello</h1>",
		Status:      domain.PostStatusScheduled,
		Tags:        []string{"Go", "SQLite"},
		RevisionSHA: "abc123",
		PublishedAt: &past,
	}
	if err := posts.Create(ctx, p); err != nil {
		t.Fatalf("create post: %v", err)
	}
	if err := posts.AddRevision(ctx, &domain.PostRevision{
		PostID:      p.ID,
		RevisionSHA: "abc123",
		Title:       p.Title,
		BodyMD:      p.BodyMD,
	}); err != nil {
		t.Fatalf("add revision: %v", err)
	}
	nPub, err := posts.PublishScheduled(ctx, time.Now().UTC())
	if err != nil || nPub != 1 {
		t.Fatalf("expected 1 scheduled post published, got %d err=%v", nPub, err)
	}
	listedPosts, err := posts.List(ctx, domain.PostFilter{Status: domain.PostStatusPublished, Tag: "go"})
	if err != nil || len(listedPosts) != 1 {
		t.Fatalf("list published posts by tag: len=%d err=%v", len(listedPosts), err)
	}
	if revs, err := posts.ListRevisions(ctx, p.ID); err != nil || len(revs) != 1 {
		t.Fatalf("list revisions: len=%d err=%v", len(revs), err)
	}

	// Constructs & HealthChecks
	constructs := sqlite.NewConstructRepo(db)
	c := &domain.Construct{
		Slug:           "ghost-cms",
		Name:           "GHOST_CMS",
		Description:    "Embedded CMS engine",
		StackTags:      []string{"Go", "SQLite", "HTMX"},
		HealthcheckURL: "https://example.org/health",
		Status:         domain.ConstructStatusUnknown,
		IconMediaID:    &m.ID,
	}
	if err := constructs.Create(ctx, c); err != nil {
		t.Fatalf("create construct: %v", err)
	}
	if err := constructs.RecordHealthCheck(ctx, &domain.ConstructHealthCheck{
		ConstructID: c.ID,
		Status:      domain.ConstructStatusOnline,
		LatencyMS:   14,
		StatusCode:  200,
	}); err != nil {
		t.Fatalf("record health check: %v", err)
	}
	gotC, err := constructs.GetBySlug(ctx, "ghost-cms")
	if err != nil || gotC.Status != domain.ConstructStatusOnline || gotC.LastLatencyMS != 14 {
		t.Fatalf("unexpected construct after healthcheck: %+v err=%v", gotC, err)
	}
	checks, err := constructs.ListHealthChecks(ctx, c.ID, 10)
	if err != nil || len(checks) != 1 {
		t.Fatalf("list healthchecks: len=%d err=%v", len(checks), err)
	}

	// Analytics
	analytics := sqlite.NewAnalyticsRepo(db)
	now := time.Now().UTC()
	err = analytics.InsertBatch(ctx, []domain.AnalyticsEvent{
		{Path: "/", VisitorHash: "vh1", Referrer: "https://github.com", OS: "Linux", Browser: "Firefox", IsUnique: true, CreatedAt: now},
		{Path: "/datalogs/hello-go", VisitorHash: "vh1", Referrer: "", OS: "Linux", Browser: "Firefox", IsUnique: false, CreatedAt: now},
	})
	if err != nil {
		t.Fatalf("insert analytics batch: %v", err)
	}
	hasVisitor, err := analytics.HasVisitorToday(ctx, "vh1", now.Add(-time.Hour))
	if err != nil || !hasVisitor {
		t.Fatalf("expected visitor today=true, got %v err=%v", hasVisitor, err)
	}
	summary, err := analytics.GetSummary(ctx, now.Add(-24*time.Hour))
	if err != nil || summary.TotalViews != 2 || summary.UniqueVisitors != 1 {
		t.Fatalf("unexpected analytics summary: %+v err=%v", summary, err)
	}

	// VacuumInto & DBSizeBytes
	backupPath := filepath.Join(t.TempDir(), "backup.db")
	if err := db.VacuumInto(ctx, backupPath); err != nil {
		t.Fatalf("vacuum into: %v", err)
	}
	if sz, err := db.DBSizeBytes(ctx); err != nil || sz <= 0 {
		t.Fatalf("expected positive db size, got %d err=%v", sz, err)
	}
}

func TestModuleNamespacedMigrationsAndLegacyUpgrade(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	// Simulate legacy schema_migrations table without `module` column.
	if _, err := db.SQL().ExecContext(ctx, `
		CREATE TABLE schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		);
		INSERT INTO schema_migrations (version, name) VALUES (1, '0001_init.sql');
	`); err != nil {
		t.Fatalf("seed legacy table: %v", err)
	}

	// Ensure module migrations upgrade schema_migrations safely without clobbering core row.
	modFS := fstest.MapFS{
		"migrations/0001_mod_alpha.sql":      {Data: []byte(`CREATE TABLE IF NOT EXISTS mod_alpha_items (id INTEGER PRIMARY KEY, val TEXT NOT NULL);`)},
		"migrations/0001_mod_alpha.down.sql": {Data: []byte(`DROP TABLE IF EXISTS mod_alpha_items;`)},
	}
	if err := db.MigrateModule(ctx, "alpha", modFS); err != nil {
		t.Fatalf("migrate alpha: %v", err)
	}
	if err := db.MigrateModule(ctx, "alpha", modFS); err != nil {
		t.Fatalf("idempotent migrate alpha: %v", err)
	}

	coreVer, err := db.ModuleSchemaVersion(ctx, "core")
	if err != nil || coreVer != 1 {
		t.Fatalf("expected preserved core version 1, got %d err=%v", coreVer, err)
	}
	alphaVer, err := db.ModuleSchemaVersion(ctx, "alpha")
	if err != nil || alphaVer != 1 {
		t.Fatalf("expected alpha version 1, got %d err=%v", alphaVer, err)
	}

	// Verify rollback runs only alpha's down migration.
	if err := db.RollbackModule(ctx, "alpha", modFS, 0); err != nil {
		t.Fatalf("rollback alpha: %v", err)
	}
	alphaVer, err = db.ModuleSchemaVersion(ctx, "alpha")
	if err != nil || alphaVer != 0 {
		t.Fatalf("expected alpha version 0 after rollback, got %d err=%v", alphaVer, err)
	}
	if coreVer, err = db.ModuleSchemaVersion(ctx, "core"); err != nil || coreVer != 1 {
		t.Fatalf("rollback of alpha must not touch core version: %d err=%v", coreVer, err)
	}
}
