package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/database"
	"github.com/simplecms/simplecms/internal/domain"
)

// ReactionsRepo implements domain.ReactionsRepository backed by SQL with atomic counter updates.
type ReactionsRepo struct {
	db *DB
	mu sync.Mutex
}

// NewReactionsRepo constructs a ReactionsRepo.
func NewReactionsRepo(db *DB) *ReactionsRepo {
	return &ReactionsRepo{db: db}
}

func (r *ReactionsRepo) ToggleReaction(ctx context.Context, targetType string, targetID, userID int64, kind string) (domain.ReactionSummary, string, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ReactionSummary{}, "", false, err
	}
	defer func() { _ = tx.Rollback() }()

	var prevKind string
	err = tx.QueryRowContext(ctx, `
SELECT kind FROM reactions WHERE target_type = ? AND target_id = ? AND user_id = ?
`, targetType, targetID, userID).Scan(&prevKind)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return domain.ReactionSummary{}, "", false, mapSQLiteError(err)
	}

	d := r.db.Dialect()
	nowVal := r.db.FormatTime(time.Now().UTC())
	active := false
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.ExecContext(ctx, `
INSERT INTO reactions (target_type, target_id, user_id, kind, created_at)
VALUES (?, ?, ?, ?, ?)
`, targetType, targetID, userID, kind, nowVal); err != nil {
			return domain.ReactionSummary{}, "", false, mapSQLiteError(err)
		}
		if err := upsertReactionCounter(ctx, tx, d, targetType, targetID, kind, 1); err != nil {
			return domain.ReactionSummary{}, "", false, err
		}
		active = true

	case prevKind == kind:
		if _, err := tx.ExecContext(ctx, `
DELETE FROM reactions WHERE target_type = ? AND target_id = ? AND user_id = ?
`, targetType, targetID, userID); err != nil {
			return domain.ReactionSummary{}, "", false, mapSQLiteError(err)
		}
		if err := upsertReactionCounter(ctx, tx, d, targetType, targetID, prevKind, -1); err != nil {
			return domain.ReactionSummary{}, "", false, err
		}
		active = false

	default:
		if _, err := tx.ExecContext(ctx, `
UPDATE reactions SET kind = ?, created_at = ? WHERE target_type = ? AND target_id = ? AND user_id = ?
`, kind, nowVal, targetType, targetID, userID); err != nil {
			return domain.ReactionSummary{}, "", false, mapSQLiteError(err)
		}
		if err := upsertReactionCounter(ctx, tx, d, targetType, targetID, prevKind, -1); err != nil {
			return domain.ReactionSummary{}, "", false, err
		}
		if err := upsertReactionCounter(ctx, tx, d, targetType, targetID, kind, 1); err != nil {
			return domain.ReactionSummary{}, "", false, err
		}
		active = true
	}

	if err := tx.Commit(); err != nil {
		return domain.ReactionSummary{}, "", false, err
	}

	sum, err := r.GetSummary(ctx, targetType, targetID, userID)
	return sum, prevKind, active, err
}

