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

// CommentsRepo implements domain.CommentsRepository backed by SQL.
type CommentsRepo struct {
	db         *DB
	mu         sync.RWMutex
	epoch      int64
	tableCache map[string]bool
}

// NewCommentsRepo constructs a CommentsRepo.
func NewCommentsRepo(db *DB) *CommentsRepo {
	return &CommentsRepo{db: db, epoch: -1}
}

func (r *CommentsRepo) Create(ctx context.Context, c *domain.Comment) error {
	now := time.Now().UTC()
	if c.Status == "" {
		c.Status = domain.CommentStatusPublished
	}
	c.CreatedAt = now
	c.UpdatedAt = now

	var parentVal, authVal any
	if c.ParentID != nil && *c.ParentID > 0 {
		parentVal = *c.ParentID
	}
	if c.AuthorID != nil && *c.AuthorID > 0 {
		authVal = *c.AuthorID
	}

	id, err := r.db.InsertReturningID(ctx, `
INSERT INTO comments (
	target_type, target_id, parent_id, depth, author_id, guest_name,
	body_md, body_html, body_hash, status, report_count, likes_count,
	created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`,
		c.TargetType, c.TargetID, parentVal, c.Depth, authVal, c.GuestName,
		c.BodyMD, c.BodyHTML, c.BodyHash, c.Status, c.ReportCount, c.LikesCount,
		r.db.FormatTime(now), r.db.FormatTime(now),
	)
	if err != nil {
		return mapSQLiteError(err)
	}
	c.ID = id
	return nil
}

