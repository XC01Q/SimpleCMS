package database

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCLISecurityValidationAndArgs(t *testing.T) {
	badConfigs := []struct {
		name string
		cfg  Config
	}{
		{"host starts with dash", Config{Engine: EngineMySQL, Host: "--ssl-mode=DISABLED", Name: "app", User: "u"}},
		{"user starts with dash", Config{Engine: EngineMySQL, Host: "db.example.com", Name: "app", User: "-p"}},
		{"db name starts with double dash", Config{Engine: EngineMySQL, Host: "db.example.com", Name: "--execute=SELECT 1", User: "u"}},
		{"pg db name starts with dash", Config{Engine: EnginePostgres, Host: "db.example.com", Name: "-f/tmp/x", User: "u"}},
	}

	ctx := context.Background()
	tmpFile := filepath.Join(t.TempDir(), "dump.sql")
	if err := os.WriteFile(tmpFile, []byte("-- test\n"), 0o600); err != nil {
		t.Fatalf("write temp dump: %v", err)
	}

	for _, tc := range badConfigs {
		t.Run("reject/"+tc.name, func(t *testing.T) {
			if err := validateCLIConfig(tc.cfg); err == nil {
				t.Fatalf("expected validateCLIConfig error for %s", tc.name)
			}
			if tc.cfg.Engine == EngineMySQL {
				if err := ExportMySQLDump(ctx, tc.cfg, filepath.Join(t.TempDir(), "out.sql")); err == nil {
					t.Fatalf("expected ExportMySQLDump error for %s", tc.name)
				}
				if err := RestoreMySQLDump(ctx, tc.cfg, tmpFile); err == nil {
					t.Fatalf("expected RestoreMySQLDump error for %s", tc.name)
				}
			} else {
				if err := ExportPostgresDump(ctx, tc.cfg, filepath.Join(t.TempDir(), "out.sql")); err == nil {
					t.Fatalf("expected ExportPostgresDump error for %s", tc.name)
				}
				if err := RestorePostgresDump(ctx, tc.cfg, tmpFile); err == nil {
					t.Fatalf("expected RestorePostgresDump error for %s", tc.name)
				}
			}
		})
	}

	t.Run("mysql TLS flags and end-of-options separator", func(t *testing.T) {
		cases := []struct {
			tls  string
			want string
		}{
			{"", "--ssl-mode=PREFERRED"},
			{"prefer", "--ssl-mode=PREFERRED"},
			{"preferred", "--ssl-mode=PREFERRED"},
			{"disable", "--ssl-mode=DISABLED"},
			{"false", "--ssl-mode=DISABLED"},
			{"require", "--ssl-mode=REQUIRED"},
			{"true", "--ssl-mode=REQUIRED"},
			{"verify-ca", "--ssl-mode=VERIFY_CA"},
			{"verify-full", "--ssl-mode=VERIFY_IDENTITY"},
		}
		for _, tc := range cases {
			cfg := Config{
				Engine: EngineMySQL,
				Host:   "mysql.example.com",
				Port:   3306,
				Name:   "simplecms",
				User:   "cms",
				TLS:    tc.tls,
			}
			dumpArgs, err := buildMySQLDumpArgs(cfg, "/tmp/out.sql")
			if err != nil {
				t.Fatalf("buildMySQLDumpArgs(tls=%q): %v", tc.tls, err)
			}
			if !slices.Contains(dumpArgs, tc.want) {
				t.Fatalf("dumpArgs missing %q: %v", tc.want, dumpArgs)
			}
			if n := len(dumpArgs); n < 2 || dumpArgs[n-2] != "--" || dumpArgs[n-1] != "simplecms" {
				t.Fatalf("expected '-- simplecms' at end of dumpArgs, got %v", dumpArgs)
			}

			restoreArgs, err := buildMySQLRestoreArgs(cfg)
			if err != nil {
				t.Fatalf("buildMySQLRestoreArgs(tls=%q): %v", tc.tls, err)
			}
			if !slices.Contains(restoreArgs, tc.want) {
				t.Fatalf("restoreArgs missing %q: %v", tc.want, restoreArgs)
			}
			if n := len(restoreArgs); n < 2 || restoreArgs[n-2] != "--" || restoreArgs[n-1] != "simplecms" {
				t.Fatalf("expected '-- simplecms' at end of restoreArgs, got %v", restoreArgs)
			}
		}

		if _, err := mysqlSSLModeArg("skip-verify"); err == nil {
			t.Fatal("expected error for invalid mysql TLS mode")
		}
	})

	t.Run("postgres args use equals form", func(t *testing.T) {
		cfg := Config{
			Engine: EnginePostgres,
			Host:   "pg.example.com",
			Port:   5432,
			Name:   "simplecms",
			User:   "cms",
		}
		dumpArgs := buildPostgresDumpArgs(cfg, "/tmp/pg.sql")
		for _, want := range []string{"--host=pg.example.com", "--port=5432", "--username=cms", "--dbname=simplecms", "--file=/tmp/pg.sql"} {
			if !slices.Contains(dumpArgs, want) {
				t.Fatalf("pg dumpArgs missing %q: %v", want, dumpArgs)
			}
		}
		restoreArgs := buildPostgresRestoreArgs(cfg, "/tmp/pg.sql")
		for _, want := range []string{"--host=pg.example.com", "--port=5432", "--username=cms", "--dbname=simplecms", "--file=/tmp/pg.sql"} {
			if !slices.Contains(restoreArgs, want) {
				t.Fatalf("pg restoreArgs missing %q: %v", want, restoreArgs)
			}
		}
	})
}

