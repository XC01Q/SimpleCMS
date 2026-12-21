package rbac

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/module"
)

// Built-in RBAC role names.
const (
	RoleReader     = "reader"
	RoleAuthor     = "author"
	RoleMaintainer = "maintainer"
	RoleModerator  = "moderator"
	RoleAdmin      = "admin"
)

// Built-in RBAC permission keys.
const (
	PermPostSubmit           = "post.submit"
	PermPostPublishDirect    = "post.publish_direct"
	PermProjectSubmit        = "project.submit"
	PermProjectPublishDirect = "project.publish_direct"
	PermCommentModerate      = "comment.moderate"
	PermModerationReview     = "moderation.review"
	PermUserManage           = "user.manage"
	PermModuleManage         = "module.manage"
	PermRoleManage           = "role.manage"
)

var roleNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)

// Service provides unified RBAC permission evaluation and audited role management.
type Service struct {
	repo    domain.RBACRepository
	audit   domain.AuditRepository
	bus     *eventbus.Bus
	enabled func() bool
}

// NewService constructs an RBAC Service. If enabledFn is nil, RBAC enforcement defaults to enabled.
func NewService(repo domain.RBACRepository, audit domain.AuditRepository, bus *eventbus.Bus, enabledFn func() bool) *Service {
	return &Service{
		repo:    repo,
		audit:   audit,
		bus:     bus,
		enabled: enabledFn,
	}
}

func (s *Service) isRBACEnabled() bool {
	return s != nil && (s.enabled == nil || s.enabled())
}

// Can evaluates whether user holds perm (optionally scoped to res).
// When the rbac module is disabled (minimal/blog presets), authenticated core sessions stay authorized.
func (s *Service) Can(ctx context.Context, user *domain.User, perm string, res *domain.Resource) bool {
	if user == nil || strings.TrimSpace(perm) == "" {
		return false
	}
	if user.Status != "" && user.Status != "active" {
		return false
	}
	if !s.isRBACEnabled() {
		return user.Role == RoleAdmin
	}
	if s.repo == nil {
		return false
	}

	perms, err := s.repo.GetUserPermissions(ctx, user.ID)
	if err != nil {
		return false
	}
	if perms[perm] {
		if res != nil && res.OwnerID > 0 && res.OwnerID != user.ID && !perms[PermRoleManage] && !perms[PermUserManage] {
			// Direct publishing or moderation permissions allow acting across resources,
			// whereas regular submit permissions only cover resources owned by user (when OwnerID is set).
			if perm == PermPostSubmit {
				return perms[PermPostPublishDirect]
			}
			if perm == PermProjectSubmit {
				return perms[PermProjectPublishDirect]
			}
		}
		return true
	}
	return false
}

// Can evaluates perm using authorizer safely (helper for callers with optional nil authorizer).
func Can(ctx context.Context, authz domain.Authorizer, user *domain.User, perm string, res *domain.Resource) bool {
	if authz == nil || user == nil || strings.TrimSpace(perm) == "" {
		return false
	}
	return authz.Can(ctx, user, perm, res)
}

// EnsureBootstrapAdminRoles backfills the admin role for legacy admin accounts without user_roles rows.
func (s *Service) EnsureBootstrapAdminRoles(ctx context.Context) error {
	if s == nil || s.repo == nil {
		return nil
	}
	return s.repo.EnsureBootstrapAdminRoles(ctx)
}

// SyncModulePermissions registers all permissions declared by active/installed modules.
func (s *Service) SyncModulePermissions(ctx context.Context, perms []module.Permission) error {
	if s == nil || s.repo == nil || len(perms) == 0 {
		return nil
	}
	list := make([]domain.PermissionInfo, 0, len(perms))
	for _, p := range perms {
		modID := "core"
		if parts := strings.SplitN(p.Key, ".", 2); len(parts) == 2 && parts[0] != "" {
			modID = parts[0]
		}
		desc := p.DescriptionKey
		if desc == "" {
			desc = p.LabelKey
		}
		list = append(list, domain.PermissionInfo{
			Key:         p.Key,
			ModuleID:    modID,
			Description: desc,
		})
	}
	return s.repo.UpsertPermissions(ctx, list)
}

