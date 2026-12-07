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

func TestApplyProxyValidationAndIdempotency(t *testing.T) {
	var patched atomic.Bool
	unproxied := false

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones/z1/dns_records":
			proxied := patched.Load()
			content := "198.51.100.1"
			if patched.Load() {
				content = "203.0.113.50"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []cfapi.DNSRecord{{
					ID: "rec-a1", Type: "A", Name: "example.org", Content: content, Proxied: &proxied,
				}},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/zones/z1/dns_records/rec-a1":
			var rec cfapi.DNSRecord
			_ = json.NewDecoder(r.Body).Decode(&rec)
			if rec.Proxied == nil || !*rec.Proxied || rec.Content != "203.0.113.50" {
				t.Fatalf("unexpected PATCH payload: %+v", rec)
			}
			patched.Store(true)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": rec})
		default:
			_ = unproxied
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mock.Close()

	client, _ := cfapi.NewHTTPClientForTest("api-tok", mock.URL)

	// Invalid / loopback IP rejected
	if _, err := cfapi.ApplyProxy(context.Background(), client, "z1", "example.org", "127.0.0.1"); err == nil {
		t.Fatal("expected loopback IP to be rejected")
	}

	res1, err := cfapi.ApplyProxy(context.Background(), client, "z1", "example.org", "203.0.113.50")
	if err != nil || !res1.Changed || res1.RecordType != "A" {
		t.Fatalf("ApplyProxy 1 failed: %+v err=%v", res1, err)
	}

	res2, err := cfapi.ApplyProxy(context.Background(), client, "z1", "example.org", "203.0.113.50")
	if err != nil || res2.Changed {
		t.Fatalf("ApplyProxy 2 expected idempotent changed=false, got %+v err=%v", res2, err)
	}
}
