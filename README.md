# SimpleCMS

[![CI](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml/badge.svg)](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml)

Fast, zero-bloat, single-binary open-source CMS built in **Go** + **SQLite (WAL, pure Go)** + **HTMX** with a Cyber-GNOME terminal UI, first-run Setup Wizard, privacy-first analytics, and built-in telemetry.

---

## Key Features

- **Single Binary (`//go:embed`)**: Templates, CSS, HTMX, JS, and SQL migrations are compiled directly into one static binary (`simplecms`) with zero CGO and zero Node.js/npm.
- **First-Run Setup Wizard (`/setup`)**:
  - Automatically redirects initial requests to `/setup` until configured.
  - Configures node metadata, owner profile (with optional **Floyd-Steinberg Dither Filter** on avatars), admin credentials, default theme, and modular Feature Flags.
  - Permanently locks `/setup*` (`404 Not Found`) upon completion.
  - Supports headless provisioning via `SIMPLECMS_AUTO_SETUP=true`.
- **Cyber-GNOME UI & 5 Themes** (instant switching via HUD or CLI, persisted in `localStorage` without FOUC):
  - `gnome-dark` *(default)* — Adwaita Dark graphite & GNOME Blue/Green/Amber/Red accents
  - `blueprint-cyan` — Deep blueprint grid with cyan highlights
  - `gits-phosphor` — Phosphor matrix terminal palette
  - `dedsec-crimson` — High-contrast crimson noir
  - `night-city` — Cyber yellow & neon cyan
- **CMS Modules**:
  - `01_DATALOGS`: Markdown (`goldmark` + `chroma` + `bluemonday`) with Draft / Published / Scheduled states, tags, SHA revisions, reading time, and HTMX live search.
  - `02_CONSTRUCTS`: Project/daemon showcase with background HTTP healthcheck probing and SVG latency sparklines + topology map.
  - **Media Manager**: Magic-bytes verification (`image/png`, `image/jpeg`, `image/gif`), 5 MB cap, UUID filenames, auto-resize, and optional Floyd-Steinberg dithering.
  - **SEO & Backups**: `/rss.xml`, `/sitemap.xml`, `/robots.txt`, OpenGraph tags, one-click full `.zip` backup (`VACUUM INTO` SQLite + media), and `.md` YAML-frontmatter export.
- **Two-Level Metrics & Privacy-First Analytics**:
  - **Cookie-less Web Analytics**: `SHA256(daily_rotating_salt + IP + User-Agent)` without storing raw IPs; buffered channel + batch SQLite inserts; bot/admin filtering; SVG traffic charts & live active reader count.
  - **System Telemetry**: `runtime.MemStats`, goroutines, uptime, DB size, HTTP latency via SSE (`/api/sse/metrics`, `/_sysadmin/sse/logs`) and Bearer-protected Prometheus `/metrics`.
- **Security Hardening**: Argon2id (`m=65536, t=3, p=2`), HMAC-signed `HttpOnly` + `SameSite=Strict` cookies, session-bound CSRF tokens, per-IP token bucket rate limiting, strict CSP (`script-src 'self'`), `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`.

---

## Quick Start (1 Minute)

### Option A: Single Binary

```bash
go build -trimpath -ldflags="-s -w" -o simplecms ./cmd/simplecms
./simplecms
```

Open `http://localhost:8080` — you will be guided through `/setup`.

### Option B: Docker Compose + Caddy (Auto-HTTPS)

```bash
cp .env.example .env
# Edit .env (set SIMPLECMS_DOMAIN, SIMPLECMS_SECURE_COOKIES=true, etc.)
docker compose up --build -d
```

Caddy terminates TLS automatically and disables buffering (`flush_interval -1`) for SSE streams.

---

## Environment Variables

