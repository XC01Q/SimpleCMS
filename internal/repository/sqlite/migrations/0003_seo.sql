-- SEO metadata columns on posts & constructs, redirects, 404 monitor, and IndexNow log

ALTER TABLE posts ADD COLUMN seo_title TEXT NOT NULL DEFAULT '';
ALTER TABLE posts ADD COLUMN seo_description TEXT NOT NULL DEFAULT '';
ALTER TABLE posts ADD COLUMN canonical_url TEXT NOT NULL DEFAULT '';
ALTER TABLE posts ADD COLUMN og_image_id TEXT NOT NULL DEFAULT '';
ALTER TABLE posts ADD COLUMN noindex INTEGER NOT NULL DEFAULT 0 CHECK (noindex IN (0, 1));
ALTER TABLE posts ADD COLUMN lang TEXT NOT NULL DEFAULT '';
ALTER TABLE posts ADD COLUMN excerpt TEXT NOT NULL DEFAULT '';

ALTER TABLE constructs ADD COLUMN seo_title TEXT NOT NULL DEFAULT '';
ALTER TABLE constructs ADD COLUMN seo_description TEXT NOT NULL DEFAULT '';
ALTER TABLE constructs ADD COLUMN og_image_id TEXT NOT NULL DEFAULT '';
ALTER TABLE constructs ADD COLUMN noindex INTEGER NOT NULL DEFAULT 0 CHECK (noindex IN (0, 1));

CREATE TABLE IF NOT EXISTS redirects (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    from_path   TEXT NOT NULL UNIQUE,
    to_url      TEXT NOT NULL DEFAULT '',
    code        INTEGER NOT NULL DEFAULT 301 CHECK (code IN (301, 302, 410)),
    hits        INTEGER NOT NULL DEFAULT 0,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_hit_at DATETIME NULL
);

CREATE INDEX IF NOT EXISTS idx_redirects_from_path ON redirects(from_path);

CREATE TABLE IF NOT EXISTS not_found_log (
    path         TEXT PRIMARY KEY,
    hits         INTEGER NOT NULL DEFAULT 1,
    first_seen   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    referer_host TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_not_found_hits ON not_found_log(hits DESC, last_seen DESC);

CREATE TABLE IF NOT EXISTS indexnow_log (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    url_count   INTEGER NOT NULL,
    status_code INTEGER NOT NULL,
    result      TEXT NOT NULL,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
