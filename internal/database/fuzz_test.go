package database

import (
	"net/url"
	"strings"
	"testing"
)

func FuzzBuildDSNAndRedact(f *testing.F) {
	f.Add("postgres", "db.example.com", 5432, "cms", "app", "SuperSecretPass!@#", "require")
	f.Add("mysql", "127.0.0.1", 3306, "cms", "app", "MyS3cr3t:Pass/Word?", "true")
	f.Add("sqlite", "", 0, "", "", "ignoredSecretPass!", "")
	f.Add("postgres", "bad\nhost", 99999, "cms", "app", "LeakCheckSecret99", "invalid")
	f.Add("unknown", "db.example.com", 1234, "cms", "app", "AnotherSecret999!", "")

	f.Fuzz(func(t *testing.T, engine, host string, port int, name, user, password, tls string) {
		cfg := Config{
			Engine:   Engine(engine),
			Path:     name,
			Host:     host,
			Port:     port,
			Name:     name,
			User:     user,
			Password: password,
			TLS:      tls,
		}
		summary := RedactedSummary(cfg)
		if len(password) >= 8 {
			if strings.Contains(summary, password) {
				t.Fatalf("RedactedSummary leaked raw password for engine=%q", engine)
			}
		}
		_, _, err := BuildDSN(cfg)
		if err != nil && len(password) >= 8 {
			msg := err.Error()
			for _, variant := range []string{password, url.QueryEscape(password), url.PathEscape(password)} {
				if variant != "" && strings.Contains(msg, variant) {
					t.Fatalf("BuildDSN error leaked password variant for engine=%q: %q", engine, msg)
				}
			}
		}
	})
}

func FuzzDialectRebind(f *testing.F) {
	seeds := []string{
		"",
		"SELECT 1",
		"SELECT * FROM posts WHERE slug = ? AND status = ?",
		"SELECT '?' AS q, \"a?b\" FROM t WHERE id = ?",
		"SELECT E'it\\'s ?' FROM t WHERE id = ?",
		"SELECT $$?$$ FROM t -- comment ?\n/* block ? */ WHERE x = ?",
		"SELECT $tag$?$$$tag$ WHERE a = ?",
		"SELECT 'unterminated ?",
		"SELECT \"unterminated ?",
		"/* unterminated ?",
		"-- unterminated ?",
		"$a$ unterminated ?",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	sq := DialectFor(EngineSQLite)
	my := DialectFor(EngineMySQL)
	pg := DialectFor(EnginePostgres)

	f.Fuzz(func(t *testing.T, query string) {
		if got := sq.Rebind(query); got != query {
			t.Fatalf("sqlite Rebind modified query")
		}
		if got := my.Rebind(query); got != query {
			t.Fatalf("mysql Rebind modified query")
		}
		_ = pg.Rebind(query)
	})
}
