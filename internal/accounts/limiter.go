package accounts

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/auth"
)

type limiterEntry struct {
	failures  int
	lockUntil time.Time
	lastSeen  time.Time
}

// AccountLimiter enforces dual per-(salted IP hash) and per-account rate limiting
// with progressive exponential cooldowns without ever storing raw IP addresses.
type AccountLimiter struct {
	mu           sync.Mutex
	saltDay      string
	dailySalt    string
	ipEntries    map[string]*limiterEntry
	acctEntries  map[string]*limiterEntry
	baseDelay    time.Duration
	maxDelay     time.Duration
	freeAttempts int
	nowFn        func() time.Time
}

// NewAccountLimiter creates a dual IP-hash and account progressive rate limiter.
func NewAccountLimiter(baseDelay, maxDelay time.Duration, freeAttempts int) *AccountLimiter {
	if baseDelay <= 0 {
		baseDelay = 1 * time.Second
	}
	if maxDelay <= 0 {
		maxDelay = 60 * time.Second
	}
	if freeAttempts <= 0 {
		freeAttempts = 3
	}
	return &AccountLimiter{
		ipEntries:    make(map[string]*limiterEntry),
		acctEntries:  make(map[string]*limiterEntry),
		baseDelay:    baseDelay,
		maxDelay:     maxDelay,
		freeAttempts: freeAttempts,
		nowFn:        func() time.Time { return time.Now().UTC() },
	}
}

// HashClientIP returns a daily-salted SHA-256 digest of the real client IP (never persisting the raw IP).
func (l *AccountLimiter) HashClientIP(r *http.Request) string {
	ip := "unknown"
	if r != nil {
		ip = auth.ClientIP(r)
	}
	now := l.nowFn()
	day := now.Format("2006-01-02")

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.saltDay != day || l.dailySalt == "" {
		buf := make([]byte, 16)
		_, _ = rand.Read(buf)
		l.dailySalt = hex.EncodeToString(buf)
		l.saltDay = day
		// Prune old IP buckets on salt rotation.
		l.ipEntries = make(map[string]*limiterEntry)
	}
	sum := sha256.Sum256([]byte(l.dailySalt + "|" + ip))
	return hex.EncodeToString(sum[:])
}

// Check returns whether an action for r and username is currently permitted and any remaining retry duration.
func (l *AccountLimiter) Check(r *http.Request, username string) (bool, time.Duration) {
	ipKey := l.HashClientIP(r)
	acctKey := strings.ToLower(strings.TrimSpace(username))

	now := l.nowFn()
	l.mu.Lock()
	defer l.mu.Unlock()

	if e, ok := l.ipEntries[ipKey]; ok && now.Before(e.lockUntil) {
		return false, e.lockUntil.Sub(now)
	}
	if acctKey != "" {
		if e, ok := l.acctEntries[acctKey]; ok && now.Before(e.lockUntil) {
			return false, e.lockUntil.Sub(now)
		}
	}
	return true, 0
}

// RecordFailure increments failure counts and sets progressive delay for both salted IP hash and account.
func (l *AccountLimiter) RecordFailure(r *http.Request, username string) {
	ipKey := l.HashClientIP(r)
	acctKey := strings.ToLower(strings.TrimSpace(username))
	now := l.nowFn()

	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.ipEntries) >= 20000 {
		l.pruneLocked(l.ipEntries, now.Add(-1*time.Hour))
		if len(l.ipEntries) >= 20000 {
			for k := range l.ipEntries {
				delete(l.ipEntries, k)
				break
			}
		}
	}
	if len(l.acctEntries) >= 20000 {
		l.pruneLocked(l.acctEntries, now.Add(-1*time.Hour))
		if len(l.acctEntries) >= 20000 {
			for k := range l.acctEntries {
				delete(l.acctEntries, k)
				break
			}
		}
	}
	l.bumpLocked(l.ipEntries, ipKey, now)
	if acctKey != "" {
		l.bumpLocked(l.acctEntries, acctKey, now)
	}
	if len(l.ipEntries) > 2000 {
		l.pruneLocked(l.ipEntries, now.Add(-1*time.Hour))
	}
	if len(l.acctEntries) > 2000 {
		l.pruneLocked(l.acctEntries, now.Add(-1*time.Hour))
	}
}

// RecordSuccess clears account failure backoff after a valid authentication.
func (l *AccountLimiter) RecordSuccess(username string) {
	acctKey := strings.ToLower(strings.TrimSpace(username))
	if acctKey == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.acctEntries, acctKey)
}

func (l *AccountLimiter) bumpLocked(m map[string]*limiterEntry, key string, now time.Time) {
	e, ok := m[key]
	if !ok {
		e = &limiterEntry{}
		m[key] = e
	}
	e.failures++
	e.lastSeen = now
	if e.failures >= l.freeAttempts {
		exp := e.failures - l.freeAttempts
		if exp > 10 {
			exp = 10
		}
		delay := l.baseDelay << exp
		if delay > l.maxDelay || delay <= 0 {
			delay = l.maxDelay
		}
		e.lockUntil = now.Add(delay)
	}
}

func (l *AccountLimiter) pruneLocked(m map[string]*limiterEntry, cutoff time.Time) {
	for k, e := range m {
		if e.lastSeen.Before(cutoff) && e.lockUntil.Before(cutoff) {
			delete(m, k)
		}
	}
}
