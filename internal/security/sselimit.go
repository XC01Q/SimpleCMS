package security

import (
	"sync"
)

// SSELimiter enforces bounded per-key (e.g., salted client IP hash) and global concurrent SSE connections.
type SSELimiter struct {
	mu      sync.Mutex
	maxIP   int
	maxAll  int
	total   int
	perKey  map[string]int
}

// NewSSELimiter creates a concurrent SSE stream limiter.
func NewSSELimiter(maxPerKey, maxGlobal int) *SSELimiter {
	if maxPerKey <= 0 {
		maxPerKey = 5
	}
	if maxGlobal <= 0 {
		maxGlobal = 200
	}
	return &SSELimiter{
		maxIP:  maxPerKey,
		maxAll: maxGlobal,
		perKey: make(map[string]int),
	}
}

// Acquire reserves a slot for key and returns a release callback if permitted.
func (l *SSELimiter) Acquire(key string) (func(), bool) {
	if l == nil {
		return func() {}, true
	}
	if key == "" {
		key = "unknown"
	}
	l.mu.Lock()
	if l.total >= l.maxAll || l.perKey[key] >= l.maxIP {
		l.mu.Unlock()
		return nil, false
	}
	l.total++
	l.perKey[key]++
	l.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			l.total--
			if l.perKey[key] <= 1 {
				delete(l.perKey, key)
			} else {
				l.perKey[key]--
			}
			l.mu.Unlock()
		})
	}, true
}
