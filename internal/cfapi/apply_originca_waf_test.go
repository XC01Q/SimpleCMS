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

func TestApplyOriginCAAndAdminWAF(t *testing.T) {
	var wafCreated atomic.Bool

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/certificates":
			var req cfapi.OriginCertRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if !strings.Contains(req.CSR, "BEGIN CERTIFICATE REQUEST") || req.RequestType != "origin-ecc" {
				t.Fatalf("unexpected Origin CA request: %+v", req)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": cfapi.OriginCertResponse{
					ID:          "cert-1",
					Certificate: "-----BEGIN CERTIFICATE-----\nFAKE\n-----END CERTIFICATE-----",
					Hostnames:   req.Hostnames,
					ExpiresOn:   "2041-01-01T00:00:00Z",
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/rulesets/phases/http_request_firewall_custom/entrypoint":
			if !wafCreated.Load() {
				w.WriteHeader(http.StatusNotFound)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": cfapi.WAFRuleset{
					ID: "rs-1",
					Rules: []cfapi.WAFRule{{
						Expression:  `starts_with(http.request.uri.path, "/_sysadmin")`,
						Action:      "managed_challenge",
						Description: "SimpleCMS Admin Managed Challenge",
						Enabled:     true,
					}},
				},
			})

		case r.Method == http.MethodPut && r.URL.Path == "/zones/z1/rulesets/phases/http_request_firewall_custom/entrypoint":
			wafCreated.Store(true)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  cfapi.WAFRuleset{ID: "rs-1"},
			})

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mock.Close()

	client, _ := cfapi.NewHTTPClientForTest("api-tok", mock.URL)

	certRes, err := cfapi.ApplyOriginCA(context.Background(), client, "example.org")
	if err != nil {
		t.Fatalf("ApplyOriginCA: %v", err)
	}
	if !strings.Contains(certRes.CertPEM, "BEGIN CERTIFICATE") || !strings.Contains(certRes.KeyPEM, "BEGIN EC PRIVATE KEY") {
		t.Fatalf("expected PEM cert and private key, got %+v", certRes)
	}

	changed1, err := cfapi.ApplyAdminWAF(context.Background(), client, "z1")
	if err != nil || !changed1 {
		t.Fatalf("ApplyAdminWAF 1 failed: changed=%v err=%v", changed1, err)
	}
	changed2, err := cfapi.ApplyAdminWAF(context.Background(), client, "z1")
	if err != nil || changed2 {
		t.Fatalf("ApplyAdminWAF 2 expected idempotent changed=false, got %v err=%v", changed2, err)
	}
}
