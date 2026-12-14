package domain

import (
	"context"
	"errors"
	"time"
)

// ErrSelfLockout is returned when an RBAC operation would leave no active admin able to manage roles.
var ErrSelfLockout = errors.New("cannot remove the last active role.manage assignment")

// Role defines an RBAC role and its granted permission keys.
type Role struct {
	ID          int64
	Name        string
	Description string
	IsSystem    bool
	Permissions []string
	CreatedAt   time.Time
}

// PermissionInfo describes a permission registered by core RBAC or an opt-in module.
type PermissionInfo struct {
	Key         string
	ModuleID    string
	Description string
}

// Resource identifies an optional domain object for resource-level authorization checks.
type Resource struct {
	Type    string
	ID      int64
	OwnerID int64
}

// Authorizer evaluates unified permission checks across handlers, templates, and services.
type Authorizer interface {
	Can(ctx context.Context, user *User, perm string, res *Resource) bool
}

// RBACRepository persists roles, permissions, role-permission mappings, and user-role assignments.
type RBACRepository interface {
	EnsureBootstrapAdminRoles(ctx context.Context) error
	UpsertPermissions(ctx context.Context, perms []PermissionInfo) error
	ListPermissions(ctx context.Context) ([]PermissionInfo, error)

	ListRoles(ctx context.Context) ([]Role, error)
	GetRole(ctx context.Context, name string) (*Role, error)
	CreateRole(ctx context.Context, name, description string, perms []string) (*Role, error)
	SetRolePermissions(ctx context.Context, roleName string, perms []string) error
	DeleteRole(ctx context.Context, roleName string) error

	GetUserRoles(ctx context.Context, userID int64) ([]string, error)
	GetUserPermissions(ctx context.Context, userID int64) (map[string]bool, error)
	ListUsersWithRoles(ctx context.Context) ([]UserRoleSummary, error)
	AssignRole(ctx context.Context, userID int64, roleName string) error
	RevokeRole(ctx context.Context, userID int64, roleName string) error

	CountUsersWithPermission(ctx context.Context, perm string, excludeUserID int64, excludeRoleName string) (int, error)
}

// UserRoleSummary pairs basic account identity with assigned RBAC roles for admin listings.
type UserRoleSummary struct {
	UserID   int64
	Username string
	Status   string
	Roles    []string
}
