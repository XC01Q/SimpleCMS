package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// SettingsRepo implements domain.SettingsRepository backed by a dialect-aware *DB.
type SettingsRepo struct {
	db *DB
}

// NewSettingsRepo returns a new SettingsRepo.
func NewSettingsRepo(db *DB) *SettingsRepo {
	return &SettingsRepo{db: db}
}

func (r *SettingsRepo) Get(ctx context.Context, key string) (string, error) {
	var val string
	err := r.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE "key" = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.ErrNotFound
	}
	if err != nil {
		return "", mapDBError(err)
	}
	return val, nil
}

func (r *SettingsRepo) Set(ctx context.Context, key, value string) error {
	now := r.db.FormatTime(time.Now().UTC())
	upsert := r.db.Dialect().UpsertClause([]string{`"key"`}, []string{"value", "updated_at"})
	_, err := r.db.ExecContext(ctx, `
INSERT INTO settings ("key", value, updated_at)
VALUES (?, ?, ?)
`+upsert, key, value, now)
	return mapDBError(err)
}

func (r *SettingsRepo) SetMany(ctx context.Context, values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError(err)
	}
	defer func() { _ = tx.Rollback() }()

	upsert := r.db.Dialect().UpsertClause([]string{`"key"`}, []string{"value", "updated_at"})
	query := `
INSERT INTO settings ("key", value, updated_at)
VALUES (?, ?, ?)
` + upsert
	now := r.db.FormatTime(time.Now().UTC())
	for k, v := range values {
		if _, err := tx.ExecContext(ctx, query, k, v, now); err != nil {
			return mapDBError(err)
		}
	}
	return mapDBError(tx.Commit())
}

func (r *SettingsRepo) GetAll(ctx context.Context) (map[string]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT "key", value FROM settings`)
	if err != nil {
		return nil, mapDBError(err)
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *SettingsRepo) IsInstalled(ctx context.Context) (bool, error) {
	val, err := r.Get(ctx, "is_installed")
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return val == "true", nil
}
