package cfapi

import (
	"context"
	"fmt"
)

// SSLApplyResult summarizes the zone SSL/TLS settings applied.
type SSLApplyResult struct {
	SSLMode     string
	HSTSEnabled bool
}

// ApplySSL hardens zone SSL/TLS settings:
// - ssl = "full" (or "strict" when strictMode is true, e.g., with Origin CA cert)
// - always_use_https = "on"
// - min_tls_version = "1.2"
// - automatic_https_rewrites = "on"
// - security_header (HSTS) ONLY when enableHSTS == true.
func ApplySSL(ctx context.Context, client Client, zoneID string, strictMode, enableHSTS bool) (*SSLApplyResult, error) {
	sslMode := "full"
	if strictMode {
		sslMode = "strict"
	}

	steps := []struct {
		id  string
		val any
	}{
		{id: "ssl", val: sslMode},
		{id: "always_use_https", val: "on"},
		{id: "min_tls_version", val: "1.2"},
		{id: "automatic_https_rewrites", val: "on"},
	}

	for _, st := range steps {
		if err := client.PatchZoneSetting(ctx, zoneID, st.id, st.val); err != nil {
			return nil, fmt.Errorf("patch zone setting %s: %w", st.id, err)
		}
	}

	if enableHSTS {
		hstsPayload := map[string]any{
			"strict_transport_security": map[string]any{
				"enabled":            true,
				"max_age":            31536000,
				"include_subdomains": true,
				"preload":            false,
				"nosniff":            true,
			},
		}
		if err := client.PatchZoneSetting(ctx, zoneID, "security_header", hstsPayload); err != nil {
			return nil, fmt.Errorf("patch zone setting security_header (HSTS): %w", err)
		}
	}

	return &SSLApplyResult{
		SSLMode:     sslMode,
		HSTSEnabled: enableHSTS,
	}, nil
}
