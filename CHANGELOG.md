# Changelog

All notable changes to **SimpleCMS** are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- **Modular CMS Core (`internal/modules/*`):** `core` bootstrap, opt-in `module.Module` contract, typed asynchronous `EventBus`, and 4 deployment presets (`minimal`, `blog`, `community`, `full`) selectable via `/setup`, `install.sh`, `SIMPLECMS_PRESET`, or runtime admin controls.
- **Content, Media & Constructs:** Markdown publishing via `goldmark` + `chroma` + `bluemonday`, draft/published/scheduled workflows, revisions, HTMX search, Floyd-Steinberg dithered media pipeline with magic-byte validation, Construct project portfolio, and periodic outbound healthchecks with latency sparklines.
- **Cyber-GNOME UI & WebGL2 Background Engine:** 4-window terminal UI with 5 zero-FOUC themes (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), lazy-loaded WebGL2 background engine with 14 procedural scenes, Canvas 2D/static fallbacks, `1080p`/`1440p`/`4K` PNG export, authenticated `/me/background` preferences, and gated EventBus effects (`GET /api/sse/bg-events`).
- **Cloudflare, Turnstile & Origin Protection:** Cloudflare Tunnel and Proxy (`Caddyfile.cloudflare` + `deploy/cloudflare-ips.caddy`) with constant-time `X-Origin-Auth` verification, customizable `SIMPLECMS_ADMIN_PATH`, loopback-only `/api/health`, Cloudflare API Plan/Apply wizard (`internal/cfapi`), Turnstile verification (`internal/turnstile`) with emergency CLI recovery (`./simplecms turnstile disable`), and `scripts/check-origin.sh`.
- **Accounts, RBAC, Moderation & Community:** Dual isolated sessions (`HttpOnly`, `SameSite=Strict` admin / `SameSite=Lax` user), RBAC `Can(...)` with `ErrSelfLockout` protection, invitation/open registration, single-use recovery codes, `/me` author portal, pre-publish moderation queue with rollback and complaints, nested Markdown comments, reactions/bookmarks/subscriptions, SSE notifications, and optional external SMTP relay support.
- **Moderation Report Pagination:** Offset pagination (`ModerationReportFilter.Offset`), direct report lookup (`moderation.Service.GetReport`), total cross-page open-report badge counting (`moderation.Service.CountOpenReports`), accessible pagination controls (`aria-label="Pagination"`, `aria-current="page"`), `report_status` filter preservation, and overflow-safe `maxReportPage = 100000` clamping.
- **TOTP 2FA & Recovery Codes:** Optional AES-256-GCM encrypted TOTP enrollment (QR PNG `data:` URI + manual key), `±1` skew with atomic replay protection (`last_used_step`), 10 hashed single-use recovery codes, global `admin_require_2fa` enforcement, 5-minute / 5-attempt login challenges, and `./simplecms 2fa reset --user <username>` CLI recovery.
- **OAuth 2.0 / OIDC Sign-In:** Built-in `google`, `github`, `microsoft`, and generic `oidc` providers with PKCE S256, single-use `HttpOnly` state cookie CSRF protection, full ID token verification (`iss`, `aud`, `exp`, `nonce`, signature), SSRF-safe outbound transport, strict `(provider, subject)` identity mapping (never auto-links by email), safe unlink checks, and 2FA-after-OAuth challenge flow.
- **Managed Backups & Staged Restore:** Dedicated `<ADMIN_PATH>/backups` manager with `SIMPLECMS_BACKUP_DIR`, manual creation, listing, `no-store` downloads, deletion, retention pruning, automated scheduling (`0`/`24`/`168` hours), `manifest.json` integrity records, SHA-256 verification, zip-slip/symlink/bomb limits (`512 MiB` / `10,000` files), `PRAGMA integrity_check`, pre-restore safety snapshot, and atomic swap with rollback.
- **Configurable Admin Route Concealment & IP Allowlisting:** Runtime and env-locked controls for `SIMPLECMS_ADMIN_PATH` (`ValidateAdminPath`), `SIMPLECMS_ADMIN_CONCEAL` uniform `404` responses, IPv4/IPv6/CIDR `SIMPLECMS_ADMIN_IP_ALLOWLIST` with self-lockout prevention, and emergency CLI subcommands (`./simplecms ipallow disable`, `./simplecms admin-path reset`).
- **Multi-Engine Database Foundation:** Driver pooling, TLS modes, SQL dialect rebinding/DDL translation, `pg_dump`/`psql` and `mysqldump`/`mysql` wrappers, and portable `simplecms-logical-v1` JSON export/import in `internal/database/` configured via `SIMPLECMS_DB_*` environment variables (SQLite remains the default production backend).
- **SEO & Privacy-First Analytics:** OpenGraph/Twitter tags, JSON-LD, procedural `1200×630` OG cards with CJK fallback, dynamic `/sitemap.xml` with `hreflang`, `/rss.xml`, `/atom.xml`, `/robots.txt`, `/llms.txt`, `/.well-known/security.txt`, 301/302/410 redirects, 404 monitor, IndexNow queue, daily-salted SHA-256 analytics without cookies, Prometheus `/metrics`, and full `.zip`/`.md` exports.
- **7-Language Support & Documentation:** Embedded locale catalogs (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`), `/{lang}/...` routing, localized Cloudflare misconfiguration warnings (`admin.cloudflare.warn_origin_lock_off`, `admin.cloudflare.warn_proxy_no_secret`), glossary/translator guides, automated doc and i18n parity scripts, [docs/SCREENSHOTS.md](docs/SCREENSHOTS.md), [docs/RELEASE.md](docs/RELEASE.md), and 17 live application screenshots.
- **Release & CI Infrastructure:** Multi-arch `release.yml` workflow (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, `windows/arm64` + `checksums.txt` + multi-arch GHCR image), `docker-compose.quickstart.yml`, and deterministic SHA-256 `?v=` asset versioning via `web.StaticVersion()` / `web.StaticETag()`.
- **Post Cover & Inline Image Uploads:** Added `posts.cover_image_id` migration (`0002_post_cover_image.sql`), configurable `SIMPLECMS_MAX_UPLOAD_BYTES` (default `5 MiB`, clamped `64 KiB..50 MiB`), CSP-safe `post-editor.js` cover preview/remove and inline image upload (`POST <ADMIN_PATH>/posts/upload-image`, `POST /me/posts/upload-image`), and orphan cleanup via `DeleteIfUnreferenced`.
- **Centralized Field Limits (`internal/domain/limits.go`):** Shared Unicode rune validation limits applied across setup, profile, post, construct, and guest comment flows with matching HTML `maxlength` attributes and code-point-aware JS counters (`Array.from(value).length`).

### Changed

- Site appearance controls are available in admin settings. Signed-in users can choose a personal theme and an allowed background in `/me`. Guest pages ignore saved browser overrides, URL fragments and appearance commands.

- Aligned `server.Version` to `"1.0.0"` to match `api/openapi.yaml` and `core.Module`.
- Wired `database.NewBackupExporter` into `BackupManager` for non-SQLite engines using transactional read-only logical JSON snapshots (`BeginTx` with `ReadOnly: true`) and RFC3339-to-`time.Time` conversion on import.
- Migrated repositories across `internal/repository/sqlite/` to the shared dialect-aware executor with PostgreSQL partial unique index preservation, MySQL 8.4 compatibility (`ANSI_QUOTES`, `"key"`, `CURRENT_TIMESTAMP(6)`, derived-table `DELETE`, `FOR UPDATE` guards), and cross-engine integration test suites (`test-postgres`, `test-mysql` configured in CI, pending Linux execution).
- Switched active session counts in `<ADMIN_PATH>/security` to real non-expired database accounting (`CountActive` / `CountActiveByUser`).
- Consolidated `AdminGuard` and `UserGuard` middleware interfaces into `module.*` aliases across 7 modules.
- Updated `ApplyPreset`, `SyncModuleStates`, `Enable`, and `Disable` in `internal/module/registry.go` to release `r.mu` before SQLite I/O and commit in-memory state only after persistence succeeds; expanded `ApplyPreset` transitively over hard dependencies (keeping `core` enabled), transitioned `active_preset` to `"custom"` when `SyncModuleStates` diverges, and documented non-atomic SQLite DDL migration behavior on mid-way failure.
- Upgraded `<h1>` heading hierarchy across all 14 admin views, empty `/datalogs`, and banner-mode `/`.
- Served unversioned `/static/` responses with `Cache-Control: public, no-cache`, while `?v=` assets matching `web.StaticVersion()` serve `Cache-Control: public, max-age=3600`.
- Restricted global theme selection to the administrator settings panel and `/setup`: removed the public `#theme-switcher` HUD control, stopped reading/writing `localStorage.simplecms_theme` in `theme-init.js`/`app.js`, removed `me_theme` from `/me`, restricted CLI `theme <name>` (`cli.theme_admin_only`), and omitted `DBSizeBytes` from public CLI `status` output.
- Replaced the admin save button label on `/me/background` with `acct.me.btn_save_profile`.
- Added localized `cli.theme_admin_only` and `comments.pending_badge` keys across all 7 locales and removed `db_bytes={db}` from `cli.status_fmt` (also fixing a Russian typo in `cli.status_fmt`) plus `theme <name>` from `cli.help` and `home.cli_placeholder`.

### Fixed

- Preserved conditional index creation when MySQL modules share an index.

- Restricted comment redirects to local post and project threads and fixed MySQL integration tests to accept CI connection URLs.

- Signing in or registering on the public site now ends the previous admin session in that browser. Signing out also revokes admin access and stops live admin logs. Existing admin sessions require a fresh login after upgrading.

- Loading more comments now appends the next page. Live updates and validation errors preserve unfinished replies. Approved, hidden, edited and deleted comments trigger a thread refresh.

- SQLite setup now accepts a database directory containing `#` while still rejecting URI fragments in probe filenames.
- False `304 Not Modified` responses on nonexistent `/static/*` paths; implemented RFC 9110 `If-None-Match` parsing (`*`, comma-separated lists, and weak `W/` tag comparison).
- Missing `lifecycleMu` locking in `Registry.StartJobs`, eliminating races with `StopJobs` and module lifecycle transitions while keeping repeated calls idempotent.
- Page-scoped `OpenReportsCount` badge undercount on `/_sysadmin/moderation`.
- WebGL shader deletion on vertex/fragment compilation errors in `web/static/js/bg/math.js`.
- 200-report linear lookup cap in `HandleReportAction` and raw query concatenation in `HandleReportCreate`.
- POST OAuth account linking blocked by strict CSP `form-action 'self'` in Chromium; switched `POST <ADMIN_PATH>/security/oauth/link/{provider}` to a `200 OK` HTML meta-refresh trampoline (`Referrer-Policy: no-referrer`, zero inline scripts) verified end-to-end in Chromium `159.0.8154.113`.
- Cancelled or failed OAuth link callbacks redirecting authenticated admins silently to `<ADMIN_PATH>` instead of `<ADMIN_PATH>/security?err=oauth_failed`.
- 12 missing `admin.security.*` and `auth.oauth.err_failed` status flash translation keys across all 7 embedded locales (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`).
- Hardcoded Russian `originWarning` string replaced with localized message keys.
- Setup Wizard preset/RBAC sync ordering bug where `syncRBACPermissions` ran before preset/module sync on fresh `community`/`full` installs.
- Datalog pagination retains search and tag filters. HTMX navigation updates the article and comments together, and partial responses use `Vary` and `no-store`. Legacy published projects appear in the catalog again.
- Comment premoderation visibility so authors and authorized admins see pending comments with a localized `[PENDING MODERATION]` badge (`comments.pending_badge`), HTMX error swap handling, and safe internal return-path redirects.

### Security

- Store the uploader of new author images in `media.uploader_id`. The author picker lists only that account’s uploads. Post covers, Markdown images and social previews cannot reuse another author’s private uploads.
- Hardened `redirectModeration` and decoded `u.Path` checks in `safeAccountRedirect` against CR/LF, `\t`, backslashes, and `//` prefixes (blocking percent-encoded redirect bypasses).
- Allowlisted known `?ok=` status codes in `CommentsHandler.HandleAdminPage`, disabled untrusted `?msg=` flash banners on `/comments`, and sanitized `?err=` banners (stripping ASCII control characters and capping length at 200 runes) in admin comments and moderation views.
- Added early `target_type` `400 Bad Request` validation in `CommentsHandler.HandleCreate`.
- Added `Cache-Control: no-store` to reactions and comments JSON exports.
- Added SHA-256 verification for downloaded `gitleaks` (official `checksums.txt`) and `shellcheck` (pinned `SHELLCHECK_SHA256`) tarballs in `.github/workflows/ci.yml`.
- Scrubbed plaintext signing secrets (`session_secret`, `user_session_secret`, `csrf_secret`, `analytics_salt`) and omitted active sessions, `auth_challenges`, `oauth_states`, `.env`, and `SIMPLECMS_SECRET` from managed backup archives and `simplecms-logical-v1` exports.
- Enforced fail-closed IP allowlist checks behind trusted proxy CIDRs and strict public-host/HTTPS validation on OAuth/OIDC provider endpoints.
- Hardened OAuth account linking to `POST <ADMIN_PATH>/security/oauth/link/{provider}` with CSRF and `confirm_password` verification (rejecting `GET ?purpose=link`), and hardened unlinking with `confirm_password`, `totp_code` when 2FA is enabled, and atomic DB-level `DeleteUserIdentityIfNotLast` protection against multi-node lockout.
- Implemented distributed SQL atomic TOTP challenge attempt limiting (`ReserveAuthChallengeAttempt`), expired challenge pruning (`PruneExpiredAuthChallenges`), revocation of other sessions on 2FA disable (`DeleteByUserIDExcept`), and active session revocation during `./simplecms 2fa reset`.
- Hardened live in-place SQLite restore with staged and post-restore `PRAGMA integrity_check`, `PRAGMA foreign_key_check`, core schema-version compatibility guard, orphaned runtime row pruning (`sessions`, `user_sessions`, `auth_challenges`), automatic rollback on failure, and explicit rejection of direct cross-engine archive restores.
- Pinned GitHub Actions workflows to full 40-character commit SHAs with `persist-credentials: false`, least-privilege `permissions:`, and zero `continue-on-error` bypasses.
- Enforced strict admin isolation and fail-closed RBAC nav gating: server-side `WithAdminNav` middleware hides admin navigation and `admin_path` from anonymous and ordinary users; `RequireAuth` and `AdminRouteMiddleware` return `404` (concealed) or `403` to authenticated non-admins, `401` to unauthenticated API/HTMX/SSE/mutating requests, and revoke demoted sessions; removed dead duplicate security/backup routes from `internal/modules/core/module.go` (including `GET /security/oauth/link/{provider}`).
- Enforced private draft media gating (`IsMediaPubliclyAccessible`) so media referenced only by draft/pending posts, unpublished constructs, or non-public user profiles is not served publicly.
