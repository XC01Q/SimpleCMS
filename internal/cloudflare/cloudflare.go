package cloudflare

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/hkdf"
)

const (
	ModeOff    = "off"
	ModeProxy  = "proxy"
	ModeTunnel = "tunnel"

	defaultIPv4URL = "https://www.cloudflare.com/ips-v4"
	defaultIPv6URL = "https://www.cloudflare.com/ips-v6"
)

var defaultCloudflareCIDRs = []string{
	// Official Cloudflare IPv4 ranges
	"173.245.48.0/20",
	"103.21.244.0/22",
	"103.22.200.0/22",
	"103.31.4.0/22",
	"141.101.64.0/18",
	"108.162.192.0/18",
	"190.93.240.0/20",
	"188.114.96.0/20",
	"197.234.240.0/22",
	"198.41.128.0/17",
	"162.158.0.0/15",
	"104.16.0.0/13",
	"104.24.0.0/14",
	"172.64.0.0/13",
	"131.0.72.0/22",
	// Official Cloudflare IPv6 ranges
	"2400:cb00::/32",
	"2606:4700::/32",
	"2803:f800::/32",
	"2405:b500::/32",
	"2405:8100::/32",
	"2a06:98c0::/29",
	"2c0f:f248::/32",
}

// StatusSnapshot describes runtime Cloudflare networking configuration.
type StatusSnapshot struct {
	Mode          string
	OriginLock    bool
	LastUpdated   time.Time
	RangeCount    int
	TrustedCount  int
}

// Manager tracks Cloudflare IP ranges, resolves real client IPs, and enforces origin lock.
type Manager struct {
	mu              sync.RWMutex
	mode            string
	originLock      bool
	originAuthToken string
	cfNets          []netip.Prefix
	trustedProxies  []netip.Prefix
	lastUpdated     time.Time
	ipV4URL         string
	ipV6URL         string
	httpClient      *http.Client
}

// DeriveOriginAuthToken deterministically derives the Caddy -> SimpleCMS X-Origin-Auth
// shared token from SIMPLECMS_SECRET via HKDF-SHA256.
func DeriveOriginAuthToken(secret string) string {
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return ""
	}
	r := hkdf.New(sha256.New, []byte(secret), []byte("simplecms-origin-lock-v1"), []byte("x-origin-auth"))
	buf := make([]byte, 32)
	if _, err := io.ReadFull(r, buf); err != nil {
		return ""
	}
	return hex.EncodeToString(buf)
}

// NewManager initializes a Cloudflare Manager with embedded default ranges.
func NewManager(mode string, originLock bool, trustedProxiesCSV string) *Manager {
	mode = normalizeMode(mode)
	cfNets := parseCIDRs(defaultCloudflareCIDRs)
	trusted := parseCIDRCSV(trustedProxiesCSV)

	return &Manager{
		mode:           mode,
		originLock:     originLock,
		cfNets:         cfNets,
		trustedProxies: trusted,
		lastUpdated:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		ipV4URL:        defaultIPv4URL,
		ipV6URL:        defaultIPv6URL,
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// SetEndpointsForTest overrides IP list URLs for unit testing with httptest.
func (m *Manager) SetEndpointsForTest(v4URL, v6URL string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ipV4URL = v4URL
	m.ipV6URL = v6URL
}

// SetConfig updates the active Cloudflare mode and origin lock dynamically.
func (m *Manager) SetConfig(mode string, originLock bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mode = normalizeMode(mode)
	m.originLock = originLock
}

// SetOriginAuthSecret derives and stores the X-Origin-Auth token from SIMPLECMS_SECRET.
func (m *Manager) SetOriginAuthSecret(secret string) {
	tok := DeriveOriginAuthToken(secret)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.originAuthToken = tok
}

// HasOriginAuthToken reports whether an HKDF X-Origin-Auth token is active.
func (m *Manager) HasOriginAuthToken() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.originAuthToken != ""
}

// IsOriginProtected reports whether active origin protection meets fail-closed criteria.
func (m *Manager) IsOriginProtected() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.mode == ModeOff {
		return true
	}
	if !m.originLock {
		return false
	}
	if m.mode == ModeProxy && m.originAuthToken == "" {
		return false
	}
	return true
}

// Snapshot returns current configuration and range refresh metadata.
func (m *Manager) Snapshot() StatusSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return StatusSnapshot{
		Mode:         m.mode,
		OriginLock:   m.originLock,
		LastUpdated:  m.lastUpdated,
		RangeCount:   len(m.cfNets),
		TrustedCount: len(m.trustedProxies),
	}
}

