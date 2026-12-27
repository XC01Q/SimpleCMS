package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// ConstructRepo implements domain.ConstructRepository backed by a dialect-aware *DB.
type ConstructRepo struct {
	db       *DB
	mu       sync.RWMutex
	epoch    int64
	colCache map[string]bool
}

// NewConstructRepo returns a new ConstructRepo.
func NewConstructRepo(db *DB) *ConstructRepo {
	return &ConstructRepo{db: db, epoch: -1}
}

func (r *ConstructRepo) hasColumn(ctx context.Context, col string) bool {
	curEpoch := int64(0)
	if r.db != nil {
		curEpoch = r.db.SchemaEpoch()
	}
	r.mu.RLock()
	if r.epoch == curEpoch && r.colCache != nil {
		val := r.colCache[col]
		r.mu.RUnlock()
		return val
	}
	r.mu.RUnlock()

	colNames, err := r.db.TableColumns(ctx, "constructs")
	if err != nil {
		return false
	}
	cols := make(map[string]bool, len(colNames))
	for _, name := range colNames {
		cols[name] = true
	}
	r.mu.Lock()
	if curEpoch >= r.epoch {
		r.epoch = curEpoch
		r.colCache = cols
	}
	r.mu.Unlock()
	return cols[col]
}

func (r *ConstructRepo) selectColsSQL(ctx context.Context) (cols string, hasMod bool) {
	hasMod = r.hasColumn(ctx, "author_id") && r.hasColumn(ctx, "publish_status") && r.hasColumn(ctx, "moderator_verified")
	cols = `id, slug, name, description, stack_tags, repo_url, live_url, healthcheck_url, status, last_latency_ms, last_checked_at, icon_media_id, sort_order, created_at, updated_at, seo_title, seo_description, og_image_id, noindex, lang, translation_group`
	if hasMod {
		cols += `, COALESCE(author_id, 0), COALESCE(publish_status, 'published'), COALESCE(moderator_verified, 0)`
	}
	return cols, hasMod
}

