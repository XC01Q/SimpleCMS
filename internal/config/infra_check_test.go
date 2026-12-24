package config_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func TestInfraComposeAndCaddyHardening(t *testing.T) {
	compose := repoFile(t, "docker-compose.yml")
	if !strings.Contains(compose, `profiles: ["caddy"]`) {
		t.Error("docker-compose.yml must scope caddy under profiles: [\"caddy\"]")
	}
	if !strings.Contains(compose, `profiles: ["tunnel"]`) {
		t.Error("docker-compose.yml must scope cloudflared under profiles: [\"tunnel\"]")
	}
	if strings.Contains(compose, "8080:8080") {
		t.Error("docker-compose.yml must not publish port 8080 on host")
	}

	cfCaddy := repoFile(t, "Caddyfile.cloudflare")
	for _, want := range []string{
		"import /etc/caddy/deploy/cloudflare-ips.caddy",
		"@cf_only",
		"import cloudflare_ips",
		"header -Server",
		"header -X-Powered-By",
		"header_up X-Origin-Auth",
		"abort",
	} {
		if !strings.Contains(cfCaddy, want) {
			t.Errorf("Caddyfile.cloudflare missing required hardening directive %q", want)
		}
	}

	cfIPs := repoFile(t, "deploy/cloudflare-ips.caddy")
	if !strings.Contains(cfIPs, "(cloudflare_ips)") || !strings.Contains(cfIPs, "remote_ip ") {
		t.Error("deploy/cloudflare-ips.caddy must define (cloudflare_ips) remote_ip snippet")
	}

	qsCompose := repoFile(t, "docker-compose.quickstart.yml")
	for _, want := range []string{"ghcr.io/xc01q/simplecms:latest", "127.0.0.1:8080:8080", "/api/health"} {
		if !strings.Contains(qsCompose, want) {
			t.Errorf("docker-compose.quickstart.yml missing %q", want)
		}
	}
}

func TestEveryEnvVarDocumentedInExample(t *testing.T) {
	envEx := repoFile(t, ".env.example")
	required := []string{
		"SIMPLECMS_ADDR",
		"SIMPLECMS_DB_PATH",
		"SIMPLECMS_MEDIA_DIR",
		"SIMPLECMS_BASE_URL",
		"SIMPLECMS_SECRET",
		"SIMPLECMS_SECURE_COOKIES",
		"SIMPLECMS_ADMIN_PATH",
		"SIMPLECMS_METRICS_TOKEN",
		"SIMPLECMS_HEALTHCHECK_INTERVAL",
		"SIMPLECMS_DISABLE_HEALTHCHECKS",
		"SIMPLECMS_CF_MODE",
		"SIMPLECMS_CF_ORIGIN_LOCK",
		"SIMPLECMS_ORIGIN_AUTH_TOKEN",
		"SIMPLECMS_TRUSTED_PROXIES",
		"SIMPLECMS_TURNSTILE_SITEKEY",
		"SIMPLECMS_TURNSTILE_SECRET",
		"CLOUDFLARE_TUNNEL_TOKEN",
		"SIMPLECMS_DOMAIN",
		"CADDYFILE",
		"SIMPLECMS_AUTO_SETUP",
		"SIMPLECMS_ADMIN_USER",
		"SIMPLECMS_ADMIN_PASS",
		"SIMPLECMS_SITE_NAME",
		"SIMPLECMS_PRESET",
		"SIMPLECMS_MODULES",
	}
	for _, k := range required {
		if !strings.Contains(envEx, k+"=") {
			t.Errorf(".env.example missing %s=", k)
		}
	}
}

