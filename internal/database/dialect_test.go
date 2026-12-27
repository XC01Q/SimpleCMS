package database

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/simplecms/simplecms/internal/config"
)

func TestRebindPostgres(t *testing.T) {
	d := DialectFor(EnginePostgres)

	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "no placeholders",
			in:   "SELECT 1 FROM users",
			want: "SELECT 1 FROM users",
		},
		{
			name: "simple placeholders",
			in:   "SELECT * FROM posts WHERE slug = ? AND status = ? LIMIT ?",
			want: "SELECT * FROM posts WHERE slug = $1 AND status = $2 LIMIT $3",
		},
		{
			name: "single-quoted literal skipped",
			in:   "SELECT '?' AS q, title FROM posts WHERE slug = ?",
			want: "SELECT '?' AS q, title FROM posts WHERE slug = $1",
		},
		{
			name: "escaped single quotes in literal",
			in:   "INSERT INTO posts (title, slug) VALUES ('it''s a test? really?', ?)",
			want: "INSERT INTO posts (title, slug) VALUES ('it''s a test? really?', $1)",
		},
		{
			name: "postgres E-string escaped quote",
			in:   `SELECT E'why\'s this? ok' FROM users WHERE id = ?`,
			want: `SELECT E'why\'s this? ok' FROM users WHERE id = $1`,
		},
		{
			name: "double-quoted identifier skipped",
			in:   `SELECT "col?name", "a""?b" FROM "tbl?" WHERE id = ? AND status = ?`,
			want: `SELECT "col?name", "a""?b" FROM "tbl?" WHERE id = $1 AND status = $2`,
		},
		{
			name: "line comment skipped",
			in:   "SELECT * FROM users -- filter by ?\nWHERE id = ? AND role = ?",
			want: "SELECT * FROM users -- filter by ?\nWHERE id = $1 AND role = $2",
		},
		{
			name: "block comment skipped",
			in:   "SELECT /* param ? ignored */ id FROM users WHERE name = ? /* ? */ AND active = ?",
			want: "SELECT /* param ? ignored */ id FROM users WHERE name = $1 /* ? */ AND active = $2",
		},
		{
			name: "dollar-quoted string skipped",
			in:   "SELECT $$is this a param? no$$ FROM users WHERE id = ?",
			want: "SELECT $$is this a param? no$$ FROM users WHERE id = $1",
		},
		{
			name: "mixed literals comments and args",
			in:   "UPDATE settings SET value = 'a?b''c?d' /* ? */ WHERE \"key?\" = ? -- trailing ?\nAND updated_at < ?",
			want: "UPDATE settings SET value = 'a?b''c?d' /* ? */ WHERE \"key?\" = $1 -- trailing ?\nAND updated_at < $2",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := d.Rebind(tc.in)
			if got != tc.want {
				t.Fatalf("Rebind(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
			}
		})
	}

	if got := DialectFor(EngineSQLite).Rebind("SELECT ? FROM t"); got != "SELECT ? FROM t" {
		t.Fatalf("sqlite Rebind modified query: %q", got)
	}
	if got := DialectFor(EngineMySQL).Rebind("SELECT ? FROM t"); got != "SELECT ? FROM t" {
		t.Fatalf("mysql Rebind modified query: %q", got)
	}
}

