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
	err := r.db.SQL().QueryRowContext(ctx, `
		SELECT user_id, mode, scene, preset, seed, updated_at
		FROM user_background_prefs
		WHERE user_id = ?`, userID,
	).Scan(&p.UserID, &p.Mode, &p.Scene, &p.Preset, &p.Seed, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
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
	_, err := r.db.SQL().ExecContext(ctx, `
		INSERT INTO user_background_prefs (user_id, mode, scene, preset, seed, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET
			mode = excluded.mode,
			scene = excluded.scene,
			preset = excluded.preset,
			seed = excluded.seed,
			updated_at = excluded.updated_at`,
		pref.UserID, pref.Mode, pref.Scene, pref.Preset, pref.Seed, now,
	)
	return err
}
