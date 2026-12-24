package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/security"
)

const (
	// PurposeLogin initiates an external sign-in flow.
	PurposeLogin = "login"
	// PurposeLink initiates linking an external identity to an already-authenticated user.
	PurposeLink = "link"

	stateTTL        = 10 * time.Minute
	maxResponseBody = 1 << 20
	httpTimeout     = 10 * time.Second
)

var (
	// ErrProviderDisabled indicates the requested provider does not exist or is disabled.
	ErrProviderDisabled = errors.New("oauth provider is disabled or not configured")
	// ErrStateMismatch indicates callback CSRF state validation failed.
	ErrStateMismatch = errors.New("oauth state validation failed")
	// ErrInvalidIDToken indicates OIDC ID token verification failed (signature, issuer, audience, exp, or nonce).
	ErrInvalidIDToken = errors.New("invalid OIDC ID token")
	// ErrEmailNotVerified indicates the external provider did not return a verified email address.
	ErrEmailNotVerified = errors.New("external account email is not verified")
	// ErrLastLoginMethod indicates unlinking would leave the user with zero login methods.
	ErrLastLoginMethod = errors.New("cannot unlink the last remaining login method")
	// ErrDiscoveryFailed indicates provider metadata discovery failed.
	ErrDiscoveryFailed = errors.New("provider discovery failed")
)

