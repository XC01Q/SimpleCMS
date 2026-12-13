package module

import (
	"net/http"
	"strings"
)

// GuardedRouter wraps http.ServeMux routes with a runtime enabled check, optional prefix, and middlewares.
// When the owning module is disabled, every matched request returns the uniform notFound handler (plain 404).
type GuardedRouter struct {
	mux         *http.ServeMux
	prefix      string
	enabledFn   func() bool
	notFoundFn  http.HandlerFunc
	middlewares []func(http.Handler) http.Handler
}

// NewGuardedRouter constructs a GuardedRouter bound to mux.
func NewGuardedRouter(
	mux *http.ServeMux,
	prefix string,
	enabledFn func() bool,
	notFoundFn http.HandlerFunc,
	middlewares ...func(http.Handler) http.Handler,
) *GuardedRouter {
	if prefix != "" {
		if !strings.HasPrefix(prefix, "/") {
			prefix = "/" + prefix
		}
		prefix = strings.TrimRight(prefix, "/")
	}
	return &GuardedRouter{
		mux:         mux,
		prefix:      prefix,
		enabledFn:   enabledFn,
		notFoundFn:  notFoundFn,
		middlewares: middlewares,
	}
}

// Handle registers handler under pattern with runtime enable/disable gating.
func (g *GuardedRouter) Handle(pattern string, handler http.Handler) {
	if g == nil || g.mux == nil || handler == nil {
		return
	}
	wrapped := handler
	for i := len(g.middlewares) - 1; i >= 0; i-- {
		if g.middlewares[i] != nil {
			wrapped = g.middlewares[i](wrapped)
		}
	}

	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g.enabledFn != nil && !g.enabledFn() {
			if g.notFoundFn != nil {
				g.notFoundFn(w, r)
				return
			}
			http.NotFound(w, r)
			return
		}
		wrapped.ServeHTTP(w, r)
	})

	fullPattern := joinMethodPattern(pattern, g.prefix)
	g.mux.Handle(fullPattern, guarded)
}

// HandleFunc registers fn under pattern with runtime enable/disable gating.
func (g *GuardedRouter) HandleFunc(pattern string, fn http.HandlerFunc) {
	if fn == nil {
		return
	}
	g.Handle(pattern, fn)
}

func joinMethodPattern(pattern, prefix string) string {
	pattern = strings.TrimSpace(pattern)
	if prefix == "" {
		return pattern
	}

	method := ""
	routePath := pattern
	if sp := strings.IndexByte(pattern, ' '); sp > 0 {
		method = pattern[:sp]
		routePath = strings.TrimSpace(pattern[sp+1:])
	}

	if routePath == "" || routePath == "/" {
		routePath = prefix
	} else {
		if !strings.HasPrefix(routePath, "/") {
			routePath = "/" + routePath
		}
		routePath = prefix + routePath
	}

	if method != "" {
		return method + " " + routePath
	}
	return routePath
}
