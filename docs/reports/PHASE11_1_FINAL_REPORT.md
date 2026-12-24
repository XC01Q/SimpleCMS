# SimpleCMS — Phase 11.1 Final Hardening & Production Readiness Report

- **Date:** 2026-12-24
- **Branch:** `main`
- **Base Commit:** `129efda` (`docs(reports): add Phase 11 final engineering and security report`)
- **Final Verdict:** **READY WITH LIMITATIONS**

All documented Phase 11 code limitations have been closed, independently re-reviewed (`sec-review-p11-1`: **zero** remaining Critical, High, or unmitigated Medium findings), and verified locally (`go vet`, `go test -count=1 ./...`, 5 bounded Go fuzz tests ~1M execs, `golangci-lint`, `gosec`, `govulncheck`, `gitleaks`, `check-docs.sh`, `check-i18n.sh`, `bash -n`/`sh -n`, and Windows/Linux `amd64`/Linux `arm64` static builds — all exit `0`). A full `READY` verdict cannot be claimed strictly because this Windows host lacks `gcc` (`go test -race`), `shellcheck`, `docker`/`buildx`, and live PostgreSQL 17 / MySQL 8.4 containers, and remote pushes to trigger Linux CI were explicitly prohibited.

---

## 1. Executive Summary

- **Database runtime parity:** All 16 runtime repositories under `internal/repository/sqlite/` migrated to the shared dialect-aware `*DB` / `*Tx` executor (`ExecContext`/`QueryContext`/`QueryRowContext` auto-rebinding, `InsertReturningID`, `TableExists`, `TableColumns`, `UpsertClause`, `InsertIgnorePrefix`/`Suffix`, `DatePrefixExpr`, `FormatTime`/`FormatNullTime`, dialect-aware `DBSizeBytes`, multi-engine `mapDBError`, and serialized portable migrations).
- **Backup & restore integrity:** `restoreSQLiteInPlace` runs `PRAGMA integrity_check`, schema-version compatibility guard, critical-table checks, orphaned runtime row pruning, and `PRAGMA foreign_key_check` with rollback on error; `server.go` wires `database.NewBackupExporter` (transactional read-only logical JSON) for non-SQLite engines; direct cross-engine archive restores are explicitly rejected.
- **Authentication & session hardening:** OAuth account linking is POST-only with CSRF + `confirm_password` (`GET ?purpose=link` disabled); unlinking enforces `confirm_password`, `totp_code` (when 2FA enabled), and atomic DB-level `DeleteUserIdentityIfNotLast` (eliminating multi-node lockout races); TOTP challenge attempt limiting is distributed and SQL-atomic (`ReserveAuthChallengeAttempt` + expired pruning); `ActiveSessionsCount` uses real `CountActive`/`CountActiveByUser`, and 2FA disable uses `DeleteByUserIDExcept`.
- **Supply-chain hardening:** All 32 third-party `uses:` references across `.github/workflows/{ci,release}.yml` (11 unique actions) are pinned to verified 40-char commit SHAs with `persist-credentials: false`, least-privilege `permissions:`, zero `continue-on-error`, and `TestWorkflowActionsPinnedToSHA`. CI `test-postgres` and `test-mysql` jobs run `CGO_ENABLED=1 go test -race -v -count=1 ./internal/database/... ./internal/repository/sqlite/...`.
- **Fuzzing & independent security audit:** Added 5 bounded Go fuzz targets (~1M execs, 0 crashes), resolved 2 HIGH, 3 MEDIUM, and 2 LOW findings from the second-pass independent audit, and documented MariaDB caveats and CSP `form-action 'self'` browser check honestly.

---

## 2. Database Compatibility

### Explicit 4-Engine Matrix

