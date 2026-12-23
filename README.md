[English](README.md) | [Русский](docs/ru/README.md) | [Français](docs/fr/README.md) | [Español](docs/es/README.md) | [Deutsch](docs/de/README.md) | [Українська](docs/uk/README.md) | [日本語](docs/ja/README.md)

# SimpleCMS

[![CI](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml/badge.svg)](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml)
[![Release](https://img.shields.io/badge/Release-v1.0.0-2ec27e.svg)](CHANGELOG.md)
[![Go](https://img.shields.io/badge/Go-1.26.12-00ADD8.svg)](go.mod)
[![Platforms](https://img.shields.io/badge/Platforms-Linux%20%7C%20macOS%20%7C%20Windows-555555.svg)](docs/RELEASE.md)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**SimpleCMS** is a self-hosted, single-binary Go CMS built for speed, security, and zero operational bloat. It compiles `net/http`, pure-Go SQLite (`modernc.org/sqlite` in WAL mode), `html/template`, HTMX, embedded translations, and static assets into one static executable — with zero Node.js, zero npm, and zero runtime cookies on public traffic.

![SimpleCMS Home Desktop](docs/assets/screenshots/home-desktop.png)

<table>
  <tr>
    <td align="center" width="50%">
      <img src="docs/assets/screenshots/admin-dashboard.png" alt="SimpleCMS Admin Dashboard" />
      <br /><sub>Admin SysConsole &amp; Telemetry</sub>
    </td>
    <td align="center" width="50%">
      <img src="docs/assets/screenshots/home-blueprint-cyan.png" alt="SimpleCMS Blueprint Cyan Theme" />
      <br /><sub>Blueprint Cyan Theme &amp; WebGL2 Scene</sub>
    </td>
  </tr>
</table>

See all 17 live captures (desktop &amp; mobile) in the [Full Screenshot Gallery](docs/SCREENSHOTS.md).

## Key Features

- **Single Static Binary:** zero external databases, zero Node.js/npm build steps, embedded assets via `//go:embed`.
- **Cyber-GNOME UI & WebGL2 Engine:** 4-window terminal HUD, 5 zero-FOUC themes, lazy-loaded WebGL2 mathematical background engine (14 procedural scenes, Canvas 2D/static fallbacks, gated EventBus FX).
- **Content, Media & SEO:** Markdown publishing (`goldmark` + `chroma` + `bluemonday`), revisions, Construct portfolio with outbound healthchecks, Floyd-Steinberg dithered media pipeline, OpenGraph/JSON-LD, 1200×630 procedural OG images, sitemaps with `hreflang`, IndexNow, redirects, and 404 monitor.
- **Privacy & Origin OPSEC:** zero cookies on public pages, daily-salted SHA-256 analytics, Cloudflare Tunnel & Proxy (`X-Origin-Auth` Origin Lock), Turnstile with emergency CLI override, and external SMTP relay support.
- **Modular & Multilingual:** 14 compiled-in modules toggled via 4 presets (`minimal`, `blog`, `community`, `full`), full RBAC & moderation queue, and 7-language UI and docs.

## Deployment Modes

| Mode | Compose Profile / Target | Open Host Ports | Origin IP Hidden | Guide |
| :--- | :--- | :--- | :--- | :--- |
| **Local Demo (60s)** | `make quickstart` / `docker-compose.quickstart.yml` | `127.0.0.1:8080` | Local only | [Quick Start](docs/en/QUICKSTART.md#path-1-try-locally-in-60-seconds) |
| **Cloudflare Tunnel (Recommended)** | `docker compose --profile tunnel` | **None (0)** | Yes (outbound only) | [Cloudflare Guide](docs/en/CLOUDFLARE.md#3-option-1-cloudflare-tunnel) |
| **Cloudflare Proxy + Origin Lock** | `docker compose --profile caddy` (`Caddyfile.cloudflare`) | `80`, `443` | Yes (firewall + `X-Origin-Auth`) | [Cloudflare Guide](docs/en/CLOUDFLARE.md#4-option-2-cloudflare-proxy-with-origin-lock) |
| **Direct Caddy (Auto-HTTPS)** | `docker compose --profile caddy` (`Caddyfile`) | `80`, `443` | No | [Quick Start](docs/en/QUICKSTART.md#path-4-direct-caddy-without-cloudflare) |

## Quick Start

**3 Commands (local Go toolchain):**

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
make quickstart
# Open http://127.0.0.1:8080/setup
```

**Docker (prebuilt GHCR image):**

```bash
docker compose -f docker-compose.quickstart.yml up -d
```

**Manual static Go build:**

```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o simplecms ./cmd/simplecms
```

After startup, open `http://127.0.0.1:8080/setup`, complete the first-run wizard (the `/setup` route permanently locks to `404` afterward), and publish your first Datalog. Full walkthrough: [Quick Start Guide](docs/en/QUICKSTART.md).

## Architecture & Tech Stack

- **Backend:** Go `1.26.12` stdlib `net/http` router, structured logging (`slog`), typed async `EventBus`, and dual isolated session middleware.
- **Storage:** pure-Go SQLite (`modernc.org/sqlite`) with WAL mode, foreign keys ON, and embedded namespace-scoped migrations.
- **Frontend:** `html/template`, HTMX, vanilla ES modules, strict CSP (no `unsafe-inline` or `unsafe-eval` scripts), and deterministic SHA-256 asset cache-busting (`?v=`).
- **Layout:** `cmd/simplecms/` (CLI & entrypoint), `internal/` (core services, handlers, 14 modules), `web/` (embedded templates, locales, CSS/JS), `deploy/` (Cloudflare CIDR snippets), `scripts/` (checks & OPSEC tools).

## Configuration & Environment Variables

All runtime settings are configured via `SIMPLECMS_*` environment variables, `.env`, or the admin console. See [Configuration Reference](docs/en/CONFIGURATION.md) and `.env.example` for the complete list synchronized by `scripts/check-docs.sh`.

## Database & Backups

SQLite runs in WAL mode with parameterized queries only. Full `.zip` backups (using SQLite `VACUUM INTO`) and Markdown `.md` exports are available from the admin console. Keep `SIMPLECMS_SECRET` safe across upgrades — rotating it invalidates sessions and Vault-encrypted secrets. See [Release & Upgrade Guide](docs/RELEASE.md#upgrade--sqlite-backup-guidance).

## Authentication & RBAC

SimpleCMS enforces dual isolated cookies (`HttpOnly`, `SameSite=Strict` admin / `SameSite=Lax` user), Argon2id password hashing, CSRF tokens on all mutating routes, per-IP token-bucket rate limits (hashed daily), single-use recovery codes, and `Can(...)` RBAC with self-lockout protection. Details: [Security Model](docs/en/SECURITY.md) and [Accounts & Moderation](docs/en/ACCOUNTS.md).

## Module System & SDK v1

SimpleCMS ships 14 compiled-in modules under `internal/modules/`: `core`, `datalogs`, `constructs`, `background`, `analytics`, `seo`, `i18n`, `cloudflare`, `accounts`, `rbac`, `moderation`, `comments`, `reactions`, and `notifications`.

Modules implement the `module.Module` contract, communicate exclusively via `internal/domain` interfaces and the `EventBus`, return uniform `404 Not Found` when disabled (preserving stored data), and are grouped into 4 presets (`minimal`, `blog`, `community`, `full`). Guide: [Module System & Presets](docs/en/MODULES.md) and [EventBus Reference](docs/en/EVENTS.md).

## API & OpenAPI

Telemetry, interactive CLI (`/api/cli`), SSE event streams, SEO feeds, community actions, loopback-only `/api/health`, and Bearer-protected Prometheus `/metrics` are specified in the [OpenAPI 3.1 Specification](api/openapi.yaml).

## Supported Languages (7)

Full UI, admin console, CLI, and documentation parity across:

`en` (English) · `ru` (Русский) · `fr` (Français) · `es` (Español) · `de` (Deutsch) · `uk` (Українська) · `ja` (日本語)

Contribution guidelines for translators: [i18n README](docs/i18n/README.md) and [Glossary](docs/i18n/GLOSSARY.md).

## Development, Testing, Build & Release

```bash
make scripts-check   # Shell syntax, shellcheck, i18n keys, doc link/anchor/parity checks
make test-race       # Race detector + coverage
make ci              # vet, lint, govulncheck, gosec, gitleaks, test-race, scripts-check, build
```

Cross-platform release builds (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, `windows/arm64`), `sha256sum` checksums, GHCR multi-arch images, and upgrade procedures are documented in [Release Guide](docs/RELEASE.md).

## Documentation (`docs/en/`)

- [Overview & Architecture](docs/en/README.md) — features, stack, UI controls, backup & telemetry summary
- [5-Minute Quick Start](docs/en/QUICKSTART.md) — choose-your-path setup, `/setup` walkthrough & verification
- [Module System & Presets](docs/en/MODULES.md) — modular architecture, presets, EventBus & developer guide
- [Background Engine & Math Scenes](docs/en/BACKGROUNDS.md) — WebGL2 core, 14 procedural scenes, event FX & custom scene guide
- [Typed EventBus Reference](docs/en/EVENTS.md) — domain event catalog, payloads, publishers & subscribers
- [Security & Session Model](docs/en/SECURITY.md) — dual session cookies, RBAC, Vault encryption & external SMTP OPSEC
- [Accounts & Moderation Guide](docs/en/ACCOUNTS.md) — roles, author portal, moderation queue, complaints & rollbacks
- [Cloudflare Integration](docs/en/CLOUDFLARE.md) — Tunnel, Proxy, Origin Lock, API auto-setup, Turnstile & WAF
- [Hide Origin IP & OPSEC](docs/en/HIDE-ORIGIN-IP.md) — threat model, `DOCKER-USER` firewall rules & leak checks
- [SEO & Multilingual Guide](docs/en/SEO.md) — JSON-LD, OpenGraph/OG generator, `hreflang`, sitemap, IndexNow & redirects
- [Configuration & Env Reference](docs/en/CONFIGURATION.md) — `SIMPLECMS_*` env vars, Compose options & CLI flags
- [Troubleshooting](docs/en/TROUBLESHOOTING.md) — CSRF/setup issues, Docker permissions, TLS/5xx errors & local checks
- [Screenshot Gallery](docs/SCREENSHOTS.md) | [Release Guide](docs/RELEASE.md) | [OpenAPI Spec](api/openapi.yaml)

## Project Policies & License

[MIT License](LICENSE) · [Changelog](CHANGELOG.md) · [Security Policy](SECURITY.md) · [Contributing](CONTRIBUTING.md) · [Code of Conduct](CODE_OF_CONDUCT.md)