func TestTranslateDDLSynthetic(t *testing.T) {
	src := `
PRAGMA foreign_keys = ON;
-- A sample table with BLOB, DATETIME, COLLATE NOCASE, and literal 'INTEGER DATETIME'
CREATE TABLE IF NOT EXISTS sample_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    code TEXT NOT NULL UNIQUE COLLATE NOCASE,
    note TEXT NOT NULL DEFAULT 'INTEGER DATETIME BLOB',
    payload BLOB,
    score REAL NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_sample_code ON sample_items(code);
INSERT OR IGNORE INTO sample_items (code, note) VALUES ('a', 'hello');
`

	pg := DialectFor(EnginePostgres).TranslateDDL(src)
	for _, want := range []string{
		"BIGSERIAL PRIMARY KEY",
		"TIMESTAMPTZ",
		"BYTEA",
		"DOUBLE PRECISION",
		"ON CONFLICT DO NOTHING",
		"'INTEGER DATETIME BLOB'",
	} {
		if !strings.Contains(pg, want) {
			t.Errorf("postgres DDL missing %q:\n%s", want, pg)
		}
	}
	for _, forbid := range []string{"AUTOINCREMENT", "PRAGMA", "COLLATE NOCASE", "INSERT OR IGNORE"} {
		if strings.Contains(strings.ToUpper(pg), forbid) {
			t.Errorf("postgres DDL still contains %q:\n%s", forbid, pg)
		}
	}

	my := DialectFor(EngineMySQL).TranslateDDL(src)
	for _, want := range []string{
		"BIGINT AUTO_INCREMENT PRIMARY KEY",
		"VARCHAR(255)",
		"DATETIME(6)",
		"DEFAULT CURRENT_TIMESTAMP(6)",
		"LONGBLOB",
		"DOUBLE",
		"ENGINE=InnoDB DEFAULT CHARSET=utf8mb4",
		"INSERT IGNORE INTO",
		"CREATE INDEX idx_sample_code",
		"'INTEGER DATETIME BLOB'",
	} {
		if !strings.Contains(my, want) {
			t.Errorf("mysql DDL missing %q:\n%s", want, my)
		}
	}
	for _, forbid := range []string{"AUTOINCREMENT", "PRAGMA", "COLLATE NOCASE", "INSERT OR IGNORE", "CREATE INDEX IF NOT EXISTS", "CURRENT_TIMESTAMP(6)(6)"} {
		if strings.Contains(strings.ToUpper(my), forbid) {
			t.Errorf("mysql DDL still contains %q:\n%s", forbid, my)
		}
	}
}

