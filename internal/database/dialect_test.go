package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	for _, forbid := range []string{"AUTOINCREMENT", "PRAGMA", "COLLATE NOCASE", "INSERT OR IGNORE", "CREATE INDEX IF NOT EXISTS"} {
		if strings.Contains(strings.ToUpper(my), forbid) {
			t.Errorf("mysql DDL still contains %q:\n%s", forbid, my)
		}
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
		if strings.Contains(strings.ToUpper(sqlText), "DATETIME") && !strings.Contains(myUpper, "DATETIME(6)") {
			t.Errorf("[%s] mysql DDL missing DATETIME(6):\n%s", name, my)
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
		for _, want := range []string{"parseTime=true", "loc=UTC", "charset=utf8mb4", "tls=preferred"} {
			if !strings.Contains(dsn, want) {
				t.Fatalf("mysql DSN missing %q", want)
			}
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
