package cfapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/simplecms/simplecms/internal/cfapi"
)

func TestApplySSLWithAndWithoutHSTS(t *testing.T) {
	var mu sync.Mutex
	patched := make(map[string]any)

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/zones/z1/settings/") {
			key := strings.TrimPrefix(r.URL.Path, "/zones/z1/settings/")
			var body struct {
				Value any `json:"value"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			patched[key] = body.Value
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mock.Close()

	client, _ := cfapi.NewHTTPClientForTest("api-tok", mock.URL)

	// Without HSTS
	res1, err := cfapi.ApplySSL(context.Background(), client, "z1", false, false)
	if err != nil || res1.SSLMode != "full" || res1.HSTSEnabled {
		t.Fatalf("ApplySSL without HSTS failed: %+v err=%v", res1, err)
	}
	if _, hasHSTS := patched["security_header"]; hasHSTS {
		t.Fatal("HSTS security_header must not be patched when enableHSTS=false")
	}

	// With strict + HSTS
	res2, err := cfapi.ApplySSL(context.Background(), client, "z1", true, true)
	if err != nil || res2.SSLMode != "strict" || !res2.HSTSEnabled {
		t.Fatalf("ApplySSL with strict+HSTS failed: %+v err=%v", res2, err)
	}
	if patched["ssl"] != "strict" || patched["min_tls_version"] != "1.2" {
		t.Fatalf("unexpected patched SSL settings: %+v", patched)
	}
	if _, hasHSTS := patched["security_header"]; !hasHSTS {
		t.Fatal("expected HSTS security_header patch when enableHSTS=true")
	}
}