// ProviderView is a secret-free representation of an OAuth/OIDC provider config for UI/API responses.
type ProviderView struct {
	ID          string    `json:"id"`
	DisplayName string    `json:"display_name"`
	Enabled     bool      `json:"enabled"`
	ClientID    string    `json:"client_id"`
	HasSecret   bool      `json:"has_secret"`
	IssuerURL   string    `json:"issuer_url"`
	Scopes      string    `json:"scopes"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ProviderInput carries write-only configuration updates for an OAuth/OIDC provider.
type ProviderInput struct {
	ID           string
	DisplayName  string
	Enabled      bool
	ClientID     string
	ClientSecret string
	IssuerURL    string
	Scopes       string
}

// ExternalIdentity represents a cryptographically verified identity returned from HandleCallback.
type ExternalIdentity struct {
	Provider      string
	Subject       string
	Email         string
	EmailVerified bool
	Purpose       string
	UserID        int64
	ReturnTo      string
}

// TestResult summarizes the outcome of TestProviderConfig.
type TestResult struct {
	Provider string `json:"provider"`
	Issuer   string `json:"issuer"`
	OK       bool   `json:"ok"`
	Detail   string `json:"detail"`
}

// Service implements OAuth2/OIDC authentication, strict account linking, and provider configuration management.
type Service struct {
	repo  domain.SecurityAuthRepository
	vault *security.Vault
	audit domain.AuditRepository

	mu            sync.RWMutex
	allowLoopback bool
	endpoints     map[string]ProviderEndpoints
	nowFunc       func() time.Time
	httpClient    *http.Client
}

// NewService constructs an OAuth/OIDC Service with SSRF-safe defaults (no redirects, short timeout, neutral UA).
func NewService(repo domain.SecurityAuthRepository, vault *security.Vault, audit domain.AuditRepository) *Service {
	return &Service{
		repo:      repo,
		vault:     vault,
		audit:     audit,
		endpoints: make(map[string]ProviderEndpoints),
		nowFunc:   func() time.Time { return time.Now().UTC() },
		httpClient: &http.Client{
			Timeout:   httpTimeout,
			Transport: security.NewSafeTransport(),
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// SetAllowLoopbackForTest enables loopback HTTP/HTTPS issuers strictly for unit/E2E tests.
func (s *Service) SetAllowLoopbackForTest(allow bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allowLoopback = allow
	if allow {
		s.httpClient = &http.Client{
			Timeout: httpTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	} else {
		s.httpClient = &http.Client{
			Timeout:   httpTimeout,
			Transport: security.NewSafeTransport(),
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
}

// SetProviderEndpointsForTest overrides discovery/API URLs for providerID in unit tests.
func (s *Service) SetProviderEndpointsForTest(providerID string, ep ProviderEndpoints) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endpoints[strings.ToLower(strings.TrimSpace(providerID))] = ep
}

// SetNowFuncForTest overrides the clock used for state expiration checks in tests.
func (s *Service) SetNowFuncForTest(fn func() time.Time) {
	if fn == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nowFunc = fn
}

func (s *Service) now() time.Time {
	s.mu.RLock()
	fn := s.nowFunc
	s.mu.RUnlock()
	return fn().UTC()
}

func (s *Service) clientAndFlags() (*http.Client, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.httpClient, s.allowLoopback
}

func (s *Service) endpointOverride(providerID string) ProviderEndpoints {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.endpoints[providerID]
}

// ListProviders returns secret-free views of all built-in providers merged with stored configuration.
func (s *Service) ListProviders(ctx context.Context) ([]ProviderView, error) {
	stored, err := s.repo.ListOAuthProviders(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]domain.OAuthProviderConfig, len(stored))
	for _, p := range stored {
		byID[p.ID] = p
	}
	views := make([]ProviderView, 0, len(builtinProviders))
	for _, id := range SupportedProviderIDs() {
		spec := builtinProviders[id]
		if cfg, ok := byID[id]; ok {
			views = append(views, providerToView(spec, &cfg))
		} else {
			views = append(views, providerToView(spec, nil))
		}
	}
	return views, nil
}

// GetProviderView returns a secret-free view for providerID.
func (s *Service) GetProviderView(ctx context.Context, providerID string) (*ProviderView, error) {
	spec, ok := GetProviderSpec(providerID)
	if !ok {
		return nil, domain.ErrNotFound
	}
	cfg, err := s.repo.GetOAuthProvider(ctx, spec.ID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			v := providerToView(spec, nil)
			return &v, nil
		}
		return nil, err
	}
	v := providerToView(spec, cfg)
	return &v, nil
}

// ListEnabledProviders returns secret-free views of currently enabled providers.
func (s *Service) ListEnabledProviders(ctx context.Context) ([]ProviderView, error) {
	all, err := s.ListProviders(ctx)
	if err != nil {
		return nil, err
	}
	var out []ProviderView
	for _, v := range all {
		if v.Enabled && v.ClientID != "" {
			out = append(out, v)
		}
	}
	return out, nil
}

// SaveProviderConfig persists provider settings, encrypting ClientSecret with Vault (write-only).
func (s *Service) SaveProviderConfig(ctx context.Context, actor string, in ProviderInput) error {
	spec, ok := GetProviderSpec(in.ID)
	if !ok {
		return fmt.Errorf("%w: unsupported provider %q", domain.ErrValidation, in.ID)
	}

	_, allowLoopback := s.clientAndFlags()
	issuer := strings.TrimSpace(in.IssuerURL)
	if spec.ID == ProviderOIDC && issuer != "" {
		if err := ValidateIssuerURL(issuer, allowLoopback); err != nil {
			return err
		}
	} else if spec.IsOIDC && issuer == "" {
		issuer = spec.DefaultIssuer
	} else if spec.IsOIDC && issuer != "" {
		if err := ValidateIssuerURL(issuer, allowLoopback); err != nil {
			return err
		}
	}

	if in.Enabled && spec.ID == ProviderOIDC && issuer == "" {
		return fmt.Errorf("%w: issuer URL is required for generic OIDC", domain.ErrValidation)
	}
	if in.Enabled && strings.TrimSpace(in.ClientID) == "" {
		return fmt.Errorf("%w: client ID is required when enabling provider", domain.ErrValidation)
	}

	secretEnc := ""
	if existing, err := s.repo.GetOAuthProvider(ctx, spec.ID); err == nil {
		secretEnc = existing.ClientSecretEnc
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}

	if trimmed := strings.TrimSpace(in.ClientSecret); trimmed != "" {
		if s.vault == nil || !s.vault.Enabled() {
			return security.ErrVaultDisabled
		}
		enc, err := s.vault.Encrypt(trimmed)
		if err != nil {
			return err
		}
		secretEnc = enc
	}

	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		displayName = spec.DisplayName
	}
	scopes := strings.TrimSpace(in.Scopes)
	if scopes == "" {
		scopes = spec.DefaultScopes
	}

	cfg := &domain.OAuthProviderConfig{
		ID:              spec.ID,
		DisplayName:     displayName,
		Enabled:         in.Enabled,
		ClientID:        strings.TrimSpace(in.ClientID),
		ClientSecretEnc: secretEnc,
		IssuerURL:       issuer,
		Scopes:          scopes,
	}
	if err := s.repo.UpsertOAuthProvider(ctx, cfg); err != nil {
		return err
	}
	s.recordAudit(ctx, actor, "oauth_provider_save", spec.ID, "ok", fmt.Sprintf("enabled=%t", cfg.Enabled))
	return nil
}

// BeginAuth initiates an OAuth2/OIDC flow with crypto/rand state, PKCE S256, and OIDC nonce.
// Returns (authURL, stateCookieVal, error).
func (s *Service) BeginAuth(ctx context.Context, providerID, purpose string, userID int64, redirectURI, returnTo string) (string, string, error) {
	spec, cfg, err := s.loadEnabledProvider(ctx, providerID)
	if err != nil {
		return "", "", err
	}
	if purpose != PurposeLogin && purpose != PurposeLink {
		return "", "", fmt.Errorf("%w: invalid oauth purpose %q", domain.ErrValidation, purpose)
	}
	if purpose == PurposeLink && userID <= 0 {
		return "", "", fmt.Errorf("%w: authenticated user required for linking", domain.ErrValidation)
	}

	state, err := randomBase64URL(32)
	if err != nil {
		return "", "", fmt.Errorf("generate oauth state: %w", err)
	}
	codeVerifier, err := randomBase64URL(32)
	if err != nil {
		return "", "", fmt.Errorf("generate PKCE verifier: %w", err)
	}
	nonce := ""
	if spec.IsOIDC {
		nonce, err = randomBase64URL(32)
		if err != nil {
			return "", "", fmt.Errorf("generate OIDC nonce: %w", err)
		}
	}

	_, _ = s.repo.DeleteExpiredOAuthStates(ctx, s.now())

	st := &domain.OAuthState{
		State:        state,
		Provider:     spec.ID,
		Purpose:      purpose,
		UserID:       userID,
		CodeVerifier: codeVerifier,
		Nonce:        nonce,
		ReturnTo:     sanitizeReturnTo(returnTo),
		ExpiresAt:    s.now().Add(stateTTL),
	}

	var oauthCfg oauth2.Config
	if spec.IsOIDC {
		provider, _, err := s.discoverOIDC(ctx, spec, cfg)
		if err != nil {
			return "", "", err
		}
		oauthCfg = oauth2.Config{
			ClientID:    cfg.ClientID,
			Endpoint:    provider.Endpoint(),
			RedirectURL: redirectURI,
			Scopes:      parseScopes(cfg.Scopes, spec.DefaultScopes),
		}
	} else {
		ep := s.githubEndpoints()
		oauthCfg = oauth2.Config{
			ClientID: cfg.ClientID,
			Endpoint: oauth2.Endpoint{
				AuthURL:  ep.AuthURL,
				TokenURL: ep.TokenURL,
			},
			RedirectURL: redirectURI,
			Scopes:      parseScopes(cfg.Scopes, spec.DefaultScopes),
		}
	}

	if err := s.repo.CreateOAuthState(ctx, st); err != nil {
		return "", "", err
	}

	opts := []oauth2.AuthCodeOption{
		oauth2.SetAuthURLParam("code_challenge", pkceChallengeS256(codeVerifier)),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	}
	if spec.IsOIDC {
		opts = append(opts, oidc.Nonce(nonce))
	}

	authURL := oauthCfg.AuthCodeURL(state, opts...)
	return authURL, state, nil
}

// HandleCallback validates callback CSRF state, consumes the single-use OAuthState atomically,
// exchanges the authorization code with PKCE code_verifier, and cryptographically verifies the identity.
func (s *Service) HandleCallback(ctx context.Context, providerID, stateParam, stateCookieVal, code, redirectURI string) (*ExternalIdentity, error) {
	spec, cfg, err := s.loadEnabledProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	if stateParam == "" || stateCookieVal == "" || code == "" {
		return nil, ErrStateMismatch
	}
	if subtle.ConstantTimeCompare([]byte(stateParam), []byte(stateCookieVal)) != 1 {
		return nil, ErrStateMismatch
	}

	st, err := s.repo.ConsumeOAuthState(ctx, stateParam, s.now())
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, ErrStateMismatch
		}
		return nil, err
	}
	if st.Provider != spec.ID {
		return nil, ErrStateMismatch
	}

	clientSecret := ""
	if cfg.ClientSecretEnc != "" {
		if s.vault == nil || !s.vault.Enabled() {
			return nil, security.ErrVaultDisabled
		}
		dec, err := s.vault.Decrypt(cfg.ClientSecretEnc)
		if err != nil {
			return nil, err
		}
		clientSecret = dec
	}

	httpClient, _ := s.clientAndFlags()
	oauthCtx := context.WithValue(ctx, oauth2.HTTPClient, withNeutralUA(httpClient))

	if spec.IsOIDC {
		return s.handleOIDCCallback(oauthCtx, spec, cfg, clientSecret, st, code, redirectURI)
	}
	return s.handleGitHubCallback(oauthCtx, httpClient, cfg, clientSecret, st, code, redirectURI)
}

func (s *Service) handleOIDCCallback(
	ctx context.Context,
	spec ProviderSpec,
	cfg *domain.OAuthProviderConfig,
	clientSecret string,
	st *domain.OAuthState,
	code, redirectURI string,
) (*ExternalIdentity, error) {
	provider, issuerURL, err := s.discoverOIDC(ctx, spec, cfg)
	if err != nil {
		return nil, err
	}

	oauthCfg := oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: clientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  redirectURI,
		Scopes:       parseScopes(cfg.Scopes, spec.DefaultScopes),
	}

	tok, err := oauthCfg.Exchange(ctx, code, oauth2.SetAuthURLParam("code_verifier", st.CodeVerifier))
	if err != nil {
		return nil, fmt.Errorf("%w: token exchange failed", ErrInvalidIDToken)
	}

	rawIDToken, ok := tok.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return nil, fmt.Errorf("%w: missing id_token", ErrInvalidIDToken)
	}

	isMicrosoftCommon := spec.ID == ProviderMicrosoft && issuerURL == microsoftIssuerURL
	verifier := provider.Verifier(&oidc.Config{
		ClientID:        cfg.ClientID,
		SkipIssuerCheck: isMicrosoftCommon,
		Now:             s.now,
	})

	idToken, err := verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidIDToken, err)
	}
	if isMicrosoftCommon && !isValidMicrosoftTenantIssuer(idToken.Issuer) {
		return nil, fmt.Errorf("%w: unexpected Microsoft tenant issuer", ErrInvalidIDToken)
	}

	var claims struct {
		Subject       string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Nonce         string `json:"nonce"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return nil, fmt.Errorf("%w: parse claims: %v", ErrInvalidIDToken, err)
	}
	if claims.Subject == "" {
		return nil, fmt.Errorf("%w: missing subject claim", ErrInvalidIDToken)
	}
	if subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(st.Nonce)) != 1 {
		return nil, fmt.Errorf("%w: nonce mismatch", ErrInvalidIDToken)
	}

	return &ExternalIdentity{
		Provider:      spec.ID,
		Subject:       claims.Subject,
		Email:         claims.Email,
		EmailVerified: claims.EmailVerified,
		Purpose:       st.Purpose,
		UserID:        st.UserID,
		ReturnTo:      st.ReturnTo,
	}, nil
}