func TestDocsLinksAndEnvParity(t *testing.T) {
	langs := []string{"en", "ru", "fr", "es", "de", "uk", "ja"}
	docNames := []string{"README.md", "QUICKSTART.md", "MODULES.md", "BACKGROUNDS.md", "EVENTS.md", "ACCOUNTS.md", "SECURITY.md", "CLOUDFLARE.md", "HIDE-ORIGIN-IP.md", "SEO.md", "CONFIGURATION.md", "TROUBLESHOOTING.md"}
	docFiles := []string{
		"README.md",
		"CHANGELOG.md",
		"CODE_OF_CONDUCT.md",
		"SECURITY.md",
		"CONTRIBUTING.md",
		"AGENTS.md",
		".github/pull_request_template.md",
		"docs/RELEASE.md",
		"docs/SCREENSHOTS.md",
		"docs/DATABASE.md",
		"docs/AUTHENTICATION.md",
		"docs/BACKUPS.md",
		"docs/_templates/MODULE.md",
		"docs/_templates/PROMPT-REPORT.md",
		"docs/i18n/GLOSSARY.md",
		"docs/i18n/README.md",
	}
	modEntries, err := os.ReadDir(filepath.Join("..", "..", "internal", "modules"))
	if err != nil {
		t.Fatalf("read internal/modules: %v", err)
	}
	var modIDs []string
	for _, entry := range modEntries {
		if entry.IsDir() {
			modIDs = append(modIDs, entry.Name())
		}
	}
	if len(modIDs) == 0 {
		t.Fatal("expected at least one module under internal/modules")
	}
	for _, lang := range langs {
		for _, name := range docNames {
			docFiles = append(docFiles, filepath.ToSlash(filepath.Join("docs", lang, name)))
		}
		for _, modID := range modIDs {
			docFiles = append(docFiles, filepath.ToSlash(filepath.Join("docs", lang, "modules", modID+".md")))
		}
	}

	linkRe := regexp.MustCompile(`\[[^\]]*\]\(([^)\s]+)\)`)
	for _, rel := range docFiles {
		content := repoFile(t, rel)
		dir := filepath.Dir(filepath.Join("..", "..", rel))
		inFence := false
		for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
			if strings.HasPrefix(line, "```") {
				inFence = !inFence
				continue
			}
			if inFence {
				continue
			}
			for _, m := range linkRe.FindAllStringSubmatch(line, -1) {
				target := m[1]
				if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") ||
					strings.HasPrefix(target, "mailto:") || strings.HasPrefix(target, "#") {
					continue
				}
				pathOnly := strings.SplitN(target, "#", 2)[0]
				if pathOnly == "" {
					continue
				}
				resolved := filepath.Join(dir, filepath.FromSlash(pathOnly))
				if _, err := os.Stat(resolved); err != nil {
					t.Errorf("broken relative link in %s: %q -> %v", rel, target, err)
				}
			}
		}
	}

	cfgSrc := repoFile(t, "internal/config/config.go")
	envRe := regexp.MustCompile(`"(SIMPLECMS_[A-Z0-9_]+)"`)
	envEx := repoFile(t, ".env.example")
	configDocs := make(map[string]string, len(langs))
	for _, lang := range langs {
		p := filepath.ToSlash(filepath.Join("docs", lang, "CONFIGURATION.md"))
		configDocs[p] = repoFile(t, p)
	}

	seen := map[string]bool{}
	for _, m := range envRe.FindAllStringSubmatch(cfgSrc, -1) {
		seen[m[1]] = true
	}
	for _, extra := range []string{"CLOUDFLARE_TUNNEL_TOKEN", "CADDYFILE", "SIMPLECMS_ORIGIN_AUTH_TOKEN", "SIMPLECMS_DOMAIN"} {
		seen[extra] = true
	}
	for k := range seen {
		if !strings.Contains(envEx, k+"=") {
			t.Errorf("env var %s missing from .env.example", k)
		}
		for docPath, body := range configDocs {
			if !strings.Contains(body, k) {
				t.Errorf("env var %s missing from %s", k, docPath)
			}
		}
	}
}

func TestWorkflowActionsPinnedToSHA(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", ".github", "workflows", "*.yml"))
	if err != nil {
		t.Fatalf("glob workflows: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("expected at least one workflow file under .github/workflows/*.yml")
	}

	usesRe := regexp.MustCompile(`^\s*(?:-\s+)?uses:\s*(['"]?)([^'"#\s]+)(['"]?)\s*(?:#.*)?$`)
	pinnedRe := regexp.MustCompile(`^[^@\s]+@[0-9a-f]{40}$`)
	continueRe := regexp.MustCompile(`(?i)^\s*(?:-\s+)?continue-on-error:\s*['"]?true['"]?\s*(?:#.*)?$`)

	foundUses := 0
	for _, f := range files {
		rel := filepath.ToSlash(filepath.Join(".github", "workflows", filepath.Base(f)))
		content := repoFile(t, rel)
		for i, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "#") {
				continue
			}
			if continueRe.MatchString(line) {
				t.Errorf("%s:%d must not set continue-on-error: true", rel, i+1)
			}
			m := usesRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			target := m[2]
			if strings.HasPrefix(target, "./") {
				continue
			}
			foundUses++
			if !pinnedRe.MatchString(target) {
				t.Errorf("%s:%d action %q must be pinned to a 40-char lowercase hex commit SHA", rel, i+1, target)
			}
		}
	}
	if foundUses == 0 {
		t.Fatal("expected at least one external uses: directive in .github/workflows/*.yml")
	}
}
