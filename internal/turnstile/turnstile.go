package turnstile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
	"github.com/simplecms/simplecms/internal/config"
	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/security"
)

const (
	ModeOff           = "off"
	ModeLogin         = "login"
	ModeLoginCLISetup = "login+cli+setup"

	WidgetManaged        = "managed"
	WidgetNonInteractive = "non-interactive"
	WidgetInvisible      = "invisible"

	defaultVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	maxResponseBytes = 64 * 1024

	SettingMode       = "turnstile_mode"
	SettingWidgetMode = "turnstile_widget_mode"
	SettingSiteKey    = "turnstile_sitekey"
	SettingSecretEnc  = "turnstile_secret_enc"
)

var (
	// ErrInvalidToken indicates the Turnstile token was missing, invalid, expired, or replayed.
	ErrInvalidToken = errors.New("turnstile verification failed")
	// ErrUnavailable indicates the Cloudflare Turnstile verification endpoint could not be reached.
	ErrUnavailable = errors.New("turnstile verification service unavailable")
)

// PublicConfig represents non-secret Turnstile UI settings.
type PublicConfig struct {
	Enabled    bool
	Mode       string
	WidgetMode string
	SiteKey    string
	FromEnv    bool
}

// Service validates Turnstile responses and manages env/DB Turnstile configuration.
type Service struct {
	cfg      config.Config
	settings domain.SettingsRepository
	vault    *security.Vault
	audit    domain.AuditRepository

	mu           sync.RWMutex
	verifyURL    string
	allowedHosts map[string]bool
	httpClient   *http.Client

	replayMu sync.Mutex
	seen     map[string]time.Time
}

// NewService creates a Turnstile verification Service.
func NewService(cfg config.Config, settings domain.SettingsRepository, vault *security.Vault, audit domain.AuditRepository) *Service {
	s := &Service{
		cfg:       cfg,
		settings:  settings,
		vault:     vault,
		audit:     audit,
		verifyURL: defaultVerifyURL,
		allowedHosts: map[string]bool{
			"challenges.cloudflare.com": true,
		},
		seen: make(map[string]time.Time),
	}
	s.httpClient = &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return s
}

// SetVerifyURLForTest overrides the siteverify endpoint for unit/E2E testing with httptest.
func (s *Service) SetVerifyURLForTest(rawURL string) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.verifyURL = rawURL
	s.allowedHosts[strings.ToLower(u.Host)] = true
}

// PublicConfig returns effective Turnstile UI configuration (env keys take precedence over DB).
func (s *Service) PublicConfig(ctx context.Context, scope string) PublicConfig {
	mode := s.effectiveMode(ctx)
	widget := WidgetManaged
	siteKey := strings.TrimSpace(s.cfg.TurnstileSiteKey)
	fromEnv := siteKey != "" && strings.TrimSpace(s.cfg.TurnstileSecret) != ""

	if s.settings != nil {
		if w, err := s.settings.Get(ctx, SettingWidgetMode); err == nil && IsValidWidgetMode(w) {
			widget = w
		}
		if siteKey == "" {
			if k, err := s.settings.Get(ctx, SettingSiteKey); err == nil {
				siteKey = strings.TrimSpace(k)
			}
		}
	}

	enabled := modeAllowsScope(mode, scope) && siteKey != ""
	return PublicConfig{
		Enabled:    enabled,
		Mode:       mode,
		WidgetMode: widget,
		SiteKey:    siteKey,
		FromEnv:    fromEnv,
	}
}

// HasKeys reports whether both Turnstile sitekey and secret are configured (env or DB).
func (s *Service) HasKeys(ctx context.Context) bool {
	if s == nil {
		return false
	}
	siteKey, secret := s.effectiveKeys(ctx)
	return siteKey != "" && secret != ""
}

// WidgetForGuest returns non-secret Turnstile widget config for guest comment forms when keys are configured.
func (s *Service) WidgetForGuest(ctx context.Context) PublicConfig {
	if s == nil {
		return PublicConfig{}
	}
	siteKey, secret := s.effectiveKeys(ctx)
	widget := WidgetManaged
	if s.settings != nil {
		if w, err := s.settings.Get(ctx, SettingWidgetMode); err == nil {
			widget = NormalizeWidgetMode(w)
		}
	}
	return PublicConfig{
		Enabled:    siteKey != "" && secret != "",
		Mode:       s.effectiveMode(ctx),
		WidgetMode: widget,
		SiteKey:    siteKey,
	}
}

