package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// ConstructRepo implements domain.ConstructRepository backed by SQLite.
type ConstructRepo struct {
	db       *sql.DB
	owner    *DB
	mu       sync.RWMutex
	epoch    int64
	colCache map[string]bool
}

// NewConstructRepo returns a new ConstructRepo.
func NewConstructRepo(db *DB) *ConstructRepo {
	return &ConstructRepo{db: db.SQL(), owner: db, epoch: -1}
}

func (r *ConstructRepo) hasColumn(ctx context.Context, col string) bool {
	curEpoch := int64(0)
	if r.owner != nil {
		curEpoch = r.owner.SchemaEpoch()
	}
	r.mu.RLock()
	if r.epoch == curEpoch && r.colCache != nil {
		val := r.colCache[col]
		r.mu.RUnlock()
		return val
	}
	r.mu.RUnlock()

	cols := make(map[string]bool)
	rows, err := r.db.QueryContext(ctx, `PRAGMA table_info(constructs)`)
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if scanErr := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); scanErr != nil {
			return false
		}
		cols[name] = true
	}
	if err := rows.Err(); err != nil {
		return false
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
		c.Slug, c.Name, c.Description, joinTags(c.StackTags), c.RepoURL, c.LiveURL, c.HealthcheckURL, string(c.Status), c.LastLatencyMS, formatNullTime(c.LastCheckedAt), iconID, c.SortOrder, formatTime(now), formatTime(now), c.SEOTitle, c.SEODescription, c.OGImageID, noindex, c.Lang, c.TranslationGroup,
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

	res, err := r.db.ExecContext(ctx, "INSERT INTO constructs ("+colNames+") VALUES ("+placeholders+")", args...)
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
		c.Slug, c.Name, c.Description, joinTags(c.StackTags), c.RepoURL, c.LiveURL, c.HealthcheckURL, string(c.Status), c.LastLatencyMS, formatNullTime(c.LastCheckedAt), iconID, c.SortOrder, formatTime(now), c.SEOTitle, c.SEODescription, c.OGImageID, noindex, c.Lang, c.TranslationGroup,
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
		return nil, mapSQLiteError(err)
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
		return nil, mapSQLiteError(err)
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
		return r.listConstructs(ctx, "WHERE publish_status = 'published'")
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
