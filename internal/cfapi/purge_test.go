package cfapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/simplecms/simplecms/internal/cfapi"
)

func TestPurgeCacheURLsBatchingAndDedup(t *testing.T) {
	var mu sync.Mutex
	var batches [][]string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/zones/zone-123/purge_cache" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Files []string `json:"files"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		batches = append(batches, body.Files)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"result":{"id":"zone-123"}}`))
	}))
	defer srv.Close()

	client, err := cfapi.NewHTTPClientForTest("tok-secret-1234", srv.URL)
	if err != nil {
		t.Fatalf("NewHTTPClientForTest: %v", err)
	}

	urls := make([]string, 0, 36)
	for i := 0; i < 35; i++ {
		urls = append(urls, fmt.Sprintf("https://example.com/datalogs/post-%d", i))
	}
	// Duplicate URL should be deduplicated
	urls = append(urls, "https://example.com/datalogs/post-0", "")

	if err := client.PurgeCacheURLs(context.Background(), "zone-123", urls); err != nil {
		t.Fatalf("PurgeCacheURLs: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(batches) != 2 {
		t.Fatalf("expected 2 batches (30 + 5), got %d", len(batches))
	}
	if len(batches[0]) != 30 || len(batches[1]) != 5 {
		t.Fatalf("unexpected batch sizes: %d, %d", len(batches[0]), len(batches[1]))
	}
}