// ListRoles returns all RBAC roles and their bound permissions.
func (s *Service) ListRoles(ctx context.Context) ([]domain.Role, error) {
	return s.repo.ListRoles(ctx)
}

// ListPermissions returns all known RBAC permissions.
func (s *Service) ListPermissions(ctx context.Context) ([]domain.PermissionInfo, error) {
	return s.repo.ListPermissions(ctx)
}

// ListUsersWithRoles returns users paired with their assigned role names.
func (s *Service) ListUsersWithRoles(ctx context.Context) ([]domain.UserRoleSummary, error) {
	return s.repo.ListUsersWithRoles(ctx)
}

// GetUserRoles returns assigned role names for userID.
func (s *Service) GetUserRoles(ctx context.Context, userID int64) ([]string, error) {
	return s.repo.GetUserRoles(ctx, userID)
}

// CreateRole validates and creates a custom role, logging an audit event.
func (s *Service) CreateRole(ctx context.Context, actor, name, description string, perms []string) (*domain.Role, error) {
	normName := strings.ToLower(strings.TrimSpace(name))
	if !roleNamePattern.MatchString(normName) {
		return nil, fmt.Errorf("%w: role name must match ^[a-z][a-z0-9_-]{1,31}$", domain.ErrValidation)
	}
	role, err := s.repo.CreateRole(ctx, normName, strings.TrimSpace(description), perms)
	if err != nil {
		s.recordAudit(ctx, actor, "rbac.role_create", normName, "error", err.Error())
		return nil, err
	}
	s.recordAudit(ctx, actor, "rbac.role_create", normName, "ok", strings.Join(role.Permissions, ","))
	s.publishRoleEvent(normName, "created")
	return role, nil
}

// UpdateRolePermissions updates permissions on roleName while enforcing the self-lockout guard.
func (s *Service) UpdateRolePermissions(ctx context.Context, actor, roleName string, perms []string) error {
	normName := strings.ToLower(strings.TrimSpace(roleName))
	if !containsPerm(perms, PermRoleManage) {
		remaining, err := s.repo.CountUsersWithPermission(ctx, PermRoleManage, 0, normName)
		if err != nil {
			return err
		}
		if remaining < 1 {
			s.recordAudit(ctx, actor, "rbac.role_update", normName, "blocked", "self-lockout guard")
			return domain.ErrSelfLockout
		}
	}
	if err := s.repo.SetRolePermissions(ctx, normName, perms); err != nil {
		s.recordAudit(ctx, actor, "rbac.role_update", normName, "error", err.Error())
		return err
	}
	s.recordAudit(ctx, actor, "rbac.role_update", normName, "ok", strings.Join(perms, ","))
	s.publishRoleEvent(normName, "updated")
	return nil
}

// DeleteRole deletes a non-system role while enforcing the self-lockout guard.
func (s *Service) DeleteRole(ctx context.Context, actor, roleName string) error {
	normName := strings.ToLower(strings.TrimSpace(roleName))
	remaining, err := s.repo.CountUsersWithPermission(ctx, PermRoleManage, 0, normName)
	if err != nil {
		return err
	}
	if remaining < 1 {
		s.recordAudit(ctx, actor, "rbac.role_delete", normName, "blocked", "self-lockout guard")
		return domain.ErrSelfLockout
	}
	if err := s.repo.DeleteRole(ctx, normName); err != nil {
		s.recordAudit(ctx, actor, "rbac.role_delete", normName, "error", err.Error())
		return err
	}
	s.recordAudit(ctx, actor, "rbac.role_delete", normName, "ok", "")
	s.publishRoleEvent(normName, "deleted")
	return nil
}

