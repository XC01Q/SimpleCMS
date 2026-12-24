# SimpleCMS — Phase 11 Final Engineering & Security Report

- **Date:** 2026-12-24
- **Branch:** `main`
- **Base Commit:** `fb6ce6c` (`docs: add repository cleanup and polish report`)
- **Overall Verdict:** **READY WITH LIMITATIONS** (all local builds, unit/E2E tests, linters, SAST, vulnerability checks, leak scans, docs/i18n/script checks pass with exit `0`; `-race`, `shellcheck`, `docker`/`buildx`, and live PostgreSQL/MySQL container tests are unavailable on this Windows host and must run in Linux CI; legacy `internal/repository/sqlite/` repositories beyond `internal/database/`, `migrate.go`, and `ConsumeOAuthState` still require full non-SQLite query rebinding)

---

## A. Executive Summary

Phase 11 delivered a comprehensive platform evolution of SimpleCMS without introducing Node.js/npm/bundlers or breaking existing SQLite installations:

1. **Modernized Setup Wizard (`/setup` & `POST /setup/test-db`)** with 4-step progressive flow, theme swatch cards, collapsible advanced options (DB engine, admin route, concealment, backup directory), CSRF protection, strict pre-upload validation, orphan upload cleanup, and restricted SQLite probe validation.
2. **Centralized Theme Management** (`internal/cms/themes.go`) shared across setup and `<admin>/settings`, supporting all 5 themes with instant preview and safe fallback to `gnome-dark`.
3. **Managed Backup Lifecycle (`<admin>/backups`)** (`internal/cms/backup_manager.go`, `internal/handler/backup_admin.go`): create, list, download (`Cache-Control: no-store`, `nosniff`), password-confirmed restore, delete, retention pruning, background scheduler, manifest SHA-256 verification (fail-closed), zip-slip/symlink/bomb protections, and **live in-place SQLite restore** preserving runtime sessions/secrets/backup records.
4. **Configurable, Concealable Admin Entry Route** (`SIMPLECMS_ADMIN_PATH`, `SIMPLECMS_ADMIN_CONCEAL`, `admin_path`, `admin_conceal`) with canonical subpath rewriting, public-nav hiding, `/robots.txt` omission when concealed, and uniform `404` responses on blocked/concealed probes and OAuth errors.
5. **IP-Based Admin Access Restrictions** (`internal/security/ipallow.go`, `90.2%` test coverage) supporting IPv4, IPv6, CIDR ranges, IPv4-mapped IPv6 normalization, trusted-proxy client IP resolution, lockout prevention, and enforcement on both admin and `/auth/{provider}/*` routes.
6. **TOTP 2FA & Recovery Codes** (`internal/auth/totp.go`, `81.3%` test coverage): RFC 6238 enrollment with validated `data:image/png;base64,` QR rendering, unbiased `crypto/rand` SHA-256-hashed single-use recovery codes, step replay prevention, atomic challenge attempt limiting, global `admin_require_2fa` policy, and emergency CLI recovery commands (`2fa reset --user`, `ipallow disable`, `admin-path reset`).
7. **OAuth 2.0 & OIDC Authentication** (`internal/oauth/`): `google`, `github`, `microsoft`, and generic `oidc` providers with PKCE S256, `SameSite=Lax` state cookie CSRF, nonce/issuer/audience/signature/expiry verification, strict `(provider, subject)` identity linking (never auto-linking by email), explicit configured `redirect_uri` base (no `r.Host` trust), and mandatory 2FA continuation after OAuth sign-in.
8. **Multi-Database Foundation** (`internal/database/`): SQLite (default WAL), PostgreSQL (`pgx/v5`), and MySQL/MariaDB (`go-sql-driver/mysql`) config, TLS validation, dialect placeholder rebinding & DDL translation (verified against all repo `.sql` migrations), CLI dump/restore hardening, portable logical JSON export/import with secret preservation, and CI service-container jobs (`test-postgres`, `test-mysql`).
9. **Unified Security Center (`<admin>/security`) & 7-Language Parity**: modernized templates across `en`, `ru`, `fr`, `es`, `de`, `uk`, `ja` (1,086 keys each, pure LF, `check-i18n.sh` exit `0`), plus `docs/DATABASE.md`, `docs/AUTHENTICATION.md`, `docs/BACKUPS.md`, and synchronized `docs/*/CONFIGURATION.md`.
10. **Independent Security Audit & Remediation**: 15 audit findings (`SEC-P11-01`..`SEC-P11-15`) and 3 E2E-discovered bugs (`BUG-P11-01`..`BUG-P11-03`) were triaged, remediated, and independently re-reviewed.

