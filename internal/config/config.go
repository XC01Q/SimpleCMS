package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

var reservedAdminPrefixes = []string{
	"/static",
	"/media",
	"/api",
	"/datalogs",
	"/constructs",
	"/login",
	"/register",
	"/logout",
	"/me",
	"/setup",
	"/comments",
	"/reactions",
	"/reports",
	"/metrics",
	"/rss.xml",
	"/atom.xml",
	"/sitemap.xml",
	"/robots.txt",
	"/llms.txt",
	"/og",
	"/auth",
	"/.well-known",
	"/en",
	"/ru",
	"/fr",
	"/es",
	"/de",
	"/uk",
	"/ja",
}

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Addr                string
	DBPath              string
	MediaDir            string
	MaxUploadBytes      int64
	MetricsToken        string
	BaseURL             string
	SecureCookies       bool
	HealthcheckInterval time.Duration
	DisableHealthchecks bool
	Secret              string
	AdminPath           string
	BackupDir           string
	AdminConceal        bool
	AdminIPAllowlist    string

	// Database engine configuration (sqlite default; postgres/mysql optional)
	DBEngine   string
	DBHost     string
	DBPort     int
	DBName     string
	DBUser     string
	DBPassword string
	DBTLS      string

	// Cloudflare & Turnstile
	CloudflareMode           string
	CloudflareOriginLock     bool
	CloudflareTrustedProxies string
	TurnstileSiteKey         string
	TurnstileSecret          string

	// Module system & presets
	Preset  string
	Modules string

	// Headless auto-setup options
	AutoSetup     bool
	AutoAdminUser string
	AutoAdminPass string
	AutoSiteName  string

	// External SMTP relay options (never send directly from origin VPS MTA)
	SMTPHost string
	SMTPPort int
	SMTPUser string
	SMTPPass string
	SMTPFrom string
}

// Load reads configuration from environment variables with safe defaults.
func Load() Config {
	return Config{
		Addr:                     getEnv("SIMPLECMS_ADDR", ":8080"),
		DBPath:                   getEnv("SIMPLECMS_DB_PATH", "./data/simplecms.db"),
		MediaDir:                 getEnv("SIMPLECMS_MEDIA_DIR", "./data/media"),
		MaxUploadBytes:           clampInt64(getEnvInt64("SIMPLECMS_MAX_UPLOAD_BYTES", 5<<20), 64<<10, 50<<20),
		MetricsToken:             getEnv("SIMPLECMS_METRICS_TOKEN", ""),
		BaseURL:                  strings.TrimRight(getEnv("SIMPLECMS_BASE_URL", "http://localhost:8080"), "/"),
		SecureCookies:            getEnvBool("SIMPLECMS_SECURE_COOKIES", false),
		HealthcheckInterval:      getEnvDuration("SIMPLECMS_HEALTHCHECK_INTERVAL", 5*time.Minute),
		DisableHealthchecks:      getEnvBool("SIMPLECMS_DISABLE_HEALTHCHECKS", false),
		Secret:                   getEnv("SIMPLECMS_SECRET", ""),
		AdminPath:                NormalizeAdminPath(getEnv("SIMPLECMS_ADMIN_PATH", "/_sysadmin")),
		BackupDir:                getEnv("SIMPLECMS_BACKUP_DIR", "./data/backups"),
		AdminConceal:             getEnvBool("SIMPLECMS_ADMIN_CONCEAL", false),
		AdminIPAllowlist:         getEnv("SIMPLECMS_ADMIN_IP_ALLOWLIST", ""),
		DBEngine:                 normalizeDBEngine(getEnv("SIMPLECMS_DB_ENGINE", "sqlite")),
		DBHost:                   getEnv("SIMPLECMS_DB_HOST", ""),
		DBPort:                   getEnvInt("SIMPLECMS_DB_PORT", 0),
		DBName:                   getEnv("SIMPLECMS_DB_NAME", ""),
		DBUser:                   getEnv("SIMPLECMS_DB_USER", ""),
		DBPassword:               getEnv("SIMPLECMS_DB_PASSWORD", ""),
		DBTLS:                    getEnv("SIMPLECMS_DB_TLS", "prefer"),
		CloudflareMode:           strings.ToLower(getEnv("SIMPLECMS_CF_MODE", "off")),
		CloudflareOriginLock:     getEnvBool("SIMPLECMS_CF_ORIGIN_LOCK", false),
		CloudflareTrustedProxies: getEnv("SIMPLECMS_TRUSTED_PROXIES", "127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8"),
		TurnstileSiteKey:         getEnv("SIMPLECMS_TURNSTILE_SITEKEY", ""),
		TurnstileSecret:          getEnv("SIMPLECMS_TURNSTILE_SECRET", ""),
		Preset:                   strings.ToLower(getEnv("SIMPLECMS_PRESET", "")),
		Modules:                  getEnv("SIMPLECMS_MODULES", ""),
		AutoSetup:                getEnvBool("SIMPLECMS_AUTO_SETUP", false),
		AutoAdminUser:            getEnv("SIMPLECMS_ADMIN_USER", ""),
		AutoAdminPass:            getEnv("SIMPLECMS_ADMIN_PASS", ""),
		AutoSiteName:             getEnv("SIMPLECMS_SITE_NAME", "SimpleCMS"),
		SMTPHost:                 getEnv("SIMPLECMS_SMTP_HOST", ""),
		SMTPPort:                 getEnvInt("SIMPLECMS_SMTP_PORT", 587),
		SMTPUser:                 getEnv("SIMPLECMS_SMTP_USER", ""),
		SMTPPass:                 getEnv("SIMPLECMS_SMTP_PASS", ""),
		SMTPFrom:                 getEnv("SIMPLECMS_SMTP_FROM", ""),
	}
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		v = strings.TrimSpace(v)
		if v != "" {
			return v
		}
	}
	return fallback
}