func (s *Service) handleGitHubCallback(
	ctx context.Context,
	httpClient *http.Client,
	cfg *domain.OAuthProviderConfig,
	clientSecret string,
	st *domain.OAuthState,
	code, redirectURI string,
) (*ExternalIdentity, error) {
	ep := s.githubEndpoints()
	oauthCfg := oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: clientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:  ep.AuthURL,
			TokenURL: ep.TokenURL,
		},
		RedirectURL: redirectURI,
		Scopes:      parseScopes(cfg.Scopes, builtinProviders[ProviderGitHub].DefaultScopes),
	}

	tok, err := oauthCfg.Exchange(ctx, code, oauth2.SetAuthURLParam("code_verifier", st.CodeVerifier))
	if err != nil {
		return nil, fmt.Errorf("%w: github token exchange failed", ErrInvalidIDToken)
	}

	userResp, err := doGitHubGET(ctx, httpClient, ep.UserURL, tok.AccessToken)
	if err != nil {
		return nil, err
	}
	var ghUser struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(userResp, &ghUser); err != nil || ghUser.ID <= 0 {
		return nil, fmt.Errorf("%w: invalid github user payload", ErrInvalidIDToken)
	}

	emailsResp, err := doGitHubGET(ctx, httpClient, ep.EmailsURL, tok.AccessToken)
	if err != nil {
		return nil, err
	}
	var ghEmails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := json.Unmarshal(emailsResp, &ghEmails); err != nil {
		return nil, fmt.Errorf("%w: invalid github emails payload", ErrInvalidIDToken)
	}

	selectedEmail := ""
	for _, e := range ghEmails {
		if e.Verified && e.Primary && strings.TrimSpace(e.Email) != "" {
			selectedEmail = strings.TrimSpace(e.Email)
			break
		}
	}
	if selectedEmail == "" {
		for _, e := range ghEmails {
			if e.Verified && strings.TrimSpace(e.Email) != "" {
				selectedEmail = strings.TrimSpace(e.Email)
				break
			}
		}
	}
	if selectedEmail == "" {
		return nil, ErrEmailNotVerified
	}

	return &ExternalIdentity{
		Provider:      ProviderGitHub,
		Subject:       strconv.FormatInt(ghUser.ID, 10),
		Email:         selectedEmail,
		EmailVerified: true,
		Purpose:       st.Purpose,
		UserID:        st.UserID,
		ReturnTo:      st.ReturnTo,
	}, nil
}