---

## B. Implemented Feature Matrix

| Area | Key Files | Status |
|---|---|---|
| Config & Env Vars (10 new) | `internal/config/config.go`, `.env.example`, `docs/*/CONFIGURATION.md` | Complete |
| Database Schema & Domain | `internal/modules/core/migrations/0006_phase11_security.sql`, `internal/domain/security_auth.go` | Complete |
| Multi-DB Abstraction & Dialect | `internal/database/{config,dialect,db,backup}.go`, `internal/repository/sqlite/{db,migrate}.go` | Complete (SQLite runtime verified; see Matrix §F) |
| Security Auth Repo | `internal/repository/sqlite/security_auth_repo.go` | Complete (`ConsumeOAuthState` portable tx) |
| IP Allowlist | `internal/security/ipallow.go` | Complete (`90.2%` coverage) |
| TOTP 2FA & Recovery Codes | `internal/auth/totp.go` | Complete (`81.3%` coverage) |
| OAuth 2.0 / OIDC | `internal/oauth/{providers,service}.go`, `internal/handler/oauth_handler.go` | Complete |
| Themes & Setup Wizard | `internal/cms/{themes,setup}.go`, `internal/handler/setup.go`, `web/templates/setup.html` | Complete |
| Managed Backups & Live Restore | `internal/cms/{backup,backup_manager}.go`, `internal/handler/backup_admin.go`, `web/templates/admin_backups.html` | Complete |
| Security Center & Admin Route | `internal/handler/security_admin.go`, `internal/server/{middleware,server}.go`, `web/templates/{admin_security,admin_login_2fa}.html` | Complete |
| Emergency CLI Recovery | `cmd/simplecms/main.go` (`turnstile disable`, `2fa reset --user`, `ipallow disable`, `admin-path reset`) | Complete |
| Localization (7 languages) | `web/locales/{en,ru,fr,es,de,uk,ja}.json` | Complete (`1,086` keys each) |
| CI Multi-DB Jobs | `.github/workflows/ci.yml` (`test-postgres`, `test-mysql`) | Configured (Linux CI pending) |
| Documentation | `docs/{DATABASE,AUTHENTICATION,BACKUPS}.md`, `README.md`, `CHANGELOG.md`, `SECURITY.md` | Complete |
| E2E Test Suite | `internal/server/phase11_e2e_test.go`, `internal/server/auth_routes_security_test.go`, `internal/handler/phase11_security_test.go` | Complete |

---

## C. Added Dependencies (`go.mod`)

| Module | Version | Purpose | `govulncheck` |
|---|---|---|---|
| `github.com/pquerna/otp` | `v1.5.0` | RFC 6238 TOTP generation/validation | 0 vulnerabilities |
| `github.com/skip2/go-qrcode` | `v0.0.0-20200617195104-da1b6568686e` | Pure-Go PNG QR encoding (no external CDN) | 0 vulnerabilities |
| `golang.org/x/oauth2` | `v0.38.0` | OAuth 2.0 authorization code + PKCE S256 | 0 vulnerabilities |
| `github.com/coreos/go-oidc/v3` | `v3.22.0` | OIDC discovery + ID token verification | 0 vulnerabilities |
| `github.com/jackc/pgx/v5` | `v5.13.0` | Pure-Go PostgreSQL driver (`pgxpool`/`stdlib`) | 0 vulnerabilities |
| `github.com/go-sql-driver/mysql` | `v1.11.0` | Pure-Go MySQL/MariaDB driver | 0 vulnerabilities |

