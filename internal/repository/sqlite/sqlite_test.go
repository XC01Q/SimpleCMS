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

func TestSessionCountActive(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	users := sqlite.NewUserRepo(db)
	u1 := &domain.User{Username: "alice", PasswordHash: "h1", Role: "admin"}
	u2 := &domain.User{Username: "bob", PasswordHash: "h2", Role: "editor"}
	if err := users.Create(ctx, u1); err != nil {
		t.Fatalf("create u1: %v", err)
	}
	if err := users.Create(ctx, u2); err != nil {
		t.Fatalf("create u2: %v", err)
	}

	sessions := sqlite.NewSessionRepo(db)
	now := time.Now().UTC().Truncate(time.Second)

	fixtures := []*domain.Session{
		{ID: "u1-active-1", UserID: u1.ID, CSRFToken: "c1", ExpiresAt: now.Add(time.Hour)},
		{ID: "u1-active-2", UserID: u1.ID, CSRFToken: "c2", ExpiresAt: now.Add(2 * time.Hour)},
		{ID: "u1-exact-now", UserID: u1.ID, CSRFToken: "c3", ExpiresAt: now},
		{ID: "u1-expired", UserID: u1.ID, CSRFToken: "c4", ExpiresAt: now.Add(-time.Minute)},
		{ID: "u2-active-1", UserID: u2.ID, CSRFToken: "c5", ExpiresAt: now.Add(30 * time.Minute)},
		{ID: "u2-expired", UserID: u2.ID, CSRFToken: "c6", ExpiresAt: now.Add(-time.Hour)},
	}
	for _, s := range fixtures {
		if err := sessions.Create(ctx, s); err != nil {
			t.Fatalf("create session %s: %v", s.ID, err)
		}
	}

	total, err := sessions.CountActive(ctx, now)
	if err != nil || total != 3 {
		t.Fatalf("expected 3 active sessions, got %d err=%v", total, err)
	}
	u1Count, err := sessions.CountActiveByUser(ctx, u1.ID, now)
	if err != nil || u1Count != 2 {
		t.Fatalf("expected 2 active sessions for u1, got %d err=%v", u1Count, err)
	}
	u2Count, err := sessions.CountActiveByUser(ctx, u2.ID, now)
	if err != nil || u2Count != 1 {
		t.Fatalf("expected 1 active session for u2, got %d err=%v", u2Count, err)
	}
	noneCount, err := sessions.CountActiveByUser(ctx, 99999, now)
	if err != nil || noneCount != 0 {
		t.Fatalf("expected 0 active sessions for nonexistent user, got %d err=%v", noneCount, err)
	}
}

func TestNotFoundRepoRecordAndEviction(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	repo := sqlite.NewNotFoundRepo(db)
	if err := repo.Record(ctx, "/missing-a", "example.com", 2); err != nil {
		t.Fatalf("record /missing-a first: %v", err)
	}
	// Recording again with empty refererHost must preserve existing referer_host and increment hits.
	if err := repo.Record(ctx, "/missing-a", "", 2); err != nil {
		t.Fatalf("record /missing-a second: %v", err)
	}
	top, err := repo.ListTop(ctx, 10)
	if err != nil {
		t.Fatalf("list top after second /missing-a: %v", err)
	}
	if len(top) != 1 || top[0].Hits != 2 || top[0].RefererHost != "example.com" {
		t.Fatalf("expected hits=2 and preserved referer_host=example.com, got %+v", top)
	}
	if err := repo.Record(ctx, "/missing-b", "other.example", 2); err != nil {
		t.Fatalf("record /missing-b: %v", err)
	}
	if err := repo.Record(ctx, "/missing-c", "", 2); err != nil {
		t.Fatalf("record /missing-c: %v", err)
	}

	top, err = repo.ListTop(ctx, 10)
	if err != nil {
		t.Fatalf("list top: %v", err)
	}
	if len(top) != 2 {
		t.Fatalf("expected cap of 2 rows after eviction, got %d: %+v", len(top), top)
	}

	// Recording /missing-a again should insert cleanly with hits=1 if evicted or hits=3 if kept.
	if err := repo.Record(ctx, "/missing-a", "ref.example", 10); err != nil {
		t.Fatalf("record /missing-a after eviction: %v", err)
	}
	top, err = repo.ListTop(ctx, 10)
	if err != nil {
		t.Fatalf("list top after re-record: %v", err)
	}
	foundA := false
	for _, e := range top {
		if e.Path == "/missing-a" {
			foundA = true
			if e.Hits < 1 || e.RefererHost != "ref.example" {
				t.Fatalf("unexpected /missing-a entry: %+v", e)
			}
		}
	}
	if !foundA {
		t.Fatalf("expected /missing-a in top list: %+v", top)
	}
}