// LookupLoginUser resolves a verified external identity strictly by (provider, subject).
// NEVER auto-links by email address.
func (s *Service) LookupLoginUser(ctx context.Context, id *ExternalIdentity) (*domain.UserIdentity, error) {
	if id == nil || id.Provider == "" || id.Subject == "" {
		return nil, domain.ErrNotFound
	}
	return s.repo.GetUserIdentity(ctx, id.Provider, id.Subject)
}

// LinkIdentity links a verified external identity to an already-authenticated user.
// Enforces UNIQUE(provider, subject) and rejects duplicate links cleanly with domain.ErrConflict.
func (s *Service) LinkIdentity(ctx context.Context, user *domain.User, id *ExternalIdentity) (*domain.UserIdentity, error) {
	if user == nil || user.ID <= 0 {
		return nil, domain.ErrUnauthorized
	}
	if id == nil || id.Provider == "" || id.Subject == "" {
		return nil, fmt.Errorf("%w: valid external identity required", domain.ErrValidation)
	}
	ident := &domain.UserIdentity{
		UserID:        user.ID,
		Provider:      id.Provider,
		Subject:       id.Subject,
		Email:         id.Email,
		EmailVerified: id.EmailVerified,
	}
	if err := s.repo.CreateUserIdentity(ctx, ident); err != nil {
		return nil, err
	}
	s.recordAudit(ctx, user.Username, "oauth_identity_link", fmt.Sprintf("%s:%d", id.Provider, user.ID), "ok", "external identity linked")
	return ident, nil
}

