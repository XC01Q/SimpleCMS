package cfapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/simplecms/simplecms/internal/cfapi"
)

func TestBuildPlanIsStrictlyReadOnlyAndDetectsIPLeaks(t *testing.T) {
	var mutations atomic.Int32

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			mutations.Add(1)
		}

		switch r.URL.Path {
		case "/user/tokens/verify":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "t1", "status": "active"}})
		case "/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []map[string]any{{
					"id": "z1", "name": "example.org", "status": "active",
					"account": map[string]any{"id": "a1", "name": "Acc"},
				}},
			})
		case "/zones/z1":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "z1"}})
		case "/zones/z1/dns_records":
			unproxied := false
			proxied := true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []cfapi.DNSRecord{
					{ID: "1", Type: "A", Name: "example.org", Content: "203.0.113.10", Proxied: &proxied},
					{ID: "2", Type: "A", Name: "mail.example.org", Content: "203.0.113.10", Proxied: &unproxied},
					{ID: "3", Type: "TXT", Name: "example.org", Content: "v=spf1 ip4:203.0.113.10 -all"},
				},
			})
		case "/zones/z1/settings/ssl":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "ssl", "value": "flexible"}})
		case "/zones/z1/settings/always_use_https":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "always_use_https", "value": "off"}})
		case "/zones/z1/settings/min_tls_version":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "min_tls_version", "value": "1.0"}})
		case "/accounts/a1/cfd_tunnel":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
		case "/accounts/a1/challenges/widgets":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
		case "/certificates":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
		case "/zones/z1/rulesets/phases/http_request_firewall_custom/entrypoint":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"rules": []any{}}})
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false})
		}
	}))
	defer mock.Close()

	client, err := cfapi.NewHTTPClientForTest("test-token", mock.URL)
	if err != nil {
		t.Fatalf("NewHTTPClientForTest: %v", err)
	}

	plan, err := cfapi.BuildPlan(context.Background(), client, cfapi.PlanRequest{
		Domain:         "https://example.org",
		Mode:           "tunnel",
		ApplyMode:      true,
		ApplySSL:       true,
		ApplyTurnstile: true,
		ApplyOriginCA:  true,
		ApplyWAF:       true,
	})
	if err != nil {
		t.Fatalf("BuildPlan: %v", err)
	}

	if mutations.Load() != 0 {
		t.Fatalf("BuildPlan executed %d mutating HTTP requests; must be strictly read-only", mutations.Load())
	}
	if len(plan.Items) != 5 {
		t.Fatalf("expected 5 planned items, got %d", len(plan.Items))
	}

	// Must warn about mail.example.org and SPF ip4 leak
	var warnCount int
	for _, f := range plan.IPLeaks {
		if f.Status == "WARN" {
			warnCount++
		}
	}
	if warnCount < 2 {
		t.Fatalf("expected >= 2 IP leak warnings, got %+v", plan.IPLeaks)
	}
}
