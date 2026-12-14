package rbac_test

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/eventbus"
	"github.com/simplecms/simplecms/internal/module"
	rbacmod "github.com/simplecms/simplecms/internal/modules/rbac"
	"github.com/simplecms/simplecms/internal/rbac"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func setupRBACTestEnv(t *testing.T) (context.Context, *sqlite.DB, *sqlite.UserRepo, *sqlite.RBACRepo, *sqlite.AuditRepo, *rbac.Service) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("core migrate: %v", err)
	}

	users := sqlite.NewUserRepo(db)
	// Seed an existing pre-migration legacy admin user first to verify upgrade preservation.
	if err := users.Create(ctx, &domain.User{Username: "legacyadmin", PasswordHash: "hash", Role: "admin"}); err != nil {
		t.Fatalf("create legacy admin: %v", err)
	}

	mod := rbacmod.New(rbacmod.Deps{})
	sub, err := fs.Sub(mod.Migrations(), "migrations")
	if err != nil {
		t.Fatalf("sub migrations: %v", err)
	}
	if err := db.MigrateModule(ctx, mod.ID(), sub); err != nil {
		t.Fatalf("migrate rbac: %v", err)
	}

	repo := sqlite.NewRBACRepo(db)
	audit := sqlite.NewAuditRepo(db)
	bus := eventbus.New()
	t.Cleanup(bus.Close)

	svc := rbac.NewService(repo, audit, bus, func() bool { return true })
	return ctx, db, users, repo, audit, svc
}

func TestPermissionMatrixMultiRoleAndMigration(t *testing.T) {
	ctx, _, users, _, _, svc := setupRBACTestEnv(t)

	// 1. Existing legacy admin was preserved with the admin role by migration.
	legacyAdmin, err := users.GetByUsername(ctx, "legacyadmin")
	if err != nil {
		t.Fatalf("get legacyadmin: %v", err)
	}
	if !svc.Can(ctx, legacyAdmin, rbac.PermRoleManage, nil) || !svc.Can(ctx, legacyAdmin, rbac.PermPostPublishDirect, nil) {
		t.Fatalf("expected legacyadmin to have full admin permissions after migration")
	}

	// 2. Permission matrix across reader / author / maintainer / moderator.
	reader := &domain.User{Username: "reader1", PasswordHash: "h", Role: "reader"}
	author := &domain.User{Username: "author1", PasswordHash: "h", Role: "author"}
	maintainer := &domain.User{Username: "maint1", PasswordHash: "h", Role: "maintainer"}
	moderator := &domain.User{Username: "mod1", PasswordHash: "h", Role: "moderator"}
	for _, u := range []*domain.User{reader, author, maintainer, moderator} {
		if err := users.Create(ctx, u); err != nil {
			t.Fatalf("create user %s: %v", u.Username, err)
		}
	}
	_ = svc.AssignRole(ctx, "legacyadmin", reader.ID, rbac.RoleReader)
	_ = svc.AssignRole(ctx, "legacyadmin", author.ID, rbac.RoleAuthor)
	_ = svc.AssignRole(ctx, "legacyadmin", maintainer.ID, rbac.RoleMaintainer)
	_ = svc.AssignRole(ctx, "legacyadmin", moderator.ID, rbac.RoleModerator)

	// Reader cannot create/publish posts or manage roles.
	for _, p := range []string{rbac.PermPostSubmit, rbac.PermPostPublishDirect, rbac.PermProjectSubmit, rbac.PermCommentModerate, rbac.PermRoleManage} {
		if svc.Can(ctx, reader, p, nil) {
			t.Fatalf("reader must not have permission %s", p)
		}
	}

	// Author can submit posts/projects (and edit own resource), cannot publish directly or manage roles.
	if !svc.Can(ctx, author, rbac.PermPostSubmit, &domain.Resource{Type: "post", ID: 1, OwnerID: author.ID}) {
		t.Fatal("author must be allowed to post.submit own post")
	}
	if svc.Can(ctx, author, rbac.PermPostSubmit, &domain.Resource{Type: "post", ID: 2, OwnerID: legacyAdmin.ID}) {
		t.Fatal("author must not edit another user's post via submit")
	}
	if svc.Can(ctx, author, rbac.PermPostPublishDirect, nil) || svc.Can(ctx, author, rbac.PermRoleManage, nil) {
		t.Fatal("author must not have publish_direct or role.manage")
	}

	// Maintainer can direct-publish posts and projects, even across owners.
	if !svc.Can(ctx, maintainer, rbac.PermPostPublishDirect, nil) || !svc.Can(ctx, maintainer, rbac.PermProjectPublishDirect, nil) {
		t.Fatal("maintainer must have publish_direct permissions")
	}
	if !svc.Can(ctx, maintainer, rbac.PermPostSubmit, &domain.Resource{Type: "post", ID: 3, OwnerID: author.ID}) {
		t.Fatal("maintainer with post.publish_direct can manage posts across owners")
	}

	// Moderator can moderate comments, cannot manage users/roles.
	if !svc.Can(ctx, moderator, rbac.PermCommentModerate, nil) {
		t.Fatal("moderator must have comment.moderate")
	}
	if svc.Can(ctx, moderator, rbac.PermUserManage, nil) {
		t.Fatal("moderator must not have user.manage")
	}

	// Multi-role union: give reader the moderator role as well.
	if err := svc.AssignRole(ctx, "legacyadmin", reader.ID, rbac.RoleModerator); err != nil {
		t.Fatalf("assign second role: %v", err)
	}
	if !svc.Can(ctx, reader, rbac.PermCommentModerate, nil) {
		t.Fatal("user with reader+moderator must gain union of permissions")
	}

	// Suspended/banned user must be denied regardless of roles.
	author.Status = "suspended"
	if svc.Can(ctx, author, rbac.PermPostSubmit, nil) {
		t.Fatal("suspended user must be denied by Can")
	}

	// Package-level helper check + disabled RBAC fallback.
	if rbac.Can(ctx, svc, nil, rbac.PermPostSubmit, nil) {
		t.Fatal("nil user must return false")
	}
	disabledSvc := rbac.NewService(nil, nil, nil, func() bool { return false })
	if !disabledSvc.Can(ctx, legacyAdmin, rbac.PermRoleManage, nil) {
		t.Fatal("disabled RBAC must allow active core admin fallback")
	}
}

