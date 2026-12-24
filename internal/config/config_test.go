package config

import (
	"strings"
	"testing"
)

func TestValidateAdminPath(t *testing.T) {
	t.Parallel()

	validCases := []struct {
		name string
		in   string
		want string
	}{
		{name: "default sysadmin", in: "/_sysadmin", want: "/_sysadmin"},
		{name: "trailing slash trimmed", in: "/_sysadmin/", want: "/_sysadmin"},
		{name: "nested custom path", in: "/ops/control-panel_v2", want: "/ops/control-panel_v2"},
		{name: "prefix substring allowed", in: "/api-admin", want: "/api-admin"},
		{name: "lang prefix substring allowed", in: "/enterprise-panel", want: "/enterprise-panel"},
		{name: "exact 64 chars", in: "/" + strings.Repeat("a", 63), want: "/" + strings.Repeat("a", 63)},
	}

	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ValidateAdminPath(tc.in)
			if err != nil {
				t.Fatalf("ValidateAdminPath(%q) returned unexpected error: %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("ValidateAdminPath(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	reserved := []string{
		"/static", "/media", "/api", "/datalogs", "/constructs",
		"/login", "/register", "/logout", "/me", "/setup",
		"/comments", "/reactions", "/reports", "/metrics",
		"/rss.xml", "/atom.xml", "/sitemap.xml", "/robots.txt", "/llms.txt",
		"/og", "/auth", "/.well-known",
		"/en", "/ru", "/fr", "/es", "/de", "/uk", "/ja",
	}
	for _, r := range reserved {
		t.Run("reserved/"+strings.TrimPrefix(r, "/"), func(t *testing.T) {
			t.Parallel()
			if _, err := ValidateAdminPath(r); err == nil {
				t.Fatalf("ValidateAdminPath(%q) succeeded, want reserved prefix error", r)
			}
			if _, err := ValidateAdminPath(r + "/panel"); err == nil {
				t.Fatalf("ValidateAdminPath(%q) succeeded, want reserved prefix error", r+"/panel")
			}
			if _, err := ValidateAdminPath(strings.ToUpper(r)); err == nil {
				t.Fatalf("ValidateAdminPath(%q) succeeded, want case-insensitive reserved prefix error", strings.ToUpper(r))
			}
		})
	}

	invalidCases := []struct {
		name string
		in   string
	}{
		{name: "empty", in: ""},
		{name: "root only", in: "/"},
		{name: "multiple slashes root", in: "///"},
		{name: "missing leading slash", in: "admin"},
		{name: "space inside", in: "/my admin"},
		{name: "leading space", in: " /admin"},
		{name: "trailing space", in: "/admin "},
		{name: "tab char", in: "/admin\tpanel"},
		{name: "carriage return", in: "/admin\rpanel"},
		{name: "line feed", in: "/admin\npanel"},
		{name: "backslash", in: `/admin\evil`},
		{name: "query string", in: "/admin?foo=bar"},
		{name: "fragment", in: "/admin#top"},
		{name: "traversal dotdot", in: "/a/../b"},
		{name: "dotdot suffix", in: "/admin/.."},
		{name: "double slash", in: "/admin//panel"},
		{name: "single dot segment char", in: "/admin.panel"},
		{name: "special char percent", in: "/admin%20panel"},
		{name: "special char colon", in: "/admin:8080"},
		{name: "length 65", in: "/" + strings.Repeat("a", 64)},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			t.Parallel()
			if got, err := ValidateAdminPath(tc.in); err == nil {
				t.Fatalf("ValidateAdminPath(%q) = %q, want error", tc.in, got)
			}
		})
	}
}

func TestNormalizeAdminPathBackwardCompatible(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want string
	}{
		{"", "/_sysadmin"},
		{"/", "/_sysadmin"},
		{"console", "/console"},
		{"/console/", "/console"},
		{"/a/../b", "/_sysadmin"},
		{"/bad?x=1", "/_sysadmin"},
	}
	for _, tc := range cases {
		if got := NormalizeAdminPath(tc.in); got != tc.want {
			t.Fatalf("NormalizeAdminPath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLoadPhase11EnvVarsDefaults(t *testing.T) {
	for _, k := range []string{
		"SIMPLECMS_BACKUP_DIR",
		"SIMPLECMS_ADMIN_CONCEAL",
		"SIMPLECMS_ADMIN_IP_ALLOWLIST",
		"SIMPLECMS_DB_ENGINE",
		"SIMPLECMS_DB_HOST",
		"SIMPLECMS_DB_PORT",
		"SIMPLECMS_DB_NAME",
		"SIMPLECMS_DB_USER",
		"SIMPLECMS_DB_PASSWORD",
		"SIMPLECMS_DB_TLS",
	} {
		t.Setenv(k, "")
	}

	cfg := Load()
	if cfg.BackupDir != "./data/backups" {
		t.Fatalf("BackupDir = %q, want %q", cfg.BackupDir, "./data/backups")
	}
	if cfg.AdminConceal {
		t.Fatalf("AdminConceal = true, want false")
	}
	if cfg.AdminIPAllowlist != "" {
		t.Fatalf("AdminIPAllowlist = %q, want empty", cfg.AdminIPAllowlist)
	}
	if cfg.DBEngine != "sqlite" {
		t.Fatalf("DBEngine = %q, want %q", cfg.DBEngine, "sqlite")
	}
	if cfg.DBHost != "" {
		t.Fatalf("DBHost = %q, want empty", cfg.DBHost)
	}
	if cfg.DBPort != 0 {
		t.Fatalf("DBPort = %d, want 0", cfg.DBPort)
	}
	if cfg.DBName != "" {
		t.Fatalf("DBName = %q, want empty", cfg.DBName)
	}
	if cfg.DBUser != "" {
		t.Fatalf("DBUser = %q, want empty", cfg.DBUser)
	}
	if cfg.DBPassword != "" {
		t.Fatalf("DBPassword = %q, want empty", cfg.DBPassword)
	}
	if cfg.DBTLS != "prefer" {
		t.Fatalf("DBTLS = %q, want %q", cfg.DBTLS, "prefer")
	}
}

func TestLoadPhase11EnvVarsCustom(t *testing.T) {
	t.Setenv("SIMPLECMS_BACKUP_DIR", "/var/backups/simplecms")
	t.Setenv("SIMPLECMS_ADMIN_CONCEAL", "true")
	t.Setenv("SIMPLECMS_ADMIN_IP_ALLOWLIST", "203.0.113.10/32,198.51.100.0/24")
	t.Setenv("SIMPLECMS_DB_ENGINE", "POSTGRES")
	t.Setenv("SIMPLECMS_DB_HOST", "db.example.com")
	t.Setenv("SIMPLECMS_DB_PORT", "5432")
	t.Setenv("SIMPLECMS_DB_NAME", "simplecms")
	t.Setenv("SIMPLECMS_DB_USER", "cms_user")
	t.Setenv("SIMPLECMS_DB_PASSWORD", "placeholder-pass")
	t.Setenv("SIMPLECMS_DB_TLS", "require")

	cfg := Load()
	if cfg.BackupDir != "/var/backups/simplecms" {
		t.Fatalf("BackupDir = %q, want %q", cfg.BackupDir, "/var/backups/simplecms")
	}
	if !cfg.AdminConceal {
		t.Fatalf("AdminConceal = false, want true")
	}
	if cfg.AdminIPAllowlist != "203.0.113.10/32,198.51.100.0/24" {
		t.Fatalf("AdminIPAllowlist = %q", cfg.AdminIPAllowlist)
	}
	if cfg.DBEngine != "postgres" {
		t.Fatalf("DBEngine = %q, want %q", cfg.DBEngine, "postgres")
	}
	if cfg.DBHost != "db.example.com" {
		t.Fatalf("DBHost = %q", cfg.DBHost)
	}
	if cfg.DBPort != 5432 {
		t.Fatalf("DBPort = %d, want 5432", cfg.DBPort)
	}
	if cfg.DBName != "simplecms" {
		t.Fatalf("DBName = %q", cfg.DBName)
	}
	if cfg.DBUser != "cms_user" {
		t.Fatalf("DBUser = %q", cfg.DBUser)
	}
	if cfg.DBPassword != "placeholder-pass" {
		t.Fatalf("DBPassword = %q", cfg.DBPassword)
	}
	if cfg.DBTLS != "require" {
		t.Fatalf("DBTLS = %q, want %q", cfg.DBTLS, "require")
	}

	t.Setenv("SIMPLECMS_DB_ENGINE", "MySQL")
	if got := Load().DBEngine; got != "mysql" {
		t.Fatalf("DBEngine = %q, want %q", got, "mysql")
	}
}
