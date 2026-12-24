package config

import (
	"strings"
	"testing"
)

func FuzzValidateAdminPath(f *testing.F) {
	seeds := []string{
		"",
		"/",
		"/_sysadmin",
		"/ops-gate/",
		"/admin/sub_1",
		"no-leading-slash",
		"/../etc/passwd",
		"/ops//gate",
		"/api",
		"/api/v1",
		"/login",
		"/static",
		"/en",
		"/ops?x=1",
		"/ops#frag",
		"/ops\\gate",
		"/ops\r\n",
		"/" + strings.Repeat("a", 80),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		got, err := ValidateAdminPath(raw)
		if err != nil {
			return
		}
		if got == "" || got == "/" {
			t.Fatalf("ValidateAdminPath(%q) returned empty/root %q", raw, got)
		}
		if !strings.HasPrefix(got, "/") {
			t.Fatalf("ValidateAdminPath(%q) returned path without leading slash: %q", raw, got)
		}
		if strings.Contains(got, "..") || strings.Contains(got, "//") || strings.ContainsAny(got, " \t\r\n\\?#") {
			t.Fatalf("ValidateAdminPath(%q) allowed unsafe sequence in %q", raw, got)
		}
		if len(got) > 64 {
			t.Fatalf("ValidateAdminPath(%q) exceeded 64 chars: %d", raw, len(got))
		}
		for i := 0; i < len(got); i++ {
			c := got[i]
			if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '/' && c != '_' && c != '-' {
				t.Fatalf("ValidateAdminPath(%q) allowed invalid byte %q in %q", raw, c, got)
			}
		}
		lower := strings.ToLower(got)
		for _, prefix := range reservedAdminPrefixes {
			if lower == prefix || strings.HasPrefix(lower, prefix+"/") {
				t.Fatalf("ValidateAdminPath(%q) allowed reserved prefix %q in %q", raw, prefix, got)
			}
		}
	})
}
