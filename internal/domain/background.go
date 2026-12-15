package domain

import (
	"context"
	"time"
)

// UserBackgroundPref stores an authenticated account's personalized background engine configuration.
type UserBackgroundPref struct {
	UserID    int64
	Mode      string
	Scene     string
	Preset    string
	Seed      string
	UpdatedAt time.Time
}

// BackgroundPrefsRepository persists per-user background preferences safely.
type BackgroundPrefsRepository interface {
	GetByUser(ctx context.Context, userID int64) (*UserBackgroundPref, error)
	Upsert(ctx context.Context, pref *UserBackgroundPref) error
}
