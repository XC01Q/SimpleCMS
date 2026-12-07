package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// RedirectRepo implements domain.RedirectRepository backed by SQLite.
type RedirectRepo struct {
	db *sql.DB
}

// NewRedirectRepo returns a new RedirectRepo.
func NewRedirectRepo(db *DB) *RedirectRepo {
	return &RedirectRepo{db: db.SQL()}
}

func (r *RedirectRepo) Upsert(ctx context.Context, red *domain.Redirect) error {
	now := time.Now().UTC()
	if red.CreatedAt.IsZero() {
		red.CreatedAt = now
	}
	if red.Code == 0 {
		red.Code = 301
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO redirects (from_path, to_url, code, hits, created_at)
VALUES (?, ?, ?, 0, ?)
ON CONFLICT(from_path) DO UPDATE SET to_url = excluded.to_url, code = excluded.code
`, red.FromPath, red.ToURL, red.Code, formatTime(red.CreatedAt))
	return mapSQLiteError(err)
}

func (r *RedirectRepo) Delete(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM redirects WHERE id = ?", id)
	if err != nil {
		return mapSQLiteError(err)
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
		return nil, mapSQLiteError(err)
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
`, formatTime(time.Now().UTC()), fromPath)
	return mapSQLiteError(err)
}

// NotFoundRepo implements domain.NotFoundRepository with a bounded row cap.
type NotFoundRepo struct {
	db *sql.DB
}

// NewNotFoundRepo returns a new NotFoundRepo.
func NewNotFoundRepo(db *DB) *NotFoundRepo {
	return &NotFoundRepo{db: db.SQL()}
}

func (r *NotFoundRepo) Record(ctx context.Context, path, refererHost string, maxRows int) error {
	if maxRows <= 0 {
		maxRows = 1000
	}
	now := formatTime(time.Now().UTC())
	_, err := r.db.ExecContext(ctx, `
INSERT INTO not_found_log (path, hits, first_seen, last_seen, referer_host)
VALUES (?, 1, ?, ?, ?)
ON CONFLICT(path) DO UPDATE SET
  hits = not_found_log.hits + 1,
  last_seen = excluded.last_seen,
  referer_host = CASE WHEN excluded.referer_host != '' THEN excluded.referer_host ELSE not_found_log.referer_host END
`, path, now, now, refererHost)
	if err != nil {
		return mapSQLiteError(err)
	}

	// Evict oldest rows beyond maxRows
	_, err = r.db.ExecContext(ctx, `
DELETE FROM not_found_log
WHERE path NOT IN (
  SELECT path FROM not_found_log ORDER BY last_seen DESC LIMIT ?
)
`, maxRows)
	return mapSQLiteError(err)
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
		return nil, mapSQLiteError(err)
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
	return mapSQLiteError(err)
}

// IndexNowRepo implements domain.IndexNowRepository backed by SQLite.
type IndexNowRepo struct {
	db *sql.DB
}

// NewIndexNowRepo returns a new IndexNowRepo.
func NewIndexNowRepo(db *DB) *IndexNowRepo {
	return &IndexNowRepo{db: db.SQL()}
}

func (r *IndexNowRepo) Record(ctx context.Context, entry *domain.IndexNowLog) error {
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	res, err := r.db.ExecContext(ctx, `
INSERT INTO indexnow_log (url_count, status_code, result, created_at)
VALUES (?, ?, ?, ?)
`, entry.URLCount, entry.StatusCode, entry.Result, formatTime(entry.CreatedAt))
	if err != nil {
		return mapSQLiteError(err)
	}
	if id, err := res.LastInsertId(); err == nil {
		entry.ID = id
	}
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
		return nil, mapSQLiteError(err)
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