func TestDialectQueryHelpers(t *testing.T) {
	now := time.Date(2026, 12, 24, 3, 45, 12, 123456789, time.FixedZone("EST", -5*3600))
	utc := now.UTC()
	var zero time.Time

	sq := DialectFor(EngineSQLite)
	pg := DialectFor(EnginePostgres)
	my := DialectFor(EngineMySQL)

	// FormatTime / FormatNullTime
	if got, ok := sq.FormatTime(now).(string); !ok || got != utc.Format(time.RFC3339Nano) {
		t.Fatalf("sqlite FormatTime = %T %v, want %q", sq.FormatTime(now), sq.FormatTime(now), utc.Format(time.RFC3339Nano))
	}
	if got, ok := pg.FormatTime(now).(time.Time); !ok || !got.Equal(utc) || got.Location() != time.UTC {
		t.Fatalf("postgres FormatTime = %T %v, want UTC %v", pg.FormatTime(now), pg.FormatTime(now), utc)
	}
	if got, ok := my.FormatTime(now).(time.Time); !ok || !got.Equal(utc) || got.Location() != time.UTC {
		t.Fatalf("mysql FormatTime = %T %v, want UTC %v", my.FormatTime(now), my.FormatTime(now), utc)
	}

	if ns, ok := sq.FormatNullTime(nil).(sql.NullString); !ok || ns.Valid {
		t.Fatalf("sqlite FormatNullTime(nil) = %#v", sq.FormatNullTime(nil))
	}
	if ns, ok := sq.FormatNullTime(&zero).(sql.NullString); !ok || ns.Valid {
		t.Fatalf("sqlite FormatNullTime(zero) = %#v", sq.FormatNullTime(&zero))
	}
	if ns, ok := sq.FormatNullTime(&now).(sql.NullString); !ok || !ns.Valid || ns.String != utc.Format(time.RFC3339Nano) {
		t.Fatalf("sqlite FormatNullTime(now) = %#v", sq.FormatNullTime(&now))
	}
	for _, tc := range []struct {
		name string
		d    Dialect
	}{{"postgres", pg}, {"mysql", my}} {
		if nt, ok := tc.d.FormatNullTime(nil).(sql.NullTime); !ok || nt.Valid {
			t.Fatalf("%s FormatNullTime(nil) = %#v", tc.name, tc.d.FormatNullTime(nil))
		}
		if nt, ok := tc.d.FormatNullTime(&zero).(sql.NullTime); !ok || nt.Valid {
			t.Fatalf("%s FormatNullTime(zero) = %#v", tc.name, tc.d.FormatNullTime(&zero))
		}
		if nt, ok := tc.d.FormatNullTime(&now).(sql.NullTime); !ok || !nt.Valid || !nt.Time.Equal(utc) || nt.Time.Location() != time.UTC {
			t.Fatalf("%s FormatNullTime(now) = %#v", tc.name, tc.d.FormatNullTime(&now))
		}
	}

	// InsertIgnorePrefix / Suffix
	if sq.InsertIgnorePrefix() != "INSERT OR IGNORE INTO" || sq.InsertIgnoreSuffix() != "" {
		t.Fatalf("unexpected sqlite insert ignore: %q / %q", sq.InsertIgnorePrefix(), sq.InsertIgnoreSuffix())
	}
	if pg.InsertIgnorePrefix() != "INSERT INTO" || pg.InsertIgnoreSuffix() != "ON CONFLICT DO NOTHING" {
		t.Fatalf("unexpected postgres insert ignore: %q / %q", pg.InsertIgnorePrefix(), pg.InsertIgnoreSuffix())
	}
	if my.InsertIgnorePrefix() != "INSERT IGNORE INTO" || my.InsertIgnoreSuffix() != "" {
		t.Fatalf("unexpected mysql insert ignore: %q / %q", my.InsertIgnorePrefix(), my.InsertIgnoreSuffix())
	}

	// UpsertClause
	wantConflict := "ON CONFLICT (\"key\") DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at"
	if got := sq.UpsertClause([]string{`"key"`}, []string{"value", "updated_at"}); got != wantConflict {
		t.Fatalf("sqlite UpsertClause = %q, want %q", got, wantConflict)
	}
	if got := pg.UpsertClause([]string{`"key"`}, []string{"value", "updated_at"}); got != wantConflict {
		t.Fatalf("postgres UpsertClause = %q, want %q", got, wantConflict)
	}
	wantMySQL := "ON DUPLICATE KEY UPDATE value = VALUES(value), updated_at = VALUES(updated_at)"
	if got := my.UpsertClause([]string{`"key"`}, []string{"value", "updated_at"}); got != wantMySQL {
		t.Fatalf("mysql UpsertClause = %q, want %q", got, wantMySQL)
	}
	if got := pg.UpsertClause([]string{"id"}, nil); got != "ON CONFLICT (id) DO NOTHING" {
		t.Fatalf("postgres UpsertClause no updates = %q", got)
	}
	if got := my.UpsertClause([]string{"id"}, nil); got != "" {
		t.Fatalf("mysql UpsertClause no updates = %q", got)
	}

	// DatePrefixExpr
	if got := sq.DatePrefixExpr("created_at"); got != "substr(created_at, 1, 10)" {
		t.Fatalf("sqlite DatePrefixExpr = %q", got)
	}
	if got := pg.DatePrefixExpr("created_at"); got != "TO_CHAR(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD')" {
		t.Fatalf("postgres DatePrefixExpr = %q", got)
	}
	if got := my.DatePrefixExpr("created_at"); got != "DATE_FORMAT(created_at, '%Y-%m-%d')" {
		t.Fatalf("mysql DatePrefixExpr = %q", got)
	}

	// BoolLiteral
	for _, tc := range []struct {
		name string
		d    Dialect
	}{{"sqlite", sq}, {"postgres", pg}, {"mysql", my}} {
		if tc.d.BoolLiteral(true) != "1" || tc.d.BoolLiteral(false) != "0" {
			t.Fatalf("%s BoolLiteral unexpected: %q/%q", tc.name, tc.d.BoolLiteral(true), tc.d.BoolLiteral(false))
		}
	}
}