// AssignRole grants roleName to targetUserID.
func (s *Service) AssignRole(ctx context.Context, actor string, targetUserID int64, roleName string) error {
	normName := strings.ToLower(strings.TrimSpace(roleName))
	if err := s.repo.AssignRole(ctx, targetUserID, normName); err != nil {
		s.recordAudit(ctx, actor, "rbac.role_assign", fmt.Sprintf("user:%d:%s", targetUserID, normName), "error", err.Error())
		return err
	}
	s.recordAudit(ctx, actor, "rbac.role_assign", fmt.Sprintf("user:%d:%s", targetUserID, normName), "ok", "")
	s.publishRoleEvent(normName, "assigned")
	return nil
}

// RevokeRole removes roleName from targetUserID while preventing self-lockout or removing the last role.manage holder.
func (s *Service) RevokeRole(ctx context.Context, actor string, actorUserID, targetUserID int64, roleName string) error {
	normName := strings.ToLower(strings.TrimSpace(roleName))
	remaining, err := s.repo.CountUsersWithPermission(ctx, PermRoleManage, targetUserID, normName)
	if err != nil {
		return err
	}
	if remaining < 1 {
		s.recordAudit(ctx, actor, "rbac.role_revoke", fmt.Sprintf("user:%d:%s", targetUserID, normName), "blocked", "self-lockout guard")
		return domain.ErrSelfLockout
	}
	if actorUserID == targetUserID {
		role, err := s.repo.GetRole(ctx, normName)
		if err == nil && containsPerm(role.Permissions, PermRoleManage) {
			// Check whether the acting admin still keeps another role granting role.manage.
			roles, rErr := s.repo.GetUserRoles(ctx, actorUserID)
			if rErr == nil {
				stillHasElsewhere := false
				for _, other := range roles {
					if strings.EqualFold(other, normName) {
						continue
					}
					if otherRole, gErr := s.repo.GetRole(ctx, other); gErr == nil && containsPerm(otherRole.Permissions, PermRoleManage) {
						stillHasElsewhere = true
						break
					}
				}
				if !stillHasElsewhere {
					s.recordAudit(ctx, actor, "rbac.role_revoke", fmt.Sprintf("user:%d:%s", targetUserID, normName), "blocked", "actor self-lockout")
					return domain.ErrSelfLockout
				}
			}
		}
	}
	if err := s.repo.RevokeRole(ctx, targetUserID, normName); err != nil {
		s.recordAudit(ctx, actor, "rbac.role_revoke", fmt.Sprintf("user:%d:%s", targetUserID, normName), "error", err.Error())
		return err
	}
	s.recordAudit(ctx, actor, "rbac.role_revoke", fmt.Sprintf("user:%d:%s", targetUserID, normName), "ok", "")
	s.publishRoleEvent(normName, "revoked")
	return nil
}

// CheckUserDeletionSafe returns ErrSelfLockout if deleting userID would leave no active user with role.manage.
func (s *Service) CheckUserDeletionSafe(ctx context.Context, userID int64) error {
	if !s.isRBACEnabled() || s.repo == nil {
		return nil
	}
	perms, err := s.repo.GetUserPermissions(ctx, userID)
	if err != nil {
		return err
	}
	if !perms[PermRoleManage] {
		return nil
	}
	remaining, err := s.repo.CountUsersWithPermission(ctx, PermRoleManage, userID, "")
	if err != nil {
		return err
	}
	if remaining < 1 {
		return domain.ErrSelfLockout
	}
	return nil
}

func (s *Service) recordAudit(ctx context.Context, actor, action, target, status, detail string) {
	if s.audit == nil {
		return
	}
	_ = s.audit.Record(ctx, &domain.AuditEntry{
		Actor:  actor,
		Action: action,
		Target: target,
		Status: status,
		Detail: detail,
	})
}

func (s *Service) publishRoleEvent(roleName, op string) {
	if s.bus == nil {
		return
	}
	s.bus.Publish(eventbus.Event{
		Topic: "domain",
		Type:  "role.updated",
		Payload: map[string]any{
			"role": roleName,
			"op":   op,
		},
	})
}

func containsPerm(perms []string, target string) bool {
	for _, p := range perms {
		if strings.TrimSpace(p) == target {
			return true
		}
	}
	return false
}
