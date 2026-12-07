package cfapi

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
)

// ProxyApplyResult describes the upserted proxied DNS record.
type ProxyApplyResult struct {
	RecordType string
	Name       string
	IP         string
	Changed    bool
}

// ApplyProxy validates the user-provided origin IPv4/IPv6 (never auto-detected)
// and idempotently creates or updates a proxied A or AAAA record.
func ApplyProxy(ctx context.Context, client Client, zoneID, rawDomain, originIP string) (*ProxyApplyResult, error) {
	host := normalizeDomainHost(rawDomain)
	if host == "" {
		return nil, fmt.Errorf("domain is required")
	}

	addr, err := netip.ParseAddr(strings.TrimSpace(originIP))
	if err != nil {
		return nil, fmt.Errorf("invalid origin IP %q: %w", originIP, err)
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsUnspecified() || addr.IsMulticast() {
		return nil, fmt.Errorf("origin IP %q is not a routable server address", addr.String())
	}

	recType := "A"
	if addr.Is6() {
		recType = "AAAA"
	}

	proxied := true
	_, changed, err := client.UpsertDNSRecord(ctx, zoneID, DNSRecord{
		Type:    recType,
		Name:    host,
		Content: addr.String(),
		Proxied: &proxied,
	})
	if err != nil {
		return nil, fmt.Errorf("upsert proxied %s record: %w", recType, err)
	}

	return &ProxyApplyResult{
		RecordType: recType,
		Name:       host,
		IP:         addr.String(),
		Changed:    changed,
	}, nil
}