func TestBuildMinimalCLIEnv(t *testing.T) {
	base := []string{
		"PATH=/usr/bin:/bin",
		"HOME=/home/app",
		"TMPDIR=/tmp",
		"TEMP=/tmp",
		"TMP=/tmp",
		"systemroot=C:\\Windows",
		"SIMPLECMS_SECRET=must-not-leak-1",
		"SIMPLECMS_METRICS_TOKEN=must-not-leak-2",
		"SIMPLECMS_SMTP_PASS=must-not-leak-3",
		"SIMPLECMS_TURNSTILE_SECRET=must-not-leak-4",
		"UNRELATED_VAR=also-dropped",
	}

	env := buildMinimalCLIEnv(base, "PGPASSWORD=dbpass", "PGSSLMODE=require")
	joined := strings.Join(env, "\n")

	for _, want := range []string{
		"PATH=/usr/bin:/bin",
		"HOME=/home/app",
		"TMPDIR=/tmp",
		"TEMP=/tmp",
		"TMP=/tmp",
		"systemroot=C:\\Windows",
		"PGPASSWORD=dbpass",
		"PGSSLMODE=require",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("minimal env missing %q: %v", want, env)
		}
	}

	for _, forbid := range []string{
		"SIMPLECMS_SECRET",
		"SIMPLECMS_METRICS_TOKEN",
		"SIMPLECMS_SMTP_PASS",
		"SIMPLECMS_TURNSTILE_SECRET",
		"UNRELATED_VAR",
		"must-not-leak",
	} {
		if strings.Contains(joined, forbid) {
			t.Errorf("minimal env leaked %q: %v", forbid, env)
		}
	}
}

func TestRedactSecretTextIncludesURLEncoded(t *testing.T) {
	const secret = "s3cr3t+p@ss/word=1"
	msg := "raw=" + secret + " query=" + url.QueryEscape(secret) + " path=" + url.PathEscape(secret)
	got := redactSecretText(msg, secret)
	for _, variant := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
		if strings.Contains(got, variant) {
			t.Fatalf("redactSecretText leaked %q in %q", variant, got)
		}
	}
	if strings.Count(got, "[REDACTED]") != 3 {
		t.Fatalf("expected 3 redactions, got %q", got)
	}
}

