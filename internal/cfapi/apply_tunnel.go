package cfapi

import (
	"context"
	"fmt"
)

// TunnelApplyResult holds the idempotently provisioned tunnel metadata and one-time connector token.
type TunnelApplyResult struct {
	TunnelID    string
	TunnelName  string
	TunnelToken string
	CNAME       string
	DNSChanged  bool
}

// ApplyTunnel idempotently creates or reuses a Cloudflare Tunnel, configures its ingress
// (hostname -> http://simplecms:8080, fallback http_status:404), upserts a proxied CNAME,
// and fetches the tunnel token for one-time display.
func ApplyTunnel(ctx context.Context, client Client, accountID, zoneID, rawDomain string) (*TunnelApplyResult, error) {
	host := normalizeDomainHost(rawDomain)
	if host == "" {
		return nil, fmt.Errorf("domain is required")
	}
	name := tunnelNameForHost(host)

	existing, err := client.ListTunnels(ctx, accountID, name)
	if err != nil {
		return nil, fmt.Errorf("list tunnels: %w", err)
	}

	var tunnel *Tunnel
	if len(existing) > 0 {
		tunnel = &existing[0]
	} else {
		tunnel, err = client.CreateTunnel(ctx, accountID, name)
		if err != nil {
			return nil, fmt.Errorf("create tunnel: %w", err)
		}
	}

	rules := []TunnelIngressRule{
		{Hostname: host, Service: "http://simplecms:8080"},
		{Service: "http_status:404"},
	}
	if err := client.PutTunnelConfig(ctx, accountID, tunnel.ID, rules); err != nil {
		return nil, fmt.Errorf("configure tunnel ingress: %w", err)
	}

	cnameTarget := tunnel.ID + ".cfargotunnel.com"
	proxied := true
	_, dnsChanged, err := client.UpsertDNSRecord(ctx, zoneID, DNSRecord{
		Type:    "CNAME",
		Name:    host,
		Content: cnameTarget,
		Proxied: &proxied,
	})
	if err != nil {
		return nil, fmt.Errorf("upsert tunnel CNAME: %w", err)
	}

	token := tunnel.Token
	if token == "" {
		token, err = client.GetTunnelToken(ctx, accountID, tunnel.ID)
		if err != nil {
			return nil, fmt.Errorf("fetch tunnel token: %w", err)
		}
	}

	return &TunnelApplyResult{
		TunnelID:    tunnel.ID,
		TunnelName:  tunnel.Name,
		TunnelToken: token,
		CNAME:       cnameTarget,
		DNSChanged:  dnsChanged,
	}, nil
}
