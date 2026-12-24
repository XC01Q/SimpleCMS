# Database Engines & Portability

SimpleCMS uses **SQLite** by default and includes connection management, SQL dialect translation, dump helpers, and a portable JSON backup format for **PostgreSQL** and **MySQL 8+ / MariaDB** in [`internal/database/`](../internal/database/).

## Engine Status & Compatibility

| Engine | Fresh Install | Upgrade | Full Repositories | Backup / Restore | CI Verified |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **SQLite (default, WAL)** | Verified locally (PASS) | Verified locally (PASS) | Verified locally (PASS) | Verified locally (PASS, live in-place + `integrity_check` + `foreign_key_check`) | Configured (`test`) |
| **PostgreSQL 17** | Dialect & migration unit-tested, live run pending Linux CI | Pending Linux CI | Migrated to shared dialect-aware executor & partial unique indexes preserved, live run pending Linux CI | `BackupExporter` transactional logical JSON wired, live run pending Linux CI | Configured (`test-postgres`, not yet executed) |
| **MySQL 8.4** | Dialect & migration unit-tested (incl. `ANSI_QUOTES`, `"key"`, `CURRENT_TIMESTAMP(6)`, derived-table `DELETE`), live run pending Linux CI | Pending Linux CI | Migrated to shared dialect-aware executor & `FOR UPDATE` guards, live run pending Linux CI | `BackupExporter` transactional logical JSON wired (RFC3339 -> `time.Time`), live run pending Linux CI | Configured (`test-mysql`, not yet executed) |
| **MariaDB** | Not independently validated | Not independently validated | Not independently validated | Not independently validated | Not configured |

### MariaDB & MySQL CLI Caveats

MariaDB is **not independently validated** and differs from MySQL 8.4 in several areas:

- **Double-wrapped functional index syntax:** `ON users((LOWER(username)))` is valid on MySQL 8.4 but unsupported on MariaDB.
- **Native CLI TLS flags:** Oracle MySQL clients (`mysql`/`mysqldump`) use `--ssl-mode=`, whereas MariaDB clients use `--ssl` / `--skip-ssl` / `--ssl-verify-server-cert` and reject `--ssl-mode=`.
- **Inline foreign-key constraints:** `ALTER TABLE ... REFERENCES` is silently ignored on MariaDB.
- **Upsert deprecation warning:** `VALUES(col)` emits a deprecation warning on MySQL 8.4.

> **Honest compatibility note:** Application repositories under `internal/repository/sqlite/` use the shared dialect-aware executor for SQLite, PostgreSQL 17, and MySQL 8.4, and `cmd/simplecms/main.go` opens pooled `*database.DB` handles via `sqlite.OpenWithConfig` with no silent fallback to SQLite when another engine is configured. `test-postgres` (`postgres:17-alpine`) and `test-mysql` (`mysql:8.4`) are configured in `.github/workflows/ci.yml` to run with `-race` across `./internal/database/...` and `./internal/repository/sqlite/...`, but live container runs are pending Linux CI execution. Use **SQLite** for production deployments until live cross-engine CI passes for your target engine.

## Configuration

All database settings are loaded from environment variables (see [`docs/en/CONFIGURATION.md`](en/CONFIGURATION.md) and [`.env.example`](../.env.example)):

| Variable | Default | Description |
| :--- | :--- | :--- |
| `SIMPLECMS_DB_ENGINE` | `sqlite` | Engine selector: `sqlite`, `postgres` (alias `postgresql`/`pg`), or `mysql` (alias `mariadb`). |
| `SIMPLECMS_DB_PATH` | `./data/simplecms.db` | SQLite database file path (or `:memory:` for ephemeral tests). |
| `SIMPLECMS_DB_HOST` | `""` | Database server hostname (required for `postgres` and `mysql`). |
| `SIMPLECMS_DB_PORT` | `0` | TCP port (`0` selects engine default: `5432` for PostgreSQL, `3306` for MySQL). |
| `SIMPLECMS_DB_NAME` | `""` | Database name (required for `postgres` and `mysql`). |
| `SIMPLECMS_DB_USER` | `""` | Database username (required for `postgres` and `mysql`). |
| `SIMPLECMS_DB_PASSWORD` | `""` | Database password (redacted from errors and connection summaries). |
| `SIMPLECMS_DB_TLS` | `prefer` | TLS mode (see table below). |

### TLS Modes

| `SIMPLECMS_DB_TLS` Value | PostgreSQL (`sslmode`) | MySQL / MariaDB (`tls`) |
| :--- | :--- | :--- |
| `""` / `prefer` / `preferred` | `prefer` | `preferred` |
| `disable` / `false` | `disable` (PG uses `disable`) | `false` |
| `allow` | `allow` | Not supported (rejected) |
| `require` / `true` | `require` (PG uses `require`) | `true` |
| `verify-ca` | `verify-ca` | `true` (mapped by driver config) |
| `verify-full` | `verify-full` | `true` (mapped by driver config) |

## Connection Pooling & SQLite Pragmas

Configured in `internal/database/db.go` and `internal/repository/sqlite/db.go`:

