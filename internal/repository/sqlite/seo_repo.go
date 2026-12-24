package sqlite

import (
	"context"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// RedirectRepo implements domain.RedirectRepository backed by a dialect-aware *DB.
type RedirectRepo struct {
	db *DB
}

// NewRedirectRepo returns a new RedirectRepo.
func NewRedirectRepo(db *DB) *RedirectRepo {
	return &RedirectRepo{db: db}
}

func (r *RedirectRepo) Upsert(ctx context.Context, red *domain.Redirect) error {
	now := time.Now().UTC()
	if red.CreatedAt.IsZero() {
		red.CreatedAt = now
	}
	if red.Code == 0 {
		red.Code = 301
	}
	upsert := r.db.Dialect().UpsertClause([]string{"from_path"}, []string{"to_url", "code"})
	_, err := r.db.ExecContext(ctx, `
INSERT INTO redirects (from_path, to_url, code, hits, created_at)
VALUES (?, ?, ?, 0, ?)
`+upsert, red.FromPath, red.ToURL, red.Code, r.db.FormatTime(red.CreatedAt))
	return mapDBError(err)
}

func (r *RedirectRepo) Delete(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM redirects WHERE id = ?", id)
	if err != nil {
		return mapDBError(err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *RedirectRepo) List(ctx context.Context) ([]domain.Redirect, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, from_path, to_url, code, hits, created_at, last_hit_at
FROM redirects
ORDER BY id DESC
`)
	if err != nil {
		return nil, mapDBError(err)
	}
	defer rows.Close()

	var out []domain.Redirect
	for rows.Next() {
		var red domain.Redirect
		var createdRaw, lastHitRaw any
		if err := rows.Scan(&red.ID, &red.FromPath, &red.ToURL, &red.Code, &red.Hits, &createdRaw, &lastHitRaw); err != nil {
			return nil, err
		}
		if red.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		if red.LastHitAt, err = parseNullTime(lastHitRaw); err != nil {
			return nil, err
		}
		out = append(out, red)
	}
	return out, rows.Err()
}

func (r *RedirectRepo) IncrementHit(ctx context.Context, fromPath string) error {
	_, err := r.db.ExecContext(ctx, `
UPDATE redirects SET hits = hits + 1, last_hit_at = ? WHERE from_path = ?
`, r.db.FormatTime(time.Now().UTC()), fromPath)
	return mapDBError(err)
}

// NotFoundRepo implements domain.NotFoundRepository with a bounded row cap.
type NotFoundRepo struct {
	db *DB
}

// NewNotFoundRepo returns a new NotFoundRepo.
func NewNotFoundRepo(db *DB) *NotFoundRepo {
	return &NotFoundRepo{db: db}
}

func (r *NotFoundRepo) Record(ctx context.Context, path, refererHost string, maxRows int) error {
	if maxRows <= 0 {
		maxRows = 1000
	}
	now := r.db.FormatTime(time.Now().UTC())
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError(err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `
UPDATE not_found_log
SET hits = hits + 1,
    last_seen = ?,
    referer_host = CASE WHEN ? != '' THEN ? ELSE referer_host END
WHERE path = ?
`, now, refererHost, refererHost, path)
	if err != nil {
		return mapDBError(err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return mapDBError(err)
	}
	if affected == 0 {
		d := r.db.Dialect()
		insertQ := d.InsertIgnorePrefix() + ` not_found_log (path, hits, first_seen, last_seen, referer_host) VALUES (?, 1, ?, ?, ?) ` + d.InsertIgnoreSuffix()
		insRes, err := tx.ExecContext(ctx, insertQ, path, now, now, refererHost)
		if err != nil {
			return mapDBError(err)
		}
		if ins, err := insRes.RowsAffected(); err == nil && ins == 0 {
			if _, err := tx.ExecContext(ctx, `
UPDATE not_found_log
SET hits = hits + 1,
    last_seen = ?,
    referer_host = CASE WHEN ? != '' THEN ? ELSE referer_host END
WHERE path = ?
`, now, refererHost, refererHost, path); err != nil {
				return mapDBError(err)
			}
		}
	}

	// Evict oldest rows beyond maxRows. Derived table avoids MySQL 8.4 error 1093/1235.
	if _, err := tx.ExecContext(ctx, `
DELETE FROM not_found_log
WHERE path NOT IN (
  SELECT path FROM (
    SELECT path FROM not_found_log ORDER BY last_seen DESC LIMIT ?
  ) AS keep_rows
)
`, maxRows); err != nil {
		return mapDBError(err)
	}
	return mapDBError(tx.Commit())
}

func (r *NotFoundRepo) ListTop(ctx context.Context, limit int) ([]domain.NotFoundEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT path, hits, first_seen, last_seen, referer_host
FROM not_found_log
ORDER BY hits DESC, last_seen DESC
LIMIT ?
`, limit)
	if err != nil {
		return nil, mapDBError(err)
	}
	defer rows.Close()

	var out []domain.NotFoundEntry
	for rows.Next() {
		var e domain.NotFoundEntry
		var firstRaw, lastRaw any
		if err := rows.Scan(&e.Path, &e.Hits, &firstRaw, &lastRaw, &e.RefererHost); err != nil {
			return nil, err
		}
		if e.FirstSeen, err = parseTime(firstRaw); err != nil {
			return nil, err
		}
		if e.LastSeen, err = parseTime(lastRaw); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *NotFoundRepo) DeleteByPath(ctx context.Context, path string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM not_found_log WHERE path = ?", path)
	return mapDBError(err)
}

// IndexNowRepo implements domain.IndexNowRepository backed by a dialect-aware *DB.
type IndexNowRepo struct {
	db *DB
}

// NewIndexNowRepo returns a new IndexNowRepo.
func NewIndexNowRepo(db *DB) *IndexNowRepo {
	return &IndexNowRepo{db: db}
}

func (r *IndexNowRepo) Record(ctx context.Context, entry *domain.IndexNowLog) error {
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	id, err := r.db.InsertReturningID(ctx, `
INSERT INTO indexnow_log (url_count, status_code, result, created_at)
VALUES (?, ?, ?, ?)
`, entry.URLCount, entry.StatusCode, entry.Result, r.db.FormatTime(entry.CreatedAt))
	if err != nil {
		return mapDBError(err)
	}
	entry.ID = id
	return nil
}

func (r *IndexNowRepo) ListRecent(ctx context.Context, limit int) ([]domain.IndexNowLog, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT id, url_count, status_code, result, created_at
FROM indexnow_log
ORDER BY created_at DESC, id DESC
LIMIT ?
`, limit)
	if err != nil {
		return nil, mapDBError(err)
	}
	defer rows.Close()

	var out []domain.IndexNowLog
	for rows.Next() {
		var l domain.IndexNowLog
		var createdRaw any
		if err := rows.Scan(&l.ID, &l.URLCount, &l.StatusCode, &l.Result, &createdRaw); err != nil {
			return nil, err
		}
		if l.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
