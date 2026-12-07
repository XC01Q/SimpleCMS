package cfapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/simplecms/simplecms/internal/cfapi"
)

func TestApplyTunnelIdempotent(t *testing.T) {
	var createdCount atomic.Int32
	var ingressPUT atomic.Bool
	var cnameCreated atomic.Bool

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/a1/cfd_tunnel":
			if createdCount.Load() == 0 {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"result":  []cfapi.Tunnel{{ID: "tun-123", Name: "simplecms-example-org", Status: "inactive"}},
				})
			}
		case r.Method == http.MethodPost && r.URL.Path == "/accounts/a1/cfd_tunnel":
			createdCount.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  cfapi.Tunnel{ID: "tun-123", Name: "simplecms-example-org", Token: "tun-secret-tok"},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/a1/cfd_tunnel/tun-123/configurations":
			var body struct {
				Config struct {
					Ingress []cfapi.TunnelIngressRule `json:"ingress"`
				} `json:"config"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if len(body.Config.Ingress) != 2 || body.Config.Ingress[0].Service != "http://simplecms:8080" || body.Config.Ingress[1].Service != "http_status:404" {
				t.Fatalf("unexpected ingress rules: %+v", body.Config.Ingress)
			}
			ingressPUT.Store(true)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/a1/cfd_tunnel/tun-123/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": "tun-secret-tok"})
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/dns_records":
			if !cnameCreated.Load() {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
				return
			}
			proxied := true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []cfapi.DNSRecord{{
					ID: "rec-c1", Type: "CNAME", Name: "example.org", Content: "tun-123.cfargotunnel.com", Proxied: &proxied,
				}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/zones/z1/dns_records":
			cnameCreated.Store(true)
			proxied := true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": cfapi.DNSRecord{
					ID: "rec-c1", Type: "CNAME", Name: "example.org", Content: "tun-123.cfargotunnel.com", Proxied: &proxied,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mock.Close()

	client, err := cfapi.NewHTTPClientForTest("api-tok", mock.URL)
	if err != nil {
		t.Fatalf("client: %v", err)
	}

	res1, err := cfapi.ApplyTunnel(context.Background(), client, "a1", "z1", "https://example.org")
	if err != nil {
		t.Fatalf("ApplyTunnel 1: %v", err)
	}
	if !ingressPUT.Load() || !strings.HasSuffix(res1.CNAME, ".cfargotunnel.com") || res1.TunnelToken != "tun-secret-tok" || !res1.DNSChanged {
		t.Fatalf("unexpected tunnel result 1: %+v", res1)
	}

	// Second apply must reuse existing tunnel and be DNS-idempotent
	res2, err := cfapi.ApplyTunnel(context.Background(), client, "a1", "z1", "https://example.org")
	if err != nil {
		t.Fatalf("ApplyTunnel 2: %v", err)
	}
	if createdCount.Load() != 1 || res2.DNSChanged || res2.TunnelToken != "tun-secret-tok" {
		t.Fatalf("expected idempotent reuse on 2nd ApplyTunnel, created=%d res=%+v", createdCount.Load(), res2)
	}
}
