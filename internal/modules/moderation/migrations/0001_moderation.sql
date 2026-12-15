-- Moderation module schema: extends posts & constructs non-destructively and adds review/report/action tables.

ALTER TABLE posts ADD COLUMN moderation_status TEXT NOT NULL DEFAULT '';
ALTER TABLE posts ADD COLUMN moderator_verified INTEGER NOT NULL DEFAULT 0;
ALTER TABLE posts ADD COLUMN reviewed_by INTEGER NULL REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE posts ADD COLUMN reviewed_at DATETIME NULL;

ALTER TABLE constructs ADD COLUMN author_id INTEGER NULL REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE constructs ADD COLUMN publish_status TEXT NOT NULL DEFAULT 'published';
ALTER TABLE constructs ADD COLUMN moderator_verified INTEGER NOT NULL DEFAULT 0;
ALTER TABLE constructs ADD COLUMN reviewed_by INTEGER NULL REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE constructs ADD COLUMN reviewed_at DATETIME NULL;

CREATE INDEX IF NOT EXISTS idx_constructs_author_id ON constructs(author_id);
CREATE INDEX IF NOT EXISTS idx_constructs_publish_status ON constructs(publish_status);

CREATE TABLE IF NOT EXISTS moderation_submissions (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    target_type      TEXT NOT NULL CHECK (target_type IN ('post', 'project')),
    target_id        INTEGER NOT NULL,
    author_id        INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status           TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('draft', 'pending', 'changes_requested', 'rejected', 'approved', 'withdrawn')),
    is_revision      INTEGER NOT NULL DEFAULT 0 CHECK (is_revision IN (0, 1)),
    proposed_title   TEXT NOT NULL DEFAULT '',
    proposed_slug    TEXT NOT NULL DEFAULT '',
    proposed_summary TEXT NOT NULL DEFAULT '',
    proposed_body_md TEXT NOT NULL DEFAULT '',
    proposed_tags    TEXT NOT NULL DEFAULT '',
    proposed_meta    TEXT NOT NULL DEFAULT '',
    previous_title   TEXT NOT NULL DEFAULT '',
    previous_body_md TEXT NOT NULL DEFAULT '',
    content_hash     TEXT NOT NULL DEFAULT '',
    flags_json       TEXT NOT NULL DEFAULT '[]',
    reviewer_id      INTEGER NULL REFERENCES users(id) ON DELETE SET NULL,
    review_comment   TEXT NOT NULL DEFAULT '',
    submitted_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    reviewed_at      DATETIME NULL,
    created_at       DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at       DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_mod_sub_status ON moderation_submissions(status, submitted_at DESC);
CREATE INDEX IF NOT EXISTS idx_mod_sub_target ON moderation_submissions(target_type, target_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_mod_sub_author ON moderation_submissions(author_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_mod_sub_hash ON moderation_submissions(content_hash);

CREATE TABLE IF NOT EXISTS moderation_reports (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    target_type  TEXT NOT NULL CHECK (target_type IN ('post', 'project', 'comment', 'user')),
    target_id    INTEGER NOT NULL,
    target_label TEXT NOT NULL DEFAULT '',
    reporter_id  INTEGER NOT NULL DEFAULT 0,
    reason_code  TEXT NOT NULL CHECK (reason_code IN ('spam', 'abuse', 'illegal', 'copyright', 'misinfo', 'other')),
    details      TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved', 'dismissed')),
    resolved_by  INTEGER NULL REFERENCES users(id) ON DELETE SET NULL,
    resolve_note TEXT NOT NULL DEFAULT '',
    created_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    resolved_at  DATETIME NULL
);

CREATE INDEX IF NOT EXISTS idx_mod_rep_status ON moderation_reports(status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_mod_rep_target ON moderation_reports(target_type, target_id);

CREATE TABLE IF NOT EXISTS moderation_actions (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    report_id      INTEGER NULL REFERENCES moderation_reports(id) ON DELETE SET NULL,
    target_type    TEXT NOT NULL CHECK (target_type IN ('post', 'project', 'comment', 'user')),
    target_id      INTEGER NOT NULL,
    action_type    TEXT NOT NULL CHECK (action_type IN ('hide', 'delete', 'warn', 'mute', 'ban')),
    actor_id       INTEGER NOT NULL DEFAULT 0,
    reason         TEXT NOT NULL DEFAULT '',
    previous_state TEXT NOT NULL DEFAULT '',
    expires_at     DATETIME NULL,
    reverted_at    DATETIME NULL,
    reverted_by    INTEGER NULL REFERENCES users(id) ON DELETE SET NULL,
    revert_reason  TEXT NOT NULL DEFAULT '',
    created_at     DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_mod_act_target ON moderation_actions(target_type, target_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_mod_act_reverted ON moderation_actions(reverted_at, action_type);

INSERT OR IGNORE INTO permissions (key, module_id, description) VALUES
    ('moderation.review', 'moderation', 'Review user submissions and manage content reports');

INSERT OR IGNORE INTO role_permissions (role_id, permission_key)
SELECT r.id, 'moderation.review'
FROM roles r
WHERE r.name IN ('admin', 'moderator');
