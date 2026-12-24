package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// UserRepo implements domain.UserRepository backed by a dialect-aware *DB.
type UserRepo struct {
	db        *DB
	mu        sync.RWMutex
	epoch     int64
	hasStatus bool
	checked   bool
}

// NewUserRepo returns a new UserRepo.
func NewUserRepo(db *DB) *UserRepo {
	return &UserRepo{db: db, epoch: -1}
}

func (r *UserRepo) hasStatusCol(ctx context.Context) bool {
	curEpoch := int64(0)
	if r.db != nil {
		curEpoch = r.db.SchemaEpoch()
	}
	r.mu.RLock()
	if r.checked && r.epoch == curEpoch {
		v := r.hasStatus
		r.mu.RUnlock()
		return v
	}
	r.mu.RUnlock()

	colNames, err := r.db.TableColumns(ctx, "users")
	if err != nil {
		return false
	}

	found := false
	for _, name := range colNames {
		if name == "status" {
			found = true
			break
		}
	}
	r.mu.Lock()
	if curEpoch >= r.epoch {
		r.epoch = curEpoch
		r.hasStatus = found
		r.checked = true
	}
	r.mu.Unlock()
	return found
}

func (r *UserRepo) Create(ctx context.Context, user *domain.User) error {
	now := time.Now().UTC()
	if user.Role == "" {
		user.Role = "admin"
	}
	user.CreatedAt = now
	user.UpdatedAt = now

	id, err := r.db.InsertReturningID(ctx, `
INSERT INTO users (username, password_hash, role, created_at, updated_at)
VALUES (?, ?, ?, ?, ?)
`, user.Username, user.PasswordHash, user.Role, r.db.FormatTime(now), r.db.FormatTime(now))
	if err != nil {
		return mapDBError(err)
	}
	user.ID = id
	return nil
}

func (r *UserRepo) GetByUsername(ctx context.Context, username string) (*domain.User, error) {
	if r.hasStatusCol(ctx) {
		return r.scanUserWithStatus(r.db.QueryRowContext(ctx, `
SELECT id, username, password_hash, role, COALESCE(status, 'active'), created_at, updated_at
FROM users WHERE LOWER(username) = LOWER(?)
`, username))
	}
	return r.scanUser(r.db.QueryRowContext(ctx, `
SELECT id, username, password_hash, role, created_at, updated_at
FROM users WHERE LOWER(username) = LOWER(?)
`, username))
}

func (r *UserRepo) GetByID(ctx context.Context, id int64) (*domain.User, error) {
	if r.hasStatusCol(ctx) {
		return r.scanUserWithStatus(r.db.QueryRowContext(ctx, `
SELECT id, username, password_hash, role, COALESCE(status, 'active'), created_at, updated_at
FROM users WHERE id = ?
`, id))
	}
	return r.scanUser(r.db.QueryRowContext(ctx, `
SELECT id, username, password_hash, role, created_at, updated_at
FROM users WHERE id = ?
`, id))
}

func (r *UserRepo) scanUserWithStatus(row *sql.Row) (*domain.User, error) {
	var u domain.User
	var createdRaw, updatedRaw any
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Status, &createdRaw, &updatedRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(err)
	}
	if u.Status == "" {
		u.Status = domain.UserStatusActive
	}
	if u.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	if u.UpdatedAt, err = parseTime(updatedRaw); err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepo) scanUser(row *sql.Row) (*domain.User, error) {
	var u domain.User
	var createdRaw, updatedRaw any
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &createdRaw, &updatedRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(err)
	}
	u.Status = domain.UserStatusActive
	if u.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	if u.UpdatedAt, err = parseTime(updatedRaw); err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *UserRepo) UpdatePassword(ctx context.Context, id int64, passwordHash string) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?
`, passwordHash, r.db.FormatTime(time.Now().UTC()), id)
	if err != nil {
		return mapDBError(err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *UserRepo) Count(ctx context.Context) (int64, error) {
	var count int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count); err != nil {
		return 0, mapDBError(err)
	}
	return count, nil
}

// SessionRepo implements domain.SessionRepository backed by a dialect-aware *DB.
type SessionRepo struct {
	db *DB
}

// NewSessionRepo returns a new SessionRepo.
func NewSessionRepo(db *DB) *SessionRepo {
	return &SessionRepo{db: db}
}

func (r *SessionRepo) Create(ctx context.Context, s *domain.Session) error {
	now := time.Now().UTC()
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO sessions (id, user_id, csrf_token, expires_at, created_at)
VALUES (?, ?, ?, ?, ?)
`, s.ID, s.UserID, s.CSRFToken, r.db.FormatTime(s.ExpiresAt), r.db.FormatTime(s.CreatedAt))
	return mapDBError(err)
}

func (r *SessionRepo) Get(ctx context.Context, id string) (*domain.Session, error) {
	var s domain.Session
	var expRaw, createdRaw any
	err := r.db.QueryRowContext(ctx, `
SELECT id, user_id, csrf_token, expires_at, created_at
FROM sessions WHERE id = ?
`, id).Scan(&s.ID, &s.UserID, &s.CSRFToken, &expRaw, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(err)
	}
	if s.ExpiresAt, err = parseTime(expRaw); err != nil {
		return nil, err
	}
	if s.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *SessionRepo) Delete(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE id = ?", id)
	return mapDBError(err)
}

func (r *SessionRepo) DeleteByUserID(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ?", userID)
	return mapDBError(err)
}

// DeleteByUserIDExcept revokes all sessions for userID except keepSessionID.
func (r *SessionRepo) DeleteByUserIDExcept(ctx context.Context, userID int64, keepSessionID string) error {
	if strings.TrimSpace(keepSessionID) == "" {
		return r.DeleteByUserID(ctx, userID)
	}
	_, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND id <> ?", userID, keepSessionID)
	return mapDBError(err)
}

func (r *SessionRepo) DeleteExpired(ctx context.Context) (int64, error) {
	res, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", r.db.FormatTime(time.Now().UTC()))
	if err != nil {
		return 0, mapDBError(err)
	}
	return res.RowsAffected()
}

// CountActive returns the number of sessions expiring strictly after now.
func (r *SessionRepo) CountActive(ctx context.Context, now time.Time) (int64, error) {
	var count int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions WHERE expires_at > ?", r.db.FormatTime(now)).Scan(&count); err != nil {
		return 0, mapDBError(err)
	}
	return count, nil
}

// CountActiveByUser returns the number of sessions for userID expiring strictly after now.
func (r *SessionRepo) CountActiveByUser(ctx context.Context, userID int64, now time.Time) (int64, error) {
	var count int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sessions WHERE user_id = ? AND expires_at > ?", userID, r.db.FormatTime(now)).Scan(&count); err != nil {
		return 0, mapDBError(err)
	}
	return count, nil
}