Indirect pins added during resolution: `github.com/jackc/puddle/v2 v2.2.3`, `github.com/go-jose/go-jose/v4 v4.1.8`.

---

## D. Security Audit & Remediation Summary

Independent read-only audit findings (`SEC-P11-01`..`SEC-P11-15`) plus E2E defects (`BUG-P11-01`..`BUG-P11-03`) after Wave 4 remediation and independent re-review:

| ID | Severity | Status | Summary |
|---|---|---|---|
| `SEC-P11-01` | High | **FIXED** | All 4 `admin_conceal`/`admin_path` disclosure vectors closed (`layout.html`, `seo.go`, `oauth_handler.go`, canonical rewrite in `middleware.go`). |
| `SEC-P11-02` | High | **FIXED** | Active `IPAllowlist` and conceal checks enforced on `/auth/{provider}/{login,callback}` before provider lookup. |
| `SEC-P11-03` | Medium | **FIXED** | `challenge_secret` added to `scrubBackupSnapshot`, `defaultExcludedItems()`, and `preservedSecretSettingsFilter`. |
| `SEC-P11-04` | High | **FIXED** | OAuth `redirectURI` fails closed unless explicit `site_domain` or `SIMPLECMS_BASE_URL` is configured (HTTPS or loopback HTTP only); `authURL` validated before redirect. |
| `SEC-P11-05` | High | **PARTIAL** | SQLite path traversal & `file:` URIs blocked (`validateSQLitePath`, `resolveAllowedSQLiteProbePath`) with sanitized errors. Non-SQLite TCP connectivity probes remain available pre-setup (syntax-validated, CSRF + rate-limited, `404` post-install) to support local DB setup. |
| `SEC-P11-06` | High | **PARTIAL** | `ConsumeOAuthState` migrated off `DELETE ... RETURNING` to portable tx (`SELECT ... FOR UPDATE` + `DELETE` / SQLite `BEGIN IMMEDIATE`); `turnstile disable` switched to `openAppDB()`. Remaining: legacy `internal/repository/sqlite/` queries still need `Dialect().Rebind()` and `server.go` does not yet wire a non-SQLite `DBExporter` into `BackupManager`. |
| `SEC-P11-07` | Medium | **FIXED** (single-node) | `VerifyChallenge` serializes via `challengeMu` and increments `attempts` before checking codes. Multi-node deployments should push the attempt cap directly into the SQL `UPDATE`. |
| `SEC-P11-08` | Medium | **FIXED** | `HandleLogin2FAPost` re-checks `canAccessAdminPanel` before issuing a session cookie. |
| `SEC-P11-09` | Medium | **FIXED** | `restoreSQLiteInPlace` restores live SQLite DBs without closing handles or leaving stale inodes on Linux/Windows. |
| `SEC-P11-10` | Medium | **FIXED** (MySQL 8+) | CLI dump/restore rejects leading `-` args, passes `--`, uses minimal allowlisted env (no `SIMPLECMS_SECRET`), and passes explicit MySQL `--ssl-mode=...`. |
| `SEC-P11-11` | Medium | **FIXED** | `HandlePost` validates setup input before writing uploaded media and deletes newly uploaded files on error/lock. |
| `SEC-P11-12` | Medium | **FIXED** | `ImportLogicalJSON` caps input at 256 MiB via `io.LimitReader` and preserves excluded secret/salt/`*_enc`/`cf_*` settings; `RestoreBackup` fails closed when `rec.SHA256 == ""`. |
| `SEC-P11-13` | Low | **PARTIAL** | `HandleIPAllowlistSave` and `HandleOAuthSave` require `confirm_password` (when local password exists). `HandleOAuthUnlink` password confirmation and POST-only OAuth link initiation remain deferred. |
| `SEC-P11-14` | Low | **PARTIAL** | `sanitizeBackupError` and `redactSecretText` redact configured secrets plus `QueryEscape`/`PathEscape` variants. `ActiveSessionsCount` remains `1` because `domain.SessionRepository` lacks a count method. |
| `SEC-P11-15` | Low | **PARTIAL** | Stray untracked `$cov` file deleted. Pinning GitHub Actions in `.github/workflows/{ci,release}.yml` to 40-char commit SHAs remains deferred. |
| `BUG-P11-01` | High | **FIXED** | Concealed `admin_path` omitted from `/robots.txt` (`seo.go`). |
| `BUG-P11-02` | High | **FIXED** | `EnrollQRDataURI` typed as `template.URL` after strict `data:image/png;base64,` prefix check (`security_admin.go`). |
| `BUG-P11-03` | High | **FIXED** | Live SQLite restore succeeds on Windows & Linux via `restoreSQLiteInPlace` (`backup_manager.go`). |