- **SQLite (`:memory:`):** `MaxOpenConns = 1`, `MaxIdleConns = 1`.
- **SQLite (file):** `MaxOpenConns = 4`, `MaxIdleConns = 4`, `PRAGMA foreign_keys = ON`, `PRAGMA journal_mode = WAL`, `busy_timeout(5000)`, `synchronous(NORMAL)`, `temp_store(MEMORY)`, `cache_size(-16000)`, `journal_size_limit(67108864)`.
- **PostgreSQL & MySQL:** `MaxOpenConns = 25`, `MaxIdleConns = 5`, `ConnMaxLifetime = 30m`, with a 5-second initial ping timeout.

Passwords are never written to errors or `RedactedSummary()` output.

## Backup, Restore & Portable Export

SimpleCMS provides engine-native dump wrappers and an engine-independent JSON format (`simplecms-logical-v1`) in `internal/database/backup.go`:

- **SQLite:** Atomic `VACUUM INTO` snapshots and live in-place restore (`integrity_check`, `foreign_key_check`, schema-version guard, orphan pruning, rollback on failure) managed through the [Backup Manager](BACKUPS.md).
- **Non-SQLite managed backups (`database.NewBackupExporter`):** Adapts PostgreSQL and MySQL pools to the Backup Manager using transactional read-only logical JSON snapshots (`BeginTx` with `ReadOnly: true`), avoiding any runtime dependency on external `pg_dump`/`psql` or `mysqldump`/`mysql` binaries. On import, RFC3339 timestamps are parsed into `time.Time` for strict backends such as MySQL 8.4.
- **PostgreSQL (`pg_dump` / `psql`):** `ExportPostgresDump` and `RestorePostgresDump` pass credentials via `PGPASSWORD` and TLS via `PGSSLMODE` (never on the command line).
  ```bash
  # Example manual dump / restore (substitute your host, user, and database)
  PGPASSWORD="$SIMPLECMS_DB_PASSWORD" PGSSLMODE=require \
    pg_dump --format=plain --no-owner --no-acl -h "$SIMPLECMS_DB_HOST" -U "$SIMPLECMS_DB_USER" -d "$SIMPLECMS_DB_NAME" -f backup.sql
  PGPASSWORD="$SIMPLECMS_DB_PASSWORD" PGSSLMODE=require \
    psql --set ON_ERROR_STOP=1 -h "$SIMPLECMS_DB_HOST" -U "$SIMPLECMS_DB_USER" -d "$SIMPLECMS_DB_NAME" -f backup.sql
  ```
- **MySQL 8.4 (`mysqldump` / `mysql`):** `ExportMySQLDump` (`--single-transaction --quick`) and `RestoreMySQLDump` pass credentials via `MYSQL_PWD` (never on the command line) and emit Oracle MySQL's `--ssl-mode=` flag (MariaDB clients use `--ssl`/`--skip-ssl` instead and reject `--ssl-mode=`).
  ```bash
  # Example manual dump / restore (substitute your host, user, and database)
  MYSQL_PWD="$SIMPLECMS_DB_PASSWORD" \
    mysqldump --single-transaction --quick --host="$SIMPLECMS_DB_HOST" --user="$SIMPLECMS_DB_USER" --result-file=backup.sql "$SIMPLECMS_DB_NAME"
  MYSQL_PWD="$SIMPLECMS_DB_PASSWORD" \
    mysql --host="$SIMPLECMS_DB_HOST" --user="$SIMPLECMS_DB_USER" "$SIMPLECMS_DB_NAME" < backup.sql
  ```
- **Portable JSON format (`simplecms-logical-v1`):** `ExportLogicalJSON` exports allowlisted SimpleCMS tables inside a read-only transaction in parent-before-child foreign-key order, scrubs plaintext secret fields (`client_secret`, `password`, `signing_secret`, `session_secret`), skips sensitive setting keys (`secret`, `password`, `smtp_pass`, `api_token`, `api_key`, `metrics_token`, `signing_key`, `private_key`, `session_key`, `cf_token`, `cloudflare_token`, `turnstile_secret`), and refuses ephemeral tables (`sessions`, `user_sessions`, `auth_challenges`, `oauth_states`).

### Cross-Engine Migration vs Direct Archive Restore

- **Direct cross-engine archive restore is explicitly rejected.** Both `BackupManager.RestoreBackup` (via `manifest.json` `engine`) and `BackupExporter.RestoreBackup` (via the logical JSON `engine` field) refuse to restore an archive created on a different database engine.
- **Portable logical JSON migration workflow:** To intentionally move data between engines (for example, SQLite to PostgreSQL 17 or MySQL 8.4), export with `ExportLogicalJSON`, initialize the target engine schema via normal migrations, and import explicitly using `ImportLogicalJSON` (which permits cross-engine imports and converts RFC3339 timestamps to `time.Time` on import). Always test the full migration in staging and preserve `SIMPLECMS_SECRET`.

## Safe Switching Guidance

1. Always create a verified backup before changing database configuration or migrating data.
2. Preserve `SIMPLECMS_SECRET` across migrations; AES-256-GCM encrypted fields (such as TOTP secrets and OAuth client secrets) cannot be decrypted with a different key.
3. Verify connectivity in a staging environment before pointing production traffic at a different engine.
4. For production switching away from SQLite, wait until full cross-backend repository integration tests pass for your target engine.

## Related Documentation

- [Backups & Restore](BACKUPS.md)
- [Configuration Reference](en/CONFIGURATION.md)
- [Security Model](en/SECURITY.md)
