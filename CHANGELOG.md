# Changelog

All notable changes to **SimpleCMS** are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [1.0.0]

### Added

- **Modular CMS Core (`internal/modules/*`):** `core` bootstrap, opt-in `module.Module` contract, typed asynchronous `EventBus`, and 4 curated deployment presets (`minimal`, `blog`, `community`, `full`) selectable via `/setup`, `install.sh`, `SIMPLECMS_PRESET`, or runtime admin controls.
- **Content, Media & Constructs:** Markdown publishing via `goldmark` + `chroma` + `bluemonday`, draft/published/scheduled workflows, revisions, HTMX search, Floyd-Steinberg 1-bit dithered media pipeline with magic-byte validation, Construct project portfolio, and periodic outbound healthchecks with latency sparklines.
- **Cyber-GNOME UI & WebGL2 Background Engine (`v2.0.0`):** 4-window desktop terminal UI with 5 zero-FOUC themes (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), lazy-loaded WebGL2 mathematical background engine (`core.js <= 10 KB`) with 14 procedural scenes, Canvas 2D/static fallbacks, `#bg=<scene>:<seed>[:<preset>]` sharing, `1080p`/`1440p`/`4K` PNG export, authenticated `/me/background` prefs, and gated EventBus/form-error effects (`GET /api/sse/bg-events`).
- **Cloudflare, Turnstile & Origin OPSEC:** Cloudflare Tunnel and Proxy (`Caddyfile.cloudflare` + `deploy/cloudflare-ips.caddy`) with constant-time `X-Origin-Auth` verification, customizable `SIMPLECMS_ADMIN_PATH`, loopback-only `/api/health`, Cloudflare API token Plan/Apply wizard (`internal/cfapi`), Turnstile verification (`internal/turnstile`) with emergency CLI override (`./simplecms turnstile disable`), and `scripts/check-origin.sh`.
- **Accounts, RBAC, Moderation & Community:** Dual isolated sessions (`HttpOnly`, `SameSite=Strict` admin / `SameSite=Lax` user), RBAC `Can(...)` with `ErrSelfLockout` protection, invitation/open registration, single-use recovery codes, `/me` author portal, pre-publish moderation queue with rollback & complaints, nested Markdown comments, reactions/bookmarks/subscriptions, real-time notifications via SSE, and optional external SMTP relay (`Receive:` origin-IP safe).
- **SEO & Privacy-First Analytics:** OpenGraph/Twitter tags, JSON-LD, 1200x630 procedural OG image generator (with safe CJK fallback), dynamic `/sitemap.xml` + `hreflang` alternates, `/rss.xml`, `/atom.xml`, `/robots.txt`, `/llms.txt`, `/.well-known/security.txt`, 301/302/410 redirects, 404 monitor, IndexNow queue, daily-salted SHA-256 analytics without cookies, Prometheus `/metrics`, and full `.zip`/`.md` exports.
- **7-Language UI & Documentation (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`):** Embedded locale catalogs, `/{lang}/...` routes, glossary & translator guide, CI script & documentation parity enforcement (`scripts/check-i18n.sh`, `scripts/check-docs.sh`), GitHub Actions CI + multi-arch `release.yml` + `docker-compose.quickstart.yml`.
