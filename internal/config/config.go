package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Addr                string
	DBPath              string
	MediaDir            string
	MetricsToken        string
	BaseURL             string
	SecureCookies       bool
	HealthcheckInterval time.Duration
	DisableHealthchecks bool
	Secret              string
	AdminPath           string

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
		Addr:                getEnv("SIMPLECMS_ADDR", ":8080"),
		DBPath:              getEnv("SIMPLECMS_DB_PATH", "./data/simplecms.db"),
		MediaDir:            getEnv("SIMPLECMS_MEDIA_DIR", "./data/media"),
		MetricsToken:        getEnv("SIMPLECMS_METRICS_TOKEN", ""),
		BaseURL:             strings.TrimRight(getEnv("SIMPLECMS_BASE_URL", "http://localhost:8080"), "/"),
		SecureCookies:            getEnvBool("SIMPLECMS_SECURE_COOKIES", false),
		HealthcheckInterval:      getEnvDuration("SIMPLECMS_HEALTHCHECK_INTERVAL", 5*time.Minute),
		DisableHealthchecks:      getEnvBool("SIMPLECMS_DISABLE_HEALTHCHECKS", false),
		Secret:                   getEnv("SIMPLECMS_SECRET", ""),
		AdminPath:                NormalizeAdminPath(getEnv("SIMPLECMS_ADMIN_PATH", "/_sysadmin")),
		CloudflareMode:           strings.ToLower(getEnv("SIMPLECMS_CF_MODE", "off")),
		CloudflareOriginLock:     getEnvBool("SIMPLECMS_CF_ORIGIN_LOCK", false),
		CloudflareTrustedProxies: getEnv("SIMPLECMS_TRUSTED_PROXIES", "127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8"),
		TurnstileSiteKey:         getEnv("SIMPLECMS_TURNSTILE_SITEKEY", ""),
		TurnstileSecret:          getEnv("SIMPLECMS_TURNSTILE_SECRET", ""),
		Preset:                   strings.ToLower(getEnv("SIMPLECMS_PRESET", "")),
		Modules:                  getEnv("SIMPLECMS_MODULES", ""),
		AutoSetup:                getEnvBool("SIMPLECMS_AUTO_SETUP", false),
		AutoAdminUser:       getEnv("SIMPLECMS_ADMIN_USER", ""),
		AutoAdminPass:       getEnv("SIMPLECMS_ADMIN_PASS", ""),
		AutoSiteName:        getEnv("SIMPLECMS_SITE_NAME", "SimpleCMS"),
		SMTPHost:            getEnv("SIMPLECMS_SMTP_HOST", ""),
		SMTPPort:            getEnvInt("SIMPLECMS_SMTP_PORT", 587),
		SMTPUser:            getEnv("SIMPLECMS_SMTP_USER", ""),
		SMTPPass:            getEnv("SIMPLECMS_SMTP_PASS", ""),
		SMTPFrom:            getEnv("SIMPLECMS_SMTP_FROM", ""),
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
