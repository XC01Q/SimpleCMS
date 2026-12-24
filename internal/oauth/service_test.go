package oauth_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"crypto"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/oauth"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
)

type mockOIDCServer struct {
	server *httptest.Server
	key    *rsa.PrivateKey
	kid    string

	mu            sync.Mutex
	issuer        string
	audience      string
	subject       string
	email         string
	emailVerified bool
	nonce         string
	expOffset     time.Duration
	lastVerifier  string
	lastUA        string
}

func newMockOIDCServer(t *testing.T) *mockOIDCServer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	m := &mockOIDCServer{
		key:           key,
		kid:           "test-key-1",
		subject:       "sub-12345",
		email:         "alice@example.com",
		emailVerified: true,
		expOffset:     5 * time.Minute,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		m.lastUA = r.Header.Get("User-Agent")
		iss := m.issuer
		if iss == "" {
			iss = m.server.URL
		}
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                 iss,
			"authorization_endpoint": m.server.URL + "/authorize",
			"token_endpoint":         m.server.URL + "/token",
			"jwks_uri":               m.server.URL + "/jwks",
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{
				{
					"kty": "RSA",
					"kid": m.kid,
					"use": "sig",
					"alg": "RS256",
					"n":   base64.RawURLEncoding.EncodeToString(m.key.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(m.key.E)).Bytes()),
				},
			},
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.lastVerifier = r.FormValue("code_verifier")
		iss := m.issuer
		if iss == "" {
			iss = m.server.URL
		}
		aud := m.audience
		sub := m.subject
		email := m.email
		verified := m.emailVerified
		nonce := m.nonce
		exp := time.Now().UTC().Add(m.expOffset)
		m.mu.Unlock()

		idTok := signTestJWT(t, m.key, m.kid, map[string]any{
			"iss":            iss,
			"aud":            aud,
			"sub":            sub,
			"email":          email,
			"email_verified": verified,
			"nonce":          nonce,
			"iat":            time.Now().UTC().Add(-time.Minute).Unix(),
			"exp":            exp.Unix(),
		})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "mock-access-token",
			"token_type":   "Bearer",
			"id_token":     idTok,
		})
	})
	m.server = httptest.NewServer(mux)
	m.issuer = m.server.URL
	t.Cleanup(m.server.Close)
	return m
}

func signTestJWT(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdrBytes, _ := json.Marshal(map[string]string{
		"alg": "RS256",
		"typ": "JWT",
		"kid": kid,
	})
	claimsBytes, _ := json.Marshal(claims)
	signingInput := base64.RawURLEncoding.EncodeToString(hdrBytes) + "." + base64.RawURLEncoding.EncodeToString(claimsBytes)
	sum := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatalf("sign JWT: %v", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func setupOAuthTestEnv(t *testing.T) (*oauth.Service, *sqlite.SecurityAuthRepo, *sqlite.AuditRepo, *sqlite.UserRepo) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "oauth.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ddl, err := os.ReadFile(filepath.Join("..", "modules", "core", "migrations", "0006_phase11_security.sql"))
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, string(ddl)); err != nil {
		t.Fatalf("apply migration: %v", err)
	}
	vault, err := security.NewVault("oauth-test-master-secret-0123456789")
	if err != nil {
		t.Fatalf("NewVault: %v", err)
	}
	repo := sqlite.NewSecurityAuthRepo(db)
	audit := sqlite.NewAuditRepo(db)
	users := sqlite.NewUserRepo(db)
	svc := oauth.NewService(repo, vault, audit)
	return svc, repo, audit, users
}

func extractAuthParam(t *testing.T, authURL, key string) string {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse authURL: %v", err)
	}
	return u.Query().Get(key)
}