func TestTranslateDDLMySQLEdgeCases(t *testing.T) {
	my := DialectFor(EngineMySQL)

	// Standalone ALTER TABLE for cross-migration known indexed TEXT column
	alt := "ALTER TABLE posts ADD COLUMN translation_group TEXT NOT NULL DEFAULT '';"
	got := my.TranslateDDL(alt)
	if !strings.Contains(got, "VARCHAR(255)") {
		t.Fatalf("expected VARCHAR(255) for posts.translation_group, got:\n%s", got)
	}

	// Functional index wrapping (idempotent)
	idx := "CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username_nocase ON users(LOWER(username));"
	gotIdx := my.TranslateDDL(idx)
	if !strings.Contains(gotIdx, "ON users((LOWER(username)))") {
		t.Fatalf("expected MySQL 8.4 double-wrapped functional index, got:\n%s", gotIdx)
	}
	if gotAgain := my.TranslateDDL(gotIdx); strings.Contains(gotAgain, "(((LOWER") {
		t.Fatalf("functional index wrapping not idempotent:\n%s", gotAgain)
	}

	// DEFAULT CURRENT_TIMESTAMP not doubled when already precision-qualified
	ts := "CREATE TABLE t (a DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP, b DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6));"
	gotTS := my.TranslateDDL(ts)
	if !strings.Contains(gotTS, "DEFAULT CURRENT_TIMESTAMP(6)") {
		t.Fatalf("expected DEFAULT CURRENT_TIMESTAMP(6), got:\n%s", gotTS)
	}
	if strings.Contains(gotTS, "CURRENT_TIMESTAMP(6)(6)") {
		t.Fatalf("doubled CURRENT_TIMESTAMP precision:\n%s", gotTS)
	}

	// Reserved column key quoted in CREATE TABLE, REFERENCES, INSERT, SELECT
	keySQL := `
CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS role_permissions (
    role_id INTEGER NOT NULL,
    permission_key TEXT NOT NULL REFERENCES permissions(key) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_key)
);
INSERT OR IGNORE INTO permissions (key, module_id) VALUES ('a', 'b');
SELECT r.id, p.key FROM roles r, permissions p WHERE p.key IN ('a');
`
	gotKey := my.TranslateDDL(keySQL)
	for _, want := range []string{
		`"key" VARCHAR(255) PRIMARY KEY`,
		`REFERENCES permissions("key")`,
		`INSERT IGNORE INTO permissions ("key", module_id)`,
		`p."key"`,
	} {
		if !strings.Contains(gotKey, want) {
			t.Errorf("mysql key quoting missing %q:\n%s", want, gotKey)
		}
	}
}

func TestCommentReportsPartialIndexAndDerivedDelete(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "modules", "comments", "migrations", "0002_comment_reports.sql"))
	if err != nil {
		t.Fatalf("read 0002_comment_reports.sql: %v", err)
	}
	src := string(raw)
	pgDDL := DialectFor(EnginePostgres).TranslateDDL(src)
	if !strings.Contains(pgDDL, "WHERE reporter_id > 0;") {
		t.Fatalf("expected postgres DDL to preserve partial unique index, got:\n%s", pgDDL)
	}
	myDDL := DialectFor(EngineMySQL).TranslateDDL(src)
	if strings.Contains(myDDL, "CREATE UNIQUE INDEX") {
		t.Fatalf("expected mysql DDL to omit partial unique index, got:\n%s", myDDL)
	}
	if !strings.Contains(myDDL, "AS keep_rows") {
		t.Fatalf("expected mysql DDL to preserve derived-table DELETE (avoids ERROR 1093), got:\n%s", myDDL)
	}
}

