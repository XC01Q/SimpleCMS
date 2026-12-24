package database

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestDatabaseIntegration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "integration.db")

	cfg := Config{
		Engine:       EngineSQLite,
		Path:         dbPath,
		MaxOpenConns: 2,
		MaxIdleConns: 2,
	}

	db, err := Open(ctx, cfg)
	if err != nil {
		t.Fatalf("Open sqlite: %v", err)
	}
	defer db.Close()

	if db.Engine() != EngineSQLite {
		t.Fatalf("expected sqlite engine, got %q", db.Engine())
	}
	if err := db.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	// Create minimal schema covering migrations, settings, users, posts, and live sessions.
	ddl := `
CREATE TABLE schema_migrations (
	module TEXT NOT NULL,
	version INTEGER NOT NULL,
	name TEXT NOT NULL,
	PRIMARY KEY (module, version)
);
CREATE TABLE settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL DEFAULT ''
);
CREATE TABLE users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL DEFAULT 'admin'
);
CREATE TABLE sessions (
	id TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	csrf_token TEXT NOT NULL
);
CREATE TABLE posts (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	slug TEXT NOT NULL UNIQUE,
	title TEXT NOT NULL
);
`
	if _, err := db.SQL().ExecContext(ctx, ddl); err != nil {
		t.Fatalf("exec DDL: %v", err)
	}

	// Seed records including a secret setting and a live session that must NOT be exported.
	if _, err := db.SQL().ExecContext(ctx, "INSERT INTO schema_migrations (module, version, name) VALUES ('core', 6, '0006_phase11_security.sql')"); err != nil {
		t.Fatalf("seed migration: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, "INSERT INTO settings (key, value) VALUES ('site_name', 'SimpleCMS Test'), ('turnstile_secret', 'SECRET_SHOULD_NOT_EXPORT'), ('smtp_pass', 'SMTP_SECRET')"); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, "INSERT INTO users (username, password_hash, role) VALUES ('alice', 'hash-alice', 'admin')"); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, "INSERT INTO sessions (id, user_id, csrf_token) VALUES ('live-sess-123', 1, 'csrf-abc')"); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, "INSERT INTO posts (slug, title) VALUES ('hello-world', 'Hello World')"); err != nil {
		t.Fatalf("seed post: %v", err)
	}

	// Verify transaction rollback leaves no partial write.
	tx, err := db.SQL().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO posts (slug, title) VALUES ('rolled-back', 'Should Disappear')"); err != nil {
		t.Fatalf("insert in tx: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback tx: %v", err)
	}
	var count int
	if err := db.SQL().QueryRowContext(ctx, "SELECT COUNT(*) FROM posts").Scan(&count); err != nil {
		t.Fatalf("count posts: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected 1 post after rollback, got %d", count)
	}

	// Export logical JSON backup.
	backupPath := filepath.Join(dir, "backup.json")
	exported, err := ExportLogicalJSON(ctx, db, backupPath)
	if err != nil {
		t.Fatalf("ExportLogicalJSON: %v", err)
	}
	if exported.Format != LogicalBackupFormat {
		t.Fatalf("unexpected format: %q", exported.Format)
	}
	if exported.SchemaVersions["core"] != 6 {
		t.Fatalf("expected core schema version 6, got %d", exported.SchemaVersions["core"])
	}

	rawJSON, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("read backup file: %v", err)
	}
	jsonText := string(rawJSON)
	for _, secret := range []string{"SECRET_SHOULD_NOT_EXPORT", "SMTP_SECRET", "live-sess-123", "csrf-abc"} {
		if strings.Contains(jsonText, secret) {
			t.Fatalf("logical backup leaked %q", secret)
		}
	}
	if !strings.Contains(jsonText, "hello-world") || !strings.Contains(jsonText, "SimpleCMS Test") {
		t.Fatalf("logical backup missing expected data")
	}

	// Mutate DB and re-import to verify round-trip.
	if _, err := db.SQL().ExecContext(ctx, "DELETE FROM posts; DELETE FROM settings WHERE key = 'site_name';"); err != nil {
		t.Fatalf("clear db: %v", err)
	}
	if _, err := ImportLogicalJSON(ctx, db, backupPath); err != nil {
		t.Fatalf("ImportLogicalJSON: %v", err)
	}
	var title, siteName string
	if err := db.SQL().QueryRowContext(ctx, "SELECT title FROM posts WHERE slug = 'hello-world'").Scan(&title); err != nil {
		t.Fatalf("query restored post: %v", err)
	}
	if title != "Hello World" {
		t.Fatalf("unexpected restored post title: %q", title)
	}
	if err := db.SQL().QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'site_name'").Scan(&siteName); err != nil {
		t.Fatalf("query restored setting: %v", err)
	}
	if siteName != "SimpleCMS Test" {
		t.Fatalf("unexpected restored site_name: %q", siteName)
	}

	// Verify tampered backup referencing forbidden/unknown tables is rejected.
	tampered := LogicalBackup{
		Format: LogicalBackupFormat,
		Engine: "sqlite",
		Tables: map[string][]map[string]any{
			"sessions": {{"id": "evil"}},
		},
	}
	tamperedBytes, _ := json.Marshal(tampered)
	tamperedPath := filepath.Join(dir, "tampered.json")
	if err := os.WriteFile(tamperedPath, tamperedBytes, 0o600); err != nil {
		t.Fatalf("write tampered backup: %v", err)
	}
	if _, err := ImportLogicalJSON(ctx, db, tamperedPath); err == nil {
		t.Fatalf("expected error importing forbidden sessions table")
	}
}

