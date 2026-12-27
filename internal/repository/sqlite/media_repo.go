package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// MediaRepo implements domain.MediaRepository backed by a dialect-aware *DB.
type MediaRepo struct {
	db *DB
}

// NewMediaRepo returns a new MediaRepo.
func NewMediaRepo(db *DB) *MediaRepo {
	return &MediaRepo{db: db}
}

func (r *MediaRepo) Create(ctx context.Context, m *domain.Media) error {
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO media (id, original_name, stored_name, dithered_name, mime_type, size_bytes, width, height, uploader_id, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`, m.ID, m.OriginalName, m.StoredName, m.DitheredName, m.MimeType, m.SizeBytes, m.Width, m.Height, m.UploaderID, r.db.FormatTime(m.CreatedAt))
	return mapDBError(err)
}

func (r *MediaRepo) GetByID(ctx context.Context, id string) (*domain.Media, error) {
	var m domain.Media
	var createdRaw any
	err := r.db.QueryRowContext(ctx, `
SELECT id, original_name, stored_name, dithered_name, mime_type, size_bytes, width, height, uploader_id, created_at
FROM media WHERE id = ?
`, id).Scan(&m.ID, &m.OriginalName, &m.StoredName, &m.DitheredName, &m.MimeType, &m.SizeBytes, &m.Width, &m.Height, &m.UploaderID, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapDBError(err)
	}
	if m.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *MediaRepo) List(ctx context.Context) ([]domain.Media, error) {
	return r.list(ctx, 0)
}
func (r *MediaRepo) ListByUploader(ctx context.Context, userID int64) ([]domain.Media, error) {
	if userID <= 0 {
		return nil, domain.ErrForbidden
	}
	return r.list(ctx, userID)
}
func (r *MediaRepo) list(ctx context.Context, userID int64) ([]domain.Media, error) {
	query := `
SELECT id, original_name, stored_name, dithered_name, mime_type, size_bytes, width, height, uploader_id, created_at
FROM media`
	var args []any
	if userID > 0 {
		query += " WHERE uploader_id = ?"
		args = append(args, userID)
	}
	rows, err := r.db.QueryContext(ctx, query+" ORDER BY created_at DESC", args...)
	if err != nil {
		return nil, mapDBError(err)
	}
	defer rows.Close()

	var out []domain.Media
	for rows.Next() {
		var m domain.Media
		var createdRaw any
		if err := rows.Scan(&m.ID, &m.OriginalName, &m.StoredName, &m.DitheredName, &m.MimeType, &m.SizeBytes, &m.Width, &m.Height, &m.UploaderID, &createdRaw); err != nil {
			return nil, err
		}
		if m.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *MediaRepo) Delete(ctx context.Context, id string) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM media WHERE id = ?", id)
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

func (r *MediaRepo) tableCols(ctx context.Context, table string) (map[string]bool, bool, error) {
	exists, err := r.db.TableExists(ctx, table)
	if err != nil {
		return nil, false, err
	}
	if !exists {
		return nil, false, nil
	}
	colNames, err := r.db.TableColumns(ctx, table)
	if err != nil {
		return nil, false, err
	}
	cols := make(map[string]bool, len(colNames))
	for _, name := range colNames {
		cols[name] = true
	}
	return cols, true, nil
}

func (r *MediaRepo) existsQuery(ctx context.Context, query string, args ...any) (bool, error) {
	var one int
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, mapDBError(err)
	}
	return true, nil
}

func likeMediaPattern(filename string) string {
	repl := strings.NewReplacer("|", "||", "%", "|%", "_", "|_")
	return "%/media/" + repl.Replace(filename) + "%"
}

// IsMediaReferenced reports whether mediaID is referenced by settings, users, constructs, or posts.
func (r *MediaRepo) IsMediaReferenced(ctx context.Context, mediaID string) (bool, error) {
	mediaID = strings.TrimSpace(mediaID)
	if mediaID == "" {
		return false, nil
	}
	m, err := r.GetByID(ctx, mediaID)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	// 1. Site-wide settings references
	if ok, err := r.existsQuery(ctx,
		`SELECT 1 FROM settings WHERE "key" IN ('owner_avatar_id', 'owner_banner_id', 'site_banner_id', 'seo_default_og_image_id') AND value = ? LIMIT 1`,
		mediaID,
	); err != nil || ok {
		return ok, err
	}

	// 2. User avatar references
	if cols, exists, err := r.tableCols(ctx, "users"); err != nil {
		return false, err
	} else if exists && cols["avatar_id"] {
		if ok, err := r.existsQuery(ctx, `SELECT 1 FROM users WHERE avatar_id = ? LIMIT 1`, mediaID); err != nil || ok {
			return ok, err
		}
	}

	// 3. Construct icon / OG image references
	if cols, exists, err := r.tableCols(ctx, "constructs"); err != nil {
		return false, err
	} else if exists {
		var conds []string
		var args []any
		if cols["icon_media_id"] {
			conds = append(conds, "icon_media_id = ?")
			args = append(args, mediaID)
		}
		if cols["og_image_id"] {
			conds = append(conds, "og_image_id = ?")
			args = append(args, mediaID)
		}
		if len(conds) > 0 {
			// #nosec G202 -- static column predicates; values bound via ?
			q := "SELECT 1 FROM constructs WHERE (" + strings.Join(conds, " OR ") + ") LIMIT 1"
			if ok, err := r.existsQuery(ctx, q, args...); err != nil || ok {
				return ok, err
			}
		}
	}

	// 4. Post cover_image_id / og_image_id / body_md markdown references
	if cols, exists, err := r.tableCols(ctx, "posts"); err != nil {
		return false, err
	} else if exists {
		var conds []string
		var args []any
		if cols["cover_image_id"] {
			conds = append(conds, "cover_image_id = ?")
			args = append(args, mediaID)
		}
		if cols["og_image_id"] {
			conds = append(conds, "og_image_id = ?")
			args = append(args, mediaID)
		}
		if cols["body_md"] {
			if m.StoredName != "" {
				conds = append(conds, "body_md LIKE ? ESCAPE '|'")
				args = append(args, likeMediaPattern(m.StoredName))
			}
			if m.DitheredName != "" {
				conds = append(conds, "body_md LIKE ? ESCAPE '|'")
				args = append(args, likeMediaPattern(m.DitheredName))
			}
		}
		if len(conds) > 0 {
			// #nosec G202 -- static column predicates; values bound via ?
			q := "SELECT 1 FROM posts WHERE (" + strings.Join(conds, " OR ") + ") LIMIT 1"
			if ok, err := r.existsQuery(ctx, q, args...); err != nil || ok {
				return ok, err
			}
		}
	}

	return false, nil
}

// IsMediaPubliclyAccessible reports whether mediaID is referenced by a public setting,
// a public user avatar, a published construct, or a published/approved post.
func (r *MediaRepo) IsMediaPubliclyAccessible(ctx context.Context, mediaID string) (bool, error) {
	mediaID = strings.TrimSpace(mediaID)
	if mediaID == "" {
		return false, nil
	}
	m, err := r.GetByID(ctx, mediaID)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	// 1. Public site settings
	if ok, err := r.existsQuery(ctx,
		`SELECT 1 FROM settings WHERE "key" IN ('owner_avatar_id', 'owner_banner_id', 'site_banner_id', 'seo_default_og_image_id') AND value = ? LIMIT 1`,
		mediaID,
	); err != nil || ok {
		return ok, err
	}

	// 2. Public user profile avatar
	if cols, exists, err := r.tableCols(ctx, "users"); err != nil {
		return false, err
	} else if exists && cols["avatar_id"] && cols["public_profile"] {
		if ok, err := r.existsQuery(ctx, `SELECT 1 FROM users WHERE avatar_id = ? AND public_profile = 1 LIMIT 1`, mediaID); err != nil || ok {
			return ok, err
		}
	}

	// 3. Published constructs only
	if cols, exists, err := r.tableCols(ctx, "constructs"); err != nil {
		return false, err
	} else if exists {
		var conds []string
		var args []any
		if cols["icon_media_id"] {
			conds = append(conds, "icon_media_id = ?")
			args = append(args, mediaID)
		}
		if cols["og_image_id"] {
			conds = append(conds, "og_image_id = ?")
			args = append(args, mediaID)
		}
		if len(conds) > 0 {
			q := "SELECT 1 FROM constructs WHERE (" + strings.Join(conds, " OR ") + ")"
			if cols["publish_status"] {
				q += " AND COALESCE(NULLIF(publish_status, ''), 'published') = 'published'"
			}
			q += " LIMIT 1"
			// #nosec G202 -- static column predicates; values bound via ?
			if ok, err := r.existsQuery(ctx, q, args...); err != nil || ok {
				return ok, err
			}
		}
	}

	// 4. Published posts only (must not be pending/rejected/changes_requested/draft)
	if cols, exists, err := r.tableCols(ctx, "posts"); err != nil {
		return false, err
	} else if exists {
		var conds []string
		var args []any
		if cols["cover_image_id"] {
			conds = append(conds, "cover_image_id = ?")
			args = append(args, mediaID)
		}
		if cols["og_image_id"] {
			conds = append(conds, "og_image_id = ?")
			args = append(args, mediaID)
		}
		if cols["body_md"] {
			if m.StoredName != "" {
				conds = append(conds, "body_md LIKE ? ESCAPE '|'")
				args = append(args, likeMediaPattern(m.StoredName))
			}
			if m.DitheredName != "" {
				conds = append(conds, "body_md LIKE ? ESCAPE '|'")
				args = append(args, likeMediaPattern(m.DitheredName))
			}
		}
		if len(conds) > 0 {
			q := "SELECT 1 FROM posts WHERE status = 'published'"
			if cols["moderation_status"] {
				q += " AND (moderation_status IS NULL OR moderation_status = '' OR moderation_status = 'published' OR moderation_status = 'approved')"
			}
			q += " AND (" + strings.Join(conds, " OR ") + ") LIMIT 1"
			// #nosec G202 -- static column predicates; values bound via ?
			if ok, err := r.existsQuery(ctx, q, args...); err != nil || ok {
				return ok, err
			}
		}
	}

	return false, nil
}
