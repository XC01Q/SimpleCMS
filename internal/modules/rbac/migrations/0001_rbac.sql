-- RBAC module schema (roles, permissions, role_permissions, user_roles)

CREATE TABLE IF NOT EXISTS roles (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    is_system   INTEGER NOT NULL DEFAULT 0 CHECK (is_system IN (0, 1)),
    created_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS permissions (
    key         TEXT PRIMARY KEY,
    module_id   TEXT NOT NULL DEFAULT 'rbac',
    description TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS role_permissions (
    role_id        INTEGER NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_key TEXT NOT NULL REFERENCES permissions(key) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_key)
);

CREATE TABLE IF NOT EXISTS user_roles (
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id     INTEGER NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    assigned_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, role_id)
);

CREATE INDEX IF NOT EXISTS idx_user_roles_user_id ON user_roles(user_id);
CREATE INDEX IF NOT EXISTS idx_user_roles_role_id ON user_roles(role_id);

-- Built-in roles
INSERT OR IGNORE INTO roles (name, description, is_system) VALUES
    ('reader', 'Read-only registered account', 1),
    ('author', 'Submit draft posts and projects', 1),
    ('maintainer', 'Direct publishing of posts and projects', 1),
    ('moderator', 'Content submission and community moderation', 1),
    ('admin', 'Full node administration and RBAC control', 1);

-- Built-in RBAC permissions
INSERT OR IGNORE INTO permissions (key, module_id, description) VALUES
    ('post.submit', 'datalogs', 'Submit or edit draft posts'),
    ('post.publish_direct', 'datalogs', 'Publish or schedule posts directly'),
    ('project.submit', 'constructs', 'Submit draft constructs/projects'),
    ('project.publish_direct', 'constructs', 'Publish constructs directly'),
    ('comment.moderate', 'moderation', 'Moderate comments and queues'),
    ('user.manage', 'accounts', 'Manage user accounts and invites'),
    ('module.manage', 'core', 'Enable, disable, and configure modules'),
    ('role.manage', 'rbac', 'Create roles and assign permissions');

-- Role -> Permission grants
INSERT OR IGNORE INTO role_permissions (role_id, permission_key)
SELECT r.id, p.key
FROM roles r, permissions p
WHERE r.name = 'author' AND p.key IN ('post.submit', 'project.submit');

INSERT OR IGNORE INTO role_permissions (role_id, permission_key)
SELECT r.id, p.key
FROM roles r, permissions p
WHERE r.name = 'maintainer' AND p.key IN ('post.submit', 'post.publish_direct', 'project.submit', 'project.publish_direct');

INSERT OR IGNORE INTO role_permissions (role_id, permission_key)
SELECT r.id, p.key
FROM roles r, permissions p
WHERE r.name = 'moderator' AND p.key IN ('post.submit', 'project.submit', 'comment.moderate');

INSERT OR IGNORE INTO role_permissions (role_id, permission_key)
SELECT r.id, p.key
FROM roles r, permissions p
WHERE r.name = 'admin';

-- Preserve existing administrators in user_roles
INSERT OR IGNORE INTO user_roles (user_id, role_id)
SELECT u.id, r.id
FROM users u
JOIN roles r ON r.name = 'admin'
WHERE u.role = 'admin';
