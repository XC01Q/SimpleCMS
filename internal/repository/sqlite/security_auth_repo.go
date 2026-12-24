package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/database"
	"github.com/simplecms/simplecms/internal/domain"
)

var (
	_ domain.SecurityAuthRepository = (*SecurityAuthRepo)(nil)
	_ domain.BackupRecordRepository = (*BackupRecordRepo)(nil)
)

// SecurityAuthRepo implements domain.SecurityAuthRepository backed by SQL.
type SecurityAuthRepo struct {
	db      *DB
	dialect database.Dialect
}

// NewSecurityAuthRepo constructs a SecurityAuthRepo.
func NewSecurityAuthRepo(db *DB) *SecurityAuthRepo {
	return &SecurityAuthRepo{db: db, dialect: db.Dialect()}
}

func (r *SecurityAuthRepo) GetTOTP(ctx context.Context, userID int64) (*domain.UserTOTP, error) {
	var t domain.UserTOTP
	var enabledInt int
	var verifiedRaw, createdRaw, updatedRaw any
	err := r.db.QueryRowContext(ctx, `
SELECT user_id, secret_enc, enabled, verified_at, last_used_step, created_at, updated_at
FROM user_totp
WHERE user_id = ?
`, userID).Scan(&t.UserID, &t.SecretEnc, &enabledInt, &verifiedRaw, &t.LastUsedStep, &createdRaw, &updatedRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	t.Enabled = enabledInt == 1
	if t.VerifiedAt, err = parseNullTime(verifiedRaw); err != nil {
		return nil, err
	}
	if t.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	if t.UpdatedAt, err = parseTime(updatedRaw); err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *SecurityAuthRepo) UpsertTOTP(ctx context.Context, totp *domain.UserTOTP) error {
	now := time.Now().UTC()
	if totp.CreatedAt.IsZero() {
		totp.CreatedAt = now
	}
	totp.UpdatedAt = now
	enabledInt := 0
	if totp.Enabled {
		enabledInt = 1
	}
	upsert := r.db.Dialect().UpsertClause(
		[]string{"user_id"},
		[]string{"secret_enc", "enabled", "verified_at", "last_used_step", "updated_at"},
	)
	query := `
INSERT INTO user_totp (user_id, secret_enc, enabled, verified_at, last_used_step, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?) ` + upsert
	_, err := r.db.ExecContext(ctx, query, totp.UserID, totp.SecretEnc, enabledInt, r.db.FormatNullTime(totp.VerifiedAt), totp.LastUsedStep, r.db.FormatTime(totp.CreatedAt), r.db.FormatTime(totp.UpdatedAt))
	return mapSQLiteError(err)
}

func (r *SecurityAuthRepo) DeleteTOTP(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM user_totp WHERE user_id = ?`, userID)
	return mapSQLiteError(err)
}

func (r *SecurityAuthRepo) UpdateTOTPLastUsedStep(ctx context.Context, userID int64, step int64) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE user_totp
SET last_used_step = ?, updated_at = ?
WHERE user_id = ? AND last_used_step < ?
`, step, r.db.FormatTime(time.Now().UTC()), userID, step)
	if err != nil {
		return mapSQLiteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var exists int
		qErr := r.db.QueryRowContext(ctx, `SELECT 1 FROM user_totp WHERE user_id = ?`, userID).Scan(&exists)
		if errors.Is(qErr, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if qErr != nil {
			return mapSQLiteError(qErr)
		}
		return domain.ErrConflict
	}
	return nil
}

func (r *SecurityAuthRepo) ReplaceRecoveryCodes(ctx context.Context, userID int64, codeHashes []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM user_recovery_codes WHERE user_id = ?`, userID); err != nil {
		return mapSQLiteError(err)
	}
	nowVal := r.db.FormatTime(time.Now().UTC())
	for _, h := range codeHashes {
		if h == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO user_recovery_codes (user_id, code_hash, used_at, created_at)
VALUES (?, ?, NULL, ?)
`, userID, h, nowVal); err != nil {
			return mapSQLiteError(err)
		}
	}
	return tx.Commit()
}

