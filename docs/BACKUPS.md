# Backups & Restore

SimpleCMS provides a dedicated **Backup Manager** at `<ADMIN_PATH>/backups` backed by [`internal/cms/backup_manager.go`](../internal/cms/backup_manager.go) and [`internal/handler/backup_admin.go`](../internal/handler/backup_admin.go). It creates verified `.zip` archives containing a consistent database snapshot, uploaded media, and a JSON manifest.

## Configuration

| Variable / Setting | Default | Description |
| :--- | :--- | :--- |
| `SIMPLECMS_BACKUP_DIR` | `./data/backups` | Directory where managed backup archives are stored (`0o750` permissions). |
| `backup_schedule_hours` | `0` | Automated backup interval in hours: `0` (manual only), `24` (daily), or `168` (weekly). |
| `backup_retention_count` | Configured in UI | Number of recent backups to retain when pruning older archives. |

The background scheduler ticks every 15 minutes and triggers a backup when the configured interval has elapsed.

## Backup Manager Features (`<ADMIN_PATH>/backups`)

- **Manual create:** Triggers an immediate, mutex-serialized snapshot and records metadata in `backup_records` (status `ok` or `failed`, sanitized error message).
- **Listing:** Displays recorded backups, active engine, schedule, retention count, and last run status.
- **Download:** Resolves archive paths strictly by backup ID with path-containment verification and streams files with `Cache-Control: no-store` and `X-Content-Type-Options: nosniff`.
- **Confirmed restore:** Restores a selected archive through the hardened staging pipeline described below.
- **Delete:** Removes a backup archive and its database record.
- **Legacy / content exports:** One-off `.zip` backups and YAML-frontmatter Markdown (`.md`) post exports are also available via `internal/cms/backup.go`.

## What Is Included vs Excluded

Each archive created by `BackupManager` contains a `manifest.json` file recording the backup ID, engine, timestamp, database filename, `sha256_db`, media count, included entries, and excluded entries.

**Included:**
- Consistent database snapshot (`simplecms.db` via atomic `VACUUM INTO` for SQLite; or `database-<engine>.json` written inside a read-only transaction by `database.NewBackupExporter` for PostgreSQL/MySQL backends).
- Uploaded and dithered media files under `media/`.
- `manifest.json` integrity and metadata descriptor.

**Excluded (scrubbed or never bundled):**
- Plaintext signing secrets in `settings` (`session_secret`, `user_session_secret`, `csrf_secret`, `analytics_salt`).
- Active sessions (`sessions`, `user_sessions`).
- Ephemeral authentication challenges (`auth_challenges`).
- OAuth CSRF states (`oauth_states`).
- `.env` files.
- `SIMPLECMS_SECRET`.

Users must sign in again after a restore because active sessions and signing secrets are intentionally omitted.

## Hardened Staged Restore

Restoring an archive runs through the following safety checks before modifying live data:

1. **Engine match check (rejects cross-engine restore):** If `manifest.json` is present, its `engine` must match the active database engine. Direct cross-engine archive restores are explicitly rejected; use the portable logical JSON workflow in [Database Engines & Portability](DATABASE.md#cross-engine-migration-vs-direct-archive-restore) to migrate between engines.
2. **Archive safety limits:** Rejects zip-slip paths, symlinks, excessive file counts (default limit: `10,000` files), oversized manifests (`4 MiB` cap), and decompression bombs (default total restore limit: `512 MiB`).
3. **Integrity verification:** Verifies the database snapshot SHA-256 against `manifest.json` (`sha256_db`) using constant-time comparison.
4. **SQLite live in-place restore checks & rollback:** Attaches the staged database (`restore_src`) and executes inside a `BEGIN IMMEDIATE` transaction with automatic `ROLLBACK` on any failure:
   - `PRAGMA integrity_check` on the staged snapshot before copying and again on `main` after copying.
   - Schema-version compatibility guard rejecting staged backups whose `schema_migrations` core version is newer than the active database.
   - Preserves current runtime secrets/settings while refreshing `sqlite_sequence` and pruning orphaned runtime rows (`sessions`, `user_sessions`, `auth_challenges`).
   - `PRAGMA foreign_key_check` on `main` before committing, followed by `DETACH DATABASE restore_src`, re-enabling foreign keys, and `PRAGMA wal_checkpoint(TRUNCATE)`.
5. **Non-SQLite transactional logical JSON restore:** When wired with `database.NewBackupExporter`, verifies the JSON snapshot `engine` matches the active backend and imports rows transactionally (converting RFC3339 timestamps to `time.Time` for strict engines such as MySQL 8.4).
6. **Pre-restore safety snapshot:** Creates a safety snapshot of the current database before committing changes.
7. **Media swap with rollback:** Replaces media files inside a staged swap with rollback on failure.

## Encrypted Secret Caveat

> **Preserve `SIMPLECMS_SECRET`:** Fields encrypted with the AES-256-GCM vault (`*_enc`, including TOTP 2FA secrets and OAuth client secrets) are **not** stored in plaintext inside backups and require the **original `SIMPLECMS_SECRET`** to decrypt after restore. If you lose `SIMPLECMS_SECRET`, encrypted credentials cannot be recovered — admins must re-enter OAuth secrets and run `./simplecms 2fa reset --user <username>` to re-enroll 2FA.

Store `SIMPLECMS_SECRET` in a separate password manager or secret vault, never inside the backup directory.

## Off-Site & External Engine Notes

- Managed archives live on local disk in `SIMPLECMS_BACKUP_DIR`. Copy archives off-site on a schedule using encrypted storage or tools such as `restic` / `rclone`.
- For PostgreSQL and MySQL/MariaDB manual dump/restore commands and the portable `simplecms-logical-v1` JSON fallback, see [Database Engines & Portability](DATABASE.md#backup-restore--portable-export).

## Related Documentation

- [Database Engines & Portability](DATABASE.md)
- [Authentication, 2FA & OAuth](AUTHENTICATION.md)
- [Configuration Reference](en/CONFIGURATION.md)
- [Release & Upgrade Guide](RELEASE.md)
