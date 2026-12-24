package security

import (
	"strings"
	"testing"
)

func FuzzParseIPAllowlist(f *testing.F) {
	seeds := []string{
		"",
		"   ",
		"203.0.113.10",
		"203.0.113.0/24, 2001:db8::1",
		"::ffff:203.0.113.10",
		"::ffff:203.0.113.0/120",
		"198.51.100.1\n198.51.100.2/32",
		"999.999.999.999",
		"203.0.113.0/33",
		"2001:db8::/129",
		"not-an-ip",
		"::/0",
		"0.0.0.0/0",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		al, err := ParseIPAllowlist(raw)
		if err != nil {
			return
		}
		if al == nil {
			t.Fatalf("ParseIPAllowlist(%q) returned nil allowlist with nil error", raw)
		}
		if al.Enabled() {
			if al.Allow("") {
				t.Fatalf("ParseIPAllowlist(%q): enabled allowlist must fail closed on empty IP", raw)
			}
			if al.Allow("not-a-valid-ip") {
				t.Fatalf("ParseIPAllowlist(%q): enabled allowlist must fail closed on invalid IP", raw)
			}
		}
		entries := al.Entries()
		if len(entries) > 0 {
			joined := strings.Join(entries, ",")
			if _, err := ParseIPAllowlist(joined); err != nil {
				t.Fatalf("normalized Entries() %q failed to re-parse: %v", joined, err)
			}
		}
	})
}
