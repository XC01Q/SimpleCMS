package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// AccountsRepo implements domain.AccountsRepository backed by SQLite.
type AccountsRepo struct {
	db *sql.DB
}

// NewAccountsRepo constructs an AccountsRepo.
func NewAccountsRepo(db *DB) *AccountsRepo {
	return &AccountsRepo{db: db.SQL()}
}

func (r *AccountsRepo) CreateAccount(ctx context.Context, user *domain.User) error {
	now := time.Now().UTC()
	if user.Role == "" {
		user.Role = "reader"
	}
	if user.Status == "" {
		user.Status = domain.UserStatusActive
	}
	if user.Lang == "" {
		user.Lang = "en"
	}
	user.CreatedAt = now
	user.UpdatedAt = now
	pubFlag := 0
	if user.PublicProfile {
		pubFlag = 1
	}

	res, err := r.db.ExecContext(ctx, `
INSERT INTO users (
	username, display_name, email_enc, email_hash, password_hash, role,
	avatar_id, bio, lang, theme, status, public_profile, last_seen_at, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`,
		user.Username, user.DisplayName, user.EmailEnc, user.EmailHash, user.PasswordHash, user.Role,
		user.AvatarID, user.Bio, user.Lang, user.Theme, user.Status, pubFlag,
		formatNullTime(user.LastSeenAt), formatTime(now), formatTime(now),
	)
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

func (r *AccountsRepo) GetUserByID(ctx context.Context, id int64) (*domain.User, error) {
	return r.scanExtendedUser(r.db.QueryRowContext(ctx, `
SELECT id, username, display_name, email_enc, email_hash, password_hash, role,
       avatar_id, bio, lang, theme, status, public_profile, last_seen_at, created_at, updated_at
FROM users WHERE id = ?
`, id))
}

func (r *AccountsRepo) GetUserByUsernameNoCase(ctx context.Context, username string) (*domain.User, error) {
	return r.scanExtendedUser(r.db.QueryRowContext(ctx, `
SELECT id, username, display_name, email_enc, email_hash, password_hash, role,
       avatar_id, bio, lang, theme, status, public_profile, last_seen_at, created_at, updated_at
FROM users WHERE LOWER(username) = LOWER(?)
`, strings.TrimSpace(username)))
}

func (r *AccountsRepo) GetUserByEmailHash(ctx context.Context, emailHash string) (*domain.User, error) {
	if strings.TrimSpace(emailHash) == "" {
		return nil, domain.ErrNotFound
	}
	return r.scanExtendedUser(r.db.QueryRowContext(ctx, `
SELECT id, username, display_name, email_enc, email_hash, password_hash, role,
       avatar_id, bio, lang, theme, status, public_profile, last_seen_at, created_at, updated_at
FROM users WHERE email_hash = ?
`, emailHash))
}

func (r *AccountsRepo) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, username, display_name, email_enc, email_hash, password_hash, role,
       avatar_id, bio, lang, theme, status, public_profile, last_seen_at, created_at, updated_at
FROM users ORDER BY id ASC
`)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.User
	for rows.Next() {
		u, err := scanExtendedUserRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (r *AccountsRepo) scanExtendedUser(row *sql.Row) (*domain.User, error) {
	var u domain.User
	var pubInt int
	var lastSeenRaw, createdRaw, updatedRaw any
	err := row.Scan(
		&u.ID, &u.Username, &u.DisplayName, &u.EmailEnc, &u.EmailHash, &u.PasswordHash, &u.Role,
		&u.AvatarID, &u.Bio, &u.Lang, &u.Theme, &u.Status, &pubInt, &lastSeenRaw, &createdRaw, &updatedRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	u.PublicProfile = pubInt == 1
	if u.LastSeenAt, err = parseNullTime(lastSeenRaw); err != nil {
		return nil, err
	}
	if u.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	if u.UpdatedAt, err = parseTime(updatedRaw); err != nil {
		return nil, err
	}
	return &u, nil
}

func scanExtendedUserRows(rows *sql.Rows) (domain.User, error) {
	var u domain.User
	var pubInt int
	var lastSeenRaw, createdRaw, updatedRaw any
	err := rows.Scan(
		&u.ID, &u.Username, &u.DisplayName, &u.EmailEnc, &u.EmailHash, &u.PasswordHash, &u.Role,
		&u.AvatarID, &u.Bio, &u.Lang, &u.Theme, &u.Status, &pubInt, &lastSeenRaw, &createdRaw, &updatedRaw,
	)
	if err != nil {
		return domain.User{}, mapSQLiteError(err)
	}
	u.PublicProfile = pubInt == 1
	if u.LastSeenAt, err = parseNullTime(lastSeenRaw); err != nil {
		return domain.User{}, err
	}
	if u.CreatedAt, err = parseTime(createdRaw); err != nil {
		return domain.User{}, err
	}
	if u.UpdatedAt, err = parseTime(updatedRaw); err != nil {
		return domain.User{}, err
	}
	return u, nil
}

func (r *AccountsRepo) UpdateProfile(ctx context.Context, userID int64, displayName, bio, lang, theme, avatarID string) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE users
SET display_name = ?, bio = ?, lang = ?, theme = ?, avatar_id = ?, updated_at = ?
WHERE id = ?
`, displayName, bio, lang, theme, avatarID, formatTime(time.Now().UTC()), userID)
	if err != nil {
		return mapSQLiteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *AccountsRepo) UpdatePrivacy(ctx context.Context, userID int64, publicProfile bool) error {
	flag := 0
	if publicProfile {
		flag = 1
	}
	res, err := r.db.ExecContext(ctx, `
UPDATE users SET public_profile = ?, updated_at = ? WHERE id = ?
`, flag, formatTime(time.Now().UTC()), userID)
	if err != nil {
		return mapSQLiteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *AccountsRepo) UpdateStatus(ctx context.Context, userID int64, status string) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE users SET status = ?, updated_at = ? WHERE id = ?
`, status, formatTime(time.Now().UTC()), userID)
	if err != nil {
		return mapSQLiteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *AccountsRepo) UpdatePasswordHash(ctx context.Context, userID int64, passwordHash string) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?
`, passwordHash, formatTime(time.Now().UTC()), userID)
	if err != nil {
		return mapSQLiteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *AccountsRepo) TouchLastSeenHour(ctx context.Context, userID int64, roundedHour time.Time) error {
	_, err := r.db.ExecContext(ctx, `
UPDATE users SET last_seen_at = ? WHERE id = ?
`, formatTime(roundedHour.UTC().Truncate(time.Hour)), userID)
	return mapSQLiteError(err)
}

