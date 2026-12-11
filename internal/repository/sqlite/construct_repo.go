package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// ConstructRepo implements domain.ConstructRepository backed by SQLite.
type ConstructRepo struct {
	db *sql.DB
}

// NewConstructRepo returns a new ConstructRepo.
func NewConstructRepo(db *DB) *ConstructRepo {
	return &ConstructRepo{db: db.SQL()}
}

func (r *ConstructRepo) Create(ctx context.Context, c *domain.Construct) error {
	now := time.Now().UTC()
	if c.Status == "" {
		c.Status = domain.ConstructStatusUnknown
	}
	c.CreatedAt = now
	c.UpdatedAt = now

	var iconID sql.NullString
	if c.IconMediaID != nil && *c.IconMediaID != "" {
		iconID = sql.NullString{String: *c.IconMediaID, Valid: true}
	}

	noindex := 0
	if c.NoIndex {
		noindex = 1
	}
	res, err := r.db.ExecContext(ctx, `
INSERT INTO constructs (slug, name, description, stack_tags, repo_url, live_url, healthcheck_url, status, last_latency_ms, last_checked_at, icon_media_id, sort_order, created_at, updated_at, seo_title, seo_description, og_image_id, noindex, lang, translation_group)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`, c.Slug, c.Name, c.Description, joinTags(c.StackTags), c.RepoURL, c.LiveURL, c.HealthcheckURL, string(c.Status), c.LastLatencyMS, formatNullTime(c.LastCheckedAt), iconID, c.SortOrder, formatTime(now), formatTime(now), c.SEOTitle, c.SEODescription, c.OGImageID, noindex, c.Lang, c.TranslationGroup)
	if err != nil {
		return mapSQLiteError(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	c.ID = id
	return nil
}

func (r *ConstructRepo) Update(ctx context.Context, c *domain.Construct) error {
	now := time.Now().UTC()
	c.UpdatedAt = now
	if c.Status == "" {
		c.Status = domain.ConstructStatusUnknown
	}

	var iconID sql.NullString
	if c.IconMediaID != nil && *c.IconMediaID != "" {
		iconID = sql.NullString{String: *c.IconMediaID, Valid: true}
	}

	noindex := 0
	if c.NoIndex {
		noindex = 1
	}
	res, err := r.db.ExecContext(ctx, `
UPDATE constructs
SET slug = ?, name = ?, description = ?, stack_tags = ?, repo_url = ?, live_url = ?, healthcheck_url = ?, status = ?, last_latency_ms = ?, last_checked_at = ?, icon_media_id = ?, sort_order = ?, updated_at = ?, seo_title = ?, seo_description = ?, og_image_id = ?, noindex = ?, lang = ?, translation_group = ?
WHERE id = ?
`, c.Slug, c.Name, c.Description, joinTags(c.StackTags), c.RepoURL, c.LiveURL, c.HealthcheckURL, string(c.Status), c.LastLatencyMS, formatNullTime(c.LastCheckedAt), iconID, c.SortOrder, formatTime(now), c.SEOTitle, c.SEODescription, c.OGImageID, noindex, c.Lang, c.TranslationGroup, c.ID)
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

func (r *ConstructRepo) Delete(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM constructs WHERE id = ?", id)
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

func (r *ConstructRepo) GetByID(ctx context.Context, id int64) (*domain.Construct, error) {
	return r.scanConstruct(r.db.QueryRowContext(ctx, `
SELECT id, slug, name, description, stack_tags, repo_url, live_url, healthcheck_url, status, last_latency_ms, last_checked_at, icon_media_id, sort_order, created_at, updated_at, seo_title, seo_description, og_image_id, noindex, lang, translation_group
FROM constructs WHERE id = ?
`, id))
}

func (r *ConstructRepo) GetBySlug(ctx context.Context, slug string) (*domain.Construct, error) {
	return r.scanConstruct(r.db.QueryRowContext(ctx, `
SELECT id, slug, name, description, stack_tags, repo_url, live_url, healthcheck_url, status, last_latency_ms, last_checked_at, icon_media_id, sort_order, created_at, updated_at, seo_title, seo_description, og_image_id, noindex, lang, translation_group
FROM constructs WHERE slug = ?
`, slug))
}

func (r *ConstructRepo) scanConstruct(row rowScanner) (*domain.Construct, error) {
	var c domain.Construct
	var stackRaw, status string
	var iconID sql.NullString
	var checkedRaw, createdRaw, updatedRaw any
	var noindexInt int

	err := row.Scan(&c.ID, &c.Slug, &c.Name, &c.Description, &stackRaw, &c.RepoURL, &c.LiveURL, &c.HealthcheckURL, &status, &c.LastLatencyMS, &checkedRaw, &iconID, &c.SortOrder, &createdRaw, &updatedRaw, &c.SEOTitle, &c.SEODescription, &c.OGImageID, &noindexInt, &c.Lang, &c.TranslationGroup)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	c.NoIndex = noindexInt == 1
	c.StackTags = splitTags(stackRaw)
	c.Status = domain.ConstructStatus(status)
	if iconID.Valid {
		val := iconID.String
		c.IconMediaID = &val
	}
	if c.LastCheckedAt, err = parseNullTime(checkedRaw); err != nil {
		return nil, err
	}
	if c.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	if c.UpdatedAt, err = parseTime(updatedRaw); err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *ConstructRepo) List(ctx context.Context) ([]domain.Construct, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, slug, name, description, stack_tags, repo_url, live_url, healthcheck_url, status, last_latency_ms, last_checked_at, icon_media_id, sort_order, created_at, updated_at, seo_title, seo_description, og_image_id, noindex, lang, translation_group
FROM constructs
ORDER BY sort_order ASC, id ASC
`)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.Construct
	for rows.Next() {
		c, err := r.scanConstruct(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (r *ConstructRepo) RecordHealthCheck(ctx context.Context, check *domain.ConstructHealthCheck) error {
	if check.CheckedAt.IsZero() {
		check.CheckedAt = time.Now().UTC()
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}

	res, err := tx.ExecContext(ctx, `
INSERT INTO construct_health_checks (construct_id, status, latency_ms, status_code, checked_at)
VALUES (?, ?, ?, ?, ?)
`, check.ConstructID, string(check.Status), check.LatencyMS, check.StatusCode, formatTime(check.CheckedAt))
	if err != nil {
		_ = tx.Rollback()
		return mapSQLiteError(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	check.ID = id

	_, err = tx.ExecContext(ctx, `
UPDATE constructs
SET status = ?, last_latency_ms = ?, last_checked_at = ?, updated_at = ?
WHERE id = ?
`, string(check.Status), check.LatencyMS, formatTime(check.CheckedAt), formatTime(time.Now().UTC()), check.ConstructID)
	if err != nil {
		_ = tx.Rollback()
		return mapSQLiteError(err)
	}

	return tx.Commit()
}

func (r *ConstructRepo) ListHealthChecks(ctx context.Context, constructID int64, limit int) ([]domain.ConstructHealthCheck, error) {
	if limit <= 0 {
		limit = 30
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT id, construct_id, status, latency_ms, status_code, checked_at
FROM construct_health_checks
WHERE construct_id = ?
ORDER BY checked_at DESC, id DESC
LIMIT ?
`, constructID, limit)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.ConstructHealthCheck
	for rows.Next() {
		var chk domain.ConstructHealthCheck
		var status string
		var checkedRaw any
		if err := rows.Scan(&chk.ID, &chk.ConstructID, &status, &chk.LatencyMS, &chk.StatusCode, &checkedRaw); err != nil {
			return nil, err
		}
		chk.Status = domain.ConstructStatus(status)
		if chk.CheckedAt, err = parseTime(checkedRaw); err != nil {
			return nil, err
		}
		out = append(out, chk)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Reverse to chronological order for sparkline rendering.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

func (r *ConstructRepo) PruneHealthChecks(ctx context.Context, olderThan time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, "DELETE FROM construct_health_checks WHERE checked_at < ?", formatTime(olderThan))
	if err != nil {
		return 0, mapSQLiteError(err)
	}
	return res.RowsAffected()
}