func upsertReactionCounter(ctx context.Context, tx *Tx, dialect database.Dialect, targetType string, targetID int64, kind string, delta int) error {
	if delta == 0 {
		return nil
	}
	if delta > 0 {
		insQuery := dialect.InsertIgnorePrefix() + ` reaction_counts (target_type, target_id, kind, count) VALUES (?, ?, ?, 0) ` + dialect.InsertIgnoreSuffix()
		if _, err := tx.ExecContext(ctx, insQuery, targetType, targetID, kind); err != nil {
			return mapSQLiteError(err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE reaction_counts
SET count = CASE WHEN count + ? < 0 THEN 0 ELSE count + ? END
WHERE target_type = ? AND target_id = ? AND kind = ?
`, delta, delta, targetType, targetID, kind); err != nil {
		return mapSQLiteError(err)
	}
	return nil
}

func (r *ReactionsRepo) GetSummary(ctx context.Context, targetType string, targetID, viewerID int64) (domain.ReactionSummary, error) {
	sum := domain.ReactionSummary{
		TargetType: targetType,
		TargetID:   targetID,
		Counts:     make(map[string]int),
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT kind, count FROM reaction_counts WHERE target_type = ? AND target_id = ? AND count > 0
`, targetType, targetID)
	if err != nil {
		return sum, mapSQLiteError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var cnt int
		if err := rows.Scan(&kind, &cnt); err != nil {
			return sum, err
		}
		sum.Counts[kind] = cnt
		sum.Total += cnt
	}
	if err := rows.Err(); err != nil {
		return sum, err
	}
	if viewerID > 0 {
		_ = r.db.QueryRowContext(ctx, `
SELECT kind FROM reactions WHERE target_type = ? AND target_id = ? AND user_id = ?
`, targetType, targetID, viewerID).Scan(&sum.UserKind)
	}
	return sum, nil
}

func (r *ReactionsRepo) ListTopReacted(ctx context.Context, limit int) ([]domain.ReactionCount, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT target_type, target_id, kind, count
FROM reaction_counts
WHERE count > 0
ORDER BY count DESC, target_type ASC, target_id DESC
LIMIT ?
`, limit)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.ReactionCount
	for rows.Next() {
		var rc domain.ReactionCount
		if err := rows.Scan(&rc.TargetType, &rc.TargetID, &rc.Kind, &rc.Count); err != nil {
			return nil, err
		}
		out = append(out, rc)
	}
	return out, rows.Err()
}

func (r *ReactionsRepo) ToggleBookmark(ctx context.Context, userID int64, targetType string, targetID int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var id int64
	err := r.db.QueryRowContext(ctx, `
SELECT id FROM bookmarks WHERE user_id = ? AND target_type = ? AND target_id = ?
`, userID, targetType, targetID).Scan(&id)
	if err == nil {
		_, delErr := r.db.ExecContext(ctx, `DELETE FROM bookmarks WHERE id = ?`, id)
		return false, mapSQLiteError(delErr)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, mapSQLiteError(err)
	}
	_, insErr := r.db.ExecContext(ctx, `
INSERT INTO bookmarks (user_id, target_type, target_id, created_at)
VALUES (?, ?, ?, ?)
`, userID, targetType, targetID, r.db.FormatTime(time.Now().UTC()))
	return insErr == nil, mapSQLiteError(insErr)
}

func (r *ReactionsRepo) IsBookmarked(ctx context.Context, userID int64, targetType string, targetID int64) (bool, error) {
	if userID <= 0 {
		return false, nil
	}
	var cnt int
	err := r.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM bookmarks WHERE user_id = ? AND target_type = ? AND target_id = ?
`, userID, targetType, targetID).Scan(&cnt)
	return cnt > 0, mapSQLiteError(err)
}

func (r *ReactionsRepo) ListBookmarks(ctx context.Context, userID int64) ([]domain.Bookmark, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT b.id, b.user_id, b.target_type, b.target_id,
       CASE b.target_type
         WHEN 'post' THEN COALESCE((SELECT p.title FROM posts p WHERE p.id = b.target_id), '')
         WHEN 'project' THEN COALESCE((SELECT c.name FROM constructs c WHERE c.id = b.target_id), '')
         ELSE ''
       END AS title,
       CASE b.target_type
         WHEN 'post' THEN COALESCE((SELECT p.slug FROM posts p WHERE p.id = b.target_id), '')
         WHEN 'project' THEN COALESCE((SELECT c.slug FROM constructs c WHERE c.id = b.target_id), '')
         ELSE ''
       END AS slug,
       b.created_at
FROM bookmarks b
WHERE b.user_id = ?
ORDER BY b.created_at DESC, b.id DESC
LIMIT 100
`, userID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.Bookmark
	for rows.Next() {
		var bm domain.Bookmark
		var createdRaw any
		if err := rows.Scan(&bm.ID, &bm.UserID, &bm.TargetType, &bm.TargetID, &bm.Title, &bm.Slug, &createdRaw); err != nil {
			return nil, err
		}
		if bm.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, bm)
	}
	return out, rows.Err()
}

func (r *ReactionsRepo) ToggleSubscription(ctx context.Context, userID int64, targetType string, targetID int64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var id int64
	err := r.db.QueryRowContext(ctx, `
SELECT id FROM subscriptions WHERE user_id = ? AND target_type = ? AND target_id = ?
`, userID, targetType, targetID).Scan(&id)
	if err == nil {
		_, delErr := r.db.ExecContext(ctx, `DELETE FROM subscriptions WHERE id = ?`, id)
		return false, mapSQLiteError(delErr)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, mapSQLiteError(err)
	}
	_, insErr := r.db.ExecContext(ctx, `
INSERT INTO subscriptions (user_id, target_type, target_id, created_at)
VALUES (?, ?, ?, ?)
`, userID, targetType, targetID, r.db.FormatTime(time.Now().UTC()))
	return insErr == nil, mapSQLiteError(insErr)
}

func (r *ReactionsRepo) IsSubscribed(ctx context.Context, userID int64, targetType string, targetID int64) (bool, error) {
	if userID <= 0 {
		return false, nil
	}
	var cnt int
	err := r.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM subscriptions WHERE user_id = ? AND target_type = ? AND target_id = ?
`, userID, targetType, targetID).Scan(&cnt)
	return cnt > 0, mapSQLiteError(err)
}

func (r *ReactionsRepo) ListSubscriptions(ctx context.Context, userID int64) ([]domain.Subscription, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT s.id, s.user_id, s.target_type, s.target_id,
       CASE s.target_type
         WHEN 'author' THEN COALESCE((SELECT u.username FROM users u WHERE u.id = s.target_id), '')
         WHEN 'post' THEN COALESCE((SELECT p.title FROM posts p WHERE p.id = s.target_id), '')
         ELSE ''
       END AS label,
       s.created_at
FROM subscriptions s
WHERE s.user_id = ?
ORDER BY s.created_at DESC, s.id DESC
LIMIT 100
`, userID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.Subscription
	for rows.Next() {
		var sub domain.Subscription
		var createdRaw any
		if err := rows.Scan(&sub.ID, &sub.UserID, &sub.TargetType, &sub.TargetID, &sub.Label, &createdRaw); err != nil {
			return nil, err
		}
		if sub.TargetType == "author" && sub.Label != "" {
			sub.Label = "@" + sub.Label
		}
		if sub.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

func (r *ReactionsRepo) ListSubscribers(ctx context.Context, targetType string, targetID int64) ([]int64, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT user_id FROM subscriptions WHERE target_type = ? AND target_id = ?
`, strings.TrimSpace(targetType), targetID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var uid int64
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		out = append(out, uid)
	}
	return out, rows.Err()
}