func (r *AccountsRepo) CreateUserSession(ctx context.Context, s *domain.UserSession) error {
	now := time.Now().UTC()
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO user_sessions (id, user_id, csrf_token, device_label, last_seen_at, expires_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
`, s.ID, s.UserID, s.CSRFToken, s.DeviceLabel, formatNullTime(s.LastSeenAt), formatTime(s.ExpiresAt), formatTime(s.CreatedAt))
	return mapSQLiteError(err)
}

func (r *AccountsRepo) GetUserSession(ctx context.Context, id string) (*domain.UserSession, error) {
	var s domain.UserSession
	var lastSeenRaw, expRaw, createdRaw any
	err := r.db.QueryRowContext(ctx, `
SELECT id, user_id, csrf_token, device_label, last_seen_at, expires_at, created_at
FROM user_sessions WHERE id = ?
`, id).Scan(&s.ID, &s.UserID, &s.CSRFToken, &s.DeviceLabel, &lastSeenRaw, &expRaw, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if s.LastSeenAt, err = parseNullTime(lastSeenRaw); err != nil {
		return nil, err
	}
	if s.ExpiresAt, err = parseTime(expRaw); err != nil {
		return nil, err
	}
	if s.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *AccountsRepo) TouchUserSessionHour(ctx context.Context, id string, roundedHour time.Time) error {
	_, err := r.db.ExecContext(ctx, `
UPDATE user_sessions SET last_seen_at = ? WHERE id = ?
`, formatTime(roundedHour.UTC().Truncate(time.Hour)), id)
	return mapSQLiteError(err)
}

func (r *AccountsRepo) ListUserSessions(ctx context.Context, userID int64) ([]domain.UserSession, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, user_id, csrf_token, device_label, last_seen_at, expires_at, created_at
FROM user_sessions WHERE user_id = ? AND expires_at > ? ORDER BY created_at DESC
`, userID, formatTime(time.Now().UTC()))
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.UserSession
	for rows.Next() {
		var s domain.UserSession
		var lastSeenRaw, expRaw, createdRaw any
		if err := rows.Scan(&s.ID, &s.UserID, &s.CSRFToken, &s.DeviceLabel, &lastSeenRaw, &expRaw, &createdRaw); err != nil {
			return nil, err
		}
		if s.LastSeenAt, err = parseNullTime(lastSeenRaw); err != nil {
			return nil, err
		}
		if s.ExpiresAt, err = parseTime(expRaw); err != nil {
			return nil, err
		}
		if s.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *AccountsRepo) DeleteUserSession(ctx context.Context, userID int64, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM user_sessions WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return mapSQLiteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *AccountsRepo) DeleteOtherUserSessions(ctx context.Context, userID int64, keepID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM user_sessions WHERE user_id = ? AND id <> ?`, userID, keepID)
	return mapSQLiteError(err)
}

func (r *AccountsRepo) DeleteAllUserSessions(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM user_sessions WHERE user_id = ?`, userID)
	return mapSQLiteError(err)
}

