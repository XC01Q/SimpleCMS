package security

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"
)

// ErrDisallowedOutboundTarget is returned when an outbound connection resolves to a non-public IP or local host.
var ErrDisallowedOutboundTarget = errors.New("outbound target address is not allowed")

var disallowedCIDRs = []*net.IPNet{
	mustParseCIDR("0.0.0.0/8"),
	mustParseCIDR("100.64.0.0/10"),
	mustParseCIDR("198.18.0.0/15"),
	mustParseCIDR("240.0.0.0/4"),
	mustParseCIDR("64:ff9b::/96"),
	mustParseCIDR("fec0::/10"),
}

func mustParseCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

// IsDisallowedOutboundIP returns true for nil, unspecified, loopback, private (RFC1918/ULA),
// link-local (including cloud metadata 169.254.169.254), multicast, CGNAT, NAT64, or reserved IP addresses.
func IsDisallowedOutboundIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsUnspecified() ||
		ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() ||
		ip.IsMulticast() {
		return true
	}
	for _, cidr := range disallowedCIDRs {
		if cidr.Contains(ip) {
			return true
		}
	}
	return false
}

// ValidatePublicHost rejects empty, localhost, .local/.internal domains, and literal disallowed IPs.
func ValidatePublicHost(rawHost string) error {
	host := strings.ToLower(strings.TrimSpace(rawHost))
	host = strings.Trim(host, "[]")
	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return fmt.Errorf("%w: empty host", ErrDisallowedOutboundTarget)
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return fmt.Errorf("%w: local host %q", ErrDisallowedOutboundTarget, host)
	}
	if ip := net.ParseIP(host); ip != nil && IsDisallowedOutboundIP(ip) {
		return fmt.Errorf("%w: non-public IP %q", ErrDisallowedOutboundTarget, host)
	}
	return nil
}

// SafeDialControl rejects outbound TCP connections to non-public IPs at connect time (DNS-rebinding safe).
func SafeDialControl(_ string, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if IsDisallowedOutboundIP(ip) {
		return fmt.Errorf("%w: %s", ErrDisallowedOutboundTarget, host)
	}
	return nil
}

// NewSafeTransport returns an *http.Transport that blocks outbound connections to non-public IPs.
func NewSafeTransport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   SafeDialControl,
	}
	return &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
	}
}