func (r *CommentsRepo) Update(ctx context.Context, c *domain.Comment) error {
	now := time.Now().UTC()
	c.UpdatedAt = now
	res, err := r.db.ExecContext(ctx, `
UPDATE comments
SET body_md = ?, body_html = ?, body_hash = ?, status = ?, edited_at = ?, updated_at = ?
WHERE id = ?
`, c.BodyMD, c.BodyHTML, c.BodyHash, c.Status, r.db.FormatNullTime(c.EditedAt), r.db.FormatTime(now), c.ID)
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

const commentSelectCols = `
SELECT c.id, c.target_type, c.target_id, c.parent_id, c.depth, c.author_id,
       COALESCE(u.username, ''), COALESCE(u.display_name, ''), c.guest_name,
       c.body_md, c.body_html, c.body_hash, c.status, c.report_count, c.likes_count,
       c.edited_at, c.deleted_at, c.created_at, c.updated_at
FROM comments c
LEFT JOIN users u ON u.id = c.author_id`

func scanComment(row rowScanner) (*domain.Comment, error) {
	var c domain.Comment
	var parentID, authID sql.NullInt64
	var editedRaw, deletedRaw, createdRaw, updatedRaw any

	err := row.Scan(
		&c.ID, &c.TargetType, &c.TargetID, &parentID, &c.Depth, &authID,
		&c.AuthorUsername, &c.AuthorDisplay, &c.GuestName,
		&c.BodyMD, &c.BodyHTML, &c.BodyHash, &c.Status, &c.ReportCount, &c.LikesCount,
		&editedRaw, &deletedRaw, &createdRaw, &updatedRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if parentID.Valid {
		v := parentID.Int64
		c.ParentID = &v
	}
	if authID.Valid {
		v := authID.Int64
		c.AuthorID = &v
	}
	if c.EditedAt, err = parseNullTime(editedRaw); err != nil {
		return nil, err
	}
	if c.DeletedAt, err = parseNullTime(deletedRaw); err != nil {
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

func (r *CommentsRepo) GetByID(ctx context.Context, id int64) (*domain.Comment, error) {
	return scanComment(r.db.QueryRowContext(ctx, commentSelectCols+" WHERE c.id = ?", id))
}

func (r *CommentsRepo) List(ctx context.Context, filter domain.CommentFilter) ([]domain.Comment, int, error) {
	baseWhere := " WHERE 1=1"
	var baseArgs []any

	if strings.TrimSpace(filter.TargetType) != "" {
		baseWhere += " AND c.target_type = ?"
		baseArgs = append(baseArgs, filter.TargetType)
	}
	if filter.TargetID > 0 {
		baseWhere += " AND c.target_id = ?"
		baseArgs = append(baseArgs, filter.TargetID)
	}

	countWhere := baseWhere
	countArgs := append([]any(nil), baseArgs...)
	listWhere := baseWhere
	listArgs := append([]any(nil), baseArgs...)

	if strings.TrimSpace(filter.Status) != "" {
		countWhere += " AND c.status = ?"
		countArgs = append(countArgs, filter.Status)
		listWhere += " AND c.status = ?"
		listArgs = append(listArgs, filter.Status)
	} else {
		// Public total counts only published/deleted so pending comments never inflate the public counter.
		countWhere += " AND c.status IN ('published', 'deleted')"
		switch {
		case filter.IncludeAllPending:
			listWhere += " AND c.status IN ('published', 'deleted', 'pending')"
		case filter.ViewerAuthorID > 0:
			listWhere += " AND (c.status IN ('published', 'deleted') OR (c.status = 'pending' AND c.author_id = ?))"
			listArgs = append(listArgs, filter.ViewerAuthorID)
		default:
			listWhere += " AND c.status IN ('published', 'deleted')"
		}
	}

	var total int
	// #nosec G202 -- countWhere is built exclusively from fixed SQL predicates with ? placeholders
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM comments c"+countWhere, countArgs...).Scan(&total); err != nil {
		return nil, 0, mapSQLiteError(err)
	}

	orderBy := " ORDER BY c.created_at DESC, c.id DESC"
	switch filter.Sort {
	case domain.CommentSortOldest:
		orderBy = " ORDER BY c.created_at ASC, c.id ASC"
	case domain.CommentSortPopular:
		orderBy = " ORDER BY c.likes_count DESC, c.created_at DESC, c.id DESC"
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = 25
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}

	queryArgs := append(append([]any(nil), listArgs...), limit, offset)
	// #nosec G202 -- listWhere and orderBy use fixed internal clauses only; all inputs bound via ?
	rows, err := r.db.QueryContext(ctx, commentSelectCols+listWhere+orderBy+" LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return nil, 0, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.Comment
	for rows.Next() {
		c, scanErr := scanComment(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, *c)
	}
	return out, total, rows.Err()
}

func (r *CommentsRepo) CountApprovedByAuthor(ctx context.Context, authorID int64) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM comments WHERE author_id = ? AND status = 'published'", authorID,
	).Scan(&count)
	return count, mapSQLiteError(err)
}

func (r *CommentsRepo) HasDuplicateHash(ctx context.Context, targetType string, targetID int64, bodyHash string, since time.Time) (bool, error) {
	if strings.TrimSpace(bodyHash) == "" {
		return false, nil
	}
	var count int
	err := r.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM comments
WHERE target_type = ? AND target_id = ? AND body_hash = ? AND created_at >= ? AND status <> 'deleted'
`, targetType, targetID, bodyHash, r.db.FormatTime(since)).Scan(&count)
	return count > 0, mapSQLiteError(err)
}

func (r *CommentsRepo) SoftDelete(ctx context.Context, id int64) error {
	now := r.db.FormatTime(time.Now().UTC())
	res, err := r.db.ExecContext(ctx, `
UPDATE comments
SET status = 'deleted', body_md = '', body_html = '', deleted_at = ?, updated_at = ?
WHERE id = ?
`, now, now, id)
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

func (r *CommentsRepo) IncrementLikesCount(ctx context.Context, id int64, delta int) error {
	_, err := r.db.ExecContext(ctx, `
UPDATE comments
SET likes_count = CASE WHEN likes_count + ? < 0 THEN 0 ELSE likes_count + ? END
WHERE id = ?
`, delta, delta, id)
	return mapSQLiteError(err)
}

func (r *CommentsRepo) IncrementReportAndAutoHide(ctx context.Context, id int64, autoHideThreshold int) (int, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `UPDATE comments SET report_count = report_count + 1 WHERE id = ?`, id); err != nil {
		return 0, false, mapSQLiteError(err)
	}
	var cnt int
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT report_count, status FROM comments WHERE id = ?`, id).Scan(&cnt, &status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, domain.ErrNotFound
		}
		return 0, false, mapSQLiteError(err)
	}
	hidden := false
	if autoHideThreshold > 0 && cnt >= autoHideThreshold && status == domain.CommentStatusPublished {
		if _, err := tx.ExecContext(ctx, `UPDATE comments SET status = 'hidden', updated_at = ? WHERE id = ?`, r.db.FormatTime(time.Now().UTC()), id); err != nil {
			return 0, false, mapSQLiteError(err)
		}
		hidden = true
	}
	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return cnt, hidden, nil
}

