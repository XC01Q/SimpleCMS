package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
)

// AnalyticsRepo implements domain.AnalyticsRepository backed by SQLite.
type AnalyticsRepo struct {
	db *sql.DB
}

// NewAnalyticsRepo returns a new AnalyticsRepo.
func NewAnalyticsRepo(db *DB) *AnalyticsRepo {
	return &AnalyticsRepo{db: db.SQL()}
}

func (r *AnalyticsRepo) InsertBatch(ctx context.Context, events []domain.AnalyticsEvent) error {
	if len(events) == 0 {
		return nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO analytics_events (path, visitor_hash, referrer, os, browser, is_unique, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	for _, ev := range events {
		created := ev.CreatedAt
		if created.IsZero() {
			created = time.Now().UTC()
		}
		uniq := 0
		if ev.IsUnique {
			uniq = 1
		}
		osName := ev.OS
		if osName == "" {
			osName = "Other"
		}
		browser := ev.Browser
		if browser == "" {
			browser = "Other"
		}
		if _, err := stmt.ExecContext(ctx, ev.Path, ev.VisitorHash, ev.Referrer, osName, browser, uniq, formatTime(created)); err != nil {
			_ = tx.Rollback()
			return mapSQLiteError(err)
		}
	}
	return tx.Commit()
}

func (r *AnalyticsRepo) HasVisitorToday(ctx context.Context, visitorHash string, since time.Time) (bool, error) {
	var exists int
	err := r.db.QueryRowContext(ctx, `
SELECT 1 FROM analytics_events WHERE visitor_hash = ? AND created_at >= ? LIMIT 1
`, visitorHash, formatTime(since)).Scan(&exists)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, mapSQLiteError(err)
	}
	return true, nil
}

func (r *AnalyticsRepo) GetSummary(ctx context.Context, since time.Time) (*domain.AnalyticsSummary, error) {
	sinceStr := formatTime(since)
	summary := &domain.AnalyticsSummary{}

	err := r.db.QueryRowContext(ctx, `
SELECT COUNT(*), COUNT(DISTINCT visitor_hash)
FROM analytics_events
WHERE created_at >= ?
`, sinceStr).Scan(&summary.TotalViews, &summary.UniqueVisitors)
	if err != nil {
		return nil, mapSQLiteError(err)
	}

	// Top paths
	pathRows, err := r.db.QueryContext(ctx, `
SELECT path, COUNT(*) AS views, COUNT(DISTINCT visitor_hash) AS uniq
FROM analytics_events
WHERE created_at >= ?
GROUP BY path
ORDER BY views DESC, path ASC
LIMIT 10
`, sinceStr)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer pathRows.Close()
	for pathRows.Next() {
		var ps domain.PathStat
		if err := pathRows.Scan(&ps.Path, &ps.Views, &ps.Unique); err != nil {
			return nil, err
		}
		summary.TopPaths = append(summary.TopPaths, ps)
	}
	if err := pathRows.Err(); err != nil {
		return nil, err
	}

	// Top referrers
	if summary.TopReferrers, err = r.queryNameCounts(ctx, `
SELECT referrer, COUNT(*) AS cnt
FROM analytics_events
WHERE created_at >= ? AND referrer != ''
GROUP BY referrer
ORDER BY cnt DESC, referrer ASC
LIMIT 10
`, sinceStr); err != nil {
		return nil, err
	}

	// OS stats
	if summary.OSStats, err = r.queryNameCounts(ctx, `
SELECT os, COUNT(*) AS cnt
FROM analytics_events
WHERE created_at >= ?
GROUP BY os
ORDER BY cnt DESC, os ASC
LIMIT 10
`, sinceStr); err != nil {
		return nil, err
	}

	// Browser stats
	if summary.BrowserStats, err = r.queryNameCounts(ctx, `
SELECT browser, COUNT(*) AS cnt
FROM analytics_events
WHERE created_at >= ?
GROUP BY browser
ORDER BY cnt DESC, browser ASC
LIMIT 10
`, sinceStr); err != nil {
		return nil, err
	}

	// Daily series (substr on ISO-8601 UTC timestamp yields YYYY-MM-DD)
	dayRows, err := r.db.QueryContext(ctx, `
SELECT substr(created_at, 1, 10) AS day, COUNT(*) AS views, COUNT(DISTINCT visitor_hash) AS uniq
FROM analytics_events
WHERE created_at >= ?
GROUP BY day
ORDER BY day ASC
`, sinceStr)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer dayRows.Close()
	for dayRows.Next() {
		var dp domain.DailyPoint
		if err := dayRows.Scan(&dp.Date, &dp.Views, &dp.Unique); err != nil {
			return nil, err
		}
		summary.DailySeries = append(summary.DailySeries, dp)
	}
	if err := dayRows.Err(); err != nil {
		return nil, err
	}

	return summary, nil
}

func (r *AnalyticsRepo) queryNameCounts(ctx context.Context, query string, sinceStr string) ([]domain.NameCount, error) {
	rows, err := r.db.QueryContext(ctx, query, sinceStr)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	var out []domain.NameCount
	for rows.Next() {
		var nc domain.NameCount
		if err := rows.Scan(&nc.Name, &nc.Count); err != nil {
			return nil, err
		}
		out = append(out, nc)
	}
	return out, rows.Err()
}

// GetSearchTraffic aggregates organic search visits from Google, Bing, Yandex, and DuckDuckGo referrers.
func (r *AnalyticsRepo) GetSearchTraffic(ctx context.Context, since time.Time) (*domain.SearchTrafficSummary, error) {
	sinceStr := formatTime(since)
	out := &domain.SearchTrafficSummary{}

	var totalViews int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM analytics_events WHERE created_at >= ?", sinceStr).Scan(&totalViews); err != nil {
		return nil, mapSQLiteError(err)
	}

	const searchFilter = `(
		referrer LIKE '%google.%' OR
		referrer LIKE '%bing.com%' OR
		referrer LIKE '%yandex.%' OR
		referrer LIKE '%ya.ru%' OR
		referrer LIKE '%duckduckgo.com%'
	)`

	rows, err := r.db.QueryContext(ctx, `
SELECT
  CASE
    WHEN referrer LIKE '%google.%' THEN 'Google'
    WHEN referrer LIKE '%bing.com%' THEN 'Bing'
    WHEN referrer LIKE '%yandex.%' OR referrer LIKE '%ya.ru%' THEN 'Yandex'
    WHEN referrer LIKE '%duckduckgo.com%' THEN 'DuckDuckGo'
    ELSE 'Other'
  END AS engine,
  COUNT(*) AS cnt
FROM analytics_events
WHERE created_at >= ? AND `+searchFilter+`
GROUP BY engine
ORDER BY cnt DESC
`, sinceStr)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer rows.Close()

	for rows.Next() {
		var nc domain.NameCount
		if err := rows.Scan(&nc.Name, &nc.Count); err != nil {
			return nil, err
		}
		out.TotalSearchViews += nc.Count
		out.Engines = append(out.Engines, nc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if totalViews > 0 {
		out.SearchSharePct = (float64(out.TotalSearchViews) / float64(totalViews)) * 100.0
	}

	pathRows, err := r.db.QueryContext(ctx, `
SELECT path, COUNT(*) AS views, COUNT(DISTINCT visitor_hash) AS uniq
FROM analytics_events
WHERE created_at >= ? AND `+searchFilter+`
GROUP BY path
ORDER BY views DESC, path ASC
LIMIT 10
`, sinceStr)
	if err != nil {
		return nil, mapSQLiteError(err)
	}
	defer pathRows.Close()

	for pathRows.Next() {
		var ps domain.PathStat
		if err := pathRows.Scan(&ps.Path, &ps.Views, &ps.Unique); err != nil {
			return nil, err
		}
		out.TopLandingPaths = append(out.TopLandingPaths, ps)
	}
	return out, pathRows.Err()
}
