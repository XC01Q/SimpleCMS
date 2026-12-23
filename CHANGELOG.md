# Changelog

All notable changes to **SimpleCMS** are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Deterministic SHA-256 `?v=` cache-busting via `web.StaticVersion()` and `web.StaticETag()`.
- Moderation report pagination (`ModerationReportFilter.Offset` and `moderation.Service.GetReport`).
- Localized Cloudflare misconfiguration warnings (`admin.cloudflare.warn_origin_lock_off` and `admin.cloudflare.warn_proxy_no_secret`) across all 7 UI locales.
- Regression and concurrency test suites: `TestRegistrySyncModuleStates`, `TestRegistryConcurrentLifecycleStress`, and `TestPhase8_SecurityAuditFixes`.
- Phase 9 hardening regression tests covering transitive preset dependency expansion, `SyncModuleStates` dependency conflict and `"custom"` preset transition, persistence/migration failure atomicity, deterministic `StartJobs`/`StopJobs` lifecycle checks, moderation pagination bounds/a11y/filter preservation, ID > 200 report retrieval, decoded redirect rejection, strict `?v=` / RFC 9110 `If-None-Match` cache validation, and untrusted `?ok=` banner suppression.
- Project documentation and community files: [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md), [docs/SCREENSHOTS.md](docs/SCREENSHOTS.md), [docs/RELEASE.md](docs/RELEASE.md), and 17 live application screenshots in `docs/assets/screenshots/`.

### Changed

- Aligned `server.Version` to `"1.0.0"` (matching `api/openapi.yaml` and `core.Module`).
- Deduplicated `AdminGuard`/`UserGuard` middleware helpers to `module.*` aliases across 7 modules.
- Updated `ApplyPreset` and `SyncModuleStates` to release `r.mu` before performing SQLite I/O.
- Expanded `ApplyPreset` transitively over hard dependencies (keeping `core` enabled when registered), updated `SyncModuleStates` to set `active_preset` to `"custom"` when diverging from the active preset, and documented the non-atomic SQLite DDL migration limitation on mid-way failure.
- Upgraded `<h1>` heading hierarchy across all 14 admin views, empty `/datalogs`, and banner-mode `/`.
- Served unversioned `/static/` responses with `Cache-Control: public, no-cache` while `?v=` versioned assets matching `web.StaticVersion()` serve `Cache-Control: public, max-age=3600`.
- Added explicit `aria-label="Pagination"`, `aria-current="page"`, `report_status` filter preservation, and overflow-safe `maxReportPage = 100000` clamping to moderation report pagination.

### Fixed

- False `304 Not Modified` responses on nonexistent `/static/*` paths; parsed `If-None-Match` per RFC 9110 (`*`, comma-separated lists, and weak `W/` comparison).
- Missing `lifecycleMu` locking in `StartJobs`, preventing races with `StopJobs`, `Enable`, `Disable`, `ApplyPreset`, and `SyncModuleStates` while keeping repeated lifecycle calls idempotent.
- Shader compile-error cleanup in `web/static/js/bg/math.js`.
- 200-report lookup cap in `HandleReportAction`.
- Query string encoding in `HandleReportCreate`.
- Ineffective `/comments` HTML-injection regression test.
- Hardcoded Russian `originWarning` string replaced with localized message keys.

### Security

- Consolidated 24 moderation `#nosec G710` redirects into a validated `redirectModeration` helper that rejects backslashes, tabs (`\t`), and CR/LF characters.
- Validated decoded `u.Path` in `safeAccountRedirect` against CR/LF, `\t`, backslashes, and `//` prefixes to block percent-encoded redirect bypasses.
- Allowlisted known `?ok=` status codes in `CommentsHandler.HandleAdminPage` and sanitized `?err=` query banners (stripping ASCII control characters and capping at 200 runes) in `CommentsHandler.HandleAdminPage` and `ModerationAdminHandler.HandlePage`.
- Hardened `.github/workflows/ci.yml` supply chain with SHA-256 verification for `gitleaks` (via official `checksums.txt`) and `shellcheck` (via pinned `SHELLCHECK_SHA256`).
- Added `Cache-Control: no-store` to reactions and comments JSON exports.
- Disabled untrusted `?msg=` query flash banners on `/comments`.
- Added early `target_type` `400 Bad Request` validation in `CommentsHandler.HandleCreate`.

## [1.0.0]

### Added

- **Modular CMS Core (`internal/modules/*`):** `core` bootstrap, opt-in `module.Module` contract, typed asynchronous `EventBus`, and 4 curated deployment presets (`minimal`, `blog`, `community`, `full`) selectable via `/setup`, `install.sh`, `SIMPLECMS_PRESET`, or runtime admin controls.
- **Content, Media & Constructs:** Markdown publishing via `goldmark` + `chroma` + `bluemonday`, draft/published/scheduled workflows, revisions, HTMX search, Floyd-Steinberg 1-bit dithered media pipeline with magic-byte validation, Construct project portfolio, and periodic outbound healthchecks with latency sparklines.
- **Cyber-GNOME UI & WebGL2 Background Engine (`v2.0.0`):** 4-window desktop terminal UI with 5 zero-FOUC themes (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), lazy-loaded WebGL2 mathematical background engine (`core.js <= 10 KB`) with 14 procedural scenes, Canvas 2D/static fallbacks, `#bg=<scene>:<seed>[:<preset>]` sharing, `1080p`/`1440p`/`4K` PNG export, authenticated `/me/background` prefs, and gated EventBus/form-error effects (`GET /api/sse/bg-events`).
- **Cloudflare, Turnstile & Origin OPSEC:** Cloudflare Tunnel and Proxy (`Caddyfile.cloudflare` + `deploy/cloudflare-ips.caddy`) with constant-time `X-Origin-Auth` verification, customizable `SIMPLECMS_ADMIN_PATH`, loopback-only `/api/health`, Cloudflare API token Plan/Apply wizard (`internal/cfapi`), Turnstile verification (`internal/turnstile`) with emergency CLI override (`./simplecms turnstile disable`), and `scripts/check-origin.sh`.
- **Accounts, RBAC, Moderation & Community:** Dual isolated sessions (`HttpOnly`, `SameSite=Strict` admin / `SameSite=Lax` user), RBAC `Can(...)` with `ErrSelfLockout` protection, invitation/open registration, single-use recovery codes, `/me` author portal, pre-publish moderation queue with rollback & complaints, nested Markdown comments, reactions/bookmarks/subscriptions, real-time notifications via SSE, and optional external SMTP relay (`Receive:` origin-IP safe).
- **SEO & Privacy-First Analytics:** OpenGraph/Twitter tags, JSON-LD, 1200x630 procedural OG image generator (with safe CJK fallback), dynamic `/sitemap.xml` + `hreflang` alternates, `/rss.xml`, `/atom.xml`, `/robots.txt`, `/llms.txt`, `/.well-known/security.txt`, 301/302/410 redirects, 404 monitor, IndexNow queue, daily-salted SHA-256 analytics without cookies, Prometheus `/metrics`, and full `.zip`/`.md` exports.
- **7-Language UI & Documentation (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`):** Embedded locale catalogs, `/{lang}/...` routes, glossary & translator guide, CI script & documentation parity enforcement (`scripts/check-i18n.sh`, `scripts/check-docs.sh`), GitHub Actions CI + multi-arch `release.yml` + `docker-compose.quickstart.yml`.