| Engine | Fresh install | Upgrade | Full repositories | Backup/restore | CI verified |
|---|---|---|---|---|---|
| **SQLite** (default, WAL) | **PASS** (verified locally) | **PASS** (verified locally) | **PASS** (verified locally) | **PASS** (live in-place + `integrity_check` + `foreign_key_check`) | Configured (`test`, Linux `-race` pending push) |
| **PostgreSQL 17** | Dialect & migration unit-tested; live run pending Linux CI | Pending Linux CI | Migrated to shared dialect-aware executor; partial unique indexes preserved; live run pending Linux CI | `BackupExporter` transactional read-only logical JSON wired; live run pending Linux CI | Configured (`test-postgres`, not yet executed) |
| **MySQL 8.4** | Dialect & migration unit-tested (`ANSI_QUOTES`, `"key"`, `CURRENT_TIMESTAMP(6)`, derived-table `DELETE`); live run pending Linux CI | Pending Linux CI | Migrated to shared dialect-aware executor + `FOR UPDATE` guards + ERROR 1093/1235 fixes; live run pending Linux CI | `BackupExporter` transactional read-only logical JSON wired (RFC3339 -> `time.Time`); live run pending Linux CI | Configured (`test-mysql`, not yet executed) |
| **MariaDB** | **Not independently validated** | **Not independently validated** | **Not independently validated** | **Not independently validated** | None |

**MariaDB caveats documented in `docs/DATABASE.md`:** double-wrapped functional index `ON users((LOWER(username)))` is unsupported on MariaDB; Oracle `--ssl-mode=` CLI flag differs from MariaDB `--ssl`/`--skip-ssl`; `ALTER TABLE ... REFERENCES` is silently ignored; `VALUES(col)` triggers deprecation warning 1287 on MySQL 8.4.

### Repository Inventory & Wiring
- **Core repos (9):** `settings`, `user`, `post`, `construct`, `media`, `analytics`, `audit`, `seo`, `background` — zero raw `PRAGMA`, `LastInsertId(`, `ON CONFLICT`, `substr(`, `r.db.SQL()`, or `PrepareContext(`.
- **Module repos (7):** `accounts`, `rbac`, `comments`, `moderation`, `notifications`, `reactions`, `security_auth` — zero raw `PRAGMA`, `sqlite_master`, `LastInsertId(`, `INSERT OR IGNORE`, `ON CONFLICT`, or `MAX(0,`. Only intentional `r.db.SQL().Conn(ctx)` calls exist for SQLite `BEGIN IMMEDIATE` transactions (`reserveAuthChallengeAttemptSQLite`, `consumeOAuthStateSQLite`, `deleteUserIdentityIfNotLastSQLite`).
- **Server/CLI wiring:** `cmd/simplecms/main.go` routes non-SQLite engines through `sqlite.OpenWithConfig`; `internal/server/server.go` wires `database.NewBackupExporter` when `db.Engine() != database.EngineSQLite && db.Database() != nil`.
- **Cross-engine integration test:** `internal/repository/sqlite/cross_engine_integration_test.go` (`TestCrossEngineSuite_SQLite` PASS locally; `TestCrossEngineSuite_Postgres` / `TestCrossEngineSuite_MySQL` skip cleanly when DSN env vars are unset).

---

## 3. Authentication & Session Security

- **Distributed TOTP attempt limiting:** `internal/auth/totp.go` delegates exclusively to `ReserveAuthChallengeAttempt` (SQLite `BEGIN IMMEDIATE`, Postgres/MySQL atomic `UPDATE ... WHERE id = ? AND attempts < ? AND expires_at > ?` + `FOR UPDATE` follow-up) and calls `PruneExpiredAuthChallenges` in `CreateChallenge`. Verified by two-instance concurrent test (`TestTOTPVerifyChallengeDistributedTwoInstances`) and cross-handle SQLite race test (`TestSecurityAuthRepoReserveAuthChallengeAttempt`).
- **OAuth linking:** `POST <admin>/security/oauth/link/{provider}` with CSRF + `confirm_password` (when password hash exists) calls `OAuthHandler.StartLinkFlow`; `GET /auth/{provider}/login?purpose=link` and legacy `GET` link route are rejected (`404` when concealed / `405` otherwise). Audit log records `"initiated"` before handing off.
- **OAuth unlinking:** `HandleOAuthUnlink` requires POST + CSRF + `confirm_password` (when local password exists) + `totp_code` (when 2FA enabled) and calls atomic DB-level `DeleteUserIdentityIfNotLast` (`BEGIN IMMEDIATE` / `FOR UPDATE` on `users`), preventing multi-node lockout of passwordless accounts (`TestDeleteUserIdentityIfNotLastConcurrent` PASS).
- **Session accounting & invalidation:** `SessionRepo.CountActive` / `CountActiveByUser` replace the static `1` readout in `<admin>/security`; `Handle2FADisable` uses `DeleteByUserIDExcept(ctx, user.ID, sess.ID)`; `HandleLogout` clears challenge cookies; `server.go` and CLI `2fa reset` both wire `totpSvc.SetSessionRepo`.

