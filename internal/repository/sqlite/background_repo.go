package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// BackgroundRepo implements domain.BackgroundPrefsRepository against SQLite.
type BackgroundRepo struct {
	db *DB
}

// NewBackgroundRepo constructs a BackgroundRepo.
func NewBackgroundRepo(db *DB) *BackgroundRepo {
	return &BackgroundRepo{db: db}
}

// GetByUser returns userID's saved background preferences or domain.ErrNotFound.
func (r *BackgroundRepo) GetByUser(ctx context.Context, userID int64) (*domain.UserBackgroundPref, error) {
	if r == nil || r.db == nil || userID <= 0 {
		return nil, domain.ErrNotFound
	}
	var p domain.UserBackgroundPref
	var updatedRaw any
	err := r.db.QueryRowContext(ctx, `
		SELECT user_id, mode, scene, preset, seed, updated_at
		FROM user_background_prefs
		WHERE user_id = ?`, userID,
	).Scan(&p.UserID, &p.Mode, &p.Scene, &p.Preset, &p.Seed, &updatedRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(err)
	}
	if p.UpdatedAt, err = parseTime(updatedRaw); err != nil {
		return nil, err
	}
	return &p, nil
}

// Upsert saves or replaces userID's background preference.
func (r *BackgroundRepo) Upsert(ctx context.Context, pref *domain.UserBackgroundPref) error {
	if r == nil || r.db == nil || pref == nil || pref.UserID <= 0 {
		return domain.ErrValidation
	}
	now := time.Now().UTC()
	pref.UpdatedAt = now
	upsert := r.db.Dialect().UpsertClause([]string{"user_id"}, []string{"mode", "scene", "preset", "seed", "updated_at"})
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO user_background_prefs (user_id, mode, scene, preset, seed, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		`+upsert,
		pref.UserID, pref.Mode, pref.Scene, pref.Preset, pref.Seed, r.db.FormatTime(now),
	)
	return mapDBError(err)
}
