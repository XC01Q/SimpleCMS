-- Deduplicate existing local comment reports and enforce one report per (comment_id, reporter_id).

DELETE FROM comment_reports
WHERE reporter_id > 0
  AND id NOT IN (
      SELECT min_id FROM (
          SELECT MIN(id) AS min_id
          FROM comment_reports
          WHERE reporter_id > 0
          GROUP BY comment_id, reporter_id
      ) AS keep_rows
  );

CREATE UNIQUE INDEX IF NOT EXISTS idx_comment_reports_unique_reporter
ON comment_reports(comment_id, reporter_id)
WHERE reporter_id > 0;