func TestPostgresIntegration(t *testing.T) {
	rawDSN := strings.TrimSpace(os.Getenv("SIMPLECMS_TEST_PG_DSN"))
	if rawDSN == "" {
		t.Skip("SIMPLECMS_TEST_PG_DSN not set; skipping PostgreSQL integration test")
	}
	u, err := url.Parse(rawDSN)
	if err != nil {
		t.Fatalf("parse SIMPLECMS_TEST_PG_DSN: %v", err)
	}
	port, _ := strconv.Atoi(u.Port())
	pass, _ := u.User.Password()
	cfg := Config{
		Engine:   EnginePostgres,
		Host:     u.Hostname(),
		Port:     port,
		Name:     strings.TrimPrefix(u.Path, "/"),
		User:     u.User.Username(),
		Password: pass,
		TLS:      u.Query().Get("sslmode"),
	}
	ctx := context.Background()
	db, err := Open(ctx, cfg)
	if err != nil {
		t.Fatalf("Open postgres: %v", err)
	}
	defer db.Close()

	if err := db.Ping(ctx); err != nil {
		t.Fatalf("Ping postgres: %v", err)
	}
	var one int
	if err := db.SQL().QueryRowContext(ctx, db.Dialect().Rebind("SELECT ?::int"), 1).Scan(&one); err != nil || one != 1 {
		t.Fatalf("postgres query check failed: one=%d err=%v", one, err)
	}
}

func TestMySQLIntegration(t *testing.T) {
	rawDSN := strings.TrimSpace(os.Getenv("SIMPLECMS_TEST_MYSQL_DSN"))
	if rawDSN == "" {
		t.Skip("SIMPLECMS_TEST_MYSQL_DSN not set; skipping MySQL integration test")
	}
	u, err := url.Parse(rawDSN)
	if err != nil {
		t.Fatalf("parse SIMPLECMS_TEST_MYSQL_DSN: %v", err)
	}
	port, _ := strconv.Atoi(u.Port())
	pass, _ := u.User.Password()
	cfg := Config{
		Engine:   EngineMySQL,
		Host:     u.Hostname(),
		Port:     port,
		Name:     strings.TrimPrefix(u.Path, "/"),
		User:     u.User.Username(),
		Password: pass,
		TLS:      u.Query().Get("tls"),
	}
	ctx := context.Background()
	db, err := Open(ctx, cfg)
	if err != nil {
		t.Fatalf("Open mysql: %v", err)
	}
	defer db.Close()

	if err := db.Ping(ctx); err != nil {
		t.Fatalf("Ping mysql: %v", err)
	}
	var one int
	if err := db.SQL().QueryRowContext(ctx, db.Dialect().Rebind("SELECT ?"), 1).Scan(&one); err != nil || one != 1 {
		t.Fatalf("mysql query check failed: one=%d err=%v", one, err)
	}
}