---

## 4. Backup Integrity

- `restoreSQLiteInPlace` checks `PRAGMA restore_src.integrity_check`, verifies critical tables (`users`, `settings`, `schema_migrations`), enforces `srcVer <= mainVer`, prunes orphaned `sessions`/`user_sessions`/`auth_challenges` rows, runs `PRAGMA main.foreign_key_check` and `PRAGMA main.integrity_check` before `COMMIT`, and rolls back on any violation leaving the live DB untouched.
- `RestoreBackup` explicitly rejects mismatched `manifest.Engine` archives with `domain.ErrValidation`.
- `database.NewBackupExporter` wraps `ExportLogicalJSON` in a read-only snapshot transaction (`BeginTx(ctx, &sql.TxOptions{ReadOnly: true})`), quotes `"col"`/`"key"`, converts RFC3339 strings to `time.Time` UTC for non-SQLite engines, scrubs secrets/sessions, and enforces engine matching on restore.

---

## 5. Supply-Chain Security

- **32 pinned third-party `uses:` references** across 11 unique GitHub Actions verified via `git ls-remote`:
  - `actions/checkout@d23441a48e516b6c34aea4fa41551a30e30af803 # v6` (11 checkouts, all with `persist-credentials: false`)
  - `actions/setup-go@924ae3a1cded613372ab5595356fb5720e22ba16 # v6`
  - `actions/upload-artifact@b7c566a772e6b6bfb58ed0dc250532a479d7789f # v6`
  - `golangci/golangci-lint-action@9fae48acfc02a90574d7c304a1758ef9895495fa # v7`
  - `github/codeql-action/upload-sarif@536ab0cf61cdc964bbc218ac93b5274e7c297b2c # v4`
  - `softprops/action-gh-release@3bb12739c298aeb8a4eeaf626c5b8d85266b0e65 # v2`
  - `docker/login-action@c94ce9fb468520275223c153574b00df6fe4bcc9 # v3`
  - `docker/setup-qemu-action@c7c53464625b32c7a7e944ae62b3e17d2b600130 # v3`
  - `docker/metadata-action@c299e40c65443455700f0fdfc63efafe5b349051 # v5`
  - `docker/setup-buildx-action@f87e5991a6d7451dcb8d9637bfbc97413f497069 # v4`
  - `docker/build-push-action@c3c9e263c25d99ce0380d002d59b67737d91b0dc # v7`
- Least-privilege `permissions:` (`contents: read` default; `security-events: write` only on `gosec`; `contents: write` + `packages: write` only on `release`), zero `continue-on-error`, enforced by `TestWorkflowActionsPinnedToSHA`.

---

## 6. Second-Pass Security Audit & Independent Re-Review

Independent read-only worker `sec-review-p11-1` audited the full Phase 11.1 diff across all 8 gates, reported `SEC-P11-01`..`SEC-P11-09`, and independently re-verified all remediations:

