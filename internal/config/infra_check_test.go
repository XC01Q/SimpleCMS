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
	}
	for _, k := range required {
		if !strings.Contains(envEx, k+"=") {
			t.Errorf(".env.example missing %s=", k)
		}
	}
}

func TestDocsLinksAndEnvParity(t *testing.T) {
	docFiles := []string{"README.md", "README.ru.md", "docs/CLOUDFLARE.md", "docs/HIDE-ORIGIN-IP.md"}
	linkRe := regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)
	for _, rel := range docFiles {
		content := repoFile(t, rel)
		dir := filepath.Dir(filepath.Join("..", "..", rel))
		for _, m := range linkRe.FindAllStringSubmatch(content, -1) {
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

	cfgSrc := repoFile(t, "internal/config/config.go")
	envRe := regexp.MustCompile(`"(SIMPLECMS_[A-Z0-9_]+)"`)
	readme := repoFile(t, "README.md")
	readmeRU := repoFile(t, "README.ru.md")
	envEx := repoFile(t, ".env.example")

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
		if !strings.Contains(readme, k) {
			t.Errorf("env var %s missing from README.md", k)
		}
		if !strings.Contains(readmeRU, k) {
			t.Errorf("env var %s missing from README.ru.md", k)
		}
	}
}
