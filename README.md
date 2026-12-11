# SimpleCMS

[![CI](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml/badge.svg)](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml)

[English](README.md) | [Русский](README.ru.md)

Fast, self-contained, security-hardened CMS and developer node written in **Go + SQLite (WAL) + HTMX**, featuring a Cyber-GNOME terminal UI across 5 themes, SEO out-of-the-box, privacy-first analytics, and Cloudflare Origin Protection.

> `[Screenshot Placeholder: 00 // IDENT_NODE — GNOME Dark & Blueprint Cyan]`

---

## Features

- **Single Static Binary:** Embedded HTML templates, CSS/JS, migrations, and Cyrillic fonts compiled into one binary (`CGO_ENABLED=0`).
- **Cyber-GNOME UI:** 5 built-in themes (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), interactive CLI (`POST /api/cli`), and toggleable subtle animations.
- **SQLite (WAL) Storage:** Posts with Markdown (Goldmark + Chroma + Bluemonday), revision history, ZIP + `.md` export, Floyd-Steinberg dithered media, and portfolio Constructs with sparklines.
- **Hardened Origin & OPSEC:** Argon2id auth, session-bound CSRF, token-bucket rate limits, configurable admin path (`SIMPLECMS_ADMIN_PATH`), HKDF-verified `X-Origin-Auth` proxy lock, loopback-only minimal `/api/health`, zero `Server`/`X-Powered-By` headers, and optional Cloudflare Turnstile.
- **SEO Out-of-the-Box:** Control panel (`<admin>/seo`), JSON-LD, XML Sitemaps, RSS + Atom 1.0, `robots.txt`, `llms.txt`, `security.txt`, 301/302/410 redirects + auto-301 on slug change, 404 monitor, IndexNow, and dynamic `1200x630` theme-matched OG PNG cards.

---

