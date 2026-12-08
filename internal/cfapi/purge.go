package cfapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

const maxPurgeURLsPerCall = 30

// CachePurger can purge specific URLs from a Cloudflare zone cache.
type CachePurger interface {
	PurgeCacheURLs(ctx context.Context, zoneID string, urls []string) error
}

// PurgeCacheURLs purges up to 30 URLs at a time via POST /zones/{zoneID}/purge_cache.
func (c *HTTPClient) PurgeCacheURLs(ctx context.Context, zoneID string, urls []string) error {
	zoneID = strings.TrimSpace(zoneID)
	if zoneID == "" {
		return fmt.Errorf("cloudflare zone ID is empty")
	}

	clean := make([]string, 0, len(urls))
	seen := make(map[string]struct{}, len(urls))
	for _, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		if _, ok := seen[u]; ok {
			continue
		}
		seen[u] = struct{}{}
		clean = append(clean, u)
	}
	if len(clean) == 0 {
		return nil
	}

	path := fmt.Sprintf("/zones/%s/purge_cache", zoneID)
	for start := 0; start < len(clean); start += maxPurgeURLsPerCall {
		end := start + maxPurgeURLsPerCall
		if end > len(clean) {
			end = len(clean)
		}
		payload := map[string]any{
			"files": clean[start:end],
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := c.doJSON(ctx, http.MethodPost, path, payload, &out); err != nil {
			return err
		}
	}
	return nil
}

// PurgeURLs calls PurgeCacheURLs if client implements CachePurger.
func PurgeURLs(ctx context.Context, client any, zoneID string, urls []string) error {
	purger, ok := client.(CachePurger)
	if !ok {
		return fmt.Errorf("cloudflare client does not support cache purge")
	}
	return purger.PurgeCacheURLs(ctx, zoneID, urls)
}