func (r *ConstructRepo) Create(ctx context.Context, c *domain.Construct) error {
	now := time.Now().UTC()
	if c.Status == "" {
		c.Status = domain.ConstructStatusUnknown
	}
	if c.PublishStatus == "" {
		c.PublishStatus = domain.PublishStatusPublished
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

	colNames := `slug, name, description, stack_tags, repo_url, live_url, healthcheck_url, status, last_latency_ms, last_checked_at, icon_media_id, sort_order, created_at, updated_at, seo_title, seo_description, og_image_id, noindex, lang, translation_group`
	placeholders := `?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?`
	args := []any{
		c.Slug, c.Name, c.Description, joinTags(c.StackTags), c.RepoURL, c.LiveURL, c.HealthcheckURL, string(c.Status), c.LastLatencyMS, r.db.FormatNullTime(c.LastCheckedAt), iconID, c.SortOrder, r.db.FormatTime(now), r.db.FormatTime(now), c.SEOTitle, c.SEODescription, c.OGImageID, noindex, c.Lang, c.TranslationGroup,
	}
	if r.hasColumn(ctx, "author_id") && r.hasColumn(ctx, "publish_status") && r.hasColumn(ctx, "moderator_verified") {
		colNames += `, author_id, publish_status, moderator_verified`
		placeholders += `, ?, ?, ?`
		var authVal any
		if c.AuthorID > 0 {
			authVal = c.AuthorID
		}
		verInt := 0
		if c.ModeratorVerified {
			verInt = 1
		}
		args = append(args, authVal, c.PublishStatus, verInt)
	}

	id, err := r.db.InsertReturningID(ctx, "INSERT INTO constructs ("+colNames+") VALUES ("+placeholders+")", args...)
	if err != nil {
		return mapDBError(err)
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
	if c.PublishStatus == "" {
		c.PublishStatus = domain.PublishStatusPublished
	}

	var iconID sql.NullString
	if c.IconMediaID != nil && *c.IconMediaID != "" {
		iconID = sql.NullString{String: *c.IconMediaID, Valid: true}
	}

	noindex := 0
	if c.NoIndex {
		noindex = 1
	}

	setClause := `slug = ?, name = ?, description = ?, stack_tags = ?, repo_url = ?, live_url = ?, healthcheck_url = ?, status = ?, last_latency_ms = ?, last_checked_at = ?, icon_media_id = ?, sort_order = ?, updated_at = ?, seo_title = ?, seo_description = ?, og_image_id = ?, noindex = ?, lang = ?, translation_group = ?`
	args := []any{
		c.Slug, c.Name, c.Description, joinTags(c.StackTags), c.RepoURL, c.LiveURL, c.HealthcheckURL, string(c.Status), c.LastLatencyMS, r.db.FormatNullTime(c.LastCheckedAt), iconID, c.SortOrder, r.db.FormatTime(now), c.SEOTitle, c.SEODescription, c.OGImageID, noindex, c.Lang, c.TranslationGroup,
	}
	if r.hasColumn(ctx, "author_id") && r.hasColumn(ctx, "publish_status") && r.hasColumn(ctx, "moderator_verified") {
		verInt := 0
		if c.ModeratorVerified {
			verInt = 1
		}
		if c.AuthorID > 0 {
			setClause += `, author_id = ?`
			args = append(args, c.AuthorID)
		}
		setClause += `, publish_status = ?, moderator_verified = ?`
		args = append(args, c.PublishStatus, verInt)
	}
	args = append(args, c.ID)

	res, err := r.db.ExecContext(ctx, "UPDATE constructs SET "+setClause+" WHERE id = ?", args...)
	if err != nil {
		return mapDBError(err)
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
		return mapDBError(err)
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
	cols, hasMod := r.selectColsSQL(ctx)
	return r.scanConstructCols(r.db.QueryRowContext(ctx, "SELECT "+cols+" FROM constructs WHERE id = ?", id), hasMod)
}

func (r *ConstructRepo) GetBySlug(ctx context.Context, slug string) (*domain.Construct, error) {
	cols, hasMod := r.selectColsSQL(ctx)
	return r.scanConstructCols(r.db.QueryRowContext(ctx, "SELECT "+cols+" FROM constructs WHERE slug = ?", slug), hasMod)
}

func (r *ConstructRepo) scanConstructCols(row rowScanner, hasMod bool) (*domain.Construct, error) {
	var c domain.Construct
	var stackRaw, status string
	var iconID sql.NullString
	var checkedRaw, createdRaw, updatedRaw any
	var noindexInt, verifiedInt int

	dest := []any{
		&c.ID, &c.Slug, &c.Name, &c.Description, &stackRaw, &c.RepoURL, &c.LiveURL, &c.HealthcheckURL,
		&status, &c.LastLatencyMS, &checkedRaw, &iconID, &c.SortOrder, &createdRaw, &updatedRaw,
		&c.SEOTitle, &c.SEODescription, &c.OGImageID, &noindexInt, &c.Lang, &c.TranslationGroup,
	}
	if hasMod {
		dest = append(dest, &c.AuthorID, &c.PublishStatus, &verifiedInt)
	} else {
		c.PublishStatus = domain.PublishStatusPublished
	}

	err := row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(err)
	}
	c.NoIndex = noindexInt == 1
	c.ModeratorVerified = verifiedInt == 1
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

func (r *ConstructRepo) listConstructs(ctx context.Context, where string, args ...any) ([]domain.Construct, error) {
	cols, hasMod := r.selectColsSQL(ctx)
	// #nosec G202 -- cols and where are internal static clauses; values are bound via ?
	query := "SELECT " + cols + " FROM constructs " + where + " ORDER BY sort_order ASC, id ASC"
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError(err)
	}
	defer rows.Close()

	var out []domain.Construct
	for rows.Next() {
		c, err := r.scanConstructCols(rows, hasMod)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (r *ConstructRepo) List(ctx context.Context) ([]domain.Construct, error) {
	return r.listConstructs(ctx, "")
}

func (r *ConstructRepo) ListPublic(ctx context.Context) ([]domain.Construct, error) {
	if r.hasColumn(ctx, "publish_status") {
		return r.listConstructs(ctx, "WHERE COALESCE(NULLIF(publish_status, ''), 'published') = 'published'")
	}
	return r.listConstructs(ctx, "")
}

func (r *ConstructRepo) ListByAuthor(ctx context.Context, authorID int64) ([]domain.Construct, error) {
	if !r.hasColumn(ctx, "author_id") || authorID <= 0 {
		return nil, nil
	}
	return r.listConstructs(ctx, "WHERE author_id = ?", authorID)
}

func (r *ConstructRepo) RecordHealthCheck(ctx context.Context, check *domain.ConstructHealthCheck) error {
	if check.CheckedAt.IsZero() {
		check.CheckedAt = time.Now().UTC()
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return mapDBError(err)
	}
	defer func() { _ = tx.Rollback() }()

	checkedAtVal := r.db.FormatTime(check.CheckedAt)
	id, err := tx.InsertReturningID(ctx, `
INSERT INTO construct_health_checks (construct_id, status, latency_ms, status_code, checked_at)
VALUES (?, ?, ?, ?, ?)
`, check.ConstructID, string(check.Status), check.LatencyMS, check.StatusCode, checkedAtVal)
	if err != nil {
		return mapDBError(err)
	}
	check.ID = id

	_, err = tx.ExecContext(ctx, `
UPDATE constructs
SET status = ?, last_latency_ms = ?, last_checked_at = ?, updated_at = ?
WHERE id = ?
`, string(check.Status), check.LatencyMS, checkedAtVal, r.db.FormatTime(time.Now().UTC()), check.ConstructID)
	if err != nil {
		return mapDBError(err)
	}

	return mapDBError(tx.Commit())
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
		return nil, mapDBError(err)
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
	res, err := r.db.ExecContext(ctx, "DELETE FROM construct_health_checks WHERE checked_at < ?", r.db.FormatTime(olderThan))
	if err != nil {
		return 0, mapDBError(err)
	}
	return res.RowsAffected()
}