| ID | Severity | Status | Summary |
|---|---|---|---|
| `SEC-P11-01` | High | **FIXED** | Wrapped `0002_comment_reports.sql` `DELETE ... NOT IN` subquery in derived table `AS keep_rows` (avoids MySQL 8.4 ERROR 1093). |
| `SEC-P11-02` | High | **FIXED** | Restored partial unique index (`WHERE reporter_id > 0`) in `translateDDLPostgres`; unit-tested by `TestCommentReportsPartialIndexAndDerivedDelete`. |
| `SEC-P11-03` | Medium | **FIXED** | Added transactional `DeleteUserIdentityIfNotLast` (`BEGIN IMMEDIATE` / `FOR UPDATE`) in `security_auth_repo.go`; delegated from `oauth.Service.UnlinkIdentity`; verified by `TestDeleteUserIdentityIfNotLastConcurrent`. |
| `SEC-P11-04` | Medium | **FIXED** | Quoted `"col"`/`"key"` in `internal/database/backup.go` and converted RFC3339 strings to `time.Time` UTC on non-SQLite engines. |
| `SEC-P11-05` | Medium | **FIXED** | Wrapped `ExportLogicalJSON` reads in a read-only snapshot transaction via `sqlQueryer`. |
| `SEC-P11-06` | Low | **FIXED** | Removed 3 unused helpers (`formatTime`, `rollbackTx`, `formatNullTime`) from `internal/repository/sqlite/helpers.go`. |
| `SEC-P11-07` | Low | **FIXED** | Logged `"initiated"` in `HandleOAuthLinkStart`; added `DeleteByUserIDExcept` and wired into `Handle2FADisable`. |
| `SEC-P11-08` | Low/Info | **DOCUMENTED** | MariaDB caveats (`((LOWER(username)))`, `--ssl-mode=`, `ALTER TABLE ... REFERENCES`, `VALUES(col)`) documented honestly in `docs/DATABASE.md`. |
| `SEC-P11-09` | Info | **DOCUMENTED** | CSP `form-action 'self'` Chromium/Safari verification note for POST OAuth linking added to `docs/AUTHENTICATION.md`. |

**Independent reviewer verdict:** **PASS (conditionally ready for Linux CI)** — zero Critical, High, or unmitigated Medium findings remain. Minor non-blocking notes: `_ = tx.Commit()` on read-only export tx, `context.Background()` on SQLite rollback, and heuristic RFC3339 parsing on non-SQLite logical import.

---

## 7. Exact Testing & Validation Outputs

### Passed Locally (Windows Host)

| Check | Command | Exit | Result |
|---|---|---|---|
| `go vet` | `go vet ./...` | `0` | Clean |
| Full Go tests | `go test -count=1 ./...` | `0` | All packages passed (`server` `10.931s`, `cms` `7.625s`, `auth` `7.233s`, `accounts` `6.946s`, `handler` `5.158s`, `database` `3.373s`, `oauth` `1.622s`, `config` `1.850s`; `repository/sqlite` `0.599s` after adding `0006_phase11_security.sql` to `TestDeleteUserIdentityIfNotLastConcurrent`) |
| `golangci-lint` config | `golangci-lint@v2.15.0 config verify` | `0` | Clean |
| `golangci-lint` run | `golangci-lint@v2.15.0 run ./...` | `0` | `0 issues.` |
| `gosec` | `gosec@v2.30.0 ./...` | `0` | `142` files, `44,700` lines, `125` nosec, `Issues : 0` |
| `govulncheck` | `govulncheck@v1.10.0 ./...` | `0` | `No vulnerabilities found.` |
| `gitleaks` | `gitleaks@v8.30.1 detect --source . --config .gitleaks.toml --no-git` | `0` | `2.46 MB` scanned in `566ms`, `no leaks found` |
| Fuzz: `FuzzValidateAdminPath` | `go test -run=^$ -fuzz=^FuzzValidateAdminPath$ -fuzztime=3s ./internal/config` | `0` | `820,714` execs (`273,336/s`), 0 crashes |
| Fuzz: `FuzzParseIPAllowlist` | `go test -run=^$ -fuzz=^FuzzParseIPAllowlist$ -fuzztime=3s ./internal/security` | `0` | `42,058` execs (`14,015/s`), 0 crashes |
| Fuzz: `FuzzBuildDSNAndRedact` | `go test -run=^$ -fuzz=^FuzzBuildDSNAndRedact$ -fuzztime=3s ./internal/database` | `0` | `32,494` execs (`10,827/s`), 0 crashes |
| Fuzz: `FuzzDialectRebind` | `go test -run=^$ -fuzz=^FuzzDialectRebind$ -fuzztime=3s ./internal/database` | `0` | `54,616` execs (`18,204/s`), 0 crashes |
| Fuzz: `FuzzValidateArchiveEntryPath` | `go test -run=^$ -fuzz=^FuzzValidateArchiveEntryPath$ -fuzztime=3s ./internal/cms` | `0` | `51,917` execs (`17,287/s`), 0 crashes |
| Docs & i18n | `bash ./scripts/check-docs.sh`, `bash ./scripts/check-i18n.sh` | `0` | Both OK |
| Shell syntax | `bash -n` (3 bash scripts) & `sh -n` (2 sh scripts) | `0` | All 5 OK |
| JS budgets & LF | Byte scan of `web/static/js/*.js`, locales, scripts, `.env.example`, SQL | `0` | `background.js` `3,908` B (`<= 12,288` B); `PURE_LF_OK` |
| Windows build | `go build ./cmd/simplecms` (temp dir, deleted) | `0` | `41,822,720` bytes |
| Linux `amd64` static build | `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/simplecms` | `0` | `41,275,445` bytes |
| Linux `arm64` static build | `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./cmd/simplecms` | `0` | `39,090,278` bytes |

