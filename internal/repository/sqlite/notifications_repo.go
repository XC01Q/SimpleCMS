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

// NotificationsRepo implements domain.NotificationsRepository backed by SQL.
type NotificationsRepo struct {
	db *DB
	mu sync.Mutex
}

// NewNotificationsRepo constructs a NotificationsRepo.
func NewNotificationsRepo(db *DB) *NotificationsRepo {
	return &NotificationsRepo{db: db}
}

func (r *NotificationsRepo) CreateOrAggregate(ctx context.Context, n *domain.Notification, maxPerUser int) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC()
	nowVal := r.db.FormatTime(now)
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
`, nowVal, existingID); uErr != nil {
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
	id, err := tx.InsertReturningID(ctx, `
INSERT INTO notifications (
	user_id, kind, group_key, actor_id, actor_name, extra_count, title, body, target_url, is_read, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)
`, n.UserID, n.Kind, groupKey, n.ActorID, n.ActorName, n.ExtraCount, n.Title, n.Body, n.TargetURL, nowVal, nowVal)
	if err != nil {
		return false, mapSQLiteError(err)
	}
	n.ID = id

	// Enforce per-user retention cap, pruning oldest notifications first.
	// Select overflow IDs explicitly because MySQL forbids referencing the target table
	// inside DELETE ... WHERE id NOT IN (SELECT ... LIMIT ?).
	if maxPerUser > 0 {
		for {
			rows, pErr := tx.QueryContext(ctx, `
SELECT id FROM notifications
WHERE user_id = ?
ORDER BY updated_at DESC, id DESC
LIMIT 500 OFFSET ?
`, n.UserID, maxPerUser)
			if pErr != nil {
				return false, mapSQLiteError(pErr)
			}
			var overflow []int64
			for rows.Next() {
				var oid int64
				if scanErr := rows.Scan(&oid); scanErr != nil {
					_ = rows.Close()
					return false, scanErr
				}
				overflow = append(overflow, oid)
			}
			if rErr := rows.Err(); rErr != nil {
				_ = rows.Close()
				return false, rErr
			}
			_ = rows.Close()
			if len(overflow) == 0 {
				break
			}
			placeholders := strings.TrimSuffix(strings.Repeat("?,", len(overflow)), ",")
			args := make([]any, 0, len(overflow)+1)
			args = append(args, n.UserID)
			for _, oid := range overflow {
				args = append(args, oid)
			}
			// #nosec G202 -- placeholders contains only generated "?" tokens
			if _, dErr := tx.ExecContext(ctx, `DELETE FROM notifications WHERE user_id = ? AND id IN (`+placeholders+`)`, args...); dErr != nil {
				return false, mapSQLiteError(dErr)
			}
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
	upsert := r.db.Dialect().UpsertClause(
		[]string{"user_id"},
		[]string{"in_app_enabled", "email_enabled", "notify_replies", "notify_moderation", "notify_new_posts", "notify_reactions", "updated_at"},
	)
	query := `
INSERT INTO notification_prefs (
	user_id, in_app_enabled, email_enabled, notify_replies, notify_moderation, notify_new_posts, notify_reactions, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ` + upsert
	_, err := r.db.ExecContext(ctx, query, p.UserID, b2i(p.InAppEnabled), b2i(p.EmailEnabled), b2i(p.NotifyReplies), b2i(p.NotifyModeration), b2i(p.NotifyNewPosts), b2i(p.NotifyReactions), r.db.FormatTime(time.Now().UTC()))
	return mapSQLiteError(err)
}