func TestOAuthOIDCProvidersAndAttacks(t *testing.T) {
	ctx := context.Background()
	svc, repo, audit, users := setupOAuthTestEnv(t)
	svc.SetAllowLoopbackForTest(true)

	mockIDP := newMockOIDCServer(t)

	for _, pid := range []string{oauth.ProviderGoogle, oauth.ProviderMicrosoft, oauth.ProviderOIDC} {
		t.Run(pid, func(t *testing.T) {
			clientID := "client-" + pid
			clientSecret := "super-secret-" + pid
			if err := svc.SaveProviderConfig(ctx, "sysop", oauth.ProviderInput{
				ID:           pid,
				Enabled:      true,
				ClientID:     clientID,
				ClientSecret: clientSecret,
				IssuerURL:    mockIDP.server.URL,
			}); err != nil {
				t.Fatalf("SaveProviderConfig(%s): %v", pid, err)
			}

			// Secret must be encrypted at rest and never exposed in views.
			rawCfg, err := repo.GetOAuthProvider(ctx, pid)
			if err != nil {
				t.Fatalf("GetOAuthProvider: %v", err)
			}
			if rawCfg.ClientSecretEnc == clientSecret || !strings.HasPrefix(rawCfg.ClientSecretEnc, "v1:") {
				t.Fatalf("secret not encrypted properly: %q", rawCfg.ClientSecretEnc)
			}
			view, err := svc.GetProviderView(ctx, pid)
			if err != nil || !view.HasSecret {
				t.Fatalf("expected HasSecret=true in view, got %+v err=%v", view, err)
			}
			viewJSON, _ := json.Marshal(view)
			if strings.Contains(string(viewJSON), clientSecret) || strings.Contains(string(viewJSON), rawCfg.ClientSecretEnc) {
				t.Fatal("secret leaked in ProviderView JSON!")
			}

			// Test discovery check
			res, err := svc.TestProviderConfig(ctx, pid)
			if err != nil || !res.OK {
				t.Fatalf("TestProviderConfig(%s): %+v err=%v", pid, res, err)
			}
			if mockIDP.lastUA != "SimpleCMS/1.0" {
				t.Fatalf("expected neutral UA SimpleCMS/1.0, got %q", mockIDP.lastUA)
			}

			// BeginAuth with PKCE + nonce + open-redirect sanitization
			authURL, stateCookie, err := svc.BeginAuth(ctx, pid, oauth.PurposeLogin, 0, "http://127.0.0.1/cb", "https://evil.example.com")
			if err != nil {
				t.Fatalf("BeginAuth: %v", err)
			}
			state := extractAuthParam(t, authURL, "state")
			nonce := extractAuthParam(t, authURL, "nonce")
			if state != stateCookie || nonce == "" || extractAuthParam(t, authURL, "code_challenge_method") != "S256" {
				t.Fatalf("missing PKCE/nonce/state params in %q", authURL)
			}

			mockIDP.mu.Lock()
			mockIDP.audience = clientID
			mockIDP.subject = "subj-" + pid
			mockIDP.email = "alice@example.com"
			mockIDP.emailVerified = true
			mockIDP.nonce = nonce
			mockIDP.expOffset = 5 * time.Minute
			mockIDP.mu.Unlock()

			ext, err := svc.HandleCallback(ctx, pid, state, stateCookie, "auth-code-1", "http://127.0.0.1/cb")
			if err != nil {
				t.Fatalf("HandleCallback(%s): %v", pid, err)
			}
			if ext.Provider != pid || ext.Subject != "subj-"+pid || !ext.EmailVerified || ext.ReturnTo != "/" {
				t.Fatalf("unexpected ExternalIdentity: %+v", ext)
			}
			if mockIDP.lastVerifier == "" {
				t.Fatal("expected PKCE code_verifier sent during token exchange")
			}

			// Replayed state must fail
			if _, err := svc.HandleCallback(ctx, pid, state, stateCookie, "auth-code-1", "http://127.0.0.1/cb"); !errors.Is(err, oauth.ErrStateMismatch) {
				t.Fatalf("expected ErrStateMismatch on replay, got %v", err)
			}
		})
	}

	// Attack: state mismatch & missing cookie
	authURL, stateCookie, err := svc.BeginAuth(ctx, oauth.ProviderOIDC, oauth.PurposeLogin, 0, "http://127.0.0.1/cb", "/account")
	if err != nil {
		t.Fatalf("BeginAuth attack: %v", err)
	}
	state := extractAuthParam(t, authURL, "state")
	if _, err := svc.HandleCallback(ctx, oauth.ProviderOIDC, state, "", "code", "http://127.0.0.1/cb"); !errors.Is(err, oauth.ErrStateMismatch) {
		t.Fatalf("expected ErrStateMismatch on missing cookie, got %v", err)
	}
	if _, err := svc.HandleCallback(ctx, oauth.ProviderOIDC, state, "wrong-cookie", "code", "http://127.0.0.1/cb"); !errors.Is(err, oauth.ErrStateMismatch) {
		t.Fatalf("expected ErrStateMismatch on wrong cookie, got %v", err)
	}

	// Attack: nonce mismatch
	nonce := extractAuthParam(t, authURL, "nonce")
	mockIDP.mu.Lock()
	mockIDP.audience = "client-oidc"
	mockIDP.nonce = "wrong-nonce-" + nonce
	mockIDP.expOffset = 5 * time.Minute
	mockIDP.mu.Unlock()
	if _, err := svc.HandleCallback(ctx, oauth.ProviderOIDC, state, stateCookie, "code", "http://127.0.0.1/cb"); !errors.Is(err, oauth.ErrInvalidIDToken) {
		t.Fatalf("expected ErrInvalidIDToken on nonce mismatch, got %v", err)
	}

	// Attack: expired token
	authURL, stateCookie, _ = svc.BeginAuth(ctx, oauth.ProviderOIDC, oauth.PurposeLogin, 0, "http://127.0.0.1/cb", "/account")
	state = extractAuthParam(t, authURL, "state")
	mockIDP.mu.Lock()
	mockIDP.nonce = extractAuthParam(t, authURL, "nonce")
	mockIDP.expOffset = -10 * time.Minute
	mockIDP.mu.Unlock()
	if _, err := svc.HandleCallback(ctx, oauth.ProviderOIDC, state, stateCookie, "code", "http://127.0.0.1/cb"); !errors.Is(err, oauth.ErrInvalidIDToken) {
		t.Fatalf("expected ErrInvalidIDToken on expired token, got %v", err)
	}

	// Attack: bad audience
	authURL, stateCookie, _ = svc.BeginAuth(ctx, oauth.ProviderOIDC, oauth.PurposeLogin, 0, "http://127.0.0.1/cb", "/account")
	state = extractAuthParam(t, authURL, "state")
	mockIDP.mu.Lock()
	mockIDP.audience = "other-app-client-id"
	mockIDP.nonce = extractAuthParam(t, authURL, "nonce")
	mockIDP.expOffset = 5 * time.Minute
	mockIDP.mu.Unlock()
	if _, err := svc.HandleCallback(ctx, oauth.ProviderOIDC, state, stateCookie, "code", "http://127.0.0.1/cb"); !errors.Is(err, oauth.ErrInvalidIDToken) {
		t.Fatalf("expected ErrInvalidIDToken on bad audience, got %v", err)
	}

	// Strict Account Linking: never auto-link by email!
	u1 := &domain.User{Username: "alice", EmailHash: "hash-alice", PasswordHash: "h", Role: "reader"}
	if err := users.Create(ctx, u1); err != nil {
		t.Fatalf("create user1: %v", err)
	}
	u2 := &domain.User{Username: "bob", PasswordHash: "h", Role: "reader"}
	if err := users.Create(ctx, u2); err != nil {
		t.Fatalf("create user2: %v", err)
	}
	extAlice := &oauth.ExternalIdentity{
		Provider:      oauth.ProviderGoogle,
		Subject:       "google-sub-alice",
		Email:         "alice@example.com",
		EmailVerified: true,
	}
	if _, err := svc.LookupLoginUser(ctx, extAlice); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("must NOT auto-link by email, expected ErrNotFound, got %v", err)
	}
	ident, err := svc.LinkIdentity(ctx, u1, extAlice)
	if err != nil {
		t.Fatalf("LinkIdentity: %v", err)
	}
	// Duplicate link rejected
	if _, err := svc.LinkIdentity(ctx, u2, extAlice); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate link, got %v", err)
	}
	// Strict lookup now succeeds
	found, err := svc.LookupLoginUser(ctx, extAlice)
	if err != nil || found.UserID != u1.ID {
		t.Fatalf("LookupLoginUser: %+v err=%v", found, err)
	}
	// Cannot unlink last login method when hasPassword=false
	if err := svc.UnlinkIdentity(ctx, u1, ident.ID, false); !errors.Is(err, oauth.ErrLastLoginMethod) {
		t.Fatalf("expected ErrLastLoginMethod, got %v", err)
	}
	// Can unlink when hasPassword=true
	if err := svc.UnlinkIdentity(ctx, u1, ident.ID, true); err != nil {
		t.Fatalf("UnlinkIdentity with password: %v", err)
	}

	// Ensure no secrets landed in audit logs
	entries, _ := audit.ListRecent(ctx, 50)
	for _, e := range entries {
		if strings.Contains(e.Detail, "super-secret-") {
			t.Fatal("OAuth client secret leaked into audit log!")
		}
	}
}

