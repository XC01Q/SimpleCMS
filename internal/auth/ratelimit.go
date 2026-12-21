package auth

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var customIPResolver atomic.Value // holds func(*http.Request) string

// SetClientIPResolver installs a global client IP extractor (e.g., Cloudflare-aware resolver).
func SetClientIPResolver(fn func(*http.Request) string) {
	if fn != nil {
		customIPResolver.Store(fn)
	}
}

type bucket struct {
	tokens   float64
	lastSeen time.Time
}

// RateLimiter implements a per-IP token bucket limiter with stale entry cleanup.
type RateLimiter struct {
	mu          sync.Mutex
	ratePerSec  float64
	burst       float64
	buckets     map[string]*bucket
	lastCleanup time.Time
}

// NewRateLimiter creates a token bucket limiter refilling at ratePerSec up to burst tokens.
func NewRateLimiter(ratePerSec float64, burst int) *RateLimiter {
	if ratePerSec <= 0 {
		ratePerSec = 1
	}
	if burst <= 0 {
		burst = 1
	}
	return &RateLimiter{
		ratePerSec:  ratePerSec,
		burst:       float64(burst),
		buckets:     make(map[string]*bucket),
		lastCleanup: time.Now(),
	}
}

// Allow consumes one token for ip and returns true if the request is permitted.
func (rl *RateLimiter) Allow(ip string) bool {
	if ip == "" {
		ip = "unknown"
	}
	now := time.Now()

	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Periodically evict stale IP entries older than 10 minutes.
	if now.Sub(rl.lastCleanup) > 5*time.Minute {
		for k, b := range rl.buckets {
			if now.Sub(b.lastSeen) > 10*time.Minute {
				delete(rl.buckets, k)
			}
		}
		rl.lastCleanup = now
	}

	b, ok := rl.buckets[ip]
	if !ok {
		if len(rl.buckets) >= 20000 {
			for k, entry := range rl.buckets {
				if now.Sub(entry.lastSeen) > 10*time.Minute {
					delete(rl.buckets, k)
				}
			}
			if len(rl.buckets) >= 20000 {
				return false
			}
		}
		rl.buckets[ip] = &bucket{
			tokens:   rl.burst - 1,
			lastSeen: now,
		}
		return true
	}

	elapsed := now.Sub(b.lastSeen).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * rl.ratePerSec
		if b.tokens > rl.burst {
			b.tokens = rl.burst
		}
	}
	b.lastSeen = now

	if b.tokens < 1.0 {
		return false
	}
	b.tokens -= 1.0
	return true
}

// Middleware rejects requests exceeding the IP rate limit with HTTP 429 Too Many Requests.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rl.Allow(ClientIP(r)) {
			w.Header().Set("Retry-After", "5")
			http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ClientIP extracts the client IP using the configured resolver or RemoteAddr fallback.
func ClientIP(r *http.Request) string {
	if v := customIPResolver.Load(); v != nil {
		if fn, ok := v.(func(*http.Request) string); ok && fn != nil {
			return fn(r)
		}
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return "unknown"
}