// UnlinkIdentity removes an external identity owned by user.
// Atomically rejects unlinking at the database layer when it would leave the user with zero login methods.
func (s *Service) UnlinkIdentity(ctx context.Context, user *domain.User, identityID int64, hasPassword bool) error {
	if user == nil || user.ID <= 0 {
		return domain.ErrUnauthorized
	}
	if err := s.repo.DeleteUserIdentityIfNotLast(ctx, identityID, user.ID, hasPassword); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return ErrLastLoginMethod
		}
		return err
	}
	s.recordAudit(ctx, user.Username, "oauth_identity_unlink", fmt.Sprintf("identity:%d", identityID), "ok", "external identity unlinked")
	return nil
}

// TestProviderConfig performs a safe discovery/reachability check with short timeout, neutral UA, and no redirects.
// Non-HTTPS issuers are rejected unless loopback testing is explicitly enabled.
func (s *Service) TestProviderConfig(ctx context.Context, providerID string) (*TestResult, error) {
	spec, ok := GetProviderSpec(providerID)
	if !ok {
		return nil, domain.ErrNotFound
	}
	cfg, err := s.repo.GetOAuthProvider(ctx, spec.ID)
	if err != nil {
		return nil, err
	}

	httpClient, allowLoopback := s.clientAndFlags()
	if !spec.IsOIDC {
		ep := s.githubEndpoints()
		if err := ValidateIssuerURL(ep.AuthURL, allowLoopback); err != nil {
			return nil, err
		}
		if strings.TrimSpace(cfg.ClientID) == "" {
			return nil, fmt.Errorf("%w: client ID is required", domain.ErrValidation)
		}
		return &TestResult{
			Provider: spec.ID,
			Issuer:   ep.AuthURL,
			OK:       true,
			Detail:   "OAuth 2.0 endpoint validated",
		}, nil
	}

	issuerURL := s.effectiveIssuer(spec, cfg)
	if err := ValidateIssuerURL(issuerURL, allowLoopback); err != nil {
		return nil, err
	}

	discoveryURL := strings.TrimSuffix(issuerURL, "/") + "/.well-known/openid-configuration"
	reqCtx, cancel := context.WithTimeout(ctx, httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDiscoveryFailed, err)
	}
	req.Header.Set("User-Agent", oauthUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDiscoveryFailed, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrDiscoveryFailed, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))
	if err != nil {
		return nil, fmt.Errorf("%w: read body: %v", ErrDiscoveryFailed, err)
	}
	var doc struct {
		Issuer                string `json:"issuer"`
		AuthorizationEndpoint string `json:"authorization_endpoint"`
		TokenEndpoint         string `json:"token_endpoint"`
		JWKSURI               string `json:"jwks_uri"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON metadata", ErrDiscoveryFailed)
	}
	if doc.Issuer == "" || doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" || doc.JWKSURI == "" {
		return nil, fmt.Errorf("%w: incomplete discovery document", ErrDiscoveryFailed)
	}
	return &TestResult{
		Provider: spec.ID,
		Issuer:   doc.Issuer,
		OK:       true,
		Detail:   "OIDC discovery document verified",
	}, nil
}

func (s *Service) loadEnabledProvider(ctx context.Context, providerID string) (ProviderSpec, *domain.OAuthProviderConfig, error) {
	spec, ok := GetProviderSpec(providerID)
	if !ok {
		return ProviderSpec{}, nil, ErrProviderDisabled
	}
	cfg, err := s.repo.GetOAuthProvider(ctx, spec.ID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return ProviderSpec{}, nil, ErrProviderDisabled
		}
		return ProviderSpec{}, nil, err
	}
	if !cfg.Enabled || strings.TrimSpace(cfg.ClientID) == "" {
		return ProviderSpec{}, nil, ErrProviderDisabled
	}
	return spec, cfg, nil
}

func (s *Service) effectiveIssuer(spec ProviderSpec, cfg *domain.OAuthProviderConfig) string {
	if ep := s.endpointOverride(spec.ID); ep.IssuerURL != "" {
		return ep.IssuerURL
	}
	if strings.TrimSpace(cfg.IssuerURL) != "" {
		return strings.TrimSpace(cfg.IssuerURL)
	}
	return spec.DefaultIssuer
}

func (s *Service) githubEndpoints() ProviderEndpoints {
	ep := s.endpointOverride(ProviderGitHub)
	if ep.AuthURL == "" {
		ep.AuthURL = githubAuthURL
	}
	if ep.TokenURL == "" {
		ep.TokenURL = githubTokenURL
	}
	if ep.UserURL == "" {
		ep.UserURL = githubUserURL
	}
	if ep.EmailsURL == "" {
		ep.EmailsURL = githubEmailsURL
	}
	return ep
}

func (s *Service) discoverOIDC(ctx context.Context, spec ProviderSpec, cfg *domain.OAuthProviderConfig) (*oidc.Provider, string, error) {
	issuerURL := s.effectiveIssuer(spec, cfg)
	httpClient, allowLoopback := s.clientAndFlags()
	if err := ValidateIssuerURL(issuerURL, allowLoopback); err != nil {
		return nil, "", err
	}
	reqCtx := oidc.ClientContext(ctx, withNeutralUA(httpClient))
	provider, err := oidc.NewProvider(reqCtx, issuerURL)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrDiscoveryFailed, err)
	}
	return provider, issuerURL, nil
}

func doGitHubGET(ctx context.Context, httpClient *http.Client, targetURL, accessToken string) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, httpTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", oauthUserAgent)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: github request failed", ErrInvalidIDToken)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: github API status %d", ErrInvalidIDToken, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))
}

type uaRoundTripper struct {
	base http.RoundTripper
}

func (rt uaRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if clone.Header.Get("User-Agent") == "" {
		clone.Header.Set("User-Agent", oauthUserAgent)
	}
	return rt.base.RoundTrip(clone)
}

func withNeutralUA(client *http.Client) *http.Client {
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	clone := *client
	clone.Transport = uaRoundTripper{base: base}
	return &clone
}

func providerToView(spec ProviderSpec, cfg *domain.OAuthProviderConfig) ProviderView {
	if cfg == nil {
		return ProviderView{
			ID:          spec.ID,
			DisplayName: spec.DisplayName,
			IssuerURL:   spec.DefaultIssuer,
			Scopes:      spec.DefaultScopes,
		}
	}
	name := cfg.DisplayName
	if name == "" {
		name = spec.DisplayName
	}
	scopes := cfg.Scopes
	if scopes == "" {
		scopes = spec.DefaultScopes
	}
	issuer := cfg.IssuerURL
	if issuer == "" {
		issuer = spec.DefaultIssuer
	}
	return ProviderView{
		ID:          spec.ID,
		DisplayName: name,
		Enabled:     cfg.Enabled,
		ClientID:    cfg.ClientID,
		HasSecret:   cfg.ClientSecretEnc != "",
		IssuerURL:   issuer,
		Scopes:      scopes,
		UpdatedAt:   cfg.UpdatedAt,
	}
}

func randomBase64URL(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func pkceChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *Service) recordAudit(ctx context.Context, actor, action, target, status, detail string) {
	if s.audit == nil {
		return
	}
	_ = s.audit.Record(ctx, &domain.AuditEntry{
		Actor:  actor,
		Action: action,
		Target: target,
		Status: status,
		Detail: detail,
	})
}
