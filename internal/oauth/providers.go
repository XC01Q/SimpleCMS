package oauth

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/security"
)

// Built-in OAuth2 / OIDC provider IDs.
const (
	ProviderGoogle    = "google"
	ProviderGitHub    = "github"
	ProviderMicrosoft = "microsoft"
	ProviderOIDC      = "oidc"
)

const (
	githubAuthURL = "https://github.com/login/oauth/authorize"
	// #nosec G101 -- public GitHub OAuth token endpoint URL, not a credential
	githubTokenURL  = "https://github.com/login/oauth/access_token"
	githubUserURL   = "https://api.github.com/user"
	githubEmailsURL = "https://api.github.com/user/emails"

	googleIssuerURL    = "https://accounts.google.com"
	microsoftIssuerURL = "https://login.microsoftonline.com/common/v2.0"

	oauthUserAgent = "SimpleCMS/1.0"
)

var microsoftTenantIssuerRe = regexp.MustCompile(`^https://login\.microsoftonline\.com/[0-9a-fA-F-]{36}/v2\.0$`)

// ProviderSpec describes static defaults for a supported OAuth2/OIDC provider.
type ProviderSpec struct {
	ID            string
	DisplayName   string
	IsOIDC        bool
	DefaultIssuer string
	DefaultScopes string
}

// ProviderEndpoints allows overriding provider URLs for httptest-based verification.
type ProviderEndpoints struct {
	IssuerURL string
	AuthURL   string
	TokenURL  string
	UserURL   string
	EmailsURL string
}

var builtinProviders = map[string]ProviderSpec{
	ProviderGoogle: {
		ID:            ProviderGoogle,
		DisplayName:   "Google",
		IsOIDC:        true,
		DefaultIssuer: googleIssuerURL,
		DefaultScopes: "openid email profile",
	},
	ProviderGitHub: {
		ID:            ProviderGitHub,
		DisplayName:   "GitHub",
		IsOIDC:        false,
		DefaultScopes: "read:user user:email",
	},
	ProviderMicrosoft: {
		ID:            ProviderMicrosoft,
		DisplayName:   "Microsoft",
		IsOIDC:        true,
		DefaultIssuer: microsoftIssuerURL,
		DefaultScopes: "openid email profile",
	},
	ProviderOIDC: {
		ID:            ProviderOIDC,
		DisplayName:   "OpenID Connect",
		IsOIDC:        true,
		DefaultScopes: "openid email profile",
	},
}

// SupportedProviderIDs returns the ordered list of built-in provider IDs.
func SupportedProviderIDs() []string {
	return []string{ProviderGoogle, ProviderGitHub, ProviderMicrosoft, ProviderOIDC}
}

// GetProviderSpec returns the static spec for providerID.
func GetProviderSpec(providerID string) (ProviderSpec, bool) {
	spec, ok := builtinProviders[strings.ToLower(strings.TrimSpace(providerID))]
	return spec, ok
}

// ValidateIssuerURL ensures an issuer or provider endpoint URL uses HTTPS and a public host.
// Plain HTTP and loopback hosts are rejected unless allowLoopback is true (tests only).
func ValidateIssuerURL(rawURL string, allowLoopback bool) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return fmt.Errorf("%w: issuer URL is required", domain.ErrValidation)
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("%w: invalid issuer URL", domain.ErrValidation)
	}
	if u.Host == "" || u.Hostname() == "" {
		return fmt.Errorf("%w: issuer URL must include host", domain.ErrValidation)
	}
	if u.User != nil {
		return fmt.Errorf("%w: issuer URL must not include userinfo", domain.ErrValidation)
	}

	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	loopback := isLoopbackHost(host)

	if scheme != "https" {
		if !allowLoopback || scheme != "http" || !loopback {
			return fmt.Errorf("%w: issuer URL must use HTTPS", domain.ErrValidation)
		}
	}

	if allowLoopback && loopback {
		return nil
	}
	if err := security.ValidatePublicHost(host); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrValidation, err)
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return err == nil && addr.Unmap().IsLoopback()
}

func isValidMicrosoftTenantIssuer(issuer string) bool {
	if microsoftTenantIssuerRe.MatchString(issuer) {
		return true
	}
	switch issuer {
	case "https://login.microsoftonline.com/common/v2.0",
		"https://login.microsoftonline.com/organizations/v2.0",
		"https://login.microsoftonline.com/consumers/v2.0":
		return true
	default:
		return false
	}
}

func parseScopes(raw, fallback string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		s = fallback
	}
	return strings.Fields(s)
}

func sanitizeReturnTo(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") {
		return "/"
	}
	return s
}
