package module

import (
	"context"
	"net/http"
)

// AdminGuard enforces admin session authentication, RBAC permissions, and CSRF tokens.
type AdminGuard interface {
	RequireAuth(next http.Handler) http.Handler
	RequirePermission(perm string, next http.Handler) http.Handler
	RequireCSRF(next http.Handler) http.Handler
}

// UserGuard enforces end-user account session authentication and CSRF tokens.
type UserGuard interface {
	RequireUserAuth(next http.Handler) http.Handler
	RequireUserCSRF(next http.Handler) http.Handler
}

// HealthCheckerWithContext is an optional extension allowing modules to honor context timeouts in Health checks.
type HealthCheckerWithContext interface {
	HealthContext(ctx context.Context) error
}