| Variable | Default | Description |
| :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | HTTP listen address |
| `SIMPLECMS_DB_PATH` | `./data/simplecms.db` | SQLite database file path (WAL mode) |
| `SIMPLECMS_MEDIA_DIR` | `./data/media` | Uploaded and dithered media directory |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | Canonical base URL for RSS & Sitemap |
| `SIMPLECMS_SECRET` | `""` | Master secret (min 16 chars) for HKDF+AES-256-GCM encryption of Cloudflare API tokens and Turnstile secrets |
| `SIMPLECMS_SECURE_COOKIES` | `false` | Set `true` behind HTTPS/Caddy |
| `SIMPLECMS_CF_MODE` | `off` | Cloudflare networking mode: `off`, `proxy`, or `tunnel` |
| `SIMPLECMS_CF_ORIGIN_LOCK` | `false` | Require `CF-Ray` and trusted Cloudflare/proxy source IP when `SIMPLECMS_CF_MODE != off` |
| `SIMPLECMS_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8` | Trusted local reverse-proxy / `cloudflared` CIDRs |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | Optional Turnstile Site Key (overrides DB) |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | Optional Turnstile Secret Key (overrides DB) |
| `CLOUDFLARE_TUNNEL_TOKEN` | `""` | Connector token for `docker compose --profile tunnel up -d` |
| `SIMPLECMS_METRICS_TOKEN` | `""` | Enables `/metrics` when non-empty (`Authorization: Bearer`) |
| `SIMPLECMS_HEALTHCHECK_INTERVAL` | `5m` | Construct health probe interval |
| `SIMPLECMS_AUTO_SETUP` | `false` | Enable headless initial installation |
| `SIMPLECMS_ADMIN_USER` | `""` | Admin username for headless auto-setup |
| `SIMPLECMS_ADMIN_PASS` | `""` | Admin password (min 10 chars, upper+lower+digit) |
| `SIMPLECMS_SITE_NAME` | `SimpleCMS` | Site name for headless auto-setup |
| `SIMPLECMS_DOMAIN` | `localhost` | Domain used by `Caddyfile` |

---

## Architecture Overview

```text
cmd/simplecms/main.go            Entrypoint & graceful shutdown
internal/
  config/                        Env configuration loader
  domain/                        Shared entities, errors & repository interfaces
  eventbus/                      Thread-safe non-blocking SSE EventBus
  repository/sqlite/             modernc.org/sqlite (WAL, FK, //go:embed migrations)
  auth/                          Argon2id, signed sessions, CSRF, token-bucket limiter
  cms/                           Setup Wizard (+ lock), Goldmark+Bluemonday, Dithering, Constructs, Zip backups
  analytics/                     Cookie-less daily-salted analytics tracker + batch writer
  metrics/                       Runtime collector & Bearer-protected Prometheus /metrics
  handler/                       Public, Setup, Admin, CLI, SSE & SEO HTTP handlers
  server/                        net/http ServeMux, security middleware & E2E tests
web/                             //go:embed HTML templates, 5-theme CSS, HTMX & vanilla JS
api/openapi.yaml                 OpenAPI 3.1 specification for JSON/SSE/metrics endpoints
```

---

## Development & Verification Commands

```bash
make dev         # Run locally
make build       # Build static single binary
make test        # Run unit & E2E tests
make test-race   # Run tests with Go race detector (CGO_ENABLED=1)
make lint        # Run golangci-lint
make sec-check   # Run govulncheck and gosec
```

### Cloudflare Integration & Emergency Turnstile Recovery

- Open `/_sysadmin/cloudflare` to configure Cloudflare mode (`off` / `proxy` / `tunnel`), Origin Lock, encrypted API Token storage (requires `SIMPLECMS_SECRET`), read-only **Plan** + **Apply** auto-provisioning (Tunnel, Proxy DNS, SSL/TLS, Turnstile, Origin CA, optional WAF `/_sysadmin*` rule), and DNS IP-leak checks.
- If Cloudflare Turnstile is unreachable and locks out `/_sysadmin/login`, disable it locally against SQLite:
  ```bash
  ./simplecms turnstile disable
  ```

### SEO Out-of-the-Box & `/_sysadmin/seo`

- **Control Center (`/_sysadmin/seo`):** SEO Audit & score (with priority fixes), global meta title templates (`%title%`, `%site%`), `robots.txt` editor (with `Disallow: /` safety guard), 301/302/410 redirect manager (+ CSV import/export and auto-301 on published post slug changes), privacy-safe 404 monitor, Search Engine Verification tags (Google, Bing, Yandex), IndexNow async pinger (`/<key>.txt`), and optional Cloudflare CDN cache purge.
- **Endpoints & Rich Snippets:** Dynamic XML Sitemap (`/sitemap.xml`, `/sitemap-<page>.xml`), RSS (`/rss.xml`) + Atom (`/atom.xml`), `/robots.txt`, optional `/llms.txt`, RFC 9116 `/.well-known/security.txt`, JSON-LD (`WebSite`, `Person`, `BlogPosting`, `BreadcrumbList`, `SoftwareSourceCode`), and dynamically rendered 1200×630 theme-matched OG PNG cards (`/og/<slug>.png`) with Cyrillic typography.

## License

MIT — see [LICENSE](LICENSE).
