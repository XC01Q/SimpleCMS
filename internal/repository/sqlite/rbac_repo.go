package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// RBACRepo implements domain.RBACRepository backed by SQL.
type RBACRepo struct {
	db        *DB
	mu        sync.RWMutex
	epoch     int64
	hasStatus bool
}

// NewRBACRepo returns a new RBACRepo.
func NewRBACRepo(db *DB) *RBACRepo {
	return &RBACRepo{db: db, epoch: -1}
}

func (r *RBACRepo) hasUsersStatusCol(ctx context.Context) bool {
	curEpoch := int64(0)
	if r.db != nil {
		curEpoch = r.db.SchemaEpoch()
	}
	r.mu.RLock()
	if r.epoch == curEpoch {
		val := r.hasStatus
		r.mu.RUnlock()
		return val
	}
	r.mu.RUnlock()

	cols, err := r.db.TableColumns(ctx, "users")
	if err != nil {
		return false
	}
	found := false
	for _, name := range cols {
		if strings.EqualFold(name, "status") {
			found = true
			break
		}
	}
	r.mu.Lock()
	if curEpoch >= r.epoch {
		r.epoch = curEpoch
		r.hasStatus = found
	}
	r.mu.Unlock()
	return found
}

// EnsureBootstrapAdminRoles assigns the built-in admin role to any existing legacy admin user
// who does not yet have an entry in user_roles.
func (r *RBACRepo) EnsureBootstrapAdminRoles(ctx context.Context) error {
	d := r.db.Dialect()
	query := d.InsertIgnorePrefix() + ` user_roles (user_id, role_id)
SELECT u.id, r.id
FROM users u
JOIN roles r ON r.name = 'admin'
WHERE u.role = 'admin'
  AND NOT EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = u.id) ` + d.InsertIgnoreSuffix()
	_, err := r.db.ExecContext(ctx, query)
	return mapSQLiteError(err)
}

