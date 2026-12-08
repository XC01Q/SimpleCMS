package cloudflare_test

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/simplecms/simplecms/internal/cloudflare"
)

type hijackRecorder struct {
	*httptest.ResponseRecorder
	hijacked bool
	closed   bool
}

type fakeConn struct {
	net.Conn
	onClose func()
}

func (c *fakeConn) Close() error {
	if c.onClose != nil {
		c.onClose()
	}
	return nil
}

func (h *hijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h.hijacked = true
	return &fakeConn{onClose: func() { h.closed = true }}, nil, nil
}

func TestClientIPModesAndSpoofPrevention(t *testing.T) {
	const secret = "super-secret-master-key-for-hkdf-tests"
	originTok := cloudflare.DeriveOriginAuthToken(secret)
	if len(originTok) != 64 {
		t.Fatalf("expected 64-char hex HKDF token, got %q", originTok)
	}

	// 1. Proxy mode with OriginLock ON
	mgr := cloudflare.NewManager(cloudflare.ModeProxy, true, "127.0.0.1/32,172.16.0.0/12")
	mgr.SetOriginAuthSecret(secret)

	// Untrusted public peer spoofing CF-Connecting-IP and X-Origin-Auth -> ignored
	reqSpoof := httptest.NewRequest(http.MethodGet, "/", nil)
	reqSpoof.RemoteAddr = "198.51.100.44:5000"
	reqSpoof.Header.Set("CF-Connecting-IP", "203.0.113.99")
	reqSpoof.Header.Set("CF-Ray", "fake-ray")
	reqSpoof.Header.Set("X-Origin-Auth", originTok)
	if got := mgr.ClientIP(reqSpoof); got != "198.51.100.44" {
		t.Fatalf("expected untrusted peer IP 198.51.100.44, got %q", got)
	}

	// Private proxy peer WITHOUT valid X-Origin-Auth -> ignored
	reqNoAuth := httptest.NewRequest(http.MethodGet, "/", nil)
	reqNoAuth.RemoteAddr = "172.18.0.5:43210"
	reqNoAuth.Header.Set("CF-Connecting-IP", "203.0.113.55")
	if got := mgr.ClientIP(reqNoAuth); got != "172.18.0.5" {
		t.Fatalf("expected private peer without X-Origin-Auth to not trust CF-Connecting-IP, got %q", got)
	}

	// Private proxy peer WITH valid X-Origin-Auth -> trusts CF-Connecting-IP, ignores X-Forwarded-For fallback
	reqWithAuth := httptest.NewRequest(http.MethodGet, "/", nil)
	reqWithAuth.RemoteAddr = "172.18.0.5:43210"
	reqWithAuth.Header.Set("X-Origin-Auth", originTok)
	reqWithAuth.Header.Set("X-Forwarded-For", "198.51.100.1")
	if got := mgr.ClientIP(reqWithAuth); got != "172.18.0.5" {
		t.Fatalf("proxy mode must NOT fallback to X-Forwarded-For, got %q", got)
	}
	reqWithAuth.Header.Set("CF-Connecting-IP", "203.0.113.55")
	if got := mgr.ClientIP(reqWithAuth); got != "203.0.113.55" {
		t.Fatalf("expected resolved CF-Connecting-IP 203.0.113.55, got %q", got)
	}

	// Cloudflare edge IP sending CF-Connecting-IP -> trusted
	reqCF := httptest.NewRequest(http.MethodGet, "/", nil)
	reqCF.RemoteAddr = "173.245.48.10:443"
	reqCF.Header.Set("CF-Connecting-IP", "203.0.113.77")
	if got := mgr.ClientIP(reqCF); got != "203.0.113.77" {
		t.Fatalf("expected resolved CF-Connecting-IP 203.0.113.77, got %q", got)
	}

	// 2. Tunnel mode: trusted peer uses CF-Connecting-IP only (no XFF fallback), rejects public peer
	mgrTunnel := cloudflare.NewManager(cloudflare.ModeTunnel, true, "172.16.0.0/12")
	reqTunXFF := httptest.NewRequest(http.MethodGet, "/", nil)
	reqTunXFF.RemoteAddr = "172.18.0.9:51000"
	reqTunXFF.Header.Set("X-Forwarded-For", "203.0.113.10")
	if got := mgrTunnel.ClientIP(reqTunXFF); got != "172.18.0.9" {
		t.Fatalf("tunnel mode must NOT use X-Forwarded-For, got %q", got)
	}
	reqTunXFF.Header.Set("CF-Connecting-IP", "203.0.113.88")
	if got := mgrTunnel.ClientIP(reqTunXFF); got != "203.0.113.88" {
		t.Fatalf("expected 203.0.113.88 in tunnel mode, got %q", got)
	}

	// 3. ModeOff: trusts XFF only from trusted proxies, ignores CF-Connecting-IP
	mgrOff := cloudflare.NewManager(cloudflare.ModeOff, false, "127.0.0.1/32")
	reqOff := httptest.NewRequest(http.MethodGet, "/", nil)
	reqOff.RemoteAddr = "127.0.0.1:8080"
	reqOff.Header.Set("CF-Connecting-IP", "203.0.113.99")
	reqOff.Header.Set("X-Forwarded-For", "203.0.113.11, 127.0.0.1")
	if got := mgrOff.ClientIP(reqOff); got != "203.0.113.11" {
		t.Fatalf("expected 203.0.113.11 from trusted proxy XFF in off mode, got %q", got)
	}
	reqOffUntrusted := httptest.NewRequest(http.MethodGet, "/", nil)
	reqOffUntrusted.RemoteAddr = "198.51.100.7:1234"
	reqOffUntrusted.Header.Set("X-Forwarded-For", "203.0.113.11")
	if got := mgrOff.ClientIP(reqOffUntrusted); got != "198.51.100.7" {
		t.Fatalf("expected untrusted peer IP in off mode, got %q", got)
	}
}

