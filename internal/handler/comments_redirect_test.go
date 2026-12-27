package handler

import "testing"

func TestCommentReturnURL(t *testing.T) {
	for _, path := range []string{"/datalogs/hello#comments-thread-post-42", "/constructs#construct-comments-2", "/datalogs/%C3%A9#comments-thread-post-3"} {
		if dest, ok := commentReturnURL(path); !ok || dest.String() != path {
			t.Errorf("unexpected destination for %q: %v", path, dest)
		}
	}
	for _, path := range []string{"https://example.org/datalogs/test", "//example.org/datalogs/test", "/%2fexample.org", "/datalogs/%2Fhost", "/datalogs/%5chost", "/datalogs/%09host", "/datalogs/a\tb", "/datalogs/%0d%0a", "/datalogs/%2e%2e", "/datalogs/test?next=//example.org"} {
		if _, ok := commentReturnURL(path + "#comments-thread-post-1"); ok {
			t.Errorf("accepted %q", path)
		}
	}
}
