-- Phase 11 security schema: TOTP 2FA, recovery codes, auth challenges, OAuth/OIDC, and backup records.
-- Uses SQLite-compatible DDL with IF NOT EXISTS so existing databases upgrade safely
-- and the PostgreSQL/MySQL DDL translator can convert statements cleanly.

CREATE TABLE IF NOT EXISTS user_totp (
	user_id        INTEGER PRIMARY KEY,
	secret_enc     TEXT NOT NULL,
	enabled        INTEGER NOT NULL DEFAULT 0,
	verified_at    DATETIME,
	last_used_step INTEGER NOT NULL DEFAULT 0,
	created_at     DATETIME NOT NULL,
	updated_at     DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS user_recovery_codes (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id    INTEGER NOT NULL,
	code_hash  TEXT NOT NULL,
	used_at    DATETIME,
	created_at DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_user_recovery_user_id ON user_recovery_codes(user_id);

CREATE TABLE IF NOT EXISTS auth_challenges (
	id         TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL,
	flow       TEXT NOT NULL,
	provider   TEXT NOT NULL DEFAULT '',
	expires_at DATETIME NOT NULL,
	attempts   INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_auth_challenges_expires_at ON auth_challenges(expires_at);

CREATE TABLE IF NOT EXISTS oauth_providers (
	id                TEXT PRIMARY KEY,
	display_name      TEXT NOT NULL,
	enabled           INTEGER NOT NULL DEFAULT 0,
	client_id         TEXT NOT NULL DEFAULT '',
	client_secret_enc TEXT NOT NULL DEFAULT '',
	issuer_url        TEXT NOT NULL DEFAULT '',
	scopes            TEXT NOT NULL DEFAULT '',
	updated_at        DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS user_identities (
	id             INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id        INTEGER NOT NULL,
	provider       TEXT NOT NULL,
	subject        TEXT NOT NULL,
	email          TEXT NOT NULL DEFAULT '',
	email_verified INTEGER NOT NULL DEFAULT 0,
	created_at     DATETIME NOT NULL,
	UNIQUE(provider, subject)
);
CREATE INDEX IF NOT EXISTS idx_user_identities_user_id ON user_identities(user_id);

CREATE TABLE IF NOT EXISTS oauth_states (
	state         TEXT PRIMARY KEY,
	provider      TEXT NOT NULL,
	purpose       TEXT NOT NULL,
	user_id       INTEGER NOT NULL DEFAULT 0,
	code_verifier TEXT NOT NULL,
	nonce         TEXT NOT NULL DEFAULT '',
	return_to     TEXT NOT NULL DEFAULT '',
	expires_at    DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_oauth_states_expires_at ON oauth_states(expires_at);

CREATE TABLE IF NOT EXISTS backup_records (
	id               TEXT PRIMARY KEY,
	filename         TEXT NOT NULL,
	engine           TEXT NOT NULL,
	size_bytes       INTEGER NOT NULL DEFAULT 0,
	sha256           TEXT NOT NULL DEFAULT '',
	status           TEXT NOT NULL,
	error_msg        TEXT NOT NULL DEFAULT '',
	included_summary TEXT NOT NULL DEFAULT '',
	created_at       DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_backup_records_created_at ON backup_records(created_at);