### Post-Review Minor Notes (Non-Blocking)
- **`NEW-P11-01` [Low]:** `restoreSQLiteInPlace` runs with `PRAGMA foreign_keys = OFF` and preserves `sessions`/`user_sessions`/`auth_challenges`; running `PRAGMA foreign_key_check` or pruning changed sessions is a worthwhile follow-up.
- **`NEW-P11-02` [Low]:** If `swapMediaDir` fails after `restoreSQLiteInPlace` commits, the DB is restored while media stays pre-restore (the automatic `pre-restore` safety backup covers recovery).
- **`NEW-P11-03` [Low]:** `mysqlSSLModeArg` emits MySQL 8+ `--ssl-mode=...` flags; MariaDB CLI clients may require different TLS flags.
- **`#nosec` audit:** All 118 annotations across 141 files (`43,493` lines) were inspected and are backed by explicit runtime guards (allowlists, regex identifier validation, path containment, `MaxBytesReader`, URL validation, or data-URI prefix validation).

---

## E. Exact Verification Results

### Passed Checks (This Session)

| Check | Exact Command | Exit Code | Result |
|---|---|---|---|
| Go Vet | `go vet ./...` | `0` | Clean |
| Full Test Suite | `go test -count=1 ./...` | `0` | All packages passed (`server` `17.781s`, `cms` `5.406s`, `accounts` `4.328s`, `auth` `3.906s`, `config` `3.638s`, `handler` `3.042s`, `database` `1.757s`, `oauth` `1.012s`, `repository/sqlite` `0.438s`, `security` `0.268s`) |
| Post-Edit Retest | `go test -count=1 ./internal/cms/... ./internal/handler/... ./internal/server/...` | `0` | `cms` `1.846s`, `handler` `1.174s`, `server` `12.466s` |
| Phase 11 E2E Suite | `go test -v -count=1 ./internal/server -run TestPhase11` | `0` | 5/5 PASS (`2.835s`) |
| Windows Build | `go build ./cmd/simplecms` (temp dir, deleted) | `0` | `41,628,672` bytes |
| Linux `amd64` Static Build | `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/simplecms` | `0` | `41,085,429` bytes |
| Linux `arm64` Static Build | `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./cmd/simplecms` | `0` | `38,903,350` bytes |
| `golangci-lint` Config | `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 config verify` | `0` | Clean |
| `golangci-lint` Run | `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...` | `0` | `0 issues.` |
| `gosec` | `go run github.com/securego/gosec/v2/cmd/gosec@v2.30.0 ./...` | `0` | `141` files, `43,493` lines, `118` nosec, `Issues : 0` |
| `govulncheck` | `go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...` | `0` | `No vulnerabilities found.` |
| `gitleaks` | `go run github.com/zricethezav/gitleaks/v8@v8.30.1 detect --source . --config .gitleaks.toml --no-git` | `0` | `2.41 MB` scanned in `842ms`, `no leaks found` |
| Docs Check | `bash ./scripts/check-docs.sh` | `0` | Links, anchors, 7-lang & env var parity OK |
| i18n Check | `bash ./scripts/check-i18n.sh` | `0` | Template & 7-locale parity OK |
| Shell Syntax | `bash -n` (`install.sh`, `check-docs.sh`, `check-i18n.sh`), `sh -n` (`check-origin.sh`, `update-cf-ips.sh`) | `0` | All 5 scripts OK |
| JS Budgets | `web/static/js/*.js` byte counts | `0` | `background.js` `3,908` B (budget `<= 12,288` B); `anim.js` `10,116` B; `app.js` `14,618` B; `community.js` `4,749` B; `moderation.js` `2,274` B; `theme-init.js` `2,666` B; `turnstile.js` `4,297` B; `htmx.min.js` `50,917` B |
| Line Endings | Byte scan for `\r` across `web/locales/*.json`, `scripts/*.sh`, `.env.example`, `internal/modules/core/migrations/*.sql` | `0` | `PURE_LF_OK` |

