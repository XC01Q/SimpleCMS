package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// UserRepo implements domain.UserRepository backed by SQLite.
type UserRepo struct {
	db *sql.DB
}

// NewUserRepo returns a new UserRepo.
func NewUserRepo(db *DB) *UserRepo {
	return &UserRepo{db: db.SQL()}
}

func (r *UserRepo) Create(ctx context.Context, user *domain.User) error {
	now := time.Now().UTC()
	if user.Role == "" {
		user.Role = "admin"
	}
	user.CreatedAt = now
	user.UpdatedAt = now

	res, err := r.db.ExecContext(ctx, `
INSERT INTO users (username, password_hash, role, created_at, updated_at)
VALUES (?, ?, ?, ?, ?)
`, user.Username, user.PasswordHash, user.Role, formatTime(now), formatTime(now))
	if err != nil {
		return mapSQLiteError(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	user.ID = id
	return nil
}

func (r *UserRepo) GetByUsername(ctx context.Context, username string) (*domain.User, error) {
	return r.scanUser(r.db.QueryRowContext(ctx, `
SELECT id, username, password_hash, role, created_at, updated_at
FROM users WHERE LOWER(username) = LOWER(?)
`, username))
}

func (r *UserRepo) GetByID(ctx context.Context, id int64) (*domain.User, error) {
	return r.scanUser(r.db.QueryRowContext(ctx, `
SELECT id, username, password_hash, role, created_at, updated_at
FROM users WHERE id = ?
`, id))
}

func (r *UserRepo) scanUser(row *sql.Row) (*domain.User, error) {
	var u domain.User
	var createdRaw, updatedRaw any
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &createdRaw, &updatedRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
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
`, passwordHash, formatTime(time.Now().UTC()), id)
	if err != nil {
		return mapSQLiteError(err)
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
		return 0, mapSQLiteError(err)
	}
	return count, nil
}

// SessionRepo implements domain.SessionRepository backed by SQLite.
type SessionRepo struct {
	db *sql.DB
}

// NewSessionRepo returns a new SessionRepo.
func NewSessionRepo(db *DB) *SessionRepo {
	return &SessionRepo{db: db.SQL()}
}

func (r *SessionRepo) Create(ctx context.Context, s *domain.Session) error {
	now := time.Now().UTC()
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO sessions (id, user_id, csrf_token, expires_at, created_at)
VALUES (?, ?, ?, ?, ?)
`, s.ID, s.UserID, s.CSRFToken, formatTime(s.ExpiresAt), formatTime(s.CreatedAt))
	return mapSQLiteError(err)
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
		return nil, mapSQLiteError(err)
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
	return mapSQLiteError(err)
}

func (r *SessionRepo) DeleteExpired(ctx context.Context) (int64, error) {
	res, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= ?", formatTime(time.Now().UTC()))
	if err != nil {
		return 0, mapSQLiteError(err)
	}
	return res.RowsAffected()
}