func (r *SecurityAuthRepo) ListUnusedRecoveryCodes(ctx context.Context, userID int64) ([]domain.RecoveryCode, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, user_id, code_hash, used_at, created_at
FROM user_recovery_codes
WHERE user_id = ? AND used_at IS NULL
ORDER BY id ASC
`, userID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.RecoveryCode
	for rows.Next() {
		var rc domain.RecoveryCode
		var usedRaw, createdRaw any
		if err := rows.Scan(&rc.ID, &rc.UserID, &rc.CodeHash, &usedRaw, &createdRaw); err != nil {
			return nil, err
		}
		if rc.UsedAt, err = parseNullTime(usedRaw); err != nil {
			return nil, err
		}
		if rc.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, rc)
	}
	return out, rows.Err()
}

// MarkRecoveryCodeUsed atomically marks a single matching unused recovery code as used.
// Uses a single UPDATE targeting the matched row id with used_at IS NULL so concurrent callers cannot double-spend it.
func (r *SecurityAuthRepo) MarkRecoveryCodeUsed(ctx context.Context, userID int64, codeHash string) (bool, error) {
	if codeHash == "" {
		return false, nil
	}
	nowVal := r.db.FormatTime(time.Now().UTC())
	if r.db.Engine() == database.EngineMySQL {
		// MySQL forbids referencing the target table in a subquery of UPDATE (ERROR 1093).
		tx, err := r.db.BeginTx(ctx, nil)
		if err != nil {
			return false, err
		}
		defer func() { _ = tx.Rollback() }()

		var id int64
		qErr := tx.QueryRowContext(ctx, `
SELECT id FROM user_recovery_codes
WHERE user_id = ? AND code_hash = ? AND used_at IS NULL
ORDER BY id ASC
LIMIT 1
FOR UPDATE
`, userID, codeHash).Scan(&id)
		if errors.Is(qErr, sql.ErrNoRows) {
			return false, nil
		}
		if qErr != nil {
			return false, mapSQLiteError(qErr)
		}
		res, err := tx.ExecContext(ctx, `
UPDATE user_recovery_codes
SET used_at = ?
WHERE id = ? AND used_at IS NULL
`, nowVal, id)
		if err != nil {
			return false, mapSQLiteError(err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return false, err
		}
		if err := tx.Commit(); err != nil {
			return false, err
		}
		return n == 1, nil
	}
	res, err := r.db.ExecContext(ctx, `
UPDATE user_recovery_codes
SET used_at = ?
WHERE id = (
	SELECT id FROM user_recovery_codes
	WHERE user_id = ? AND code_hash = ? AND used_at IS NULL
	ORDER BY id ASC
	LIMIT 1
) AND used_at IS NULL
`, nowVal, userID, codeHash)
	if err != nil {
		return false, mapSQLiteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func (r *SecurityAuthRepo) CountUnusedRecoveryCodes(ctx context.Context, userID int64) (int, error) {
	var count int
	if err := r.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM user_recovery_codes WHERE user_id = ? AND used_at IS NULL
`, userID).Scan(&count); err != nil {
		return 0, mapSQLiteError(err)
	}
	return count, nil
}