func TestTranslateDDLAllRepoMigrations(t *testing.T) {
	coreFiles, err := filepath.Glob(filepath.Join("..", "repository", "sqlite", "migrations", "*.sql"))
	if err != nil {
		t.Fatalf("glob core migrations: %v", err)
	}
	modFiles, err := filepath.Glob(filepath.Join("..", "modules", "*", "migrations", "*.sql"))
	if err != nil {
		t.Fatalf("glob module migrations: %v", err)
	}
	files := append(coreFiles, modFiles...)
	if len(files) < 15 {
		t.Fatalf("expected at least 15 migration files, found %d", len(files))
	}

	pgDialect := DialectFor(EnginePostgres)
	myDialect := DialectFor(EngineMySQL)

	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		sqlText := string(raw)
		name := filepath.ToSlash(f)

		pg := pgDialect.TranslateDDL(sqlText)
		if strings.TrimSpace(pg) == "" {
			t.Errorf("postgres translation empty for %s", name)
		}
		pgUpper := strings.ToUpper(pg)
		for _, forbid := range []string{"AUTOINCREMENT", "PRAGMA ", "COLLATE NOCASE", "INSERT OR IGNORE"} {
			if strings.Contains(pgUpper, forbid) {
				t.Errorf("[%s] postgres DDL still contains %q:\n%s", name, forbid, pg)
			}
		}
		if strings.Contains(strings.ToUpper(sqlText), "INTEGER PRIMARY KEY AUTOINCREMENT") && !strings.Contains(pgUpper, "BIGSERIAL PRIMARY KEY") {
			t.Errorf("[%s] postgres DDL missing BIGSERIAL PRIMARY KEY:\n%s", name, pg)
		}
		if strings.Contains(strings.ToUpper(sqlText), "DATETIME") && !strings.Contains(pgUpper, "TIMESTAMPTZ") {
			t.Errorf("[%s] postgres DDL missing TIMESTAMPTZ:\n%s", name, pg)
		}

		my := myDialect.TranslateDDL(sqlText)
		if strings.TrimSpace(my) == "" {
			t.Errorf("mysql translation empty for %s", name)
		}
		myUpper := strings.ToUpper(my)
		for _, forbid := range []string{"AUTOINCREMENT", "PRAGMA ", "COLLATE NOCASE", "INSERT OR IGNORE", "CREATE INDEX IF NOT EXISTS", "CREATE UNIQUE INDEX IF NOT EXISTS"} {
			if strings.Contains(myUpper, forbid) {
				t.Errorf("[%s] mysql DDL still contains %q:\n%s", name, forbid, my)
			}
		}
		if strings.Contains(strings.ToUpper(sqlText), "CREATE TABLE") && !strings.Contains(my, "ENGINE=InnoDB DEFAULT CHARSET=utf8mb4") {
			t.Errorf("[%s] mysql DDL missing InnoDB/utf8mb4 table option:\n%s", name, my)
		}
		if strings.Contains(strings.ToUpper(sqlText), "INTEGER PRIMARY KEY AUTOINCREMENT") && !strings.Contains(myUpper, "BIGINT AUTO_INCREMENT PRIMARY KEY") {
			t.Errorf("[%s] mysql DDL missing BIGINT AUTO_INCREMENT PRIMARY KEY:\n%s", name, my)
		}
		if strings.Contains(sqlText, `"`) {
			t.Errorf("[%s] source SQL contains double quotes (forbidden for cross-engine ANSI_QUOTES compatibility)", name)
		}

		if strings.Contains(strings.ToUpper(sqlText), "DATETIME") && !strings.Contains(myUpper, "DATETIME(6)") {
			t.Errorf("[%s] mysql DDL missing DATETIME(6):\n%s", name, my)
		}
		if strings.Contains(strings.ToUpper(sqlText), "DEFAULT CURRENT_TIMESTAMP") {
			if !strings.Contains(myUpper, "DEFAULT CURRENT_TIMESTAMP(6)") {
				t.Errorf("[%s] mysql DDL missing DEFAULT CURRENT_TIMESTAMP(6):\n%s", name, my)
			}
			if strings.Contains(myUpper, "CURRENT_TIMESTAMP(6)(6)") {
				t.Errorf("[%s] mysql DDL doubled CURRENT_TIMESTAMP precision:\n%s", name, my)
			}
		}
		if strings.Contains(sqlText, "ON users(LOWER(username))") && !strings.Contains(my, "ON users((LOWER(username)))") {
			t.Errorf("[%s] mysql DDL missing double-wrapped functional index ON users((LOWER(username))):\n%s", name, my)
		}
		if (strings.Contains(name, "0001_init.sql") || strings.Contains(name, "0001_rbac.sql")) && !strings.Contains(my, `"key"`) {
			t.Errorf("[%s] mysql DDL missing quoted \"key\" column:\n%s", name, my)
		}
		if strings.Contains(name, "0001_rbac.sql") {
			if !strings.Contains(my, `REFERENCES permissions("key")`) || !strings.Contains(my, `p."key"`) {
				t.Errorf("[%s] mysql DDL missing quoted permissions key references:\n%s", name, my)
			}
		}
		if strings.Contains(name, "0004_i18n.sql") && strings.Count(my, "VARCHAR(255)") < 2 {
			t.Errorf("[%s] mysql DDL expected VARCHAR(255) for translation_group columns:\n%s", name, my)
		}
	}
}

