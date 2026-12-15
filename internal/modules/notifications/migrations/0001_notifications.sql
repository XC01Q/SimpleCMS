-- Notifications module schema: user notifications with aggregation support and per-user delivery preferences.

CREATE TABLE IF NOT EXISTS notifications (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('reply', 'moderation', 'new_post', 'reaction')),
    group_key   TEXT NOT NULL DEFAULT '',
    actor_id    INTEGER NOT NULL DEFAULT 0,
    actor_name  TEXT NOT NULL DEFAULT '',
    extra_count INTEGER NOT NULL DEFAULT 0 CHECK (extra_count >= 0),
    title       TEXT NOT NULL,
    body        TEXT NOT NULL DEFAULT '',
    target_url  TEXT NOT NULL DEFAULT '',
    is_read     INTEGER NOT NULL DEFAULT 0 CHECK (is_read IN (0, 1)),
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_notif_user_read ON notifications(user_id, is_read, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_notif_group ON notifications(user_id, group_key, is_read);

CREATE TABLE IF NOT EXISTS notification_prefs (
    user_id           INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    in_app_enabled    INTEGER NOT NULL DEFAULT 1 CHECK (in_app_enabled IN (0, 1)),
    email_enabled     INTEGER NOT NULL DEFAULT 0 CHECK (email_enabled IN (0, 1)),
    notify_replies    INTEGER NOT NULL DEFAULT 1 CHECK (notify_replies IN (0, 1)),
    notify_moderation INTEGER NOT NULL DEFAULT 1 CHECK (notify_moderation IN (0, 1)),
    notify_new_posts  INTEGER NOT NULL DEFAULT 1 CHECK (notify_new_posts IN (0, 1)),
    notify_reactions  INTEGER NOT NULL DEFAULT 1 CHECK (notify_reactions IN (0, 1)),
    updated_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
