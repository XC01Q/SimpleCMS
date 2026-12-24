package cms

import (
	"strings"
	"testing"
)

func FuzzValidateArchiveEntryPath(f *testing.F) {
	seeds := []struct {
		raw   string
		isDir bool
	}{
		{"manifest.json", false},
		{"media/photo.png", false},
		{"media/", true},
		{"../evil.txt", false},
		{"media/../../etc/passwd", false},
		{"/etc/passwd", false},
		{"C:\\Windows\\System32\\cmd.exe", false},
		{"C:relative", false},
		{"a\\b", false},
		{"a\x00b", false},
		{"a\nb", false},
		{"media//file.png", false},
		{"./manifest.json", false},
		{"file/", false},
		{"", false},
		{"/", true},
	}
	for _, s := range seeds {
		f.Add(s.raw, s.isDir)
	}

	f.Fuzz(func(t *testing.T, raw string, isDir bool) {
		got, err := validateArchiveEntryPath(raw, isDir)
		if err != nil {
			return
		}
		if got == "" {
			t.Fatalf("validateArchiveEntryPath(%q, %v) returned empty path", raw, isDir)
		}
		if strings.ContainsRune(got, '\x00') || strings.ContainsRune(got, '\\') {
			t.Fatalf("validateArchiveEntryPath(%q, %v) allowed null/backslash: %q", raw, isDir, got)
		}
		if strings.HasPrefix(got, "/") || strings.HasSuffix(got, "/") {
			t.Fatalf("validateArchiveEntryPath(%q, %v) allowed leading/trailing slash: %q", raw, isDir, got)
		}
		if len(got) >= 2 && isASCIIAlpha(got[0]) && got[1] == ':' {
			t.Fatalf("validateArchiveEntryPath(%q, %v) allowed drive prefix: %q", raw, isDir, got)
		}
		for i := 0; i < len(got); i++ {
			if got[i] < 0x20 || got[i] == 0x7f {
				t.Fatalf("validateArchiveEntryPath(%q, %v) allowed control char in %q", raw, isDir, got)
			}
		}
		if !isDir && strings.HasSuffix(raw, "/") {
			t.Fatalf("validateArchiveEntryPath(%q, false) allowed trailing slash on file", raw)
		}
		for _, seg := range strings.Split(got, "/") {
			if seg == "" || seg == "." || seg == ".." {
				t.Fatalf("validateArchiveEntryPath(%q, %v) allowed bad segment %q in %q", raw, isDir, seg, got)
			}
		}
	})
}
