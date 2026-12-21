package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/simplecms/simplecms/internal/domain"
)

const (
	CSRFCookieName = "simplecms_csrf"
	CSRFHeaderName = "X-CSRF-Token"
	CSRFFormField  = "_csrf"
	csrfSecretKey  = "csrf_secret"
)

// CSRFManager handles signed double-submit CSRF tokens for public pre-auth forms
// and session-bound CSRF validation for authenticated admin mutations.
type CSRFManager struct {
	settings      domain.SettingsRepository
	secureCookies bool

	secretMu sync.RWMutex
	secret   []byte
}

// NewCSRFManager creates a CSRFManager.
func NewCSRFManager(settings domain.SettingsRepository, secureCookies bool) *CSRFManager {
	return &CSRFManager{
		settings:      settings,
		secureCookies: secureCookies,
	}
}

func (c *CSRFManager) getSecret(ctx context.Context) ([]byte, error) {
	c.secretMu.RLock()
	if len(c.secret) >= 32 {
		s := c.secret
		c.secretMu.RUnlock()
		return s, nil
	}
	c.secretMu.RUnlock()

	c.secretMu.Lock()
	defer c.secretMu.Unlock()
	if len(c.secret) >= 32 {
		return c.secret, nil
	}
	raw, err := c.settings.Get(ctx, csrfSecretKey)
	if err == nil && len(raw) >= 64 {
		decoded, decErr := hex.DecodeString(raw)
		if decErr == nil && len(decoded) >= 32 {
			c.secret = decoded
			return c.secret, nil
		}
	} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("generate csrf secret: %w", err)
	}
	if err := c.settings.Set(ctx, csrfSecretKey, hex.EncodeToString(buf)); err != nil {
		return nil, fmt.Errorf("persist csrf secret: %w", err)
	}
	c.secret = buf
	return c.secret, nil
}

// GenerateToken generates a 32-byte random hex CSRF token.
func (c *CSRFManager) GenerateToken() (string, error) {
	return randomHex(32)
}

// SetFormCookie issues a signed CSRF double-submit cookie for pre-auth forms (/setup, /_sysadmin/login).
func (c *CSRFManager) SetFormCookie(ctx context.Context, w http.ResponseWriter, token string) error {
	secret, err := c.getSecret(ctx)
	if err != nil {
		return err
	}
	sig := signValue(secret, token)
	// #nosec G124 -- Secure flag is configurable via SIMPLECMS_SECURE_COOKIES
	http.SetCookie(w, &http.Cookie{
		Name:     CSRFCookieName,
		Value:    token + "." + sig,
		Path:     "/",
		HttpOnly: true,
		Secure:   c.secureCookies,
		SameSite: http.SameSiteStrictMode,
	})
	return nil
}

// VerifyFormToken validates that the submitted token matches the signed CSRF cookie.
func (c *CSRFManager) VerifyFormToken(r *http.Request) error {
	cookie, err := r.Cookie(CSRFCookieName)
	if err != nil || cookie.Value == "" {
		return domain.ErrForbidden
	}
	parts := strings.SplitN(cookie.Value, ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return domain.ErrForbidden
	}

	secret, err := c.getSecret(r.Context())
	if err != nil {
		return err
	}
	if !verifySignature(secret, parts[0], parts[1]) {
		return domain.ErrForbidden
	}

	submitted := extractSubmittedCSRF(r)
	if submitted == "" || len(submitted) != len(parts[0]) {
		return domain.ErrForbidden
	}
	if subtle.ConstantTimeCompare([]byte(submitted), []byte(parts[0])) != 1 {
		return domain.ErrForbidden
	}
	return nil
}

// VerifySessionCSRF checks X-CSRF-Token or _csrf form field against the active session token.
func VerifySessionCSRF(r *http.Request, sessionCSRF string) error {
	if sessionCSRF == "" {
		return domain.ErrForbidden
	}
	submitted := extractSubmittedCSRF(r)
	if submitted == "" || len(submitted) != len(sessionCSRF) {
		return domain.ErrForbidden
	}
	if subtle.ConstantTimeCompare([]byte(submitted), []byte(sessionCSRF)) != 1 {
		return domain.ErrForbidden
	}
	return nil
}

// RequireSessionCSRF enforces session-bound CSRF validation for state-changing HTTP methods.
func RequireSessionCSRF(next http.Handler, getSession func(*http.Request) (*domain.Session, bool)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}

		sess, ok := getSession(r)
		if !ok || sess == nil {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		if err := VerifySessionCSRF(r, sess.CSRFToken); err != nil {
			http.Error(w, "Invalid CSRF token", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func extractSubmittedCSRF(r *http.Request) string {
	if hdr := strings.TrimSpace(r.Header.Get(CSRFHeaderName)); hdr != "" {
		return hdr
	}
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if r.MultipartForm == nil {
			r.Body = http.MaxBytesReader(nil, r.Body, 8<<20)
			// #nosec G120 -- bounded by MaxBytesReader above
			_ = r.ParseMultipartForm(8 << 20)
		}
	} else {
		r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
		// #nosec G120 -- bounded by MaxBytesReader above
		_ = r.ParseForm()
	}
	return strings.TrimSpace(r.FormValue(CSRFFormField))
}