// IsAnyEnabled reports whether Turnstile is active for any endpoint (used for dynamic CSP).
func (s *Service) IsAnyEnabled(ctx context.Context) bool {
	if s.settings != nil {
		if guestOn, err := s.settings.Get(ctx, "comments_guest_enabled"); err == nil && guestOn == "true" && s.HasKeys(ctx) {
			return true
		}
	}
	mode := s.effectiveMode(ctx)
	if mode == ModeOff {
		return false
	}
	siteKey, _ := s.effectiveKeys(ctx)
	return siteKey != ""
}

func (s *Service) effectiveMode(ctx context.Context) string {
	if s.settings != nil {
		if v, err := s.settings.Get(ctx, SettingMode); err == nil {
			return NormalizeMode(v)
		}
	}
	return ModeOff
}

func (s *Service) effectiveKeys(ctx context.Context) (siteKey, secret string) {
	envKey := strings.TrimSpace(s.cfg.TurnstileSiteKey)
	envSec := strings.TrimSpace(s.cfg.TurnstileSecret)
	if envKey != "" && envSec != "" {
		return envKey, envSec
	}
	if s.settings != nil {
		if envKey == "" {
			if k, err := s.settings.Get(ctx, SettingSiteKey); err == nil {
				siteKey = strings.TrimSpace(k)
			}
		} else {
			siteKey = envKey
		}
		if envSec == "" && s.vault != nil && s.vault.Enabled() {
			if enc, err := s.settings.Get(ctx, SettingSecretEnc); err == nil && enc != "" {
				if dec, decErr := s.vault.Decrypt(enc); decErr == nil {
					secret = strings.TrimSpace(dec)
				}
			}
		} else {
			secret = envSec
		}
	}
	return siteKey, secret
}

// SaveConfig persists Turnstile settings and encrypts secret (if provided) via Vault.
func (s *Service) SaveConfig(ctx context.Context, actor, mode, widgetMode, siteKey, secret string) error {
	mode = NormalizeMode(mode)
	widgetMode = NormalizeWidgetMode(widgetMode)
	siteKey = strings.TrimSpace(siteKey)
	secret = strings.TrimSpace(secret)

	updates := map[string]string{
		SettingMode:       mode,
		SettingWidgetMode: widgetMode,
		SettingSiteKey:    siteKey,
	}

	if secret != "" {
		if s.vault == nil || !s.vault.Enabled() {
			return security.ErrVaultDisabled
		}
		enc, err := s.vault.Encrypt(secret)
		if err != nil {
			return err
		}
		updates[SettingSecretEnc] = enc
	}

	if err := s.settings.SetMany(ctx, updates); err != nil {
		return err
	}
	if s.audit != nil {
		_ = s.audit.Record(ctx, &domain.AuditEntry{
			Actor:  actor,
			Action: "turnstile_config_save",
			Target: "turnstile",
			Status: "ok",
			Detail: fmt.Sprintf("mode=%s widget=%s", mode, widgetMode),
		})
	}
	return nil
}

// DisableInDB turns Turnstile protection off in SQLite for emergency CLI recovery.
func DisableInDB(ctx context.Context, settings domain.SettingsRepository, audit domain.AuditRepository) error {
	if err := settings.Set(ctx, SettingMode, ModeOff); err != nil {
		return err
	}
	if audit != nil {
		_ = audit.Record(ctx, &domain.AuditEntry{
			Actor:  "cli",
			Action: "turnstile_disable",
			Target: "turnstile",
			Status: "ok",
			Detail: "emergency CLI disable",
		})
	}
	return nil
}

type siteVerifyResponse struct {
	Success    bool     `json:"success"`
	Hostname   string   `json:"hostname"`
	Action     string   `json:"action"`
	ErrorCodes []string `json:"error-codes"`
}

