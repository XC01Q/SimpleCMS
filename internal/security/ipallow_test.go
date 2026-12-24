package security_test

import (
	"context"
	"errors"
	"testing"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
	"github.com/simplecms/simplecms/internal/security"
)

func TestIPAllowlistParsingAndMatching(t *testing.T) {
	// Empty allowlist is disabled and permits everything.
	empty, err := security.ParseIPAllowlist("  , \n ")
	if err != nil {
		t.Fatalf("ParseIPAllowlist empty: %v", err)
	}
	if empty.Enabled() {
		t.Fatal("expected empty allowlist disabled")
	}
	if !empty.Allow("") || !empty.Allow("203.0.113.10") {
		t.Fatal("empty/disabled allowlist must return true")
	}

	// Explicit disabled flag permits everything even with entries.
	disabled, err := security.NewIPAllowlist(false, "203.0.113.10")
	if err != nil {
		t.Fatalf("NewIPAllowlist disabled: %v", err)
	}
	if !disabled.Allow("198.51.100.1") {
		t.Fatal("disabled allowlist must allow all IPs")
	}

	// Mixed IPv4, IPv6, CIDRs, IPv4-mapped IPv6, duplicates.
	csv := "203.0.113.10, 198.51.100.0/24, 2001:db8::/32, ::ffff:192.0.2.5, ::ffff:192.0.2.0/120, 203.0.113.10"
	al, err := security.ParseIPAllowlist(csv)
	if err != nil {
		t.Fatalf("ParseIPAllowlist mixed: %v", err)
	}
	if !al.Enabled() {
		t.Fatal("expected allowlist enabled")
	}
	if len(al.Entries()) != 5 {
		t.Fatalf("expected deduplicated 5 entries, got %v", al.Entries())
	}

	cases := []struct {
		ip   string
		want bool
	}{
		{"203.0.113.10", true},
		{"203.0.113.10:443", true},
		{"::ffff:203.0.113.10", true},
		{"198.51.100.42", true},
		{"::ffff:198.51.100.99", true},
		{"2001:db8::1", true},
		{"[2001:db8::abcd]:8443", true},
		{"192.0.2.5", true},
		{"192.0.2.250", true},
		{"203.0.113.11", false},
		{"192.0.3.1", false},
		{"2001:db9::1", false},
		// Fail-closed on empty/invalid client IP
		{"", false},
		{"not-an-ip", false},
		{"unknown", false},
	}
	for _, tc := range cases {
		if got := al.Allow(tc.ip); got != tc.want {
			t.Errorf("Allow(%q) = %v, want %v", tc.ip, got, tc.want)
		}
	}

	// Malformed entries must fail parsing.
	for _, bad := range []string{"not-an-ip", "203.0.113.10/99", "999.0.0.1", "2001:db8::/200"} {
		if _, err := security.ParseIPAllowlist(bad); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("expected ErrValidation for %q, got %v", bad, err)
		}
		if _, err := security.ValidateAllowlistCSV(bad); !errors.Is(err, domain.ErrValidation) {
			t.Errorf("expected ValidateAllowlistCSV ErrValidation for %q, got %v", bad, err)
		}
	}
}

func TestIPAllowlistValidateSelfIncluded(t *testing.T) {
	if err := security.ValidateSelfIncluded("", "203.0.113.10"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on empty allowlist, got %v", err)
	}
	if err := security.ValidateSelfIncluded("203.0.113.0/24", ""); !errors.Is(err, security.ErrSelfIPExcluded) {
		t.Fatalf("expected ErrSelfIPExcluded on empty IP, got %v", err)
	}
	if err := security.ValidateSelfIncluded("203.0.113.0/24", "198.51.100.5"); !errors.Is(err, security.ErrSelfIPExcluded) {
		t.Fatalf("expected ErrSelfIPExcluded when IP not in list, got %v", err)
	}
	if err := security.ValidateSelfIncluded("203.0.113.0/24", "::ffff:203.0.113.77"); err != nil {
		t.Fatalf("expected mapped IPv4 inside CIDR to pass, got %v", err)
	}
	if err := security.ValidateSelfIncluded("2001:db8::/48", "2001:db8::42"); err != nil {
		t.Fatalf("expected IPv6 self-inclusion to pass, got %v", err)
	}
}

func TestIPAllowlistDisableInDB(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	settings := sqlite.NewSettingsRepo(db)
	audit := sqlite.NewAuditRepo(db)
	if err := settings.Set(ctx, security.SettingAdminIPAllowlistEnabled, "true"); err != nil {
		t.Fatalf("set enabled: %v", err)
	}

	if err := security.DisableInDB(ctx, settings, audit); err != nil {
		t.Fatalf("DisableInDB: %v", err)
	}
	val, err := settings.Get(ctx, security.SettingAdminIPAllowlistEnabled)
	if err != nil || val != "false" {
		t.Fatalf("expected disabled flag false, got %q err=%v", val, err)
	}
	entries, err := audit.ListRecent(ctx, 10)
	if err != nil || len(entries) != 1 || entries[0].Action != "admin_ip_allowlist_disable" || entries[0].Actor != "cli" {
		t.Fatalf("unexpected audit entries: %+v err=%v", entries, err)
	}
}
