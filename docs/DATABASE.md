# Database Engines & Portability

SimpleCMS uses **SQLite** by default and includes connection management, SQL dialect translation, dump helpers, and a portable JSON backup format for **PostgreSQL** and **MySQL 8+ / MariaDB** in [`internal/database/`](../internal/database/).

## Engine Status & Compatibility

| Engine | Driver | Default Port | Current Verification Status |
| :--- | :--- | :--- | :--- |
| **SQLite** (default) | `modernc.org/sqlite` (pure Go, WAL, foreign keys ON) | N/A (file or `:memory:`) | **Production-ready.** Default runtime backend; all repository packages and E2E tests run against SQLite locally and in CI. |
| **PostgreSQL** | `github.com/jackc/pgx/v5/stdlib` | `5432` | **Experimental / partial.** Connection pooling, DSN building, TLS modes, `$1` placeholder rebinding, DDL translation, and `pg_dump`/`psql` wrappers are implemented and unit-tested (`internal/database/dialect_test.go`). `.github/workflows/ci.yml` defines a `test-postgres` service-container job (`postgres:17-alpine`) for live connectivity tests (`TestPostgresIntegration` via `SIMPLECMS_TEST_PG_DSN`; skipped locally when unset and not run on Windows hosts without a local Postgres instance). |
| **MySQL 8+ / MariaDB** | `github.com/go-sql-driver/mysql` | `3306` | **Experimental / partial.** Connection pooling, DSN building (`utf8mb4`, `parseTime=true`, `loc=UTC`), TLS modes, DDL translation, and `mysqldump`/`mysql` wrappers are implemented and unit-tested. `.github/workflows/ci.yml` defines a `test-mysql` service-container job (`mysql:8.4`) for live connectivity tests (`TestMySQLIntegration` via `SIMPLECMS_TEST_MYSQL_DSN`; skipped locally when unset and not run on Windows hosts without a local MySQL instance). |

> **Honest compatibility note:** Application repositories currently live under `internal/repository/sqlite/`. When `SIMPLECMS_DB_ENGINE` is set to `postgres` or `mysql`, `cmd/simplecms/main.go` opens the pooled `*database.DB` handle and attaches dialect metadata via `sqlite.OpenWithConfig`. While CI defines `test-postgres` (`postgres:17-alpine`) and `test-mysql` (`mysql:8.4`) jobs covering `internal/database/...` connectivity tests (not executed locally on Windows), legacy repository queries beyond `internal/database/` and migration handling still require full PostgreSQL/MySQL runtime query rebinding and live cross-engine verification. Use SQLite for production deployments until full cross-engine repository verification ships.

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

- **SQLite:** Atomic `VACUUM INTO` snapshots managed through the [Backup Manager](BACKUPS.md).
- **PostgreSQL (`pg_dump` / `psql`):** `ExportPostgresDump` and `RestorePostgresDump` pass credentials via `PGPASSWORD` and TLS via `PGSSLMODE` (never on the command line).
  ```bash
  # Example manual dump / restore (substitute your host, user, and database)
  PGPASSWORD="$SIMPLECMS_DB_PASSWORD" PGSSLMODE=require \
    pg_dump --format=plain --no-owner --no-acl -h "$SIMPLECMS_DB_HOST" -U "$SIMPLECMS_DB_USER" -d "$SIMPLECMS_DB_NAME" -f backup.sql
  PGPASSWORD="$SIMPLECMS_DB_PASSWORD" PGSSLMODE=require \
    psql --set ON_ERROR_STOP=1 -h "$SIMPLECMS_DB_HOST" -U "$SIMPLECMS_DB_USER" -d "$SIMPLECMS_DB_NAME" -f backup.sql
  ```
- **MySQL / MariaDB (`mysqldump` / `mysql`):** `ExportMySQLDump` (`--single-transaction --quick`) and `RestoreMySQLDump` pass credentials via `MYSQL_PWD` (never on the command line).
  ```bash
  # Example manual dump / restore (substitute your host, user, and database)
  MYSQL_PWD="$SIMPLECMS_DB_PASSWORD" \
    mysqldump --single-transaction --quick --host="$SIMPLECMS_DB_HOST" --user="$SIMPLECMS_DB_USER" --result-file=backup.sql "$SIMPLECMS_DB_NAME"
  MYSQL_PWD="$SIMPLECMS_DB_PASSWORD" \
    mysql --host="$SIMPLECMS_DB_HOST" --user="$SIMPLECMS_DB_USER" "$SIMPLECMS_DB_NAME" < backup.sql
  ```
- **Portable JSON fallback (`simplecms-logical-v1`):** `ExportLogicalJSON` / `ImportLogicalJSON` exports allowlisted SimpleCMS tables in parent-before-child foreign-key order, scrubs plaintext secret fields (`client_secret`, `password`, `signing_secret`, `session_secret`), skips sensitive setting keys (`secret`, `password`, `smtp_pass`, `api_token`, `api_key`, `metrics_token`, `signing_key`, `private_key`, `session_key`, `cf_token`, `cloudflare_token`, `turnstile_secret`), and refuses ephemeral tables (`sessions`, `user_sessions`, `auth_challenges`, `oauth_states`).

## Safe Switching Guidance

1. Always create a verified backup before changing database configuration or migrating data.
2. Preserve `SIMPLECMS_SECRET` across migrations; AES-256-GCM encrypted fields (such as TOTP secrets and OAuth client secrets) cannot be decrypted with a different key.
3. Verify connectivity in a staging environment before pointing production traffic at a different engine.
4. For production switching away from SQLite, wait until full cross-backend repository integration tests pass for your target engine.

## Related Documentation

- [Backups & Restore](BACKUPS.md)
- [Configuration Reference](en/CONFIGURATION.md)
- [Security Model](en/SECURITY.md)
