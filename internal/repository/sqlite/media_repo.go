package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// MediaRepo implements domain.MediaRepository backed by SQLite.
type MediaRepo struct {
	db *sql.DB
}

// NewMediaRepo returns a new MediaRepo.
func NewMediaRepo(db *DB) *MediaRepo {
	return &MediaRepo{db: db.SQL()}
}

func (r *MediaRepo) Create(ctx context.Context, m *domain.Media) error {
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO media (id, original_name, stored_name, dithered_name, mime_type, size_bytes, width, height, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
`, m.ID, m.OriginalName, m.StoredName, m.DitheredName, m.MimeType, m.SizeBytes, m.Width, m.Height, formatTime(m.CreatedAt))
	return mapSQLiteError(err)
}

func (r *MediaRepo) GetByID(ctx context.Context, id string) (*domain.Media, error) {
	var m domain.Media
	var createdRaw any
	err := r.db.QueryRowContext(ctx, `
SELECT id, original_name, stored_name, dithered_name, mime_type, size_bytes, width, height, created_at
FROM media WHERE id = ?
`, id).Scan(&m.ID, &m.OriginalName, &m.StoredName, &m.DitheredName, &m.MimeType, &m.SizeBytes, &m.Width, &m.Height, &createdRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	if m.CreatedAt, err = parseTime(createdRaw); err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *MediaRepo) List(ctx context.Context) ([]domain.Media, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT id, original_name, stored_name, dithered_name, mime_type, size_bytes, width, height, created_at
FROM media ORDER BY created_at DESC
`)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.Media
	for rows.Next() {
		var m domain.Media
		var createdRaw any
		if err := rows.Scan(&m.ID, &m.OriginalName, &m.StoredName, &m.DitheredName, &m.MimeType, &m.SizeBytes, &m.Width, &m.Height, &createdRaw); err != nil {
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