func TestImportLogicalJSONPreservesExcludedSettings(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "preserve.db")

	db, err := Open(ctx, Config{Engine: EngineSQLite, Path: dbPath})
	if err != nil {
		t.Fatalf("Open sqlite: %v", err)
	}
	defer db.Close()

	if _, err := db.SQL().ExecContext(ctx, `CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL DEFAULT '')`); err != nil {
		t.Fatalf("create settings table: %v", err)
	}

	preserved := map[string]string{
		"session_secret":   "live-session-secret",
		"user_session_secret": "live-user-session-secret",
		"csrf_secret":      "live-csrf-secret",
		"challenge_secret": "live-challenge-secret",
		"analytics_salt":   "live-analytics-salt",
		"smtp_pass_enc":    "v1:encrypted-smtp",
		"cf_api_token_enc": "v1:encrypted-cf",
		"cf_zone_id":       "zone-123",
	}
	for k, v := range preserved {
		if _, err := db.SQL().ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			t.Fatalf("seed %s: %v", k, err)
		}
	}
	if _, err := db.SQL().ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('site_title', 'Old Title'), ('stale_key', 'ShouldBeRemoved')`); err != nil {
		t.Fatalf("seed non-secret settings: %v", err)
	}

	backup := LogicalBackup{
		Format: LogicalBackupFormat,
		Engine: "sqlite",
		Tables: map[string][]map[string]any{
			"settings": {
				{"key": "site_title", "value": "Restored Title"},
				{"key": "session_secret", "value": "attacker-secret"},
				{"key": "challenge_secret", "value": "attacker-challenge"},
			},
		},
	}
	raw, err := json.Marshal(backup)
	if err != nil {
		t.Fatalf("marshal backup: %v", err)
	}
	inPath := filepath.Join(dir, "logical.json")
	if err := os.WriteFile(inPath, raw, 0o600); err != nil {
		t.Fatalf("write logical backup: %v", err)
	}

	if _, err := ImportLogicalJSON(ctx, db, inPath); err != nil {
		t.Fatalf("ImportLogicalJSON: %v", err)
	}

	for k, want := range preserved {
		var got string
		if err := db.SQL().QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, k).Scan(&got); err != nil {
			t.Fatalf("expected excluded setting %q preserved, query failed: %v", k, err)
		}
		if got != want {
			t.Fatalf("excluded setting %q = %q, want %q", k, got, want)
		}
	}

	var title string
	if err := db.SQL().QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'site_title'`).Scan(&title); err != nil {
		t.Fatalf("query site_title: %v", err)
	}
	if title != "Restored Title" {
		t.Fatalf("site_title = %q, want %q", title, "Restored Title")
	}

	var staleCnt int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM settings WHERE key = 'stale_key'`).Scan(&staleCnt); err != nil {
		t.Fatalf("query stale_key: %v", err)
	}
	if staleCnt != 0 {
		t.Fatalf("expected non-excluded stale_key deleted, got %d", staleCnt)
	}
}

func TestValidateSQLitePathRejectsUnsafeURIsAndControlChars(t *testing.T) {
	ctx := context.Background()
	rejected := []string{
		"",
		"file:/etc/passwd",
		"file:///tmp/test.db?mode=ro",
		"FILE:./test.db",
		"file::memory:?cache=shared",
		"db\x00.sqlite",
		"db\n.sqlite",
		"db\r.sqlite",
	}
	for _, p := range rejected {
		t.Run("reject", func(t *testing.T) {
			if err := validateSQLitePath(p); err == nil {
				t.Fatalf("expected validateSQLitePath(%q) to fail", p)
			}
			cfg := Config{Engine: EngineSQLite, Path: p, Password: "never-leak-this-password"}
			if _, err := Open(ctx, cfg); err == nil {
				t.Fatalf("expected Open(%q) to fail", p)
			} else if strings.Contains(err.Error(), "never-leak-this-password") {
				t.Fatalf("Open leaked password: %v", err)
			}
			if err := TestConnection(ctx, cfg); err == nil {
				t.Fatalf("expected TestConnection(%q) to fail", p)
			} else if strings.Contains(err.Error(), "never-leak-this-password") {
				t.Fatalf("TestConnection leaked password: %v", err)
			}
		})
	}

	allowed := []string{
		":memory:",
		"./data/simplecms.db",
		filepath.Join(t.TempDir(), "ok.db"),
	}
	for _, p := range allowed {
		if err := validateSQLitePath(p); err != nil {
			t.Fatalf("expected validateSQLitePath(%q) to succeed, got %v", p, err)
		}
	}
}
