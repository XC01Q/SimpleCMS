package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

const (
	SessionCookieName = "simplecms_session"
	sessionDuration   = 7 * 24 * time.Hour
	sessionSecretKey  = "session_secret"
)

// Manager handles signed cookie sessions backed by SQLite storage.
type Manager struct {
	sessions      domain.SessionRepository
	users         domain.UserRepository
	settings      domain.SettingsRepository
	secureCookies bool

	secretMu sync.RWMutex
	secret   []byte
}

// NewManager creates a session Manager.
func NewManager(sessions domain.SessionRepository, users domain.UserRepository, settings domain.SettingsRepository, secureCookies bool) *Manager {
	return &Manager{
		sessions:      sessions,
		users:         users,
		settings:      settings,
		secureCookies: secureCookies,
	}
}

func (m *Manager) getSecret(ctx context.Context) ([]byte, error) {
	m.secretMu.RLock()
	if len(m.secret) >= 32 {
		s := m.secret
		m.secretMu.RUnlock()
		return s, nil
	}
	m.secretMu.RUnlock()

	m.secretMu.Lock()
	defer m.secretMu.Unlock()
	if len(m.secret) >= 32 {
		return m.secret, nil
	}
	raw, err := m.settings.Get(ctx, sessionSecretKey)
	if err == nil && len(raw) >= 64 {
		decoded, decErr := hex.DecodeString(raw)
		if decErr == nil && len(decoded) >= 32 {
			m.secret = decoded
			return m.secret, nil
		}
	} else if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("generate session secret: %w", err)
	}
	if err := m.settings.Set(ctx, sessionSecretKey, hex.EncodeToString(buf)); err != nil {
		return nil, fmt.Errorf("persist session secret: %w", err)
	}
	m.secret = buf
	return m.secret, nil
}

// CreateSession generates a cryptographically random session + CSRF token and sets the signed cookie.
func (m *Manager) CreateSession(ctx context.Context, w http.ResponseWriter, userID int64) (*domain.Session, error) {
	secret, err := m.getSecret(ctx)
	if err != nil {
		return nil, err
	}

	sid, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	csrfTok, err := randomHex(32)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	_, _ = m.sessions.DeleteExpired(ctx)
	sess := &domain.Session{
		ID:        sid,
		UserID:    userID,
		CSRFToken: csrfTok,
		ExpiresAt: now.Add(sessionDuration),
		CreatedAt: now,
	}

	if err := m.sessions.Create(ctx, sess); err != nil {
		return nil, err
	}

	sig := signValue(secret, "admin:"+sid)
	// #nosec G124 -- Secure flag is configurable via SIMPLECMS_SECURE_COOKIES
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sid + "." + sig,
		Path:     "/",
		Expires:  sess.ExpiresAt,
		MaxAge:   int(sessionDuration.Seconds()),
		HttpOnly: true,
		Secure:   m.secureCookies,
		SameSite: http.SameSiteStrictMode,
	})

	return sess, nil
}

// Authenticate validates the signed session cookie and returns the session and associated user.
func (m *Manager) Authenticate(r *http.Request) (*domain.Session, *domain.User, error) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil, nil, domain.ErrUnauthorized
	}

	parts := strings.SplitN(cookie.Value, ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, nil, domain.ErrUnauthorized
	}

	secret, err := m.getSecret(r.Context())
	if err != nil {
		return nil, nil, err
	}

	if !verifySignature(secret, "admin:"+parts[0], parts[1]) {
		return nil, nil, domain.ErrUnauthorized
	}

	sess, err := m.sessions.Get(r.Context(), parts[0])
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil, domain.ErrUnauthorized
		}
		return nil, nil, err
	}

	if time.Now().UTC().After(sess.ExpiresAt) {
		_ = m.sessions.Delete(r.Context(), sess.ID)
		return nil, nil, domain.ErrUnauthorized
	}

	user, err := m.users.GetByID(r.Context(), sess.UserID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil, domain.ErrUnauthorized
		}
		return nil, nil, err
	}
	if user.Status != "" && user.Status != domain.UserStatusActive {
		_ = m.sessions.Delete(r.Context(), sess.ID)
		return nil, nil, domain.ErrUnauthorized
	}

	return sess, user, nil
}

// HasSessionCookie performs a fast check whether an incoming request carries a session cookie.
func (m *Manager) HasSessionCookie(r *http.Request) bool {
	c, err := r.Cookie(SessionCookieName)
	return err == nil && c.Value != ""
}

// DestroySession deletes the session from SQLite and clears the client cookie.
func (m *Manager) DestroySession(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
	var deleteErr error
	if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
		if parts := strings.SplitN(c.Value, ".", 2); len(parts) == 2 && parts[0] != "" {
			deleteErr = m.sessions.Delete(ctx, parts[0])
		}
	}

	// #nosec G124 -- Secure flag is configurable via SIMPLECMS_SECURE_COOKIES
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
		HttpOnly: true,
		Secure:   m.secureCookies,
		SameSite: http.SameSiteStrictMode,
	})
	return deleteErr
}

func randomHex(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func signValue(secret []byte, value string) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

func verifySignature(secret []byte, value, sigHex string) bool {
	expected := signValue(secret, value)
	gotBytes, err := hex.DecodeString(sigHex)
	if err != nil {
		return false
	}
	expBytes, err := hex.DecodeString(expected)
	if err != nil {
		return false
	}
	return hmac.Equal(gotBytes, expBytes)
}
