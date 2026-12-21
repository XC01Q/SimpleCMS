package security

import (
	"net"
	"testing"
)

func TestIsDisallowedOutboundIP(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"127.0.0.1", true},
		{"10.0.0.1", true},
		{"172.16.0.5", true},
		{"192.168.1.10", true},
		{"169.254.169.254", true},
		{"100.64.0.1", true},
		{"0.0.0.0", true},
		{"0.1.2.3", true},
		{"198.18.0.1", true},
		{"240.0.0.1", true},
		{"224.0.0.1", true},
		{"::1", true},
		{"::", true},
		{"fc00::1", true},
		{"fe80::1", true},
		{"fec0::1", true},
		{"64:ff9b::169.254.169.254", true},
		{"::ffff:127.0.0.1", true},
		{"::ffff:169.254.169.254", true},
		{"203.0.113.10", false},
		{"198.51.100.5", false},
		{"1.1.1.1", false},
		{"2001:db8::1", false},
	}
	for _, tc := range cases {
		got := IsDisallowedOutboundIP(net.ParseIP(tc.ip))
		if got != tc.want {
			t.Errorf("IsDisallowedOutboundIP(%q) = %v, want %v", tc.ip, got, tc.want)
		}
	}
	if !IsDisallowedOutboundIP(nil) {
		t.Error("expected nil IP to be disallowed")
	}
}

func TestValidatePublicHost(t *testing.T) {
	disallowed := []string{"", "localhost", "localhost.", "api.localhost", "printer.local", "printer.local.", "db.internal", "127.0.0.1", "169.254.169.254", "[::1]", "10.1.2.3"}
	for _, h := range disallowed {
		if err := ValidatePublicHost(h); err == nil {
			t.Errorf("ValidatePublicHost(%q) expected error, got nil", h)
		}
	}
	allowed := []string{"example.com", "203.0.113.10", "status.example.org"}
	for _, h := range allowed {
		if err := ValidatePublicHost(h); err != nil {
			t.Errorf("ValidatePublicHost(%q) unexpected error: %v", h, err)
		}
	}
}

func TestSafeDialControl(t *testing.T) {
	if err := SafeDialControl("tcp4", "127.0.0.1:8080", nil); err == nil {
		t.Error("expected loopback dial to be rejected")
	}
	if err := SafeDialControl("tcp4", "169.254.169.254:80", nil); err == nil {
		t.Error("expected metadata dial to be rejected")
	}
	if err := SafeDialControl("tcp4", "203.0.113.10:443", nil); err != nil {
		t.Errorf("expected public IP dial to succeed, got %v", err)
	}
}