func TestOriginLockMiddlewareHardened(t *testing.T) {
	const secret = "test-origin-secret-at-least-32-bytes"
	originTok := cloudflare.DeriveOriginAuthToken(secret)

	mgr := cloudflare.NewManager(cloudflare.ModeProxy, true, "172.16.0.0/12")
	mgr.SetOriginAuthSecret(secret)
	h := mgr.OriginLockMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// /api/health allowed from loopback only
	recLoopHealth := httptest.NewRecorder()
	reqLoopHealth := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	reqLoopHealth.RemoteAddr = "127.0.0.1:50000"
	h.ServeHTTP(recLoopHealth, reqLoopHealth)
	if recLoopHealth.Code != http.StatusOK {
		t.Fatalf("expected loopback /api/health 200, got %d", recLoopHealth.Code)
	}

	// /api/health blocked from external IP when OriginLock is active
	recExtHealth := httptest.NewRecorder()
	reqExtHealth := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	reqExtHealth.RemoteAddr = "198.51.100.9:1234"
	h.ServeHTTP(recExtHealth, reqExtHealth)
	if recExtHealth.Code != http.StatusForbidden {
		t.Fatalf("expected external /api/health to be blocked (403 fallback), got %d", recExtHealth.Code)
	}

	// Public peer spoofing CF-Ray + CF-Connecting-IP + X-Origin-Auth -> rejected via Hijack+Close
	hjRec := &hijackRecorder{ResponseRecorder: httptest.NewRecorder()}
	reqSpoofCF := httptest.NewRequest(http.MethodGet, "/", nil)
	reqSpoofCF.RemoteAddr = "198.51.100.9:1234"
	reqSpoofCF.Header.Set("CF-Ray", "89abc123-FRA")
	reqSpoofCF.Header.Set("CF-Connecting-IP", "203.0.113.10")
	reqSpoofCF.Header.Set("X-Origin-Auth", originTok)
	h.ServeHTTP(hjRec, reqSpoofCF)
	if !hjRec.hijacked || !hjRec.closed {
		t.Fatalf("expected spoofed public request to be hijacked and closed")
	}

	// Private peer (e.g. Caddy) with ONLY spoofed CF-Ray and NO X-Origin-Auth -> rejected
	recNoOriginAuth := httptest.NewRecorder()
	reqNoOriginAuth := httptest.NewRequest(http.MethodGet, "/", nil)
	reqNoOriginAuth.RemoteAddr = "172.18.0.2:443"
	reqNoOriginAuth.Header.Set("CF-Ray", "spoofed-by-client")
	h.ServeHTTP(recNoOriginAuth, reqNoOriginAuth)
	if recNoOriginAuth.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for private peer without X-Origin-Auth, got %d", recNoOriginAuth.Code)
	}

	// Private peer with wrong X-Origin-Auth -> rejected
	recBadOriginAuth := httptest.NewRecorder()
	reqBadOriginAuth := httptest.NewRequest(http.MethodGet, "/", nil)
	reqBadOriginAuth.RemoteAddr = "172.18.0.2:443"
	reqBadOriginAuth.Header.Set("X-Origin-Auth", "deadbeef")
	h.ServeHTTP(recBadOriginAuth, reqBadOriginAuth)
	if recBadOriginAuth.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong X-Origin-Auth, got %d", recBadOriginAuth.Code)
	}

	// Private peer with valid X-Origin-Auth -> allowed
	recValidProxy := httptest.NewRecorder()
	reqValidProxy := httptest.NewRequest(http.MethodGet, "/", nil)
	reqValidProxy.RemoteAddr = "172.18.0.2:443"
	reqValidProxy.Header.Set("X-Origin-Auth", originTok)
	h.ServeHTTP(recValidProxy, reqValidProxy)
	if recValidProxy.Code != http.StatusOK {
		t.Fatalf("expected 200 with trusted proxy + valid X-Origin-Auth, got %d", recValidProxy.Code)
	}

	// Direct Cloudflare IP -> allowed without X-Origin-Auth (and CF-Ray no longer required as sole proof)
	recCF := httptest.NewRecorder()
	reqCF := httptest.NewRequest(http.MethodGet, "/", nil)
	reqCF.RemoteAddr = "173.245.48.10:443"
	h.ServeHTTP(recCF, reqCF)
	if recCF.Code != http.StatusOK {
		t.Fatalf("expected 200 from direct Cloudflare edge IP, got %d", recCF.Code)
	}

	// Tunnel mode: allows trusted cloudflared peer, rejects public peer
	mgrTunnel := cloudflare.NewManager(cloudflare.ModeTunnel, true, "172.16.0.0/12")
	hTun := mgrTunnel.OriginLockMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	recTunOK := httptest.NewRecorder()
	reqTunOK := httptest.NewRequest(http.MethodGet, "/", nil)
	reqTunOK.RemoteAddr = "172.18.0.8:55555"
	hTun.ServeHTTP(recTunOK, reqTunOK)
	if recTunOK.Code != http.StatusOK {
		t.Fatalf("expected 200 in tunnel mode from trusted network peer, got %d", recTunOK.Code)
	}
	recTunPub := httptest.NewRecorder()
	reqTunPub := httptest.NewRequest(http.MethodGet, "/", nil)
	reqTunPub.RemoteAddr = "198.51.100.55:1234"
	hTun.ServeHTTP(recTunPub, reqTunPub)
	if recTunPub.Code != http.StatusForbidden {
		t.Fatalf("expected 403 in tunnel mode from public peer, got %d", recTunPub.Code)
	}
}