### Unavailable / Not Executed on This Windows Host

| Check | Reason | Where Verified |
|---|---|---|
| `go test -race ./...` | `gcc`/`clang` not installed in PATH on Windows | Linux CI (`test` job) |
| `shellcheck` | Not installed on Windows | Linux CI (`scripts` job) |
| `docker` / `buildx` multi-arch build | Docker daemon unavailable on Windows | Linux CI (`build` job) |
| Live PostgreSQL 17 integration test | No local PostgreSQL server | Linux CI (`test-postgres` job) |
| Live MySQL 8.4 integration test | No local MySQL server | Linux CI (`test-mysql` job) |
| Fresh live browser visual capture of Phase 11 screens | Deferred (existing E2E HTTP/HTML assertions pass; prior Phase 7/9 screenshots remain in `docs/SCREENSHOTS.md`) | Recommended manual spot check |

---

## F. Database Compatibility Matrix

| Engine | Driver | Dialect / DDL Translation | Live Integration Tests | Full Runtime Repo Support |
|---|---|---|---|---|
| SQLite (default) | `modernc.org/sqlite` | Native | **PASS (local Windows)** | **Yes — production ready** |
| PostgreSQL 17 | `github.com/jackc/pgx/v5` | Unit-tested against all `.sql` migrations | Configured in CI (`test-postgres`), **not run locally** | **Partial** — legacy `internal/repository/sqlite/` repos still need `Dialect().Rebind()` & `DBExporter` wiring |
| MySQL 8.4 / MariaDB | `github.com/go-sql-driver/mysql` | Unit-tested against all `.sql` migrations; `ConsumeOAuthState` portable | Configured in CI (`test-mysql`), **not run locally** | **Partial** — legacy `internal/repository/sqlite/` repos still need full MySQL query verification, `DBExporter` wiring, and MariaDB CLI TLS flag check |

---

## G. Remaining Limitations & Recommended Follow-Ups

1. Complete `Dialect().Rebind()` migration across remaining `internal/repository/sqlite/` repositories and wire `DBExporter` into `BackupManager` in `internal/server/server.go` for non-SQLite engines.
2. Add `CountActive` to `domain.SessionRepository` to replace the static `1` active session readout in `<admin>/security`.
3. Add `confirm_password` to `HandleOAuthUnlink` and convert `HandleOAuthLinkRedirect` to CSRF-protected `POST`.
4. Pin GitHub Actions in `.github/workflows/{ci,release}.yml` to immutable 40-char commit SHAs.
5. Push `totp.go` challenge attempt cap into SQL for multi-node deployments, and add post-restore `PRAGMA foreign_key_check` / session pruning in `restoreSQLiteInPlace`.
6. Execute Linux CI (`-race`, `shellcheck`, `docker buildx`, `test-postgres`, `test-mysql`) upon first authorized push.
