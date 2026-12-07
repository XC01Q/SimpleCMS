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

func TestApplyTurnstileProvisionAndReuse(t *testing.T) {
	var created atomic.Int32

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/a1/challenges/widgets":
			if created.Load() == 0 {
				_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"success": true,
					"result": []cfapi.TurnstileWidget{{
						SiteKey: "0x4AAAAAA_SITE",
						Name:    "SimpleCMS (example.org)",
						Domains: []string{"example.org"},
						Mode:    "managed",
					}},
				})
			}
		case r.Method == http.MethodPost && r.URL.Path == "/accounts/a1/challenges/widgets":
			created.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": cfapi.TurnstileWidget{
					SiteKey: "0x4AAAAAA_SITE",
					Secret:  "0x4AAAAAA_SECRET",
					Name:    "SimpleCMS (example.org)",
					Domains: []string{"example.org"},
					Mode:    "managed",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mock.Close()

	client, _ := cfapi.NewHTTPClientForTest("api-tok", mock.URL)

	res1, err := cfapi.ApplyTurnstile(context.Background(), client, "a1", "example.org", "https://example.org", "managed")
	if err != nil || res1.Reused || res1.SiteKey != "0x4AAAAAA_SITE" || res1.Secret != "0x4AAAAAA_SECRET" {
		t.Fatalf("ApplyTurnstile 1 failed: %+v err=%v", res1, err)
	}

	res2, err := cfapi.ApplyTurnstile(context.Background(), client, "a1", "example.org", "https://example.org", "managed")
	if err != nil || !res2.Reused || created.Load() != 1 {
		t.Fatalf("ApplyTurnstile 2 expected reuse, got %+v created=%d err=%v", res2, created.Load(), err)
	}
}