func TestIsOriginProtectedFailClosed(t *testing.T) {
	mgr := cloudflare.NewManager(cloudflare.ModeProxy, false, "172.16.0.0/12")
	if mgr.IsOriginProtected() {
		t.Fatal("expected IsOriginProtected=false when mode=proxy and OriginLock=false")
	}
	mgr.SetConfig(cloudflare.ModeProxy, true)
	if mgr.IsOriginProtected() {
		t.Fatal("expected IsOriginProtected=false when mode=proxy and SIMPLECMS_SECRET/originAuthToken is empty")
	}
	mgr.SetOriginAuthSecret("configured-secret-key")
	if !mgr.IsOriginProtected() {
		t.Fatal("expected IsOriginProtected=true when OriginLock=true and originAuthToken is set")
	}
}

func TestRefreshRanges(t *testing.T) {
	v4 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("192.0.2.0/24\n"))
	}))
	defer v4.Close()
	v6 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("2001:db8::/32\n"))
	}))
	defer v6.Close()

	mgr := cloudflare.NewManager(cloudflare.ModeProxy, false, "")
	mgr.SetEndpointsForTest(v4.URL, v6.URL)

	if err := mgr.RefreshRanges(context.Background()); err != nil {
		t.Fatalf("RefreshRanges: %v", err)
	}
	snap := mgr.Snapshot()
	if snap.RangeCount != 2 {
		t.Fatalf("expected 2 refreshed ranges, got %d", snap.RangeCount)
	}
}
