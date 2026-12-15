-- Comments module schema: nested comments, local fallback reports, and per-target toggles.

CREATE TABLE IF NOT EXISTS comments (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    target_type TEXT NOT NULL CHECK (target_type IN ('post', 'project')),
    target_id   INTEGER NOT NULL,
    parent_id   INTEGER NULL REFERENCES comments(id) ON DELETE CASCADE,
    depth       INTEGER NOT NULL DEFAULT 0 CHECK (depth >= 0 AND depth <= 10),
    author_id   INTEGER NULL REFERENCES users(id) ON DELETE SET NULL,
    guest_name  TEXT NOT NULL DEFAULT '',
    body_md     TEXT NOT NULL DEFAULT '',
    body_html   TEXT NOT NULL DEFAULT '',
    body_hash   TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'published' CHECK (status IN ('published', 'pending', 'hidden', 'deleted')),
    report_count INTEGER NOT NULL DEFAULT 0,
    likes_count INTEGER NOT NULL DEFAULT 0,
    edited_at   DATETIME NULL,
    deleted_at  DATETIME NULL,
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_comments_target ON comments(target_type, target_id, status, created_at);
CREATE INDEX IF NOT EXISTS idx_comments_parent ON comments(parent_id);
CREATE INDEX IF NOT EXISTS idx_comments_author ON comments(author_id, status);
CREATE INDEX IF NOT EXISTS idx_comments_hash ON comments(target_type, target_id, body_hash);

-- Local comment report queue used only when moderation module is disabled.
CREATE TABLE IF NOT EXISTS comment_reports (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    comment_id  INTEGER NOT NULL REFERENCES comments(id) ON DELETE CASCADE,
    reporter_id INTEGER NOT NULL DEFAULT 0,
    reason_code TEXT NOT NULL DEFAULT 'other',
    details     TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved')),
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_comment_reports_status ON comment_reports(status, created_at DESC);

-- Per-post / per-project comments disabled override.
CREATE TABLE IF NOT EXISTS comment_target_settings (
    target_type TEXT NOT NULL CHECK (target_type IN ('post', 'project')),
    target_id   INTEGER NOT NULL,
    disabled    INTEGER NOT NULL DEFAULT 0 CHECK (disabled IN (0, 1)),
    PRIMARY KEY (target_type, target_id)
);

-- Seed permission grant for post/comment moderators & admins.
INSERT OR IGNORE INTO role_permissions (role_id, permission_key)
SELECT r.id, 'comment.moderate'
FROM roles r
WHERE r.name IN ('admin', 'moderator');
