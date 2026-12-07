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

func TestHTTPClientVerifyZoneUpsertRetryAndNoTokenLeak(t *testing.T) {
	const secretToken = "cf_super_secret_token_do_not_leak"
	var getAttempts atomic.Int32
	var dnsCreated atomic.Bool

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secretToken {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": false,
				"errors":  []map[string]any{{"code": 1000, "message": "Invalid token"}},
			})
			return
		}

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user/tokens/verify":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  map[string]any{"id": "tok-1", "status": "active"},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			// First attempt returns 429 to test idempotent retry
			if getAttempts.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(map[string]any{"success": false})
				return
			}
			if r.URL.Query().Get("name") == "example.org" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"result": []map[string]any{{
						"id":     "zone-1",
						"name":   "example.org",
						"status": "active",
						"account": map[string]any{
							"id":   "acc-1",
							"name": "Main",
						},
					}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})

		case r.Method == http.MethodGet && r.URL.Path == "/zones/zone-1/dns_records":
			if !dnsCreated.Load() {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
				return
			}
			proxied := true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []cfapi.DNSRecord{{
					ID: "rec-1", Type: "A", Name: "blog.example.org", Content: "203.0.113.10", Proxied: &proxied,
				}},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/zones/zone-1/dns_records":
			dnsCreated.Store(true)
			proxied := true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": cfapi.DNSRecord{
					ID: "rec-1", Type: "A", Name: "blog.example.org", Content: "203.0.113.10", Proxied: &proxied,
				},
			})

		case r.URL.Path == "/zones/zone-err/dns_records":
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": false,
				"errors":  []map[string]any{{"code": 9109, "message": "Unauthorized for " + secretToken}},
			})

		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false})
		}
	}))
	defer mock.Close()

	client, err := cfapi.NewHTTPClientForTest(secretToken, mock.URL)
	if err != nil {
		t.Fatalf("NewHTTPClientForTest: %v", err)
	}

	ctx := context.Background()
	info, err := client.VerifyToken(ctx)
	if err != nil || info.Status != "active" {
		t.Fatalf("VerifyToken failed: %+v err=%v", info, err)
	}

	// Subdomain progressively resolves apex zone example.org after 429 retry
	zone, err := client.FindZoneByDomain(ctx, "https://blog.example.org:8443")
	if err != nil || zone.ID != "zone-1" || zone.Account.ID != "acc-1" {
		t.Fatalf("FindZoneByDomain failed: %+v err=%v", zone, err)
	}
	if getAttempts.Load() < 2 {
		t.Fatalf("expected retry on 429, attempts=%d", getAttempts.Load())
	}

	// Idempotent DNS upsert: first creates, second is a no-op
	proxied := true
	_, changed1, err := client.UpsertDNSRecord(ctx, "zone-1", cfapi.DNSRecord{
		Type: "A", Name: "blog.example.org", Content: "203.0.113.10", Proxied: &proxied,
	})
	if err != nil || !changed1 {
		t.Fatalf("expected first upsert changed=true, got %v err=%v", changed1, err)
	}
	_, changed2, err := client.UpsertDNSRecord(ctx, "zone-1", cfapi.DNSRecord{
		Type: "A", Name: "blog.example.org", Content: "203.0.113.10", Proxied: &proxied,
	})
	if err != nil || changed2 {
		t.Fatalf("expected second upsert idempotent changed=false, got %v err=%v", changed2, err)
	}

	// Token must never leak in error messages
	_, err = client.ListDNSRecords(ctx, "zone-err")
	if err == nil || strings.Contains(err.Error(), secretToken) {
		t.Fatalf("token leaked in error: %v", err)
	}
}
