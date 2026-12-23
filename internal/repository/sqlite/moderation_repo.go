package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// ModerationRepo implements domain.ModerationRepository backed by SQLite.
type ModerationRepo struct {
	db *sql.DB
}

// NewModerationRepo constructs a ModerationRepo.
func NewModerationRepo(db *DB) *ModerationRepo {
	return &ModerationRepo{db: db.SQL()}
}

func (r *ModerationRepo) CreateSubmission(ctx context.Context, sub *domain.ModerationSubmission) error {
	now := time.Now().UTC()
	if sub.Status == "" {
		sub.Status = domain.ModStatusPending
	}
	if sub.SubmittedAt.IsZero() {
		sub.SubmittedAt = now
	}
	sub.CreatedAt = now
	sub.UpdatedAt = now

	flagsBytes, err := json.Marshal(sub.Flags)
	if err != nil || len(sub.Flags) == 0 {
		flagsBytes = []byte("[]")
	}
	isRev := 0
	if sub.IsRevision {
		isRev = 1
	}
	var revID any
	if sub.ReviewerID > 0 {
		revID = sub.ReviewerID
	}

	res, err := r.db.ExecContext(ctx, `
INSERT INTO moderation_submissions (
	target_type, target_id, author_id, status, is_revision,
	proposed_title, proposed_slug, proposed_summary, proposed_body_md, proposed_tags, proposed_meta,
	previous_title, previous_body_md, content_hash, flags_json,
	reviewer_id, review_comment, submitted_at, reviewed_at, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`,
		sub.TargetType, sub.TargetID, sub.AuthorID, sub.Status, isRev,
		sub.ProposedTitle, sub.ProposedSlug, sub.ProposedSummary, sub.ProposedBodyMD, sub.ProposedTags, sub.ProposedMeta,
		sub.PreviousTitle, sub.PreviousBodyMD, sub.ContentHash, string(flagsBytes),
		revID, sub.ReviewComment, formatTime(sub.SubmittedAt), formatNullTime(sub.ReviewedAt), formatTime(now), formatTime(now),
	)
	if err != nil {
		return mapSQLiteError(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	sub.ID = id
	return nil
}

func (r *ModerationRepo) UpdateSubmission(ctx context.Context, sub *domain.ModerationSubmission) error {
	now := time.Now().UTC()
	sub.UpdatedAt = now

	flagsBytes, err := json.Marshal(sub.Flags)
	if err != nil || len(sub.Flags) == 0 {
		flagsBytes = []byte("[]")
	}
	isRev := 0
	if sub.IsRevision {
		isRev = 1
	}
	var revID any
	if sub.ReviewerID > 0 {
		revID = sub.ReviewerID
	}

	res, err := r.db.ExecContext(ctx, `
UPDATE moderation_submissions
SET status = ?, is_revision = ?,
	proposed_title = ?, proposed_slug = ?, proposed_summary = ?, proposed_body_md = ?, proposed_tags = ?, proposed_meta = ?,
	previous_title = ?, previous_body_md = ?, content_hash = ?, flags_json = ?,
	reviewer_id = ?, review_comment = ?, submitted_at = ?, reviewed_at = ?, updated_at = ?
WHERE id = ?
`,
		sub.Status, isRev,
		sub.ProposedTitle, sub.ProposedSlug, sub.ProposedSummary, sub.ProposedBodyMD, sub.ProposedTags, sub.ProposedMeta,
		sub.PreviousTitle, sub.PreviousBodyMD, sub.ContentHash, string(flagsBytes),
		revID, sub.ReviewComment, formatTime(sub.SubmittedAt), formatNullTime(sub.ReviewedAt), formatTime(now), sub.ID,
	)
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

const submissionSelectCols = `
SELECT s.id, s.target_type, s.target_id, s.author_id, COALESCE(u.username, ''), s.status, s.is_revision,
       s.proposed_title, s.proposed_slug, s.proposed_summary, s.proposed_body_md, s.proposed_tags, s.proposed_meta,
       s.previous_title, s.previous_body_md, s.content_hash, s.flags_json,
       COALESCE(s.reviewer_id, 0), COALESCE(rev.username, ''), s.review_comment,
       s.submitted_at, s.reviewed_at, s.created_at, s.updated_at
FROM moderation_submissions s
LEFT JOIN users u ON u.id = s.author_id
LEFT JOIN users rev ON rev.id = s.reviewer_id`

func scanSubmission(row rowScanner) (*domain.ModerationSubmission, error) {
	var sub domain.ModerationSubmission
	var isRev int
	var flagsRaw string
	var subAtRaw, revAtRaw, createdRaw, updatedRaw any

	err := row.Scan(
		&sub.ID, &sub.TargetType, &sub.TargetID, &sub.AuthorID, &sub.AuthorUsername, &sub.Status, &isRev,
		&sub.ProposedTitle, &sub.ProposedSlug, &sub.ProposedSummary, &sub.ProposedBodyMD, &sub.ProposedTags, &sub.ProposedMeta,
		&sub.PreviousTitle, &sub.PreviousBodyMD, &sub.ContentHash, &flagsRaw,
		&sub.ReviewerID, &sub.ReviewerName, &sub.ReviewComment,
		&subAtRaw, &revAtRaw, &createdRaw, &updatedRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	sub.IsRevision = isRev == 1
	if flagsRaw != "" && flagsRaw != "[]" {
		_ = json.Unmarshal([]byte(flagsRaw), &sub.Flags)
	}
	if sub.SubmittedAt, err = parseTime(subAtRaw); err != nil {
		return nil, err
	}
	if sub.ReviewedAt, err = parseNullTime(revAtRaw); err != nil {
		return nil, err
	}
	if sub.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	if sub.UpdatedAt, err = parseTime(updatedRaw); err != nil {
		return nil, err
	}
	return &sub, nil
}

func (r *ModerationRepo) GetSubmissionByID(ctx context.Context, id int64) (*domain.ModerationSubmission, error) {
	return scanSubmission(r.db.QueryRowContext(ctx, submissionSelectCols+" WHERE s.id = ?", id))
}

func (r *ModerationRepo) GetActiveSubmissionForTarget(ctx context.Context, targetType string, targetID int64) (*domain.ModerationSubmission, error) {
	return scanSubmission(r.db.QueryRowContext(ctx,
		submissionSelectCols+`
WHERE s.target_type = ? AND s.target_id = ? AND s.status IN ('pending', 'changes_requested', 'rejected')
ORDER BY s.id DESC LIMIT 1`,
		targetType, targetID,
	))
}

func (r *ModerationRepo) ListSubmissions(ctx context.Context, filter domain.ModerationSubmissionFilter) ([]domain.ModerationSubmission, error) {
	query := submissionSelectCols + " WHERE 1=1"
	var args []any

	if t := strings.TrimSpace(filter.TargetType); t != "" {
		query += " AND s.target_type = ?"
		args = append(args, t)
	}
	if st := strings.TrimSpace(filter.Status); st != "" {
		query += " AND s.status = ?"
		args = append(args, st)
	}
	if aq := strings.TrimSpace(filter.AuthorQuery); aq != "" {
		like := "%" + strings.ToLower(aq) + "%"
		query += " AND LOWER(COALESCE(u.username, '')) LIKE ?"
		args = append(args, like)
	}

	query += " ORDER BY CASE s.status WHEN 'pending' THEN 0 WHEN 'changes_requested' THEN 1 ELSE 2 END, s.submitted_at DESC, s.id DESC"
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	query += " LIMIT ?"
	args = append(args, limit)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.ModerationSubmission
	for rows.Next() {
		sub, scanErr := scanSubmission(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *sub)
	}
	return out, rows.Err()
}

func (r *ModerationRepo) ListSubmissionsByAuthor(ctx context.Context, authorID int64) ([]domain.ModerationSubmission, error) {
	rows, err := r.db.QueryContext(ctx,
		submissionSelectCols+" WHERE s.author_id = ? ORDER BY s.updated_at DESC, s.id DESC LIMIT 100",
		authorID,
	)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.ModerationSubmission
	for rows.Next() {
		sub, scanErr := scanSubmission(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *sub)
	}
	return out, rows.Err()
}

func (r *ModerationRepo) CountPendingSubmissions(ctx context.Context) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM moderation_submissions WHERE status = 'pending'").Scan(&count)
	return count, mapSQLiteError(err)
}

func (r *ModerationRepo) CountApprovedByAuthor(ctx context.Context, authorID int64) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM moderation_submissions WHERE author_id = ? AND status = 'approved'", authorID).Scan(&count)
	return count, mapSQLiteError(err)
}

func (r *ModerationRepo) FindDuplicateHash(ctx context.Context, contentHash, targetType string, excludeTargetID int64) (int64, error) {
	if strings.TrimSpace(contentHash) == "" {
		return 0, nil
	}
	var id int64
	err := r.db.QueryRowContext(ctx, `
SELECT target_id
FROM moderation_submissions
WHERE content_hash = ? AND target_type = ? AND target_id <> ? AND status IN ('pending', 'approved')
ORDER BY id DESC LIMIT 1
`, contentHash, targetType, excludeTargetID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, mapSQLiteError(err)
	}
	return id, nil
}

func (r *ModerationRepo) CreateReport(ctx context.Context, rep *domain.ModerationReport) error {
	now := time.Now().UTC()
	if rep.Status == "" {
		rep.Status = domain.ReportStatusOpen
	}
	rep.CreatedAt = now
	res, err := r.db.ExecContext(ctx, `
INSERT INTO moderation_reports (
	target_type, target_id, target_label, reporter_id, reason_code, details, status, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
`, rep.TargetType, rep.TargetID, rep.TargetLabel, rep.ReporterID, rep.ReasonCode, rep.Details, rep.Status, formatTime(now))
	if err != nil {
		return mapSQLiteError(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	rep.ID = id
	return nil
}

const reportSelectCols = `
SELECT r.id, r.target_type, r.target_id, r.target_label, r.reporter_id, COALESCE(u.username, ''),
       r.reason_code, r.details, r.status, COALESCE(r.resolved_by, 0), COALESCE(resv.username, ''),
       r.resolve_note, r.created_at, r.resolved_at
FROM moderation_reports r
LEFT JOIN users u ON u.id = r.reporter_id
LEFT JOIN users resv ON resv.id = r.resolved_by`

func scanReport(row rowScanner) (*domain.ModerationReport, error) {
	var rep domain.ModerationReport
	var createdRaw, resolvedRaw any
	err := row.Scan(
		&rep.ID, &rep.TargetType, &rep.TargetID, &rep.TargetLabel, &rep.ReporterID, &rep.ReporterName,
		&rep.ReasonCode, &rep.Details, &rep.Status, &rep.ResolvedBy, &rep.ResolverName,
		&rep.ResolveNote, &createdRaw, &resolvedRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if rep.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	if rep.ResolvedAt, err = parseNullTime(resolvedRaw); err != nil {
		return nil, err
	}
	return &rep, nil
}

func (r *ModerationRepo) GetReportByID(ctx context.Context, id int64) (*domain.ModerationReport, error) {
	return scanReport(r.db.QueryRowContext(ctx, reportSelectCols+" WHERE r.id = ?", id))
}

func (r *ModerationRepo) ListReports(ctx context.Context, filter domain.ModerationReportFilter) ([]domain.ModerationReport, error) {
	query := reportSelectCols + " WHERE 1=1"
	var args []any

	if t := strings.TrimSpace(filter.TargetType); t != "" {
		query += " AND r.target_type = ?"
		args = append(args, t)
	}
	if st := strings.TrimSpace(filter.Status); st != "" {
		query += " AND r.status = ?"
		args = append(args, st)
	}

	query += " ORDER BY CASE r.status WHEN 'open' THEN 0 ELSE 1 END, r.created_at DESC, r.id DESC"
	limit := filter.Limit
	if limit <= 0 {
		limit = 100
	}
	query += " LIMIT ?"
	args = append(args, limit)
	if filter.Offset > 0 {
		query += " OFFSET ?"
		args = append(args, filter.Offset)
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.ModerationReport
	for rows.Next() {
		rep, scanErr := scanReport(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *rep)
	}
	return out, rows.Err()
}

func (r *ModerationRepo) CountOpenReports(ctx context.Context) (int, error) {
	var count int
	err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM moderation_reports WHERE status = 'open'").Scan(&count)
	return count, mapSQLiteError(err)
}

func (r *ModerationRepo) ResolveReport(ctx context.Context, id int64, status string, resolvedBy int64, note string) error {
	now := time.Now().UTC()
	var resBy any
	if resolvedBy > 0 {
		resBy = resolvedBy
	}
	res, err := r.db.ExecContext(ctx, `
UPDATE moderation_reports
SET status = ?, resolved_by = ?, resolve_note = ?, resolved_at = ?
WHERE id = ?
`, status, resBy, note, formatTime(now), id)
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

func (r *ModerationRepo) CreateAction(ctx context.Context, act *domain.ModerationAction) error {
	now := time.Now().UTC()
	act.CreatedAt = now
	var repID any
	if act.ReportID != nil && *act.ReportID > 0 {
		repID = *act.ReportID
	}
	res, err := r.db.ExecContext(ctx, `
INSERT INTO moderation_actions (
	report_id, target_type, target_id, action_type, actor_id, reason, previous_state, expires_at, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
`, repID, act.TargetType, act.TargetID, act.ActionType, act.ActorID, act.Reason, act.PreviousState, formatNullTime(act.ExpiresAt), formatTime(now))
	if err != nil {
		return mapSQLiteError(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	act.ID = id
	return nil
}

const actionSelectCols = `
SELECT a.id, a.report_id, a.target_type, a.target_id, a.action_type, a.actor_id, COALESCE(u.username, ''),
       a.reason, a.previous_state, a.expires_at, a.reverted_at, COALESCE(a.reverted_by, 0),
       COALESCE(rev.username, ''), a.revert_reason, a.created_at
FROM moderation_actions a
LEFT JOIN users u ON u.id = a.actor_id
LEFT JOIN users rev ON rev.id = a.reverted_by`

func scanAction(row rowScanner) (*domain.ModerationAction, error) {
	var act domain.ModerationAction
	var repID sql.NullInt64
	var expRaw, revAtRaw, createdRaw any
	err := row.Scan(
		&act.ID, &repID, &act.TargetType, &act.TargetID, &act.ActionType, &act.ActorID, &act.ActorName,
		&act.Reason, &act.PreviousState, &expRaw, &revAtRaw, &act.RevertedBy,
		&act.RevertedByName, &act.RevertReason, &createdRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if repID.Valid {
		v := repID.Int64
		act.ReportID = &v
	}
	if act.ExpiresAt, err = parseNullTime(expRaw); err != nil {
		return nil, err
	}
	if act.RevertedAt, err = parseNullTime(revAtRaw); err != nil {
		return nil, err
	}
	if act.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	return &act, nil
}

func (r *ModerationRepo) GetActionByID(ctx context.Context, id int64) (*domain.ModerationAction, error) {
	return scanAction(r.db.QueryRowContext(ctx, actionSelectCols+" WHERE a.id = ?", id))
}

func (r *ModerationRepo) ListActions(ctx context.Context, limit int) ([]domain.ModerationAction, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, actionSelectCols+" ORDER BY a.created_at DESC, a.id DESC LIMIT ?", limit)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.ModerationAction
	for rows.Next() {
		act, scanErr := scanAction(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *act)
	}
	return out, rows.Err()
}

func (r *ModerationRepo) MarkActionReverted(ctx context.Context, id int64, revertedBy int64, reason string) error {
	now := time.Now().UTC()
	var revBy any
	if revertedBy > 0 {
		revBy = revertedBy
	}
	res, err := r.db.ExecContext(ctx, `
UPDATE moderation_actions
SET reverted_at = ?, reverted_by = ?, revert_reason = ?
WHERE id = ? AND reverted_at IS NULL
`, formatTime(now), revBy, reason, id)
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

func (r *ModerationRepo) HasActiveMute(ctx context.Context, userID int64, now time.Time) (*domain.ModerationAction, error) {
	act, err := scanAction(r.db.QueryRowContext(ctx, actionSelectCols+`
WHERE a.target_type = 'user' AND a.target_id = ? AND a.action_type = 'mute' AND a.reverted_at IS NULL
  AND (a.expires_at IS NULL OR a.expires_at > ?)
ORDER BY a.id DESC LIMIT 1
`, userID, formatTime(now)))
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	return act, err
}

func (r *ModerationRepo) ListActiveWarningsForUser(ctx context.Context, userID int64) ([]domain.ModerationAction, error) {
	rows, err := r.db.QueryContext(ctx, actionSelectCols+`
WHERE a.target_type = 'user' AND a.target_id = ? AND a.action_type IN ('warn', 'mute') AND a.reverted_at IS NULL
ORDER BY a.created_at DESC, a.id DESC LIMIT 10
`, userID)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.ModerationAction
	for rows.Next() {
		act, scanErr := scanAction(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, *act)
	}
	return out, rows.Err()
}

func (r *ModerationRepo) SetPostModerationState(ctx context.Context, postID int64, modStatus string, verified bool, reviewerID int64) error {
	verInt := 0
	if verified {
		verInt = 1
	}
	var revID any
	var revAt any
	if reviewerID > 0 {
		revID = reviewerID
		revAt = formatTime(time.Now().UTC())
	}
	res, err := r.db.ExecContext(ctx, `
UPDATE posts
SET moderation_status = ?, moderator_verified = ?, reviewed_by = ?, reviewed_at = ?
WHERE id = ?
`, modStatus, verInt, revID, revAt, postID)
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

func (r *ModerationRepo) SetConstructModerationState(ctx context.Context, constructID int64, publishStatus string, verified bool, reviewerID int64) error {
	verInt := 0
	if verified {
		verInt = 1
	}
	var revID any
	var revAt any
	if reviewerID > 0 {
		revID = reviewerID
		revAt = formatTime(time.Now().UTC())
	}
	res, err := r.db.ExecContext(ctx, `
UPDATE constructs
SET publish_status = ?, moderator_verified = ?, reviewed_by = ?, reviewed_at = ?
WHERE id = ?
`, publishStatus, verInt, revID, revAt, constructID)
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

func (r *ModerationRepo) RestoreDeletedPost(ctx context.Context, post *domain.Post) error {
	noindex := 0
	if post.NoIndex {
		noindex = 1
	}
	verInt := 0
	if post.ModeratorVerified {
		verInt = 1
	}
	var authVal any
	if post.AuthorID > 0 {
		authVal = post.AuthorID
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO posts (
	id, slug, title, summary, body_md, body_html, status, tags, reading_time_min, revision_sha,
	published_at, created_at, updated_at, seo_title, seo_description, canonical_url, og_image_id,
	noindex, lang, translation_group, excerpt, author_id, moderation_status, moderator_verified
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`,
		post.ID, post.Slug, post.Title, post.Summary, post.BodyMD, post.BodyHTML, string(post.Status), joinTags(post.Tags),
		post.ReadingTimeMin, post.RevisionSHA, formatNullTime(post.PublishedAt), formatTime(post.CreatedAt), formatTime(time.Now().UTC()),
		post.SEOTitle, post.SEODescription, post.CanonicalURL, post.OGImageID,
		noindex, post.Lang, post.TranslationGroup, post.Excerpt, authVal, post.ModerationStatus, verInt,
	)
	return mapSQLiteError(err)
}

func (r *ModerationRepo) RestoreDeletedConstruct(ctx context.Context, c *domain.Construct) error {
	var iconID sql.NullString
	if c.IconMediaID != nil && *c.IconMediaID != "" {
		iconID = sql.NullString{String: *c.IconMediaID, Valid: true}
	}
	noindex := 0
	if c.NoIndex {
		noindex = 1
	}
	verInt := 0
	if c.ModeratorVerified {
		verInt = 1
	}
	var authVal any
	if c.AuthorID > 0 {
		authVal = c.AuthorID
	}
	pubStatus := c.PublishStatus
	if pubStatus == "" {
		pubStatus = domain.PublishStatusPublished
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO constructs (
	id, slug, name, description, stack_tags, repo_url, live_url, healthcheck_url,
	status, last_latency_ms, last_checked_at, icon_media_id, sort_order, created_at, updated_at,
	seo_title, seo_description, og_image_id, noindex, lang, translation_group,
	author_id, publish_status, moderator_verified
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`,
		c.ID, c.Slug, c.Name, c.Description, joinTags(c.StackTags), c.RepoURL, c.LiveURL, c.HealthcheckURL,
		string(c.Status), c.LastLatencyMS, formatNullTime(c.LastCheckedAt), iconID, c.SortOrder, formatTime(c.CreatedAt), formatTime(time.Now().UTC()),
		c.SEOTitle, c.SEODescription, c.OGImageID, noindex, c.Lang, c.TranslationGroup,
		authVal, pubStatus, verInt,
	)
	return mapSQLiteError(err)
}