## Quick Start (3 Commands)

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env && chmod +x install.sh scripts/*.sh
./install.sh
```

`install.sh` creates `.env` with a strong `SIMPLECMS_SECRET`, lets you choose the deployment profile (`caddy`, `proxy`, or `tunnel`), derives `SIMPLECMS_ORIGIN_AUTH_TOKEN` when needed, prints the first-run OPSEC checklist, and starts Docker Compose.

---

## Deployment Modes

| Mode | Compose Profile | Exposed Host Ports | Origin IP Hidden | TLS Termination | Guide |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Direct Caddy (`caddy`)** | `caddy` | `80`, `443` | No | Caddy (Let's Encrypt) | — |
| **Cloudflare Proxy (`proxy`)** | `caddy` + `Caddyfile.cloudflare` | `80`, `443` (CF IP allowlist + `abort`) | Yes (with firewall) | CF Edge + CF Origin Cert | [docs/CLOUDFLARE.md](docs/CLOUDFLARE.md) |
| **Cloudflare Tunnel (`tunnel`)** | `tunnel` | **None (0)** | Yes (outbound only) | Cloudflare Edge + `cloudflared` | [docs/CLOUDFLARE.md](docs/CLOUDFLARE.md) |

---

## Environment Variables

Every variable below matches [`.env.example`](.env.example) and [`internal/config/config.go`](internal/config/config.go):

| Variable | Default | Description |
| :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | HTTP listen address (`127.0.0.1:8080` recommended outside Docker) |
| `SIMPLECMS_DB_PATH` | `./data/simplecms.db` | SQLite database file path (`/data/simplecms.db` in Docker) |
| `SIMPLECMS_MEDIA_DIR` | `./data/media` | Uploaded and dithered media directory |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | Canonical base URL for sitemaps, feeds, JSON-LD, and IndexNow |
| `SIMPLECMS_SECRET` | _(empty)_ | Master secret (>= 16 chars) for vault AES-256-GCM and HKDF `X-Origin-Auth` |
| `SIMPLECMS_SECURE_COOKIES` | `false` | Set `true` behind HTTPS |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | Custom admin panel URL prefix (stealth / non-default path) |
| `SIMPLECMS_METRICS_TOKEN` | _(empty)_ | Bearer token for `GET /metrics` (returns uniform 404 when empty/invalid) |
| `SIMPLECMS_HEALTHCHECK_INTERVAL` | `5m` | Interval for probing Construct healthcheck URLs |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | Disable all outbound Construct healthcheck probes from server IP |
| `SIMPLECMS_CF_MODE` | `off` | Cloudflare mode: `off`, `proxy`, or `tunnel` |
| `SIMPLECMS_CF_ORIGIN_LOCK` | `false` | Block direct origin requests without `X-Origin-Auth` / CF / Tunnel trust |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | _(empty)_ | HKDF token passed by Caddy via `X-Origin-Auth` (`simplecms origin-auth-token`) |
| `SIMPLECMS_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8` | Comma-separated CIDRs trusted for reverse proxies / `cloudflared` |
| `SIMPLECMS_TURNSTILE_SITEKEY` | _(empty)_ | Env override for Cloudflare Turnstile site key |
| `SIMPLECMS_TURNSTILE_SECRET` | _(empty)_ | Env override for Cloudflare Turnstile secret key |
| `CLOUDFLARE_TUNNEL_TOKEN` | _(empty)_ | Cloudflare Zero Trust tunnel token for `--profile tunnel` |
| `SIMPLECMS_DOMAIN` | `localhost` | Domain served by Caddy |
| `CADDYFILE` | `./Caddyfile` | Caddy configuration file (`./Caddyfile.cloudflare` for proxy mode) |
| `SIMPLECMS_AUTO_SETUP` | `false` | Enable non-interactive headless first-run installation |
| `SIMPLECMS_ADMIN_USER` | _(empty)_ | Admin username for headless auto-setup |
| `SIMPLECMS_ADMIN_PASS` | _(empty)_ | Admin password for headless auto-setup |
| `SIMPLECMS_SITE_NAME` | `SimpleCMS` | Site title for headless auto-setup |

---

## Architecture & Documentation

```text
cmd/simplecms/           CLI & server entrypoint (origin-auth-token, turnstile disable)
internal/
  config/                Env configuration loader & AdminPath normalizer
  domain/                Entities, errors & repository interfaces
  repository/sqlite/     modernc.org/sqlite (WAL, FK, //go:embed migrations)
  auth/                  Argon2id, signed sessions, CSRF, token-bucket limiter
  cloudflare/            HKDF Origin Lock, ClientIP resolver, IP range updater
  cfapi/                 Cloudflare API v4 plan/apply, Origin CA, WAF, Cache Purge
  cms/                   Setup Wizard (+ 404 lock), Goldmark, Dithering, Constructs, Zip backups
  seo/                   Meta resolver, JSON-LD, Audit, Redirects, 404 Monitor, OG PNG, IndexNow
  handler/               Public, Setup, Admin, Cloudflare, SEO, CLI & SSE handlers
  server/                net/http router, security headers & E2E suites
web/                     //go:embed HTML templates, 5-theme CSS, animations & vanilla JS
```

- [Cloudflare Integration Guide](docs/CLOUDFLARE.md) — Tunnel, Proxy, Origin CA, API automation, Turnstile, WAF, troubleshooting.
- [Hide Origin IP & OPSEC Guide](docs/HIDE-ORIGIN-IP.md) — threat model, firewall (`DOCKER-USER` vs UFW), leak prevention, audit script, honest limits.
- [OpenAPI 3.1 Spec](api/openapi.yaml) — JSON, feeds, OG images, health, and metrics contracts.

---

## Development & Verification

```bash
make test          # Run unit & E2E tests
make test-race     # Run tests with Go race detector (CGO_ENABLED=1)
make lint          # Verify config & run golangci-lint
make sec-check     # Run govulncheck & gosec
make scripts-check # Validate shell scripts (bash/sh + shellcheck) & docs parity
make ci            # Full local gate
```

---

## License

MIT — see [LICENSE](LICENSE).