func (r *SecurityAuthRepo) CreateAuthChallenge(ctx context.Context, ch *domain.AuthChallenge) error {
	now := time.Now().UTC()
	if ch.CreatedAt.IsZero() {
		ch.CreatedAt = now
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO auth_challenges (id, user_id, flow, provider, expires_at, attempts, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
`, ch.ID, ch.UserID, ch.Flow, ch.Provider, r.db.FormatTime(ch.ExpiresAt), ch.Attempts, r.db.FormatTime(ch.CreatedAt))
	return mapSQLiteError(err)
}

func (r *SecurityAuthRepo) GetAuthChallenge(ctx context.Context, id string) (*domain.AuthChallenge, error) {
	var ch domain.AuthChallenge
	var expRaw, createdRaw any
	err := r.db.QueryRowContext(ctx, `
SELECT id, user_id, flow, provider, expires_at, attempts, created_at
FROM auth_challenges
WHERE id = ?
`, id).Scan(&ch.ID, &ch.UserID, &ch.Flow, &ch.Provider, &expRaw, &ch.Attempts, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if ch.ExpiresAt, err = parseTime(expRaw); err != nil {
		return nil, err
	}
	if ch.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	return &ch, nil
}

func (r *SecurityAuthRepo) IncrementAuthChallengeAttempts(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE auth_challenges SET attempts = attempts + 1 WHERE id = ?
`, id)
	if err != nil {
		return mapSQLiteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ReserveAuthChallengeAttempt atomically reserves one attempt against an active auth challenge.
// Returns the updated challenge on success, domain.ErrNotFound if missing or expired (deleting expired rows),
// or domain.ErrConflict if the challenge has reached maxAttempts (locked).
func (r *SecurityAuthRepo) ReserveAuthChallengeAttempt(ctx context.Context, id string, maxAttempts int, now time.Time) (*domain.AuthChallenge, error) {
	if id == "" {
		return nil, domain.ErrNotFound
	}
	now = now.UTC()
	if r.db.Engine() == database.EngineSQLite {
		return r.reserveAuthChallengeAttemptSQLite(ctx, id, maxAttempts, now)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
UPDATE auth_challenges
SET attempts = attempts + 1
WHERE id = ? AND attempts < ? AND expires_at > ?
`, id, maxAttempts, r.db.FormatTime(now))
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 1 {
		ch, err := scanAuthChallengeRow(tx.QueryRowContext(ctx, `
SELECT id, user_id, flow, provider, expires_at, attempts, created_at
FROM auth_challenges
WHERE id = ?
`, id))
		if err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return ch, nil
	}

	// Row was not incremented: inspect with FOR UPDATE for a current read across Postgres and MySQL InnoDB.
	ch, err := scanAuthChallengeRow(tx.QueryRowContext(ctx, `
SELECT id, user_id, flow, provider, expires_at, attempts, created_at
FROM auth_challenges
WHERE id = ?
FOR UPDATE
`, id))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !now.Before(ch.ExpiresAt) {
		if _, delErr := tx.ExecContext(ctx, `DELETE FROM auth_challenges WHERE id = ?`, id); delErr != nil {
			return nil, mapSQLiteError(delErr)
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return nil, domain.ErrNotFound
	}
	return nil, domain.ErrConflict
}

func (r *SecurityAuthRepo) reserveAuthChallengeAttemptSQLite(ctx context.Context, id string, maxAttempts int, now time.Time) (*domain.AuthChallenge, error) {
	conn, err := r.db.SQL().Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return nil, mapSQLiteError(err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
		}
	}()

	res, err := conn.ExecContext(ctx, `
UPDATE auth_challenges
SET attempts = attempts + 1
WHERE id = ? AND attempts < ? AND expires_at > ?
`, id, maxAttempts, r.db.FormatTime(now))
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 1 {
		ch, err := scanAuthChallengeRow(conn.QueryRowContext(ctx, `
SELECT id, user_id, flow, provider, expires_at, attempts, created_at
FROM auth_challenges
WHERE id = ?
`, id))
		if err != nil {
			return nil, err
		}
		if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
			return nil, mapSQLiteError(err)
		}
		committed = true
		return ch, nil
	}

	ch, err := scanAuthChallengeRow(conn.QueryRowContext(ctx, `
SELECT id, user_id, flow, provider, expires_at, attempts, created_at
FROM auth_challenges
WHERE id = ?
`, id))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !now.Before(ch.ExpiresAt) {
		if _, delErr := conn.ExecContext(ctx, `DELETE FROM auth_challenges WHERE id = ?`, id); delErr != nil {
			return nil, mapSQLiteError(delErr)
		}
		if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
			return nil, mapSQLiteError(err)
		}
		committed = true
		return nil, domain.ErrNotFound
	}
	return nil, domain.ErrConflict
}

func scanAuthChallengeRow(row *sql.Row) (*domain.AuthChallenge, error) {
	var ch domain.AuthChallenge
	var expRaw, createdRaw any
	err := row.Scan(&ch.ID, &ch.UserID, &ch.Flow, &ch.Provider, &expRaw, &ch.Attempts, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if ch.ExpiresAt, err = parseTime(expRaw); err != nil {
		return nil, err
	}
	if ch.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	return &ch, nil
}

func (r *SecurityAuthRepo) DeleteAuthChallenge(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM auth_challenges WHERE id = ?`, id)
	return mapSQLiteError(err)
}

func (r *SecurityAuthRepo) DeleteExpiredAuthChallenges(ctx context.Context, now time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM auth_challenges WHERE expires_at <= ?`, r.db.FormatTime(now))
	if err != nil {
		return 0, mapSQLiteError(err)
	}
	return res.RowsAffected()
}

// PruneExpiredAuthChallenges removes auth challenges whose expiration timestamp is at or before now.
func (r *SecurityAuthRepo) PruneExpiredAuthChallenges(ctx context.Context, now time.Time) (int64, error) {
	return r.DeleteExpiredAuthChallenges(ctx, now)
}

func (r *SecurityAuthRepo) ListOAuthProviders(ctx context.Context) ([]domain.OAuthProviderConfig, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, display_name, enabled, client_id, client_secret_enc, issuer_url, scopes, updated_at
FROM oauth_providers
ORDER BY id ASC
`)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.OAuthProviderConfig
	for rows.Next() {
		var p domain.OAuthProviderConfig
		var enabledInt int
		var updatedRaw any
		if err := rows.Scan(&p.ID, &p.DisplayName, &enabledInt, &p.ClientID, &p.ClientSecretEnc, &p.IssuerURL, &p.Scopes, &updatedRaw); err != nil {
			return nil, err
		}
		p.Enabled = enabledInt == 1
		if p.UpdatedAt, err = parseTime(updatedRaw); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *SecurityAuthRepo) GetOAuthProvider(ctx context.Context, id string) (*domain.OAuthProviderConfig, error) {
	var p domain.OAuthProviderConfig
	var enabledInt int
	var updatedRaw any
	err := r.db.QueryRowContext(ctx, `
SELECT id, display_name, enabled, client_id, client_secret_enc, issuer_url, scopes, updated_at
FROM oauth_providers
WHERE id = ?
`, id).Scan(&p.ID, &p.DisplayName, &enabledInt, &p.ClientID, &p.ClientSecretEnc, &p.IssuerURL, &p.Scopes, &updatedRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	p.Enabled = enabledInt == 1
	if p.UpdatedAt, err = parseTime(updatedRaw); err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *SecurityAuthRepo) UpsertOAuthProvider(ctx context.Context, p *domain.OAuthProviderConfig) error {
	p.UpdatedAt = time.Now().UTC()
	enabledInt := 0
	if p.Enabled {
		enabledInt = 1
	}
	upsert := r.db.Dialect().UpsertClause(
		[]string{"id"},
		[]string{"display_name", "enabled", "client_id", "client_secret_enc", "issuer_url", "scopes", "updated_at"},
	)
	query := `
INSERT INTO oauth_providers (id, display_name, enabled, client_id, client_secret_enc, issuer_url, scopes, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?) ` + upsert
	_, err := r.db.ExecContext(ctx, query, p.ID, p.DisplayName, enabledInt, p.ClientID, p.ClientSecretEnc, p.IssuerURL, p.Scopes, r.db.FormatTime(p.UpdatedAt))
	return mapSQLiteError(err)
}

func (r *SecurityAuthRepo) DeleteOAuthProvider(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM oauth_providers WHERE id = ?`, id)
	if err != nil {
		return mapSQLiteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *SecurityAuthRepo) ListUserIdentities(ctx context.Context, userID int64) ([]domain.UserIdentity, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, user_id, provider, subject, email, email_verified, created_at
FROM user_identities
WHERE user_id = ?
ORDER BY id ASC
`, userID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.UserIdentity
	for rows.Next() {
		var ident domain.UserIdentity
		var verifiedInt int
		var createdRaw any
		if err := rows.Scan(&ident.ID, &ident.UserID, &ident.Provider, &ident.Subject, &ident.Email, &verifiedInt, &createdRaw); err != nil {
			return nil, err
		}
		ident.EmailVerified = verifiedInt == 1
		if ident.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, ident)
	}
	return out, rows.Err()
}

func (r *SecurityAuthRepo) GetUserIdentity(ctx context.Context, provider, subject string) (*domain.UserIdentity, error) {
	var ident domain.UserIdentity
	var verifiedInt int
	var createdRaw any
	err := r.db.QueryRowContext(ctx, `
SELECT id, user_id, provider, subject, email, email_verified, created_at
FROM user_identities
WHERE provider = ? AND subject = ?
`, provider, subject).Scan(&ident.ID, &ident.UserID, &ident.Provider, &ident.Subject, &ident.Email, &verifiedInt, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	ident.EmailVerified = verifiedInt == 1
	if ident.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	return &ident, nil
}

func (r *SecurityAuthRepo) CreateUserIdentity(ctx context.Context, ident *domain.UserIdentity) error {
	if ident.CreatedAt.IsZero() {
		ident.CreatedAt = time.Now().UTC()
	}
	verifiedInt := 0
	if ident.EmailVerified {
		verifiedInt = 1
	}
	id, err := r.db.InsertReturningID(ctx, `
INSERT INTO user_identities (user_id, provider, subject, email, email_verified, created_at)
VALUES (?, ?, ?, ?, ?, ?)
`, ident.UserID, ident.Provider, ident.Subject, ident.Email, verifiedInt, r.db.FormatTime(ident.CreatedAt))
	if err != nil {
		return mapSQLiteError(err)
	}
	ident.ID = id
	return nil
}

func (r *SecurityAuthRepo) DeleteUserIdentity(ctx context.Context, id, userID int64) error {
	res, err := r.db.ExecContext(ctx, `
DELETE FROM user_identities WHERE id = ? AND user_id = ?
`, id, userID)
	if err != nil {
		return mapSQLiteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// DeleteUserIdentityIfNotLast atomically checks the user's password presence and linked-identity
// count inside a database transaction before removing an external identity, preventing multi-node
// TOCTOU races that could permanently lock out a passwordless account.
// Returns domain.ErrConflict if deleting would leave the user with zero usable login methods.
func (r *SecurityAuthRepo) DeleteUserIdentityIfNotLast(ctx context.Context, id, userID int64, allowLastIfPassword bool) error {
	if r.db.Engine() == database.EngineSQLite {
		return r.deleteUserIdentityIfNotLastSQLite(ctx, id, userID, allowLastIfPassword)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return mapSQLiteError(err)
	}
	defer func() { _ = tx.Rollback() }()

	var passwordHash string
	err = tx.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ? FOR UPDATE`, userID).Scan(&passwordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return mapSQLiteError(err)
	}
	effectiveHasPassword := allowLastIfPassword && strings.TrimSpace(passwordHash) != ""
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_identities WHERE user_id = ?`, userID).Scan(&count); err != nil {
		return mapSQLiteError(err)
	}
	if !effectiveHasPassword && count <= 1 {
		return domain.ErrConflict
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM user_identities WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return mapSQLiteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return mapSQLiteError(tx.Commit())
}

func (r *SecurityAuthRepo) deleteUserIdentityIfNotLastSQLite(ctx context.Context, id, userID int64, allowLastIfPassword bool) error {
	conn, err := r.db.SQL().Conn(ctx)
	if err != nil {
		return mapSQLiteError(err)
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return mapSQLiteError(err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK`)
		}
	}()

	var passwordHash string
	err = conn.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ?`, userID).Scan(&passwordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNotFound
	}
	if err != nil {
		return mapSQLiteError(err)
	}
	effectiveHasPassword := allowLastIfPassword && strings.TrimSpace(passwordHash) != ""
	var count int
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_identities WHERE user_id = ?`, userID).Scan(&count); err != nil {
		return mapSQLiteError(err)
	}
	if !effectiveHasPassword && count <= 1 {
		return domain.ErrConflict
	}
	res, err := conn.ExecContext(ctx, `DELETE FROM user_identities WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return mapSQLiteError(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return mapSQLiteError(err)
	}
	committed = true
	return nil
}

func (r *SecurityAuthRepo) CountUserIdentities(ctx context.Context, userID int64) (int, error) {
	var count int
	if err := r.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM user_identities WHERE user_id = ?
`, userID).Scan(&count); err != nil {
		return 0, mapSQLiteError(err)
	}
	return count, nil
}

func (r *SecurityAuthRepo) CreateOAuthState(ctx context.Context, st *domain.OAuthState) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO oauth_states (state, provider, purpose, user_id, code_verifier, nonce, return_to, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
`, st.State, st.Provider, st.Purpose, st.UserID, st.CodeVerifier, st.Nonce, st.ReturnTo, r.db.FormatTime(st.ExpiresAt))
	return mapSQLiteError(err)
}

// ConsumeOAuthState atomically retrieves and deletes a single-use OAuth state inside a transaction.
// Expired states are deleted and treated as domain.ErrNotFound.
func (r *SecurityAuthRepo) ConsumeOAuthState(ctx context.Context, state string, now time.Time) (*domain.OAuthState, error) {
	if state == "" {
		return nil, domain.ErrNotFound
	}
	dialect := r.db.Dialect()
	if dialect.Engine() == database.EngineSQLite {
		return r.consumeOAuthStateSQLite(ctx, state, now)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var st domain.OAuthState
	var expRaw any
	err = tx.QueryRowContext(ctx, `
SELECT state, provider, purpose, user_id, code_verifier, nonce, return_to, expires_at
FROM oauth_states
WHERE state = ?
FOR UPDATE
`, state).Scan(
		&st.State, &st.Provider, &st.Purpose, &st.UserID, &st.CodeVerifier, &st.Nonce, &st.ReturnTo, &expRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if st.ExpiresAt, err = parseTime(expRaw); err != nil {
		return nil, err
	}

	res, err := tx.ExecContext(ctx, `DELETE FROM oauth_states WHERE state = ?`, state)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, domain.ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if !now.UTC().Before(st.ExpiresAt) {
		return nil, domain.ErrNotFound
	}
	return &st, nil
}

func (r *SecurityAuthRepo) consumeOAuthStateSQLite(ctx context.Context, state string, now time.Time) (*domain.OAuthState, error) {
	conn, err := r.db.SQL().Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()

	// Acquire the SQLite write lock up front so concurrent consumers serialize via busy_timeout
	// instead of hitting a DEFERRED-to-write upgrade deadlock.
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		return nil, mapSQLiteError(err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.WithoutCancel(ctx), `ROLLBACK`)
		}
	}()

	var st domain.OAuthState
	var expRaw any
	err = conn.QueryRowContext(ctx, `
SELECT state, provider, purpose, user_id, code_verifier, nonce, return_to, expires_at
FROM oauth_states
WHERE state = ?
`, state).Scan(&st.State, &st.Provider, &st.Purpose, &st.UserID, &st.CodeVerifier, &st.Nonce, &st.ReturnTo, &expRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if st.ExpiresAt, err = parseTime(expRaw); err != nil {
		return nil, err
	}

	res, err := conn.ExecContext(ctx, `DELETE FROM oauth_states WHERE state = ?`, state)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, domain.ErrNotFound
	}
	if _, err := conn.ExecContext(ctx, `COMMIT`); err != nil {
		return nil, mapSQLiteError(err)
	}
	committed = true

	if !now.UTC().Before(st.ExpiresAt) {
		return nil, domain.ErrNotFound
	}
	return &st, nil
}

func (r *SecurityAuthRepo) DeleteExpiredOAuthStates(ctx context.Context, now time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM oauth_states WHERE expires_at <= ?`, r.db.FormatTime(now))
	if err != nil {
		return 0, mapSQLiteError(err)
	}
	return res.RowsAffected()
}

// BackupRecordRepo implements domain.BackupRecordRepository backed by SQL.
type BackupRecordRepo struct {
	db *DB
}

// NewBackupRecordRepo constructs a BackupRecordRepo.
func NewBackupRecordRepo(db *DB) *BackupRecordRepo {
	return &BackupRecordRepo{db: db}
}

func (r *BackupRecordRepo) Create(ctx context.Context, rec *domain.BackupRecord) error {
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now().UTC()
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO backup_records (id, filename, engine, size_bytes, sha256, status, error_msg, included_summary, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
`, rec.ID, rec.Filename, rec.Engine, rec.SizeBytes, rec.SHA256, rec.Status, rec.ErrorMsg, rec.IncludedSummary, r.db.FormatTime(rec.CreatedAt))
	return mapSQLiteError(err)
}

func (r *BackupRecordRepo) Get(ctx context.Context, id string) (*domain.BackupRecord, error) {
	var rec domain.BackupRecord
	var createdRaw any
	err := r.db.QueryRowContext(ctx, `
SELECT id, filename, engine, size_bytes, sha256, status, error_msg, included_summary, created_at
FROM backup_records
WHERE id = ?
`, id).Scan(&rec.ID, &rec.Filename, &rec.Engine, &rec.SizeBytes, &rec.SHA256, &rec.Status, &rec.ErrorMsg, &rec.IncludedSummary, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if rec.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *BackupRecordRepo) List(ctx context.Context) ([]domain.BackupRecord, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, filename, engine, size_bytes, sha256, status, error_msg, included_summary, created_at
FROM backup_records
ORDER BY created_at DESC, id DESC
`)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.BackupRecord
	for rows.Next() {
		var rec domain.BackupRecord
		var createdRaw any
		if err := rows.Scan(&rec.ID, &rec.Filename, &rec.Engine, &rec.SizeBytes, &rec.SHA256, &rec.Status, &rec.ErrorMsg, &rec.IncludedSummary, &createdRaw); err != nil {
			return nil, err
		}
		if rec.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *BackupRecordRepo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, `DELETE FROM backup_records WHERE id = ?`, id)
	if err != nil {
		return mapSQLiteError(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}