func getEnvBool(key string, fallback bool) bool {
	if v, ok := os.LookupEnv(key); ok {
		parsed, err := strconv.ParseBool(strings.TrimSpace(v))
		if err == nil {
			return parsed
		}
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v, ok := os.LookupEnv(key); ok {
		parsed, err := strconv.Atoi(strings.TrimSpace(v))
		if err == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}

func getEnvInt64(key string, fallback int64) int64 {
	if v, ok := os.LookupEnv(key); ok {
		parsed, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}

func clampInt64(v, minVal, maxVal int64) int64 {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok {
		parsed, err := time.ParseDuration(strings.TrimSpace(v))
		if err == nil && parsed > 0 {
			return parsed
		}
	}
	return fallback
}

// NormalizeAdminPath normalizes SIMPLECMS_ADMIN_PATH into a safe leading-slash prefix (default "/_sysadmin").
func NormalizeAdminPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "/_sysadmin"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimRight(p, "/")
	if p == "" || strings.Contains(p, "..") || strings.ContainsAny(p, " ?#") {
		return "/_sysadmin"
	}
	return p
}

// ValidateAdminPath strictly validates a custom admin path prefix.
// It rejects empty/root paths, missing leading slashes, whitespace, CR/LF,
// backslashes, query/fragment delimiters, traversal sequences, double slashes,
// paths longer than 64 bytes, reserved route prefixes, and characters outside
// [a-zA-Z0-9/_-].
func ValidateAdminPath(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("admin path must not be empty")
	}
	if strings.ContainsAny(raw, " \t\r\n\\?#") {
		return "", errors.New("admin path contains disallowed whitespace or control characters")
	}
	if !strings.HasPrefix(raw, "/") {
		return "", errors.New("admin path must start with '/'")
	}
	if strings.Contains(raw, "..") {
		return "", errors.New("admin path must not contain '..'")
	}
	p := strings.TrimRight(raw, "/")
	if p == "" {
		return "", errors.New("admin path must not be root '/'")
	}
	if strings.Contains(p, "//") {
		return "", errors.New("admin path must not contain '//'")
	}
	if len(p) > 64 {
		return "", errors.New("admin path must be at most 64 characters")
	}
	lower := strings.ToLower(p)
	for _, prefix := range reservedAdminPrefixes {
		if lower == prefix || strings.HasPrefix(lower, prefix+"/") {
			return "", fmt.Errorf("admin path conflicts with reserved prefix %q", prefix)
		}
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '/' && c != '_' && c != '-' {
			return "", fmt.Errorf("admin path contains invalid character %q", c)
		}
	}
	return p, nil
}

func normalizeDBEngine(raw string) string {
	e := strings.ToLower(strings.TrimSpace(raw))
	switch e {
	case "":
		return "sqlite"
	case "postgresql":
		return "postgres"
	default:
		return e
	}
}
