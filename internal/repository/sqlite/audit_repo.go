package sqlite

import (
	"context"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// AuditRepo implements domain.AuditRepository backed by a dialect-aware *DB.
type AuditRepo struct {
	db *DB
}

// NewAuditRepo returns a new AuditRepo.
func NewAuditRepo(db *DB) *AuditRepo {
	return &AuditRepo{db: db}
}

func (r *AuditRepo) Record(ctx context.Context, entry *domain.AuditEntry) error {
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	id, err := r.db.InsertReturningID(ctx, `
INSERT INTO audit_log (actor, action, target, status, detail, created_at)
VALUES (?, ?, ?, ?, ?, ?)
`, entry.Actor, entry.Action, entry.Target, entry.Status, entry.Detail, r.db.FormatTime(entry.CreatedAt))
	if err != nil {
		return mapDBError(err)
	}
	entry.ID = id
	return nil
}

func (r *AuditRepo) ListRecent(ctx context.Context, limit int) ([]domain.AuditEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
SELECT id, actor, action, target, status, detail, created_at
FROM audit_log
ORDER BY created_at DESC, id DESC
LIMIT ?
`, limit)
	if err != nil {
		return nil, mapDBError(err)
	}
	defer rows.Close()

	var out []domain.AuditEntry
	for rows.Next() {
		var e domain.AuditEntry
		var createdRaw any
		if err := rows.Scan(&e.ID, &e.Actor, &e.Action, &e.Target, &e.Status, &e.Detail, &createdRaw); err != nil {
			return nil, err
		}
		if e.CreatedAt, err = parseTime(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