### Not Executed / Unavailable on This Windows Host

| Check | Status | Reason |
|---|---|---|
| `go test -race ./...` | Blocked by environment | `gcc`/`clang` unavailable on Windows; configured in Linux CI |
| Live PostgreSQL 17 integration suite | Configured, not executed | No local PostgreSQL server; configured in CI `test-postgres` |
| Live MySQL 8.4 integration suite | Configured, not executed | No local MySQL server; configured in CI `test-mysql` |
| MariaDB integration suite | Not configured / not executed | Not independently validated |
| `shellcheck` | Blocked by environment | Not installed on Windows; configured in CI `scripts` |
| Docker / Buildx multi-arch & Caddy validation | Blocked by environment | Docker unavailable on Windows; configured in CI `build` |
| Live Chromium/Safari check of CSP `form-action 'self'` on POST OAuth link | Pending manual check | Browser UI test deferred |

---

## 8. Git Summary

- **Branch:** `main` (local commits only — no `git push`, no tags, no releases, no history rewrites).
- **Base commit:** `129efda` (Phase 11 final report).
- **Working tree:** clean after Phase 11.1 commits (no stray binaries, test databases, or `testdata/fuzz` files).

---

## 9. Production Deployment Checklist

1. Generate and persist a strong `SIMPLECMS_SECRET` (required for vault encryption, CSRF/session keys, and origin-auth HMAC).
2. Choose database backend (`SIMPLECMS_DB_ENGINE=sqlite|postgres|mysql`); for Postgres/MySQL, verify TLS mode (`SIMPLECMS_DB_TLS=require` or `verify-full`) and run the Linux CI matrix against your exact server version before production cutover.
3. Configure explicit `SIMPLECMS_BASE_URL` or `site_domain` (HTTPS) before enabling OAuth/OIDC providers.
4. Configure trusted proxy / Cloudflare mode (`SIMPLECMS_CF_MODE`, `SIMPLECMS_CF_ORIGIN_LOCK`) and optional `SIMPLECMS_ADMIN_PATH` / `SIMPLECMS_ADMIN_CONCEAL` / `SIMPLECMS_ADMIN_IP_ALLOWLIST`.
5. Configure `SIMPLECMS_BACKUP_DIR` on durable storage and test a full backup + restore cycle in staging.
6. Verify emergency CLI recovery access (`simplecms turnstile disable`, `simplecms 2fa reset --user <name>`, `simplecms ipallow disable`, `simplecms admin-path reset`).
7. Upon authorized push to GitHub, confirm all Linux CI jobs (`test`, `test-postgres`, `test-mysql`, `lint`, `govulncheck`, `gosec`, `gitleaks`, `build`, `scripts`) are green, and verify POST OAuth account linking in Chromium and Safari under `form-action 'self'`.