func TestCustomRolesSelfLockoutAndAuditLog(t *testing.T) {
	ctx, _, users, repo, audit, svc := setupRBACTestEnv(t)

	legacyAdmin, _ := users.GetByUsername(ctx, "legacyadmin")

	// Sync an extra module permission and confirm admin gets it.
	if err := svc.SyncModulePermissions(ctx, []module.Permission{
		{Key: "analytics.read", LabelKey: "perm.analytics_read"},
	}); err != nil {
		t.Fatalf("sync perms: %v", err)
	}
	if !svc.Can(ctx, legacyAdmin, "analytics.read", nil) {
		t.Fatal("expected synced permission to be granted to admin")
	}

	// Self-lockout guard: cannot strip role.manage from admin role when legacyadmin is the only holder.
	if err := svc.UpdateRolePermissions(ctx, "legacyadmin", "admin", []string{rbac.PermPostSubmit}); !errors.Is(err, domain.ErrSelfLockout) {
		t.Fatalf("expected ErrSelfLockout updating admin role without role.manage, got %v", err)
	}
	// Self-lockout guard: cannot revoke admin role from the only admin user.
	if err := svc.RevokeRole(ctx, "legacyadmin", legacyAdmin.ID, legacyAdmin.ID, "admin"); !errors.Is(err, domain.ErrSelfLockout) {
		t.Fatalf("expected ErrSelfLockout revoking last admin role, got %v", err)
	}
	// Self-lockout guard on CheckUserDeletionSafe.
	if err := svc.CheckUserDeletionSafe(ctx, legacyAdmin.ID); !errors.Is(err, domain.ErrSelfLockout) {
		t.Fatalf("expected ErrSelfLockout deleting last admin user, got %v", err)
	}

	// Create custom role with invalid name -> ErrValidation.
	if _, err := svc.CreateRole(ctx, "legacyadmin", "Bad Role!", "desc", []string{rbac.PermPostSubmit}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation on bad role name, got %v", err)
	}

	// Create valid custom role, edit its permissions, delete it.
	custom, err := svc.CreateRole(ctx, "legacyadmin", "reviewer", "Editorial reviewer", []string{rbac.PermPostSubmit, rbac.PermCommentModerate})
	if err != nil {
		t.Fatalf("create custom role: %v", err)
	}
	if custom.Name != "reviewer" || len(custom.Permissions) != 2 {
		t.Fatalf("unexpected custom role: %+v", custom)
	}

	if err := svc.UpdateRolePermissions(ctx, "legacyadmin", "reviewer", []string{rbac.PermPostSubmit, rbac.PermRoleManage}); err != nil {
		t.Fatalf("update custom role: %v", err)
	}
	gotRole, err := repo.GetRole(ctx, "reviewer")
	if err != nil || len(gotRole.Permissions) != 2 {
		t.Fatalf("get updated role failed: %+v err=%v", gotRole, err)
	}

	// Built-in system role cannot be deleted.
	if err := svc.DeleteRole(ctx, "legacyadmin", "reader"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation deleting built-in role, got %v", err)
	}
	if err := svc.DeleteRole(ctx, "legacyadmin", "reviewer"); err != nil {
		t.Fatalf("delete custom role: %v", err)
	}

	// Add a second admin -> now revoking the second admin's role is allowed, while actor self-lockout still triggers if actor tries to drop their own last role.manage role.
	admin2 := &domain.User{Username: "admin2", PasswordHash: "h", Role: "reader"}
	_ = users.Create(ctx, admin2)
	_ = svc.AssignRole(ctx, "legacyadmin", admin2.ID, "admin")
	if err := svc.RevokeRole(ctx, "legacyadmin", legacyAdmin.ID, legacyAdmin.ID, "admin"); !errors.Is(err, domain.ErrSelfLockout) {
		t.Fatalf("expected actor self-lockout when actor drops their own last role.manage role, got %v", err)
	}
	if err := svc.RevokeRole(ctx, "legacyadmin", legacyAdmin.ID, admin2.ID, "admin"); err != nil {
		t.Fatalf("revoking second admin role should succeed: %v", err)
	}

	// Verify audit log entries recorded mutations.
	entries, err := audit.ListRecent(ctx, 20)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected audit entries for RBAC actions, got len=%d err=%v", len(entries), err)
	}

	// Cover listing helpers, bootstrap backfill, duplicate/error paths, and multi-admin self-lockout exception.
	if err := svc.EnsureBootstrapAdminRoles(ctx); err != nil {
		t.Fatalf("bootstrap backfill: %v", err)
	}
	if roles, err := svc.ListRoles(ctx); err != nil || len(roles) < 5 {
		t.Fatalf("list roles failed: len=%d err=%v", len(roles), err)
	}
	if perms, err := svc.ListPermissions(ctx); err != nil || len(perms) < 8 {
		t.Fatalf("list permissions failed: len=%d err=%v", len(perms), err)
	}
	if usersRoles, err := svc.ListUsersWithRoles(ctx); err != nil || len(usersRoles) == 0 {
		t.Fatalf("list users with roles failed: len=%d err=%v", len(usersRoles), err)
	}
	if ur, err := svc.GetUserRoles(ctx, legacyAdmin.ID); err != nil || len(ur) == 0 {
		t.Fatalf("get user roles failed: %v %v", ur, err)
	}
	if err := svc.AssignRole(ctx, "legacyadmin", legacyAdmin.ID, "nonexistent"); err == nil {
		t.Fatal("expected assign unknown role to fail")
	}
	if err := svc.RevokeRole(ctx, "legacyadmin", legacyAdmin.ID, legacyAdmin.ID, "nonexistent"); err == nil {
		t.Fatal("expected revoke unknown role to fail")
	}
	if err := svc.UpdateRolePermissions(ctx, "legacyadmin", "nonexistent", []string{rbac.PermRoleManage}); err == nil {
		t.Fatal("expected update unknown role to fail")
	}
	if err := svc.DeleteRole(ctx, "legacyadmin", "nonexistent"); err == nil {
		t.Fatal("expected delete unknown role to fail")
	}

	// Grant actor a second role with role.manage -> actor can safely revoke admin from self.
	extraAdmin, err := svc.CreateRole(ctx, "legacyadmin", "superop", "Extra ops", []string{rbac.PermRoleManage})
	if err != nil {
		t.Fatalf("create superop: %v", err)
	}
	if err := svc.AssignRole(ctx, "legacyadmin", legacyAdmin.ID, extraAdmin.Name); err != nil {
		t.Fatalf("assign superop: %v", err)
	}
	if err := svc.RevokeRole(ctx, "legacyadmin", legacyAdmin.ID, legacyAdmin.ID, "admin"); err != nil {
		t.Fatalf("actor holding another role.manage role should be allowed to revoke admin: %v", err)
	}
}
