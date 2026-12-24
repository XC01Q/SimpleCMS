package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"

	"github.com/simplecms/simplecms/internal/domain"
)

const (
	// SettingAdminIPAllowlistEnabled toggles admin IP allowlist enforcement.
	SettingAdminIPAllowlistEnabled = "admin_ip_allowlist_enabled"
	// SettingAdminIPAllowlistCIDRs stores the CSV/newline-separated IP/CIDR entries.
	SettingAdminIPAllowlistCIDRs = "admin_ip_allowlist_cidrs"
)

// ErrSelfIPExcluded is returned when enabling an IP allowlist that does not match the caller's effective IP.
var ErrSelfIPExcluded = errors.New("current client IP is not included in the allowlist")

// IPAllowlist restricts access to a configured set of IPv4/IPv6 addresses and CIDR ranges.
// When disabled or empty, Allow returns true. When enabled with entries, invalid or empty client IPs fail closed (false).
type IPAllowlist struct {
	enabled  bool
	prefixes []netip.Prefix
}

// ParseIPAllowlist parses a CSV (or newline-separated) list of IPv4, IPv6, and CIDR entries.
// IPv4-mapped IPv6 addresses and prefixes are normalized to IPv4.
// An empty input returns a disabled allowlist.
func ParseIPAllowlist(entriesCSV string) (*IPAllowlist, error) {
	prefixes, err := parseAllowlistPrefixes(entriesCSV)
	if err != nil {
		return nil, err
	}
	return &IPAllowlist{
		enabled:  len(prefixes) > 0,
		prefixes: prefixes,
	}, nil
}

// NewIPAllowlist builds an IPAllowlist with an explicit enabled flag.
func NewIPAllowlist(enabled bool, entriesCSV string) (*IPAllowlist, error) {
	prefixes, err := parseAllowlistPrefixes(entriesCSV)
	if err != nil {
		return nil, err
	}
	return &IPAllowlist{
		enabled:  enabled && len(prefixes) > 0,
		prefixes: prefixes,
	}, nil
}

// Enabled reports whether allowlist enforcement is active.
func (a *IPAllowlist) Enabled() bool {
	return a != nil && a.enabled && len(a.prefixes) > 0
}

// Entries returns the normalized IP/CIDR entries configured in this allowlist.
func (a *IPAllowlist) Entries() []string {
	if a == nil || len(a.prefixes) == 0 {
		return nil
	}
	out := make([]string, len(a.prefixes))
	for i, p := range a.prefixes {
		out[i] = p.String()
	}
	return out
}

// Allow reports whether ipStr is permitted.
// Empty/disabled allowlists permit all requests; enabled allowlists fail closed on empty or invalid client IPs.
func (a *IPAllowlist) Allow(ipStr string) bool {
	if a == nil || !a.enabled || len(a.prefixes) == 0 {
		return true
	}
	addr, err := normalizeAllowlistAddr(ipStr)
	if err != nil {
		return false
	}
	for _, p := range a.prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// ValidateAllowlistCSV parses and normalizes entriesCSV without activating an allowlist.
func ValidateAllowlistCSV(entriesCSV string) ([]string, error) {
	al, err := ParseIPAllowlist(entriesCSV)
	if err != nil {
		return nil, err
	}
	return al.Entries(), nil
}

// ValidateSelfIncluded ensures entriesCSV is valid, non-empty, and matches currentIP to prevent self-lockout.
func ValidateSelfIncluded(entriesCSV, currentIP string) error {
	al, err := ParseIPAllowlist(entriesCSV)
	if err != nil {
		return err
	}
	if !al.Enabled() {
		return fmt.Errorf("%w: allowlist must contain at least one IP or CIDR entry", domain.ErrValidation)
	}
	addr, err := normalizeAllowlistAddr(currentIP)
	if err != nil {
		return fmt.Errorf("%w: invalid current client IP %q", ErrSelfIPExcluded, currentIP)
	}
	if !al.Allow(addr.String()) {
		return fmt.Errorf("%w: %s", ErrSelfIPExcluded, addr.String())
	}
	return nil
}

// DisableInDB disables admin IP allowlist enforcement in settings for emergency CLI recovery.
func DisableInDB(ctx context.Context, settings domain.SettingsRepository, audit domain.AuditRepository) error {
	if err := settings.Set(ctx, SettingAdminIPAllowlistEnabled, "false"); err != nil {
		return err
	}
	if audit != nil {
		_ = audit.Record(ctx, &domain.AuditEntry{
			Actor:  "cli",
			Action: "admin_ip_allowlist_disable",
			Target: "ip_allowlist",
			Status: "ok",
			Detail: "emergency CLI disable",
		})
	}
	return nil
}

func parseAllowlistPrefixes(entriesCSV string) ([]netip.Prefix, error) {
	fields := strings.FieldsFunc(entriesCSV, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	})
	var prefixes []netip.Prefix
	seen := make(map[netip.Prefix]struct{}, len(fields))

	for _, raw := range fields {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		var prefix netip.Prefix
		if strings.Contains(entry, "/") {
			p, err := netip.ParsePrefix(entry)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid CIDR entry %q", domain.ErrValidation, entry)
			}
			addr := p.Addr().WithZone("")
			bits := p.Bits()
			if addr.Is4In6() {
				addr = addr.Unmap()
				bits -= 96
				if bits < 0 {
					return nil, fmt.Errorf("%w: invalid IPv4-mapped CIDR entry %q", domain.ErrValidation, entry)
				}
			}
			prefix = netip.PrefixFrom(addr, bits).Masked()
		} else {
			addr, err := normalizeAllowlistAddr(entry)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid IP entry %q", domain.ErrValidation, entry)
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		if _, exists := seen[prefix]; !exists {
			seen[prefix] = struct{}{}
			prefixes = append(prefixes, prefix)
		}
	}
	return prefixes, nil
}

func normalizeAllowlistAddr(raw string) (netip.Addr, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Addr{}, errors.New("empty IP address")
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	s = strings.TrimPrefix(strings.TrimSuffix(s, "]"), "[")
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, err
	}
	return addr.WithZone("").Unmap(), nil
}
