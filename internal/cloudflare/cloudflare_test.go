package cloudflare_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/simplecms/simplecms/internal/cloudflare"
)

func TestClientIPTrustAndSpoofPrevention(t *testing.T) {
	mgr := cloudflare.NewManager(cloudflare.ModeProxy, false, "127.0.0.1/32")

	// Untrusted peer attempting to spoof CF-Connecting-IP -> ignored
	reqSpoof := httptest.NewRequest(http.MethodGet, "/", nil)
	reqSpoof.RemoteAddr = "198.51.100.44:5000"
	reqSpoof.Header.Set("CF-Connecting-IP", "203.0.113.99")
	if got := mgr.ClientIP(reqSpoof); got != "198.51.100.44" {
		t.Fatalf("expected untrusted peer IP 198.51.100.44, got %q", got)
	}

	// Cloudflare edge IP sending CF-Connecting-IP -> trusted
	reqCF := httptest.NewRequest(http.MethodGet, "/", nil)
	reqCF.RemoteAddr = "173.245.48.10:443"
	reqCF.Header.Set("CF-Connecting-IP", "203.0.113.77")
	if got := mgr.ClientIP(reqCF); got != "203.0.113.77" {
		t.Fatalf("expected resolved CF-Connecting-IP 203.0.113.77, got %q", got)
	}

	// Local trusted proxy (Caddy/cloudflared) sending CF-Connecting-IP -> trusted
	reqProxy := httptest.NewRequest(http.MethodGet, "/", nil)
	reqProxy.RemoteAddr = "127.0.0.1:8080"
	reqProxy.Header.Set("CF-Connecting-IP", "203.0.113.55")
	if got := mgr.ClientIP(reqProxy); got != "203.0.113.55" {
		t.Fatalf("expected resolved proxy CF-Connecting-IP 203.0.113.55, got %q", got)
	}

	// ModeOff ignores CF-Connecting-IP even from trusted peer
	mgrOff := cloudflare.NewManager(cloudflare.ModeOff, false, "127.0.0.1/32")
	if got := mgrOff.ClientIP(reqProxy); got != "127.0.0.1" {
		t.Fatalf("expected 127.0.0.1 in off mode, got %q", got)
	}
}

func TestOriginLockMiddleware(t *testing.T) {
	mgr := cloudflare.NewManager(cloudflare.ModeProxy, true, "127.0.0.1/32")
	h := mgr.OriginLockMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// /api/health always bypasses origin lock
	recHealth := httptest.NewRecorder()
	reqHealth := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	reqHealth.RemoteAddr = "198.51.100.9:1234"
	h.ServeHTTP(recHealth, reqHealth)
	if recHealth.Code != http.StatusOK {
		t.Fatalf("expected /api/health 200, got %d", recHealth.Code)
	}

	// Direct origin hit without CF-Ray -> 403
	recDirect := httptest.NewRecorder()
	reqDirect := httptest.NewRequest(http.MethodGet, "/", nil)
	reqDirect.RemoteAddr = "198.51.100.9:1234"
	h.ServeHTTP(recDirect, reqDirect)
	if recDirect.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for direct origin hit, got %d", recDirect.Code)
	}

	// Trusted peer without CF-Ray -> 403
	recNoRay := httptest.NewRecorder()
	reqNoRay := httptest.NewRequest(http.MethodGet, "/", nil)
	reqNoRay.RemoteAddr = "173.245.48.10:443"
	h.ServeHTTP(recNoRay, reqNoRay)
	if recNoRay.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CF-Ray, got %d", recNoRay.Code)
	}

	// Trusted CF peer with CF-Ray -> 200
	recOK := httptest.NewRecorder()
	reqOK := httptest.NewRequest(http.MethodGet, "/", nil)
	reqOK.RemoteAddr = "173.245.48.10:443"
	reqOK.Header.Set("CF-Ray", "89abc123-FRA")
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 with trusted peer + CF-Ray, got %d", recOK.Code)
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