// RefreshRanges downloads current Cloudflare IPv4/IPv6 CIDR lists and replaces in-memory prefixes.
func (m *Manager) RefreshRanges(ctx context.Context) error {
	m.mu.RLock()
	v4URL, v6URL := m.ipV4URL, m.ipV6URL
	m.mu.RUnlock()

	v4, err := m.fetchCIDRs(ctx, v4URL)
	if err != nil {
		return fmt.Errorf("fetch cloudflare ipv4 ranges: %w", err)
	}
	v6, err := m.fetchCIDRs(ctx, v6URL)
	if err != nil {
		return fmt.Errorf("fetch cloudflare ipv6 ranges: %w", err)
	}
	combined := append(v4, v6...)
	if len(combined) == 0 {
		return fmt.Errorf("empty cloudflare IP range response")
	}

	m.mu.Lock()
	m.cfNets = combined
	m.lastUpdated = time.Now().UTC()
	m.mu.Unlock()
	return nil
}

func (m *Manager) fetchCIDRs(ctx context.Context, rawURL string) ([]netip.Prefix, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(body), "\n")
	nets := parseCIDRs(lines)
	if len(nets) == 0 {
		return nil, fmt.Errorf("no valid CIDRs parsed")
	}
	return nets, nil
}

// ClientIP resolves the real visitor IP while preventing header spoofing from untrusted peers.
func (m *Manager) ClientIP(r *http.Request) string {
	remoteAddr, ok := parseRemoteIP(r.RemoteAddr)
	if !ok {
		return "unknown"
	}

	m.mu.RLock()
	mode := m.mode
	lock := m.originLock
	isCF := m.isCloudflareIPLocked(remoteAddr)
	isProxy := m.isTrustedProxyLocked(remoteAddr)
	authTok := m.originAuthToken
	m.mu.RUnlock()

	switch mode {
	case ModeOff:
		if isProxy {
			if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
				parts := strings.Split(xff, ",")
				for i := len(parts) - 1; i >= 0; i-- {
					cand := strings.TrimSpace(parts[i])
					if parsed, err := netip.ParseAddr(cand); err == nil {
						unmapped := parsed.Unmap()
						m.mu.RLock()
						trusted := m.isTrustedProxyLocked(unmapped)
						m.mu.RUnlock()
						if !trusted {
							return unmapped.String()
						}
					}
				}
			}
		}
		return remoteAddr.String()

	case ModeProxy:
		trusted := isCF || (isProxy && (!lock || validOriginToken(r.Header.Get("X-Origin-Auth"), authTok)))
		if !trusted {
			return remoteAddr.String()
		}
		if cfIP := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cfIP != "" {
			if parsed, err := netip.ParseAddr(cfIP); err == nil {
				return parsed.Unmap().String()
			}
		}
		return remoteAddr.String()

	case ModeTunnel:
		if !isProxy {
			return remoteAddr.String()
		}
		if cfIP := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cfIP != "" {
			if parsed, err := netip.ParseAddr(cfIP); err == nil {
				return parsed.Unmap().String()
			}
		}
		return remoteAddr.String()

	default:
		return remoteAddr.String()
	}
}

func validOriginToken(provided, expected string) bool {
	if expected == "" {
		return false
	}
	provided = strings.TrimSpace(provided)
	if len(provided) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

// OriginLockMiddleware blocks direct-to-origin traffic when mode != "off" and OriginLock is enabled.
// /api/health bypasses the lock exclusively on loopback addresses (local container healthchecks).
func (m *Manager) OriginLockMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteAddr, ok := parseRemoteIP(r.RemoteAddr)
		if r.URL.Path == "/api/health" && ok && remoteAddr.IsLoopback() {
			next.ServeHTTP(w, r)
			return
		}

		m.mu.RLock()
		mode := m.mode
		lock := m.originLock
		isCF := ok && m.isCloudflareIPLocked(remoteAddr)
		isProxy := ok && m.isTrustedProxyLocked(remoteAddr)
		authTok := m.originAuthToken
		m.mu.RUnlock()

		if mode != ModeOff && lock {
			allowed := false
			switch mode {
			case ModeProxy:
				allowed = isCF || (isProxy && validOriginToken(r.Header.Get("X-Origin-Auth"), authTok))
			case ModeTunnel:
				allowed = isProxy
			}
			if !allowed {
				if hj, canHijack := w.(http.Hijacker); canHijack {
					if conn, _, err := hj.Hijack(); err == nil {
						_ = conn.Close()
						return
					}
				}
				http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

func (m *Manager) isCloudflareIPLocked(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range m.cfNets {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func (m *Manager) isTrustedProxyLocked(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range m.trustedProxies {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func parseRemoteIP(remoteAddr string) (netip.Addr, bool) {
	raw := strings.TrimSpace(remoteAddr)
	if raw == "" {
		return netip.Addr{}, false
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func parseCIDRs(items []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(items))
	for _, item := range items {
		s := strings.TrimSpace(item)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func parseCIDRCSV(csv string) []netip.Prefix {
	if strings.TrimSpace(csv) == "" {
		return nil
	}
	return parseCIDRs(strings.Split(csv, ","))
}

func normalizeMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ModeProxy:
		return ModeProxy
	case ModeTunnel:
		return ModeTunnel
	default:
		return ModeOff
	}
}