// Verify validates a single-use Turnstile token against Cloudflare siteverify.
func (s *Service) Verify(ctx context.Context, token, remoteIP, expectedHostname, expectedAction string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return fmt.Errorf("%w: missing response token", ErrInvalidToken)
	}

	_, secret := s.effectiveKeys(ctx)
	if secret == "" {
		return fmt.Errorf("%w: turnstile secret is not configured", ErrInvalidToken)
	}

	// Single-use replay check before calling Cloudflare
	tokDigest := tokenHash(token)
	if s.isReplay(tokDigest) {
		return fmt.Errorf("%w: token already consumed", ErrInvalidToken)
	}

	s.mu.RLock()
	targetURL := s.verifyURL
	parsedURL, err := url.Parse(targetURL)
	hostAllowed := err == nil && s.allowedHosts[strings.ToLower(parsedURL.Host)]
	s.mu.RUnlock()

	if !hostAllowed {
		return fmt.Errorf("%w: disallowed verification host", ErrUnavailable)
	}

	payload, err := json.Marshal(map[string]string{
		"secret":   secret,
		"response": token,
		"remoteip": remoteIP,
	})
	if err != nil {
		return err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("%w: read response: %v", ErrUnavailable, err)
	}

	var vr siteVerifyResponse
	if err := json.Unmarshal(body, &vr); err != nil {
		return fmt.Errorf("%w: decode response: %v", ErrUnavailable, err)
	}
	if !vr.Success {
		return fmt.Errorf("%w: codes=%v", ErrInvalidToken, vr.ErrorCodes)
	}
	if expectedHostname != "" && vr.Hostname != "" && !strings.EqualFold(vr.Hostname, expectedHostname) {
		return fmt.Errorf("%w: hostname mismatch", ErrInvalidToken)
	}
	if expectedAction != "" && vr.Action != "" && vr.Action != expectedAction {
		return fmt.Errorf("%w: action mismatch", ErrInvalidToken)
	}

	s.markSeen(tokDigest)
	return nil
}

// RequireTurnstile enforces Turnstile verification for scope ("login", "cli", "setup") when active.
func (s *Service) RequireTurnstile(scope string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode := s.effectiveMode(r.Context())
		if !modeAllowsScope(mode, scope) {
			next.ServeHTTP(w, r)
			return
		}

		token := extractTurnstileToken(r)
		remoteIP := auth.ClientIP(r)
		expectedHost := expectedRequestHost(r)

		if err := s.Verify(r.Context(), token, remoteIP, expectedHost, scope); err != nil {
			if scope == "cli" {
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusForbidden)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"output": "error: Turnstile captcha verification failed",
				})
				return
			}
			http.Error(w, "Turnstile verification failed. If Cloudflare is unreachable, run: simplecms turnstile disable", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func extractTurnstileToken(r *http.Request) string {
	if h := strings.TrimSpace(r.Header.Get("X-Turnstile-Token")); h != "" {
		return h
	}
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if r.MultipartForm == nil {
			r.Body = http.MaxBytesReader(nil, r.Body, 12<<20)
			// #nosec G120 -- bounded by MaxBytesReader above
			_ = r.ParseMultipartForm(12 << 20)
		}
		return strings.TrimSpace(r.FormValue("cf-turnstile-response"))
	}
	if strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
		r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
		// #nosec G120 -- bounded by MaxBytesReader above
		_ = r.ParseForm()
		return strings.TrimSpace(r.FormValue("cf-turnstile-response"))
	}
	return ""
}

func expectedRequestHost(r *http.Request) string {
	host := strings.TrimSpace(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	// Skip localhost / 127.0.0.1 host checks because Cloudflare test keys return example.com
	if host == "" || host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return ""
	}
	return host
}

func (s *Service) isReplay(digest string) bool {
	now := time.Now().UTC()
	s.replayMu.Lock()
	defer s.replayMu.Unlock()
	for k, exp := range s.seen {
		if now.After(exp) {
			delete(s.seen, k)
		}
	}
	_, exists := s.seen[digest]
	return exists
}

func (s *Service) markSeen(digest string) {
	now := time.Now().UTC()
	s.replayMu.Lock()
	if len(s.seen) >= 20000 {
		for k, exp := range s.seen {
			if now.After(exp) {
				delete(s.seen, k)
			}
		}
		if len(s.seen) >= 20000 {
			for k := range s.seen {
				delete(s.seen, k)
				if len(s.seen) < 20000 {
					break
				}
			}
		}
	}
	s.seen[digest] = now.Add(10 * time.Minute)
	s.replayMu.Unlock()
}

func tokenHash(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func modeAllowsScope(mode, scope string) bool {
	switch NormalizeMode(mode) {
	case ModeLogin:
		return scope == "login" || scope == "register"
	case ModeLoginCLISetup:
		return scope == "login" || scope == "register" || scope == "cli" || scope == "setup" || scope == "comment"
	default:
		return false
	}
}

func NormalizeMode(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case ModeLogin:
		return ModeLogin
	case ModeLoginCLISetup:
		return ModeLoginCLISetup
	default:
		return ModeOff
	}
}

func IsValidWidgetMode(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case WidgetManaged, WidgetNonInteractive, WidgetInvisible:
		return true
	default:
		return false
	}
}

func NormalizeWidgetMode(v string) string {
	l := strings.ToLower(strings.TrimSpace(v))
	if IsValidWidgetMode(l) {
		return l
	}
	return WidgetManaged
}