// UpsertPermissions registers permissions and grants any newly added permission to the admin role.
func (r *RBACRepo) UpsertPermissions(ctx context.Context, perms []domain.PermissionInfo) error {
	if len(perms) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	d := r.db.Dialect()
	insertPermQuery := d.InsertIgnorePrefix() + ` permissions ("key", module_id, description) VALUES (?, ?, ?) ` + d.InsertIgnoreSuffix()
	grantAdminQuery := d.InsertIgnorePrefix() + ` role_permissions (role_id, permission_key) SELECT id, ? FROM roles WHERE name = 'admin' ` + d.InsertIgnoreSuffix()

	for _, p := range perms {
		key := strings.TrimSpace(p.Key)
		if key == "" {
			continue
		}
		modID := strings.TrimSpace(p.ModuleID)
		if modID == "" {
			modID = "core"
		}
		if _, err := tx.ExecContext(ctx, insertPermQuery, key, modID, p.Description); err != nil {
			return mapSQLiteError(err)
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE permissions
SET module_id = CASE WHEN ? <> '' THEN ? ELSE module_id END,
    description = CASE WHEN ? <> '' THEN ? ELSE description END
WHERE "key" = ?
`, modID, modID, p.Description, p.Description, key); err != nil {
			return mapSQLiteError(err)
		}
		if _, err := tx.ExecContext(ctx, grantAdminQuery, key); err != nil {
			return mapSQLiteError(err)
		}
	}
	return tx.Commit()
}

// ListPermissions returns all known RBAC permissions ordered by module and key.
func (r *RBACRepo) ListPermissions(ctx context.Context) ([]domain.PermissionInfo, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT "key", module_id, description
FROM permissions
ORDER BY module_id ASC, "key" ASC
`)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.PermissionInfo
	for rows.Next() {
		var p domain.PermissionInfo
		if err := rows.Scan(&p.Key, &p.ModuleID, &p.Description); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListRoles returns all roles with their assigned permission keys.
func (r *RBACRepo) ListRoles(ctx context.Context) ([]domain.Role, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, name, description, is_system, created_at
FROM roles
ORDER BY is_system DESC, name ASC
`)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var roles []domain.Role
	roleIndex := make(map[int64]int)
	for rows.Next() {
		var role domain.Role
		var isSys int
		var createdRaw any
		if err := rows.Scan(&role.ID, &role.Name, &role.Description, &isSys, &createdRaw); err != nil {
			return nil, err
		}
		role.IsSystem = isSys == 1
		if role.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		roleIndex[role.ID] = len(roles)
		roles = append(roles, role)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	prows, err := r.db.QueryContext(ctx, `
SELECT role_id, permission_key
FROM role_permissions
ORDER BY permission_key ASC
`)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer prows.Close()

	for prows.Next() {
		var rid int64
		var pkey string
		if err := prows.Scan(&rid, &pkey); err != nil {
			return nil, err
		}
		if idx, ok := roleIndex[rid]; ok {
			roles[idx].Permissions = append(roles[idx].Permissions, pkey)
		}
	}
	return roles, prows.Err()
}

// GetRole returns a single role by name along with its granted permissions.
func (r *RBACRepo) GetRole(ctx context.Context, name string) (*domain.Role, error) {
	var role domain.Role
	var isSys int
	var createdRaw any
	err := r.db.QueryRowContext(ctx, `
SELECT id, name, description, is_system, created_at
FROM roles
WHERE LOWER(name) = LOWER(?)
`, name).Scan(&role.ID, &role.Name, &role.Description, &isSys, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	role.IsSystem = isSys == 1
	if role.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}

	prows, err := r.db.QueryContext(ctx, `
SELECT permission_key FROM role_permissions WHERE role_id = ? ORDER BY permission_key ASC
`, role.ID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer prows.Close()
	for prows.Next() {
		var pk string
		if err := prows.Scan(&pk); err != nil {
			return nil, err
		}
		role.Permissions = append(role.Permissions, pk)
	}
	if err := prows.Err(); err != nil {
		return nil, err
	}
	return &role, nil
}

// CreateRole inserts a new custom role and binds initial permission keys.
func (r *RBACRepo) CreateRole(ctx context.Context, name, description string, perms []string) (*domain.Role, error) {
	now := time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	rid, err := tx.InsertReturningID(ctx, `
INSERT INTO roles (name, description, is_system, created_at)
VALUES (?, ?, 0, ?)
`, name, description, r.db.FormatTime(now))
	if err != nil {
		return nil, mapSQLiteError(err)
	}

	uniquePerms := normalizePermSlice(perms)
	for _, pk := range uniquePerms {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO role_permissions (role_id, permission_key) VALUES (?, ?)
`, rid, pk); err != nil {
			return nil, mapSQLiteError(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &domain.Role{
		ID:          rid,
		Name:        name,
		Description: description,
		IsSystem:    false,
		Permissions: uniquePerms,
		CreatedAt:   now,
	}, nil
}

// SetRolePermissions replaces the permission set bound to roleName.
func (r *RBACRepo) SetRolePermissions(ctx context.Context, roleName string, perms []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var rid int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM roles WHERE LOWER(name) = LOWER(?)`, roleName).Scan(&rid); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		return mapSQLiteError(err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM role_permissions WHERE role_id = ?`, rid); err != nil {
		return mapSQLiteError(err)
	}
	for _, pk := range normalizePermSlice(perms) {
		if _, err := tx.ExecContext(ctx, `
INSERT INTO role_permissions (role_id, permission_key) VALUES (?, ?)
`, rid, pk); err != nil {
			return mapSQLiteError(err)
		}
	}
	return tx.Commit()
}

// DeleteRole removes a non-system role.
func (r *RBACRepo) DeleteRole(ctx context.Context, roleName string) error {
	var isSys int
	err := r.db.QueryRowContext(ctx, `SELECT is_system FROM roles WHERE LOWER(name) = LOWER(?)`, roleName).Scan(&isSys)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return mapSQLiteError(err)
	}
	if isSys == 1 {
		return fmt.Errorf("%w: system role cannot be deleted", domain.ErrValidation)
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM roles WHERE LOWER(name) = LOWER(?) AND is_system = 0`, roleName)
	if err != nil {
		return mapSQLiteError(err)
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// GetUserRoles returns the sorted list of role names assigned to userID.
func (r *RBACRepo) GetUserRoles(ctx context.Context, userID int64) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT r.name
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE ur.user_id = ?
ORDER BY r.name ASC
`, userID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// GetUserPermissions computes the effective permission set granted to userID across all roles.
func (r *RBACRepo) GetUserPermissions(ctx context.Context, userID int64) (map[string]bool, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT DISTINCT rp.permission_key
FROM user_roles ur
JOIN role_permissions rp ON rp.role_id = ur.role_id
WHERE ur.user_id = ?
`, userID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	perms := make(map[string]bool)
	for rows.Next() {
		var pk string
		if err := rows.Scan(&pk); err != nil {
			return nil, err
		}
		perms[pk] = true
	}
	return perms, rows.Err()
}

// ListUsersWithRoles lists all users alongside their assigned roles for admin management.
func (r *RBACRepo) ListUsersWithRoles(ctx context.Context) ([]domain.UserRoleSummary, error) {
	query := `SELECT id, username, 'active' AS status FROM users ORDER BY id ASC`
	if r.hasUsersStatusCol(ctx) {
		query = `SELECT id, username, status FROM users ORDER BY id ASC`
	}
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var list []domain.UserRoleSummary
	byID := make(map[int64]int)
	for rows.Next() {
		var u domain.UserRoleSummary
		if err := rows.Scan(&u.UserID, &u.Username, &u.Status); err != nil {
			return nil, err
		}
		byID[u.UserID] = len(list)
		list = append(list, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rrows, err := r.db.QueryContext(ctx, `
SELECT ur.user_id, r.name
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
ORDER BY r.name ASC
`)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rrows.Close()

	for rrows.Next() {
		var uid int64
		var rname string
		if err := rrows.Scan(&uid, &rname); err != nil {
			return nil, err
		}
		if idx, ok := byID[uid]; ok {
			list[idx].Roles = append(list[idx].Roles, rname)
		}
	}
	return list, rrows.Err()
}

// AssignRole grants roleName to userID (idempotent).
func (r *RBACRepo) AssignRole(ctx context.Context, userID int64, roleName string) error {
	var rid int64
	if err := r.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE LOWER(name) = LOWER(?)`, roleName).Scan(&rid); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		return mapSQLiteError(err)
	}
	d := r.db.Dialect()
	query := d.InsertIgnorePrefix() + ` user_roles (user_id, role_id) VALUES (?, ?) ` + d.InsertIgnoreSuffix()
	_, err := r.db.ExecContext(ctx, query, userID, rid)
	return mapSQLiteError(err)
}

// RevokeRole removes roleName from userID.
func (r *RBACRepo) RevokeRole(ctx context.Context, userID int64, roleName string) error {
	res, err := r.db.ExecContext(ctx, `
DELETE FROM user_roles
WHERE user_id = ?
  AND role_id = (SELECT id FROM roles WHERE LOWER(name) = LOWER(?))
`, userID, roleName)
	if err != nil {
		return mapSQLiteError(err)
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// CountUsersWithPermission counts distinct active users holding perm, optionally excluding a specific (userID, roleName) pair or an entire role.
func (r *RBACRepo) CountUsersWithPermission(ctx context.Context, perm string, excludeUserID int64, excludeRoleName string) (int, error) {
	statusJoin := ""
	statusFilter := ""
	if r.hasUsersStatusCol(ctx) {
		statusJoin = "JOIN users u ON u.id = ur.user_id"
		statusFilter = "AND u.status = 'active'"
	}

	var count int
	var query string
	var args []any

	switch {
	case excludeRoleName != "" && excludeUserID > 0:
		// Simulate revoking excludeRoleName from excludeUserID only.
		query = fmt.Sprintf(`
SELECT COUNT(DISTINCT ur.user_id)
FROM user_roles ur
%s
JOIN roles r ON r.id = ur.role_id
JOIN role_permissions rp ON rp.role_id = r.id
WHERE rp.permission_key = ?
  %s
  AND NOT (ur.user_id = ? AND LOWER(r.name) = LOWER(?))
`, statusJoin, statusFilter)
		args = []any{perm, excludeUserID, excludeRoleName}
	case excludeRoleName != "":
		// Simulate removing perm from excludeRoleName (or deleting excludeRoleName) across all users.
		query = fmt.Sprintf(`
SELECT COUNT(DISTINCT ur.user_id)
FROM user_roles ur
%s
JOIN roles r ON r.id = ur.role_id
JOIN role_permissions rp ON rp.role_id = r.id
WHERE rp.permission_key = ?
  %s
  AND LOWER(r.name) <> LOWER(?)
`, statusJoin, statusFilter)
		args = []any{perm, excludeRoleName}
	case excludeUserID > 0:
		// Simulate deleting excludeUserID completely.
		query = fmt.Sprintf(`
SELECT COUNT(DISTINCT ur.user_id)
FROM user_roles ur
%s
JOIN role_permissions rp ON rp.role_id = ur.role_id
WHERE rp.permission_key = ?
  %s
  AND ur.user_id <> ?
`, statusJoin, statusFilter)
		args = []any{perm, excludeUserID}
	default:
		query = fmt.Sprintf(`
SELECT COUNT(DISTINCT ur.user_id)
FROM user_roles ur
%s
JOIN role_permissions rp ON rp.role_id = ur.role_id
WHERE rp.permission_key = ?
  %s
`, statusJoin, statusFilter)
		args = []any{perm}
	}

	if err := r.db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		return 0, mapSQLiteError(err)
	}
	return count, nil
}

func normalizePermSlice(perms []string) []string {
	seen := make(map[string]struct{}, len(perms))
	var out []string
	for _, p := range perms {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; !ok {
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}
