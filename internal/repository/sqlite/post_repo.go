package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/simplecms/simplecms/internal/database"
	"github.com/simplecms/simplecms/internal/domain"
)

// PostRepo implements domain.PostRepository backed by a dialect-aware *DB.
type PostRepo struct {
	db       *DB
	mu       sync.RWMutex
	epoch    int64
	colCache map[string]bool
}

// NewPostRepo returns a new PostRepo.
func NewPostRepo(db *DB) *PostRepo {
	return &PostRepo{db: db, epoch: -1}
}

func (r *PostRepo) hasColumn(ctx context.Context, col string) bool {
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

	colNames, err := r.db.TableColumns(ctx, "posts")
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

func (r *PostRepo) selectColsSQL(ctx context.Context) (cols string, hasCover, hasAuthor, hasMod bool) {
	hasCover = r.hasColumn(ctx, "cover_image_id")
	hasAuthor = r.hasColumn(ctx, "author_id")
	hasMod = r.hasColumn(ctx, "moderation_status") && r.hasColumn(ctx, "moderator_verified")
	cols = `id, slug, title, summary, body_md, body_html, status, tags, reading_time_min, revision_sha, published_at, created_at, updated_at, seo_title, seo_description, canonical_url, og_image_id, noindex, lang, translation_group, excerpt`
	if hasCover {
		cols += `, COALESCE(cover_image_id, '')`
	}
	if hasAuthor {
		cols += `, COALESCE(author_id, 0)`
	}
	if hasMod {
		cols += `, COALESCE(moderation_status, ''), COALESCE(moderator_verified, 0)`
	}
	return cols, hasCover, hasAuthor, hasMod
}

func (r *PostRepo) Create(ctx context.Context, post *domain.Post) error {
	now := time.Now().UTC()
	if post.Status == "" {
		post.Status = domain.PostStatusDraft
	}
	if post.ReadingTimeMin <= 0 {
		post.ReadingTimeMin = 1
	}
	post.CreatedAt = now
	post.UpdatedAt = now

	noindex := 0
	if post.NoIndex {
		noindex = 1
	}
	hasCover := r.hasColumn(ctx, "cover_image_id")
	hasAuthor := r.hasColumn(ctx, "author_id")
	hasMod := r.hasColumn(ctx, "moderation_status") && r.hasColumn(ctx, "moderator_verified")

	var colNames = `slug, title, summary, body_md, body_html, status, tags, reading_time_min, revision_sha, published_at, created_at, updated_at, seo_title, seo_description, canonical_url, og_image_id, noindex, lang, translation_group, excerpt`
	var placeholders = `?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?`
	args := []any{
		post.Slug, post.Title, post.Summary, post.BodyMD, post.BodyHTML, string(post.Status), joinTags(post.Tags), post.ReadingTimeMin, post.RevisionSHA, r.db.FormatNullTime(post.PublishedAt), r.db.FormatTime(now), r.db.FormatTime(now), post.SEOTitle, post.SEODescription, post.CanonicalURL, post.OGImageID, noindex, post.Lang, post.TranslationGroup, post.Excerpt,
	}
	if hasCover {
		colNames += `, cover_image_id`
		placeholders += `, ?`
		if c := strings.TrimSpace(post.CoverImageID); c != "" {
			args = append(args, c)
		} else {
			args = append(args, nil)
		}
	}
	if hasAuthor {
		colNames += `, author_id`
		placeholders += `, ?`
		if post.AuthorID > 0 {
			args = append(args, post.AuthorID)
		} else {
			args = append(args, nil)
		}
	}
	if hasMod {
		colNames += `, moderation_status, moderator_verified`
		placeholders += `, ?, ?`
		verInt := 0
		if post.ModeratorVerified {
			verInt = 1
		}
		args = append(args, post.ModerationStatus, verInt)
	}

	id, err := r.db.InsertReturningID(ctx, "INSERT INTO posts ("+colNames+") VALUES ("+placeholders+")", args...)
	if err != nil {
		return mapDBError(err)
	}
	post.ID = id
	return nil
}

func (r *PostRepo) Update(ctx context.Context, post *domain.Post) error {
	now := time.Now().UTC()
	post.UpdatedAt = now
	if post.ReadingTimeMin <= 0 {
		post.ReadingTimeMin = 1
	}

	noindex := 0
	if post.NoIndex {
		noindex = 1
	}
	hasCover := r.hasColumn(ctx, "cover_image_id")
	hasAuthor := r.hasColumn(ctx, "author_id")
	hasMod := r.hasColumn(ctx, "moderation_status") && r.hasColumn(ctx, "moderator_verified")

	setClause := `slug = ?, title = ?, summary = ?, body_md = ?, body_html = ?, status = ?, tags = ?, reading_time_min = ?, revision_sha = ?, published_at = ?, updated_at = ?, seo_title = ?, seo_description = ?, canonical_url = ?, og_image_id = ?, noindex = ?, lang = ?, translation_group = ?, excerpt = ?`
	args := []any{
		post.Slug, post.Title, post.Summary, post.BodyMD, post.BodyHTML, string(post.Status), joinTags(post.Tags), post.ReadingTimeMin, post.RevisionSHA, r.db.FormatNullTime(post.PublishedAt), r.db.FormatTime(now), post.SEOTitle, post.SEODescription, post.CanonicalURL, post.OGImageID, noindex, post.Lang, post.TranslationGroup, post.Excerpt,
	}
	if hasCover {
		setClause += `, cover_image_id = ?`
		if c := strings.TrimSpace(post.CoverImageID); c != "" {
			args = append(args, c)
		} else {
			args = append(args, nil)
		}
	}
	if hasAuthor && post.AuthorID > 0 {
		setClause += `, author_id = ?`
		args = append(args, post.AuthorID)
	}
	if hasMod {
		verInt := 0
		if post.ModeratorVerified {
			verInt = 1
		}
		setClause += `, moderation_status = ?, moderator_verified = ?`
		args = append(args, post.ModerationStatus, verInt)
	}
	args = append(args, post.ID)

	res, err := r.db.ExecContext(ctx, "UPDATE posts SET "+setClause+" WHERE id = ?", args...)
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

func (r *PostRepo) Delete(ctx context.Context, id int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM posts WHERE id = ?", id)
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

func (r *PostRepo) GetByID(ctx context.Context, id int64) (*domain.Post, error) {
	cols, hasCover, hasAuthor, hasMod := r.selectColsSQL(ctx)
	return r.scanPostCols(r.db.QueryRowContext(ctx, "SELECT "+cols+" FROM posts WHERE id = ?", id), hasCover, hasAuthor, hasMod)
}

func (r *PostRepo) GetBySlug(ctx context.Context, slug string) (*domain.Post, error) {
	cols, hasCover, hasAuthor, hasMod := r.selectColsSQL(ctx)
	return r.scanPostCols(r.db.QueryRowContext(ctx, "SELECT "+cols+" FROM posts WHERE slug = ?", slug), hasCover, hasAuthor, hasMod)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (r *PostRepo) scanPostCols(row rowScanner, hasCover, hasAuthor, hasMod bool) (*domain.Post, error) {
	var p domain.Post
	var status, tagsRaw string
	var pubRaw, createdRaw, updatedRaw any
	var noindexInt, verifiedInt int

	dest := []any{
		&p.ID, &p.Slug, &p.Title, &p.Summary, &p.BodyMD, &p.BodyHTML, &status, &tagsRaw,
		&p.ReadingTimeMin, &p.RevisionSHA, &pubRaw, &createdRaw, &updatedRaw,
		&p.SEOTitle, &p.SEODescription, &p.CanonicalURL, &p.OGImageID, &noindexInt, &p.Lang, &p.TranslationGroup, &p.Excerpt,
	}
	if hasCover {
		dest = append(dest, &p.CoverImageID)
	}
	if hasAuthor {
		dest = append(dest, &p.AuthorID)
	}
	if hasMod {
		dest = append(dest, &p.ModerationStatus, &verifiedInt)
	}

	err := row.Scan(dest...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(err)
	}

	p.NoIndex = noindexInt == 1
	p.ModeratorVerified = verifiedInt == 1
	p.Status = domain.PostStatus(status)
	p.Tags = splitTags(tagsRaw)
	if p.PublishedAt, err = parseNullTime(pubRaw); err != nil {
		return nil, err
	}
	if p.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	if p.UpdatedAt, err = parseTime(updatedRaw); err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *PostRepo) List(ctx context.Context, filter domain.PostFilter) ([]domain.Post, error) {
	cols, hasCover, hasAuthor, hasMod := r.selectColsSQL(ctx)
	// #nosec G202 -- cols selects static schema columns; all filter values use ? placeholders
	query := "SELECT " + cols + " FROM posts WHERE 1=1"
	var args []any

	if filter.Status != "" {
		query += " AND status = ?"
		args = append(args, string(filter.Status))
	}
	if filter.AuthorID > 0 && hasAuthor {
		query += " AND author_id = ?"
		args = append(args, filter.AuthorID)
	}
	if lang := strings.TrimSpace(filter.Lang); lang != "" {
		query += " AND LOWER(lang) = LOWER(?)"
		args = append(args, lang)
	}
	if tag := strings.TrimSpace(filter.Tag); tag != "" {
		// Exact comma-delimited token match (case-insensitive)
		if r.db.Engine() == database.EngineMySQL {
			query += " AND CONCAT(',', LOWER(tags), ',') LIKE ?"
		} else {
			query += " AND (',' || LOWER(tags) || ',') LIKE ?"
		}
		args = append(args, "%,"+strings.ToLower(tag)+",%")
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		query += " AND (LOWER(title) LIKE ? OR LOWER(summary) LIKE ? OR LOWER(body_md) LIKE ? OR LOWER(tags) LIKE ?)"
		args = append(args, like, like, like, like)
	}

	query += " ORDER BY COALESCE(published_at, created_at) DESC, id DESC"
	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
	}
	if filter.Offset > 0 {
		if filter.Limit <= 0 {
			switch r.db.Engine() {
			case database.EngineSQLite:
				query += " LIMIT -1"
			case database.EngineMySQL:
				query += " LIMIT 18446744073709551615"
			}
		}
		query += " OFFSET ?"
		args = append(args, filter.Offset)
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapDBError(err)
	}
	defer rows.Close()

	var posts []domain.Post
	for rows.Next() {
		p, err := r.scanPostCols(rows, hasCover, hasAuthor, hasMod)
		if err != nil {
			return nil, err
		}
		posts = append(posts, *p)
	}
	return posts, rows.Err()
}

func (r *PostRepo) ListByTranslationGroup(ctx context.Context, group string) ([]domain.Post, error) {
	g := strings.TrimSpace(group)
	if g == "" {
		return nil, nil
	}
	cols, hasCover, hasAuthor, hasMod := r.selectColsSQL(ctx)
	// #nosec G202 -- cols selects static schema columns; group value is bound via ?
	rows, err := r.db.QueryContext(ctx,
		"SELECT "+cols+" FROM posts WHERE translation_group = ? AND status = 'published' ORDER BY id ASC", g)
	if err != nil {
		return nil, mapDBError(err)
	}
	defer rows.Close()

	var posts []domain.Post
	for rows.Next() {
		p, err := r.scanPostCols(rows, hasCover, hasAuthor, hasMod)
		if err != nil {
			return nil, err
		}
		posts = append(posts, *p)
	}
	return posts, rows.Err()
}

func (r *PostRepo) ListAllTags(ctx context.Context) ([]domain.NameCount, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT tags FROM posts WHERE status = 'published' AND tags != ''")
	if err != nil {
		return nil, mapDBError(err)
	}
	defer rows.Close()

	counts := make(map[string]int64)
	display := make(map[string]string)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		for _, t := range splitTags(raw) {
			key := strings.ToLower(t)
			if _, ok := display[key]; !ok {
				display[key] = t
			}
			counts[key]++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]domain.NameCount, 0, len(counts))
	for k, c := range counts {
		out = append(out, domain.NameCount{Name: display[k], Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count == out[j].Count {
			return out[i].Name < out[j].Name
		}
		return out[i].Count > out[j].Count
	})
	return out, nil
}

func (r *PostRepo) PublishScheduled(ctx context.Context, now time.Time) (int64, error) {
	nowVal := r.db.FormatTime(now)
	res, err := r.db.ExecContext(ctx, `
UPDATE posts
SET status = 'published', updated_at = ?
WHERE status = 'scheduled' AND published_at IS NOT NULL AND published_at <= ?
`, nowVal, nowVal)
	if err != nil {
		return 0, mapDBError(err)
	}
	return res.RowsAffected()
}

func (r *PostRepo) AddRevision(ctx context.Context, rev *domain.PostRevision) error {
	if rev.CreatedAt.IsZero() {
		rev.CreatedAt = time.Now().UTC()
	}
	id, err := r.db.InsertReturningID(ctx, `
INSERT INTO post_revisions (post_id, revision_sha, title, body_md, created_at)
VALUES (?, ?, ?, ?, ?)
`, rev.PostID, rev.RevisionSHA, rev.Title, rev.BodyMD, r.db.FormatTime(rev.CreatedAt))
	if err != nil {
		return mapDBError(err)
	}
	rev.ID = id
	return nil
}

func (r *PostRepo) ListRevisions(ctx context.Context, postID int64) ([]domain.PostRevision, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, post_id, revision_sha, title, body_md, created_at
FROM post_revisions
WHERE post_id = ?
ORDER BY created_at DESC, id DESC
`, postID)
	if err != nil {
		return nil, mapDBError(err)
	}
	defer rows.Close()

	var out []domain.PostRevision
	for rows.Next() {
		var rev domain.PostRevision
		var createdRaw any
		if err := rows.Scan(&rev.ID, &rev.PostID, &rev.RevisionSHA, &rev.Title, &rev.BodyMD, &createdRaw); err != nil {
			return nil, err
		}
		if rev.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, rev)
	}
	return out, rows.Err()
}