func (r *AccountsRepo) DeleteExpiredUserSessionsAndInvites(ctx context.Context) (int64, error) {
	nowStr := formatTime(time.Now().UTC())
	res1, err := r.db.ExecContext(ctx, `DELETE FROM user_sessions WHERE expires_at <= ?`, nowStr)
	if err != nil {
		return 0, mapSQLiteError(err)
	}
	n1, _ := res1.RowsAffected()

	res2, err := r.db.ExecContext(ctx, `DELETE FROM user_invites WHERE used_at IS NULL AND expires_at <= ?`, nowStr)
	if err != nil {
		return n1, mapSQLiteError(err)
	}
	n2, _ := res2.RowsAffected()
	return n1 + n2, nil
}

func (r *AccountsRepo) CreateInvite(ctx context.Context, inv *domain.Invite) error {
	now := time.Now().UTC()
	if inv.CreatedAt.IsZero() {
		inv.CreatedAt = now
	}
	res, err := r.db.ExecContext(ctx, `
INSERT INTO user_invites (code_hash, code_prefix, role_name, created_by, expires_at, created_at)
VALUES (?, ?, ?, ?, ?, ?)
`, inv.CodeHash, inv.CodePrefix, inv.RoleName, inv.CreatedBy, formatTime(inv.ExpiresAt), formatTime(inv.CreatedAt))
	if err != nil {
		return mapSQLiteError(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	inv.ID = id
	return nil
}

func (r *AccountsRepo) GetInviteByHash(ctx context.Context, codeHash string) (*domain.Invite, error) {
	var inv domain.Invite
	var usedBy sql.NullInt64
	var usedAtRaw, expRaw, createdRaw any
	err := r.db.QueryRowContext(ctx, `
SELECT id, code_hash, code_prefix, role_name, created_by, used_by, used_at, expires_at, created_at
FROM user_invites WHERE code_hash = ?
`, codeHash).Scan(&inv.ID, &inv.CodeHash, &inv.CodePrefix, &inv.RoleName, &inv.CreatedBy, &usedBy, &usedAtRaw, &expRaw, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if usedBy.Valid {
		v := usedBy.Int64
		inv.UsedBy = &v
	}
	if inv.UsedAt, err = parseNullTime(usedAtRaw); err != nil {
		return nil, err
	}
	if inv.ExpiresAt, err = parseTime(expRaw); err != nil {
		return nil, err
	}
	if inv.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	return &inv, nil
}

func (r *AccountsRepo) ListInvites(ctx context.Context) ([]domain.Invite, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, code_hash, code_prefix, role_name, created_by, used_by, used_at, expires_at, created_at
FROM user_invites ORDER BY created_at DESC LIMIT 100
`)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.Invite
	for rows.Next() {
		var inv domain.Invite
		var usedBy sql.NullInt64
		var usedAtRaw, expRaw, createdRaw any
		if err := rows.Scan(&inv.ID, &inv.CodeHash, &inv.CodePrefix, &inv.RoleName, &inv.CreatedBy, &usedBy, &usedAtRaw, &expRaw, &createdRaw); err != nil {
			return nil, err
		}
		if usedBy.Valid {
			v := usedBy.Int64
			inv.UsedBy = &v
		}
		if inv.UsedAt, err = parseNullTime(usedAtRaw); err != nil {
			return nil, err
		}
		if inv.ExpiresAt, err = parseTime(expRaw); err != nil {
			return nil, err
		}
		if inv.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

func (r *AccountsRepo) DeleteInvite(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM user_invites WHERE id = ?`, id)
	if err != nil {
		return mapSQLiteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *AccountsRepo) ConsumeInviteByHash(ctx context.Context, codeHash string, usedByUserID int64) (*domain.Invite, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer rollbackTx(tx)

	var inv domain.Invite
	var expRaw, createdRaw any
	err = tx.QueryRowContext(ctx, `
SELECT id, code_hash, code_prefix, role_name, created_by, expires_at, created_at
FROM user_invites
WHERE code_hash = ? AND used_at IS NULL
`, codeHash).Scan(&inv.ID, &inv.CodeHash, &inv.CodePrefix, &inv.RoleName, &inv.CreatedBy, &expRaw, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if inv.ExpiresAt, err = parseTime(expRaw); err != nil {
		return nil, err
	}
	if inv.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if now.After(inv.ExpiresAt) {
		return nil, fmt.Errorf("%w: invite code expired", domain.ErrValidation)
	}

	res, err := tx.ExecContext(ctx, `
UPDATE user_invites SET used_by = ?, used_at = ?
WHERE id = ? AND used_at IS NULL
`, usedByUserID, formatTime(now), inv.ID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, domain.ErrConflict
	}
	inv.UsedBy = &usedByUserID
	inv.UsedAt = &now

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &inv, nil
}

func (r *AccountsRepo) ReplaceRecoveryCodes(ctx context.Context, userID int64, codeHashes []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackTx(tx)

	if _, err := tx.ExecContext(ctx, `DELETE FROM user_recovery_codes WHERE user_id = ?`, userID); err != nil {
		return mapSQLiteError(err)
	}
	nowStr := formatTime(time.Now().UTC())
	for _, ch := range codeHashes {
		if ch == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO user_recovery_codes (user_id, code_hash, created_at) VALUES (?, ?, ?)
`, userID, ch, nowStr); err != nil {
			return mapSQLiteError(err)
		}
	}
	return tx.Commit()
}

func (r *AccountsRepo) ConsumeRecoveryCode(ctx context.Context, userID int64, codeHash string) (bool, error) {
	nowStr := formatTime(time.Now().UTC())
	res, err := r.db.ExecContext(ctx, `
UPDATE user_recovery_codes
SET used_at = ?
WHERE user_id = ? AND code_hash = ? AND used_at IS NULL
`, nowStr, userID, codeHash)
	if err != nil {
		return false, mapSQLiteError(err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (r *AccountsRepo) CountUnusedRecoveryCodes(ctx context.Context, userID int64) (int, error) {
	var count int
	if err := r.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM user_recovery_codes WHERE user_id = ? AND used_at IS NULL
`, userID).Scan(&count); err != nil {
		return 0, mapSQLiteError(err)
	}
	return count, nil
}

func (r *AccountsRepo) ListPostsByAuthor(ctx context.Context, userID int64) ([]domain.Post, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, slug, title, status, published_at, created_at, updated_at
FROM posts WHERE author_id = ? ORDER BY created_at DESC
`, userID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.Post
	for rows.Next() {
		var p domain.Post
		var pubRaw, createdRaw, updatedRaw any
		if err := rows.Scan(&p.ID, &p.Slug, &p.Title, &p.Status, &pubRaw, &createdRaw, &updatedRaw); err != nil {
			return nil, err
		}
		if p.PublishedAt, err = parseNullTime(pubRaw); err != nil {
			return nil, err
		}
		if p.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		if p.UpdatedAt, err = parseTime(updatedRaw); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *AccountsRepo) DeleteAccountCascade(ctx context.Context, userID int64, keepPosts bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollbackTx(tx)

	// Anonymize comments if the comments module table is installed.
	var commentsTable string
	_ = tx.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name='comments'`).Scan(&commentsTable)
	if commentsTable == "comments" {
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET author_id = NULL WHERE author_id = ?`, userID); err != nil {
			return mapSQLiteError(err)
		}
	}

	if keepPosts {
		if _, err := tx.ExecContext(ctx, `UPDATE posts SET author_id = NULL WHERE author_id = ?`, userID); err != nil {
			return mapSQLiteError(err)
		}
	} else {
		if _, err := tx.ExecContext(ctx, `DELETE FROM posts WHERE author_id = ?`, userID); err != nil {
			return mapSQLiteError(err)
		}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM user_sessions WHERE user_id = ?`, userID); err != nil {
		return mapSQLiteError(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_recovery_codes WHERE user_id = ?`, userID); err != nil {
		return mapSQLiteError(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_roles WHERE user_id = ?`, userID); err != nil {
		return mapSQLiteError(err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID)
	if err != nil {
		return mapSQLiteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return tx.Commit()
}
