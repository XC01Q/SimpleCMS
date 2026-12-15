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

// NotificationsRepo implements domain.NotificationsRepository backed by SQLite.
type NotificationsRepo struct {
	db *sql.DB
	mu sync.Mutex
}

// NewNotificationsRepo constructs a NotificationsRepo.
func NewNotificationsRepo(db *DB) *NotificationsRepo {
	return &NotificationsRepo{db: db.SQL()}
}

func (r *NotificationsRepo) CreateOrAggregate(ctx context.Context, n *domain.Notification, maxPerUser int) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer rollbackTx(tx)

	now := time.Now().UTC()
	nowStr := formatTime(now)
	groupKey := strings.TrimSpace(n.GroupKey)

	if groupKey != "" && n.Kind == domain.NotifKindReaction {
		var existingID int64
		var prevActor int64
		var prevName string
		err := tx.QueryRowContext(ctx, `
SELECT id, actor_id, actor_name
FROM notifications
WHERE user_id = ? AND group_key = ? AND is_read = 0
ORDER BY id DESC LIMIT 1
`, n.UserID, groupKey).Scan(&existingID, &prevActor, &prevName)
		if err == nil {
			if prevActor != n.ActorID {
				if _, uErr := tx.ExecContext(ctx, `
UPDATE notifications
SET extra_count = extra_count + 1, updated_at = ?
WHERE id = ?
`, nowStr, existingID); uErr != nil {
					return false, mapSQLiteError(uErr)
				}
			}
			n.ID = existingID
			n.UpdatedAt = now
			if cErr := tx.Commit(); cErr != nil {
				return false, cErr
			}
			return true, nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return false, mapSQLiteError(err)
		}
	}

	n.CreatedAt = now
	n.UpdatedAt = now
	res, err := tx.ExecContext(ctx, `
INSERT INTO notifications (
	user_id, kind, group_key, actor_id, actor_name, extra_count, title, body, target_url, is_read, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
`, n.UserID, n.Kind, groupKey, n.ActorID, n.ActorName, n.ExtraCount, n.Title, n.Body, n.TargetURL, nowStr, nowStr)
	if err != nil {
		return false, mapSQLiteError(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return false, err
	}
	n.ID = id

	// Enforce per-user retention cap, pruning oldest notifications first.
	if maxPerUser > 0 {
		if _, pErr := tx.ExecContext(ctx, `
DELETE FROM notifications
WHERE user_id = ?
  AND id NOT IN (
    SELECT id FROM notifications WHERE user_id = ? ORDER BY updated_at DESC, id DESC LIMIT ?
  )
`, n.UserID, n.UserID, maxPerUser); pErr != nil {
			return false, mapSQLiteError(pErr)
		}
	}

	if err := tx.Commit(); err != nil {
		return false, err
	}
	return false, nil
}

func (r *NotificationsRepo) ListByUser(ctx context.Context, userID int64, limit int) ([]domain.Notification, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT id, user_id, kind, group_key, actor_id, actor_name, extra_count, title, body, target_url, is_read, created_at, updated_at
FROM notifications
WHERE user_id = ?
ORDER BY is_read ASC, updated_at DESC, id DESC
LIMIT ?
`, userID, limit)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.Notification
	for rows.Next() {
		var n domain.Notification
		var isReadInt int
		var createdRaw, updatedRaw any
		if err := rows.Scan(
			&n.ID, &n.UserID, &n.Kind, &n.GroupKey, &n.ActorID, &n.ActorName,
			&n.ExtraCount, &n.Title, &n.Body, &n.TargetURL, &isReadInt, &createdRaw, &updatedRaw,
		); err != nil {
			return nil, err
		}
		n.IsRead = isReadInt == 1
		if n.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		if n.UpdatedAt, err = parseTime(updatedRaw); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (r *NotificationsRepo) CountUnread(ctx context.Context, userID int64) (int, error) {
	if userID <= 0 {
		return 0, nil
	}
	var cnt int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE user_id = ? AND is_read = 0`, userID).Scan(&cnt)
	return cnt, mapSQLiteError(err)
}

func (r *NotificationsRepo) MarkRead(ctx context.Context, userID, id int64) error {
	res, err := r.db.ExecContext(ctx, `
UPDATE notifications SET is_read = 1 WHERE id = ? AND user_id = ?
`, id, userID)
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

func (r *NotificationsRepo) MarkAllRead(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, `UPDATE notifications SET is_read = 1 WHERE user_id = ? AND is_read = 0`, userID)
	return mapSQLiteError(err)
}

func (r *NotificationsRepo) GetPrefs(ctx context.Context, userID int64) (domain.NotificationPrefs, error) {
	prefs := domain.NotificationPrefs{
		UserID:           userID,
		InAppEnabled:     true,
		EmailEnabled:     false,
		NotifyReplies:    true,
		NotifyModeration: true,
		NotifyNewPosts:   true,
		NotifyReactions:  true,
	}
	var inApp, email, rep, mod, np, rx int
	err := r.db.QueryRowContext(ctx, `
SELECT in_app_enabled, email_enabled, notify_replies, notify_moderation, notify_new_posts, notify_reactions
FROM notification_prefs WHERE user_id = ?
`, userID).Scan(&inApp, &email, &rep, &mod, &np, &rx)
	if errors.Is(err, sql.ErrNoRows) {
		return prefs, nil
	}
	if err != nil {
		return prefs, mapSQLiteError(err)
	}
	prefs.InAppEnabled = inApp == 1
	prefs.EmailEnabled = email == 1
	prefs.NotifyReplies = rep == 1
	prefs.NotifyModeration = mod == 1
	prefs.NotifyNewPosts = np == 1
	prefs.NotifyReactions = rx == 1
	return prefs, nil
}

func (r *NotificationsRepo) SavePrefs(ctx context.Context, p domain.NotificationPrefs) error {
	b2i := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO notification_prefs (
	user_id, in_app_enabled, email_enabled, notify_replies, notify_moderation, notify_new_posts, notify_reactions, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(user_id) DO UPDATE SET
	in_app_enabled = excluded.in_app_enabled,
	email_enabled = excluded.email_enabled,
	notify_replies = excluded.notify_replies,
	notify_moderation = excluded.notify_moderation,
	notify_new_posts = excluded.notify_new_posts,
	notify_reactions = excluded.notify_reactions,
	updated_at = excluded.updated_at
`, p.UserID, b2i(p.InAppEnabled), b2i(p.EmailEnabled), b2i(p.NotifyReplies), b2i(p.NotifyModeration), b2i(p.NotifyNewPosts), b2i(p.NotifyReactions), formatTime(time.Now().UTC()))
	return mapSQLiteError(err)
}