func TestConfigValidationAndPasswordRedaction(t *testing.T) {
	const secret = "SuperS3cr3t!Pass@Word#2026"

	t.Run("ConfigFromAppConfig", func(t *testing.T) {
		appCfg := config.Config{
			DBEngine:   "postgresql",
			DBPath:     "./data/test.db",
			DBHost:     "db.example.com",
			DBPort:     5433,
			DBName:     "simplecms",
			DBUser:     "cmsuser",
			DBPassword: secret,
			DBTLS:      "verify-full",
		}
		cfg := ConfigFromAppConfig(appCfg)
		if cfg.Engine != EnginePostgres || cfg.Port != 5433 || cfg.TLS != "verify-full" || cfg.Password != secret {
			t.Fatalf("unexpected mapped config: %+v", cfg)
		}
	})

	t.Run("BuildDSN postgres", func(t *testing.T) {
		cfg := Config{
			Engine:   EnginePostgres,
			Host:     "db.example.com",
			Port:     5432,
			Name:     "simplecms",
			User:     "cmsuser",
			Password: secret,
			TLS:      "require",
		}
		driver, dsn, err := BuildDSN(cfg)
		if err != nil {
			t.Fatalf("BuildDSN failed: %v", err)
		}
		if driver != "pgx" {
			t.Fatalf("expected driver pgx, got %q", driver)
		}
		if !strings.Contains(dsn, "sslmode=require") || !strings.HasPrefix(dsn, "postgres://") {
			t.Fatalf("unexpected postgres DSN format")
		}
		summary := RedactedSummary(cfg)
		if strings.Contains(summary, secret) {
			t.Fatalf("RedactedSummary leaked password: %q", summary)
		}
		if !strings.Contains(summary, "sslmode=require") {
			t.Fatalf("RedactedSummary missing sslmode: %q", summary)
		}
	})

	t.Run("BuildDSN mysql", func(t *testing.T) {
		cfg := Config{
			Engine:   EngineMySQL,
			Host:     "mysql.example.com",
			Port:     3306,
			Name:     "simplecms",
			User:     "cmsuser",
			Password: secret,
			TLS:      "prefer",
		}
		driver, dsn, err := BuildDSN(cfg)
		if err != nil {
			t.Fatalf("BuildDSN failed: %v", err)
		}
		if driver != "mysql" {
			t.Fatalf("expected driver mysql, got %q", driver)
		}
		for _, want := range []string{"parseTime=true", "loc=UTC", "charset=utf8mb4", "tls=preferred", "sql_mode="} {
			if !strings.Contains(dsn, want) {
				t.Fatalf("mysql DSN missing %q: %s", want, dsn)
			}
		}
		parsed, err := mysql.ParseDSN(dsn)
		if err != nil {
			t.Fatalf("mysql.ParseDSN failed: %v", err)
		}
		wantSQLMode := "'ANSI_QUOTES,STRICT_TRANS_TABLES,NO_ZERO_IN_DATE,NO_ZERO_DATE,ERROR_FOR_DIVISION_BY_ZERO,NO_ENGINE_SUBSTITUTION'"
		if gotMode := parsed.Params["sql_mode"]; gotMode != wantSQLMode {
			t.Fatalf("mysql sql_mode = %q, want %q", gotMode, wantSQLMode)
		}
		summary := RedactedSummary(cfg)
		if strings.Contains(summary, secret) {
			t.Fatalf("RedactedSummary leaked password: %q", summary)
		}
	})

	t.Run("BuildDSN sqlite", func(t *testing.T) {
		cfg := Config{Engine: EngineSQLite, Path: filepath.Join(t.TempDir(), "app.db")}
		driver, dsn, err := BuildDSN(cfg)
		if err != nil {
			t.Fatalf("BuildDSN sqlite failed: %v", err)
		}
		if driver != "sqlite" {
			t.Fatalf("expected sqlite driver, got %q", driver)
		}
		for _, want := range []string{"journal_mode%28WAL%29", "foreign_keys%281%29"} {
			if !strings.Contains(dsn, want) {
				t.Fatalf("sqlite DSN missing %q: %s", want, dsn)
			}
		}
	})

	invalidCases := []struct {
		name string
		cfg  Config
	}{
		{"empty sqlite path", Config{Engine: EngineSQLite, Path: ""}},
		{"invalid engine", Config{Engine: "oracle", Password: secret}},
		{"pg missing host", Config{Engine: EnginePostgres, Name: "db", User: "u", Password: secret}},
		{"pg missing name", Config{Engine: EnginePostgres, Host: "h", User: "u", Password: secret}},
		{"pg missing user", Config{Engine: EnginePostgres, Host: "h", Name: "db", Password: secret}},
		{"pg bad port", Config{Engine: EnginePostgres, Host: "h", Port: 70000, Name: "db", User: "u", Password: secret}},
		{"pg unsafe tls", Config{Engine: EnginePostgres, Host: "h", Name: "db", User: "u", TLS: "insecure", Password: secret}},
		{"mysql skip-verify rejected", Config{Engine: EngineMySQL, Host: "h", Name: "db", User: "u", TLS: "skip-verify", Password: secret}},
		{"mysql bogus tls", Config{Engine: EngineMySQL, Host: "h", Name: "db", User: "u", TLS: "none", Password: secret}},
		{"control char in host", Config{Engine: EnginePostgres, Host: "h\n" + secret, Name: "db", User: "u", Password: secret}},
	}
	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			_, _, err := BuildDSN(tc.cfg)
			if err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("error leaked password for %s: %v", tc.name, err)
			}
		})
	}
}

func TestConnectionSQLiteTempFile(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "testconn.db")
	cfg := Config{Engine: EngineSQLite, Path: dbPath}

	if err := TestConnection(ctx, cfg); err != nil {
		t.Fatalf("TestConnection sqlite failed: %v", err)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("expected sqlite file to exist after TestConnection: %v", err)
	}
}

func TestMySQLExistingIndex(t *testing.T) {
	const source = "-- shared index\nCREATE INDEX IF NOT EXISTS idx_user ON codes(user_id);"
	stmt := SplitStatements(translateDDLMySQL(source))[0]
	duplicate := &mysql.MySQLError{Number: 1061}
	if !IsMySQLExistingIndex(source, stmt, duplicate) {
		t.Fatal("expected conditional index creation to tolerate an existing index")
	}
	if IsMySQLExistingIndex(stmt, stmt, duplicate) ||
		IsMySQLExistingIndex(source, stmt, &mysql.MySQLError{Number: 1062}) ||
		IsMySQLExistingIndex(source, "CREATE INDEX idx_user ON other(user_id)", duplicate) {
		t.Fatal("unexpected migration error ignored")
	}
}
