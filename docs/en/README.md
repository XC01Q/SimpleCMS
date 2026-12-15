[English](../en/README.md) | [Русский](../ru/README.md) | [Français](../fr/README.md) | [Español](../es/README.md) | [Deutsch](../de/README.md) | [Українська](../uk/README.md) | [日本語](../ja/README.md)

# SimpleCMS Documentation Overview

**SimpleCMS** is a self-hosted, single-binary Go CMS built around `net/http`, pure-Go SQLite (`modernc.org/sqlite` in WAL mode), `html/template`, HTMX, and embedded static assets (`//go:embed`).

> **Translation note:** This documentation is available in 7 languages (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`). Machine-assisted translations can always be refined by native speakers; see [Contributing Translations](../i18n/README.md) and [Terminology Glossary](../i18n/GLOSSARY.md).

## Core Capabilities

- **Cyber-GNOME Desktop UI:** 4-window modular layout (`00 // IDENT_NODE`, `01 // DATALOGS`, `02 // CONSTRUCTS`, `03 // SYS_ADMIN`) with 5 themes (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), lazy-loaded WebGL2 mathematical background engine (`scene`, `rotate`, `static`, `off`), and an interactive terminal CLI (`/api/cli`).
- **7-Language i18n:** Localized UI, admin console, CLI, and SEO URLs (`/{lang}/...`) for `en`, `ru`, `fr`, `es`, `de`, `uk`, and `ja`, plus linked post/project translations (`translation_group`).
- **Security Hardening:** Argon2id password hashing, HMAC-signed `HttpOnly` cookies, CSRF protection, per-IP token-bucket rate limiting, magic-byte upload validation with optional Floyd-Steinberg dithering, `bluemonday` HTML sanitization, strict CSP (`script-src 'self'`), customizable admin path (`SIMPLECMS_ADMIN_PATH`), and Cloudflare Origin Lock (`X-Origin-Auth` + Tunnel mode + Turnstile).
- **Zero-Cookie Analytics & Telemetry:** Daily-salted SHA-256 visitor hashing, async channel batch inserts, SSE telemetry streams, and Bearer-protected Prometheus `/metrics`.
- **Built-In SEO & Backups:** `<head>` OpenGraph/Twitter tags, JSON-LD, auto-generated 1200x630 OG cards, dynamic `/sitemap.xml` + `xhtml:link` alternates, `/rss.xml`, `/atom.xml`, `/robots.txt`, IndexNow pings, 301/302/410 redirects, 404 monitor, full `.zip` backups (`VACUUM INTO`), and Markdown `.md` export.

## Documentation Map

1. [5-Minute Quick Start](QUICKSTART.md) — local 60-second demo, Tunnel, Proxy, and Direct Caddy deployment paths
2. [Cloudflare Integration Guide](CLOUDFLARE.md) — Tunnel, Proxy, Origin CA, API token Plan/Apply, Turnstile, WAF, cache purge
3. [Hide Origin IP and OPSEC](HIDE-ORIGIN-IP.md) — threat model, first-run order, `DOCKER-USER` firewall, leak checks, honest limits
4. [SEO and Multilingual Guide](SEO.md) — structured data, `hreflang`, OG image generator, IndexNow, redirects, SEO audit
5. [Configuration Reference](CONFIGURATION.md) — all environment variables (`SIMPLECMS_*`, Compose), CLI subcommands, `Makefile` targets
6. [Troubleshooting Guide](TROUBLESHOOTING.md) — fixes for setup/CSRF, Docker profiles, 521/522/525/526/redirect loops, and local CI checks
7. [Module System & Presets](MODULES.md) — modular architecture, presets (`minimal`/`blog`/`community`/`full`), and 15-minute module guide
8. [Typed EventBus Reference](EVENTS.md) — domain event catalog, payloads, publishers, and subscribers
9. [Security & Privacy Model](SECURITY.md) — dual sessions, RBAC `Can(...)`, password denylist, rate limits, external SMTP OPSEC
10. [Accounts & Moderation Guide](ACCOUNTS.md) — roles, becoming an author, queue review, complaints, and rollbacks
11. [Background Engine & Scenes](BACKGROUNDS.md) — lazy-loaded WebGL2 core, 14 procedural scenes, app event FX, HUD/PNG export, and custom scene guide

## Repository Layout and Local Verification

```text
cmd/simplecms/        Single binary entrypoint & subcommands
internal/             Domain, SQLite repo, auth, CMS, Cloudflare, Turnstile, i18n, SEO, handlers
web/                  Embedded templates, locales (web/locales/*.json), CSS, JS
deploy/               Cloudflare CIDR Caddy snippet
scripts/              check-origin.sh, update-cf-ips.sh, check-i18n.sh, check-docs.sh
```

Run local checks matching GitHub Actions before submitting changes:

```bash
make scripts-check
make ci
```

See [OpenAPI Specification](../../api/openapi.yaml) and [MIT License](../../LICENSE).