func (r *CommentsRepo) CreateLocalReport(ctx context.Context, rep *domain.CommentReport) error {
	now := time.Now().UTC()
	rep.CreatedAt = now
	if rep.Status == "" {
		rep.Status = "open"
	}
	if r.db.Engine() == database.EngineMySQL && rep.ReporterID > 0 {
		// MySQL does not support partial unique indexes (WHERE reporter_id > 0);
		// enforce logged-in reporter uniqueness while permitting multiple anonymous reports.
		tx, err := r.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()

		var existing int64
		qErr := tx.QueryRowContext(ctx, `
SELECT id FROM comment_reports WHERE comment_id = ? AND reporter_id = ? LIMIT 1 FOR UPDATE
`, rep.CommentID, rep.ReporterID).Scan(&existing)
		if qErr == nil {
			return domain.ErrConflict
		}
		if !errors.Is(qErr, sql.ErrNoRows) {
			return mapSQLiteError(qErr)
		}
		id, err := tx.InsertReturningID(ctx, `
INSERT INTO comment_reports (comment_id, reporter_id, reason_code, details, status, created_at)
VALUES (?, ?, ?, ?, ?, ?)
`, rep.CommentID, rep.ReporterID, rep.ReasonCode, rep.Details, rep.Status, r.db.FormatTime(now))
		if err != nil {
			return mapSQLiteError(err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		rep.ID = id
		return nil
	}
	id, err := r.db.InsertReturningID(ctx, `
INSERT INTO comment_reports (comment_id, reporter_id, reason_code, details, status, created_at)
VALUES (?, ?, ?, ?, ?, ?)
`, rep.CommentID, rep.ReporterID, rep.ReasonCode, rep.Details, rep.Status, r.db.FormatTime(now))
	if err != nil {
		return mapSQLiteError(err)
	}
	rep.ID = id
	return nil
}

func (r *CommentsRepo) ListLocalReports(ctx context.Context, limit int) ([]domain.CommentReport, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT id, comment_id, reporter_id, reason_code, details, status, created_at
FROM comment_reports
ORDER BY CASE status WHEN 'open' THEN 0 ELSE 1 END, created_at DESC, id DESC
LIMIT ?
`, limit)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.CommentReport
	for rows.Next() {
		var rep domain.CommentReport
		var createdRaw any
		if err := rows.Scan(&rep.ID, &rep.CommentID, &rep.ReporterID, &rep.ReasonCode, &rep.Details, &rep.Status, &createdRaw); err != nil {
			return nil, err
		}
		if rep.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, rep)
	}
	return out, rows.Err()
}

func (r *CommentsRepo) ResolveLocalReport(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, `UPDATE comment_reports SET status = 'resolved' WHERE id = ?`, id)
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

func (r *CommentsRepo) SetTargetDisabled(ctx context.Context, targetType string, targetID int64, disabled bool) error {
	flag := 0
	if disabled {
		flag = 1
	}
	upsert := r.db.Dialect().UpsertClause([]string{"target_type", "target_id"}, []string{"disabled"})
	query := `
INSERT INTO comment_target_settings (target_type, target_id, disabled)
VALUES (?, ?, ?) ` + upsert
	if _, err := r.db.ExecContext(ctx, query, targetType, targetID, flag); err != nil {
		return mapSQLiteError(err)
	}
	return nil
}

func (r *CommentsRepo) IsTargetDisabled(ctx context.Context, targetType string, targetID int64) (bool, error) {
	var flag int
	err := r.db.QueryRowContext(ctx, `
SELECT disabled FROM comment_target_settings WHERE target_type = ? AND target_id = ?
`, targetType, targetID).Scan(&flag)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return flag == 1, mapSQLiteError(err)
}

func (r *CommentsRepo) hasTable(ctx context.Context, name string) bool {
	curEpoch := int64(0)
	if r.db != nil {
		curEpoch = r.db.SchemaEpoch()
	}
	r.mu.RLock()
	if r.epoch == curEpoch && r.tableCache != nil {
		if val, ok := r.tableCache[name]; ok {
			r.mu.RUnlock()
			return val
		}
	}
	r.mu.RUnlock()

	exists, err := r.db.TableExists(ctx, name)
	if err != nil {
		// Do not poison schema cache on transient DB/context errors.
		return false
	}
	r.mu.Lock()
	if curEpoch >= r.epoch {
		if r.epoch != curEpoch || r.tableCache == nil {
			r.epoch = curEpoch
			r.tableCache = make(map[string]bool)
		}
		r.tableCache[name] = exists
	}
	r.mu.Unlock()
	return exists
}

func (r *CommentsRepo) ListEngagementStats(ctx context.Context, limit int) ([]domain.EngagementStat, error) {
	if limit <= 0 {
		limit = 10
	}
	hasReactions := r.hasTable(ctx, "reaction_counts")
	var query string
	if hasReactions {
		query = `
SELECT p.id, p.slug, p.title,
       COALESCE((SELECT COUNT(*) FROM comments c WHERE c.target_type = 'post' AND c.target_id = p.id AND c.status = 'published'), 0) AS c_cnt,
       COALESCE((SELECT SUM(rc.count) FROM reaction_counts rc WHERE rc.target_type = 'post' AND rc.target_id = p.id AND rc.kind <> 'dislike'), 0) AS l_cnt
FROM posts p
WHERE p.status = 'published'
ORDER BY (c_cnt + l_cnt) DESC, p.id DESC
LIMIT ?`
	} else {
		query = `
SELECT p.id, p.slug, p.title,
       COALESCE((SELECT COUNT(*) FROM comments c WHERE c.target_type = 'post' AND c.target_id = p.id AND c.status = 'published'), 0) AS c_cnt,
       0 AS l_cnt
FROM posts p
WHERE p.status = 'published'
ORDER BY c_cnt DESC, p.id DESC
LIMIT ?`
	}

	rows, err := r.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.EngagementStat
	for rows.Next() {
		var st domain.EngagementStat
		if err := rows.Scan(&st.PostID, &st.Slug, &st.Title, &st.CommentsCount, &st.LikesCount); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}
