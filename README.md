[English](README.md) | [Русский](docs/ru/README.md) | [Français](docs/fr/README.md) | [Español](docs/es/README.md) | [Deutsch](docs/de/README.md) | [Українська](docs/uk/README.md) | [日本語](docs/ja/README.md)

# SimpleCMS

[![CI](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml/badge.svg)](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml)
[![Status](https://img.shields.io/badge/Target%20Version-1.0.0%20(unreleased)-f5c211.svg)](CHANGELOG.md)
[![Go](https://img.shields.io/badge/Go-1.26.12-00ADD8.svg)](go.mod)
[![Platforms](https://img.shields.io/badge/Platforms-Linux%20%7C%20macOS%20%7C%20Windows-555555.svg)](docs/RELEASE.md)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**SimpleCMS** is a self-hosted, single-binary Go content management system. It embeds `net/http` routing, pure-Go SQLite (`modernc.org/sqlite` in WAL mode), `html/template`, HTMX, translations, migrations, and static assets into one executable — with no Node.js runtime, no npm build step, and no cookies on public traffic.

![SimpleCMS Home Desktop](docs/assets/screenshots/home-desktop.png)

<table>
  <tr>
    <td align="center" width="50%">
      <img src="docs/assets/screenshots/admin-dashboard.png" alt="SimpleCMS Admin Dashboard" />
      <br /><sub>Admin Console &amp; Telemetry</sub>
    </td>
    <td align="center" width="50%">
      <img src="docs/assets/screenshots/home-blueprint-cyan.png" alt="SimpleCMS Blueprint Cyan Theme" />
      <br /><sub>Blueprint Cyan Theme &amp; WebGL2 Scene</sub>
    </td>
  </tr>
</table>

Browse all 17 live desktop and mobile captures in the [Screenshot Gallery](docs/SCREENSHOTS.md).

## Features

- **Single-binary deployment:** compiled static Go binary with all templates, SQL migrations, locales, and static assets embedded via `//go:embed`.
- **Modular architecture:** 14 compiled-in modules toggled via 4 presets (`minimal`, `blog`, `community`, `full`). Disabled routes return uniform `404 Not Found` without deleting stored data.
- **Publishing, media & SEO:** Markdown editor (`goldmark` + `chroma` + `bluemonday`), draft/published/scheduled workflows, revisions, project portfolio (`constructs`) with outbound healthchecks, magic-byte upload checks with optional Floyd-Steinberg dithering, OpenGraph/JSON-LD, procedural `1200×630` OG images, dynamic `sitemap.xml` with `hreflang`, IndexNow, redirects, and 404 tracking.
- **Terminal-inspired UI & WebGL2 engine:** 4-window layout, 5 zero-FOUC themes, lazy-loaded WebGL2 background engine (14 procedural scenes, Canvas 2D and static fallbacks, reduced-motion support).
- **Security & privacy:** Argon2id password hashing, dual isolated sessions, CSRF protection, RBAC with self-lockout prevention, daily-salted SHA-256 analytics without cookies, strict CSP (`script-src 'self'`), Cloudflare Tunnel/Proxy Origin Lock (`X-Origin-Auth`), Turnstile verification, and external SMTP relay support.
- **Multilingual:** 7 UI and documentation languages (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`) with `/{lang}/...` SEO routing and linked content translations.

## Architecture & Tech Stack

- **Backend:** Go `1.26.12`, stdlib `net/http` router, structured logging (`log/slog`), typed asynchronous `EventBus`.
- **Database:** pure-Go SQLite (`modernc.org/sqlite`) in WAL mode with foreign keys enabled, parameterized queries only, and namespace-scoped embedded migrations.
- **Frontend:** `html/template`, HTMX, vanilla ES modules, CSS custom properties, and deterministic SHA-256 static asset versioning (`?v=`).
- **Supported platforms:** `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, `windows/arm64`.
- **Repository layout:** `cmd/simplecms/` (CLI entrypoint), `internal/` (domain, repositories, auth, handlers, 14 modules), `web/` (embedded templates, locales, CSS/JS), `deploy/` (Cloudflare CIDR snippets), `scripts/` (verification & OPSEC helpers).

## Quick Start

### Docker

```bash
docker compose -f docker-compose.quickstart.yml up -d
```

*Note: prebuilt GHCR images (`ghcr.io/xc01q/simplecms:latest`) are published when a `v*` release tag runs `.github/workflows/release.yml`. Before the first tagged release, build locally using the native Go build below or `make quickstart`.*

### Native Go Build

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o simplecms ./cmd/simplecms
./simplecms
```

Or run the local demo helper with `make quickstart`.

After startup, open `http://localhost:8080/setup` to complete the first-run wizard. Once finished, `/setup` permanently returns `404 Not Found`. See the [Quick Start Guide](docs/en/QUICKSTART.md) for the complete walkthrough.

### Deployment Modes

| Mode | Compose Profile / Target | Open Host Ports | Origin IP Hidden | Guide |
| :--- | :--- | :--- | :--- | :--- |
| **Local Demo** | `make quickstart` / `docker-compose.quickstart.yml` | `127.0.0.1:8080` | Local only | [Quick Start](docs/en/QUICKSTART.md#path-1-try-locally-in-60-seconds) |
| **Cloudflare Tunnel** | `docker compose --profile tunnel` | None (0) | Yes (outbound only) | [Cloudflare Guide](docs/en/CLOUDFLARE.md#3-option-1-cloudflare-tunnel) |
| **Cloudflare Proxy + Origin Lock** | `docker compose --profile caddy` (`Caddyfile.cloudflare`) | `80`, `443` | Yes (firewall + `X-Origin-Auth`) | [Cloudflare Guide](docs/en/CLOUDFLARE.md#4-option-2-cloudflare-proxy-with-origin-lock) |
| **Direct Caddy (Auto-HTTPS)** | `docker compose --profile caddy` (`Caddyfile`) | `80`, `443` | No | [Quick Start](docs/en/QUICKSTART.md#path-4-direct-caddy-without-cloudflare) |

## Configuration

Administrators manage the site theme, background, allowed scenes and animations in settings. Signed-in users can override the theme and background for their own account in `/me`. Authors can create posts from `/me/posts/new` and submit drafts for review. Authors can upload a cover or paste and drop PNG, JPEG and GIF images into the Markdown editor. The default upload limit is 5 MiB per file. An author’s media picker lists their own uploads. Existing posts keep their images after an upgrade.

Runtime options are configured via `SIMPLECMS_*` environment variables, `.env`, or the admin console. See [Configuration Reference](docs/en/CONFIGURATION.md) and [.env.example](.env.example).

## Database & Backups

SQLite (WAL mode, foreign keys ON) is the default backend and is verified locally across fresh installs, upgrades, repositories, and backups/restores. Runtime parity for PostgreSQL 17 and MySQL 8.4 is implemented in `internal/database/` and `internal/repository/sqlite/` with Linux CI jobs configured (`test-postgres`, `test-mysql`, pending execution); MariaDB is not independently validated. The managed **Backup Manager** (`<ADMIN_PATH>/backups`) creates scheduled or on-demand `.zip` archives with SHA-256 verification, live in-place SQLite restore integrity checks (`PRAGMA integrity_check`, `PRAGMA foreign_key_check`, rollback on failure), and transactional logical JSON snapshots (`BackupExporter`) for non-SQLite engines, while Markdown `.md` exports remain available. Preserve `SIMPLECMS_SECRET` across upgrades so existing sessions and AES-256-GCM encrypted secrets remain valid. See [Database Engines & Portability](docs/DATABASE.md), [Backups & Restore](docs/BACKUPS.md), and [Release & Upgrade Guide](docs/RELEASE.md#upgrade--sqlite-backup-guidance).

## Authentication & RBAC

Admin and user sessions use isolated `HttpOnly` cookies (`SameSite=Strict` for admin, `SameSite=Lax` for public accounts) backed by Argon2id hashing, CSRF validation on every mutating route, per-IP rate limits using daily-salted IP hashes, optional TOTP 2FA with 10 single-use recovery codes, OAuth 2.0 / OIDC login (`google`, `github`, `microsoft`, `oidc`) with PKCE S256, configurable admin routes with concealment mode, IP allowlisting, and `Can(...)` RBAC checks. Details: [Authentication, 2FA & OAuth](docs/AUTHENTICATION.md), [Security Model](docs/en/SECURITY.md), and [Accounts & Moderation](docs/en/ACCOUNTS.md).

## Module System & SDK v1

SimpleCMS includes 14 compiled-in modules under `internal/modules/`: `core`, `datalogs`, `constructs`, `background`, `analytics`, `seo`, `i18n`, `cloudflare`, `accounts`, `rbac`, `moderation`, `comments`, `reactions`, and `notifications`.

Modules implement `module.Module`, communicate through `internal/domain` interfaces and the `EventBus`, and never import sibling module internals. Start from [examples/hello-module](examples/hello-module/module.go) and [Module System & Presets](docs/en/MODULES.md).

## API & OpenAPI

The interactive CLI (`/api/cli`), SSE streams, SEO feeds, community endpoints, loopback-only `/api/health`, and Bearer-protected Prometheus `/metrics` are specified in [api/openapi.yaml](api/openapi.yaml).

## Localization

Full UI, admin console, CLI, and documentation support for 7 languages:

`en` (English) · `ru` (Русский) · `fr` (Français) · `es` (Español) · `de` (Deutsch) · `uk` (Українська) · `ja` (日本語)

Translator guide and terminology: [i18n README](docs/i18n/README.md) and [Glossary](docs/i18n/GLOSSARY.md).

## Development & Testing

```bash
go test -count=1 ./...   # Unit and E2E tests
go vet ./...             # Static analysis
make scripts-check       # Shell syntax, shellcheck, i18n keys, doc link/parity checks
make test-race           # Race detector + coverage (requires CGO / C compiler)
make ci                  # Full check suite matching GitHub Actions
```

Release packaging and checksum verification are documented in [Release Guide](docs/RELEASE.md).

## Documentation

- [Overview & Architecture](docs/en/README.md)
- [Quick Start](docs/en/QUICKSTART.md)
- [Configuration Reference](docs/en/CONFIGURATION.md)
- [Module System & Presets](docs/en/MODULES.md)
- [Typed EventBus Reference](docs/en/EVENTS.md)
- [Background Engine & Scenes](docs/en/BACKGROUNDS.md)
- [Security & Privacy Model](docs/en/SECURITY.md)
- [Accounts & Moderation](docs/en/ACCOUNTS.md)
- [Cloudflare Integration](docs/en/CLOUDFLARE.md)
- [Hide Origin IP & OPSEC](docs/en/HIDE-ORIGIN-IP.md)
- [SEO & Multilingual Guide](docs/en/SEO.md)
- [Troubleshooting](docs/en/TROUBLESHOOTING.md)
- [Database Engines & Portability](docs/DATABASE.md) | [Authentication, 2FA & OAuth](docs/AUTHENTICATION.md) | [Backups & Restore](docs/BACKUPS.md)
- [Screenshot Gallery](docs/SCREENSHOTS.md) | [Release Guide](docs/RELEASE.md) | [OpenAPI Spec](api/openapi.yaml)

## Contributing, Security & License

- Contributions: [CONTRIBUTING.md](CONTRIBUTING.md)
- Security disclosures: [SECURITY.md](SECURITY.md)
- Release history: [CHANGELOG.md](CHANGELOG.md)
- License: [MIT License](LICENSE)