func TestOAuthGitHubVerifiedEmailsAndSSRFRedirect(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _ := setupOAuthTestEnv(t)

	// SSRF / non-HTTPS validation with allowLoopback=false (production default)
	for _, badURL := range []string{
		"http://example.com",
		"http://127.0.0.1:8080",
		"https://127.0.0.1",
		"https://169.254.169.254/latest/meta-data",
		"https://localhost/oidc",
		"https://user:pass@idp.example.com",
	} {
		if err := oauth.ValidateIssuerURL(badURL, false); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("expected ValidateIssuerURL(%q, false) to fail, got %v", badURL, err)
		}
	}

	// Redirect refusal on discovery check
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.com/evil", http.StatusFound)
	}))
	t.Cleanup(redirSrv.Close)

	svc.SetAllowLoopbackForTest(true)
	if err := svc.SaveProviderConfig(ctx, "sysop", oauth.ProviderInput{
		ID:        oauth.ProviderOIDC,
		Enabled:   true,
		ClientID:  "cid",
		IssuerURL: redirSrv.URL,
	}); err != nil {
		t.Fatalf("SaveProviderConfig redir: %v", err)
	}
	if _, err := svc.TestProviderConfig(ctx, oauth.ProviderOIDC); !errors.Is(err, oauth.ErrDiscoveryFailed) {
		t.Fatalf("expected discovery redirect to fail, got %v", err)
	}

	// Mock GitHub OAuth2 server
	var emailsMu sync.Mutex
	var emailsPayload any
	var ghSrv *httptest.Server
	ghMux := http.NewServeMux()
	ghMux.HandleFunc("/login/oauth/access_token", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "gho_test_token",
			"token_type":   "bearer",
		})
	})
	ghMux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gho_test_token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 424242})
	})
	ghMux.HandleFunc("/user/emails", func(w http.ResponseWriter, _ *http.Request) {
		emailsMu.Lock()
		p := emailsPayload
		emailsMu.Unlock()
		_ = json.NewEncoder(w).Encode(p)
	})
	ghSrv = httptest.NewServer(ghMux)
	t.Cleanup(ghSrv.Close)

	svc.SetProviderEndpointsForTest(oauth.ProviderGitHub, oauth.ProviderEndpoints{
		AuthURL:   ghSrv.URL + "/login/oauth/authorize",
		TokenURL:  ghSrv.URL + "/login/oauth/access_token",
		UserURL:   ghSrv.URL + "/user",
		EmailsURL: ghSrv.URL + "/user/emails",
	})
	if err := svc.SaveProviderConfig(ctx, "sysop", oauth.ProviderInput{
		ID:           oauth.ProviderGitHub,
		Enabled:      true,
		ClientID:     "gh-client-id",
		ClientSecret: "gh-secret",
	}); err != nil {
		t.Fatalf("SaveProviderConfig github: %v", err)
	}

	// Only unverified email -> must reject with ErrEmailNotVerified
	emailsMu.Lock()
	emailsPayload = []map[string]any{
		{"email": "spoof@example.com", "primary": true, "verified": false},
	}
	emailsMu.Unlock()
	authURL, stateCookie, err := svc.BeginAuth(ctx, oauth.ProviderGitHub, oauth.PurposeLink, 5, "http://127.0.0.1/cb", "/settings")
	if err != nil {
		t.Fatalf("BeginAuth github: %v", err)
	}
	state := extractAuthParam(t, authURL, "state")
	if _, err := svc.HandleCallback(ctx, oauth.ProviderGitHub, state, stateCookie, "gh-code", "http://127.0.0.1/cb"); !errors.Is(err, oauth.ErrEmailNotVerified) {
		t.Fatalf("expected ErrEmailNotVerified, got %v", err)
	}

	// Verified primary email -> succeeds
	emailsMu.Lock()
	emailsPayload = []map[string]any{
		{"email": "secondary@example.com", "primary": false, "verified": true},
		{"email": "primary@example.com", "primary": true, "verified": true},
	}
	emailsMu.Unlock()
	authURL, stateCookie, err = svc.BeginAuth(ctx, oauth.ProviderGitHub, oauth.PurposeLink, 5, "http://127.0.0.1/cb", "/settings")
	if err != nil {
		t.Fatalf("BeginAuth github2: %v", err)
	}
	state = extractAuthParam(t, authURL, "state")
	ext, err := svc.HandleCallback(ctx, oauth.ProviderGitHub, state, stateCookie, "gh-code", "http://127.0.0.1/cb")
	if err != nil {
		t.Fatalf("HandleCallback github: %v", err)
	}
	if ext.Provider != oauth.ProviderGitHub || ext.Subject != "424242" || ext.Email != "primary@example.com" || !ext.EmailVerified || ext.Purpose != oauth.PurposeLink || ext.UserID != 5 {
		t.Fatalf("unexpected GitHub ExternalIdentity: %+v", ext)
	}
}
