[English](../en/QUICKSTART.md) | [Русский](../ru/QUICKSTART.md) | [Français](../fr/QUICKSTART.md) | [Español](../es/QUICKSTART.md) | [Deutsch](../de/QUICKSTART.md) | [Українська](../uk/QUICKSTART.md) | [日本語](../ja/QUICKSTART.md)

# 5-Minute Quick Start

Get **SimpleCMS** running cleanly in under 5 minutes. Choose the deployment path that matches your goal before writing DNS records or opening ports.

> **OPSEC Warning (Read Before Deploying on a Public VPS):** If your goal is to hide your server origin IP behind Cloudflare, **move your domain nameservers to Cloudflare and configure firewall rules first**. Never create an unproxied DNS `A` record pointing at a new VPS or issue a public Let's Encrypt certificate directly if you care about DNS/CT history. Read [Hide Origin IP and OPSEC](HIDE-ORIGIN-IP.md) first.

## Choose Your Deployment Path

| Path | Best For | Requirements | Host Ports Exposed | Guide Section |
| :--- | :--- | :--- | :--- | :--- |
| **Try locally (60s)** | Local testing & UI preview | Go 1.26+ or Docker | `127.0.0.1:8080` | [Path 1](#path-1-try-locally-in-60-seconds) |
| **Cloudflare Tunnel (Recommended)** | Public VPS with hidden IP | Docker + Cloudflare Tunnel token | **0 (none)** | [Path 2](#path-2-production-via-cloudflare-tunnel) |
| **Cloudflare Proxy + Origin Lock** | Direct `:443` with CF IP allowlist | Docker + Origin CA cert + CF DNS | `80`, `443` | [Path 3](#path-3-production-via-cloudflare-proxy) |
| **Without Cloudflare (Direct Caddy)** | Simple HTTPS via Let's Encrypt | Docker + domain pointed at VPS | `80`, `443` | [Path 4](#path-4-direct-caddy-without-cloudflare) |

## Path 1: Try Locally in 60 Seconds

**Requirements:** Go `1.26+` and `make`, or Docker with Compose v2.

Run from source with `make quickstart`:

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
make quickstart
```

Or launch immediately without compiling locally using the prebuilt GHCR container image:

```bash
curl -fsSLO https://raw.githubusercontent.com/XC01Q/SimpleCMS/main/docker-compose.quickstart.yml
docker compose -f docker-compose.quickstart.yml up -d
```

Expected output:

```text
SimpleCMS quickstart listening at http://127.0.0.1:8080 (open /setup)
```

Verify health:

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

Expected JSON:

```json
{"status":"ok"}
```

Open `http://127.0.0.1:8080/setup` in your browser.

## Path 2: Production via Cloudflare Tunnel

**Requirements:** Clean Linux VPS with Docker + Compose v2, domain nameservers on Cloudflare, outbound firewall allowing HTTPS (`443`/UDP `7844`), and inbound `:80/:443/:8080` closed.

1. In Cloudflare Zero Trust, create a Tunnel and point a Public Hostname (`example.com`) to `HTTP` -> `http://simplecms:8080`.
2. Copy `.env.example`, configure Tunnel mode, and paste your Tunnel token:

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

Set these values in `.env`:

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_SECRET=<64-hex-chars-from-openssl>
SIMPLECMS_ADMIN_PATH=/_opsec-gate
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

3. Start the `tunnel` profile (`caddy` stays off, zero host ports open):

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

4. Check from inside the `simplecms` container and from a separate external machine:

```bash
docker compose exec simplecms wget -qO- http://127.0.0.1:8080/api/health
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Open `https://example.com/setup`.

## Path 3: Production via Cloudflare Proxy

**Requirements:** VPS with Docker + Compose v2, `DOCKER-USER` / Cloud Firewall restricting `80/443` to Cloudflare IP ranges only, Cloudflare Origin CA cert in `./certs/origin.pem` and `./certs/origin.key`, and SSL/TLS set to `Full (strict)`.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

Generate `SIMPLECMS_ORIGIN_AUTH_TOKEN` after setting `SIMPLECMS_SECRET` in `.env`, refresh Cloudflare CIDRs, and start Caddy + SimpleCMS:

```bash
docker compose build simplecms
docker compose run --rm --no-deps -T simplecms origin-auth-token
./scripts/update-cf-ips.sh
```

Update `.env` (`SIMPLECMS_CF_MODE=proxy`, `SIMPLECMS_CF_ORIGIN_LOCK=true`, `SIMPLECMS_ORIGIN_AUTH_TOKEN=<token>`, `CADDYFILE=./Caddyfile.cloudflare`, `SIMPLECMS_DOMAIN=example.com`, `SIMPLECMS_BASE_URL=https://example.com`, `SIMPLECMS_SECURE_COOKIES=true`) and start:

```bash
docker compose --profile caddy up -d
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

See [Cloudflare Integration Guide](CLOUDFLARE.md) for API auto-setup and Turnstile details.

## Path 4: Direct Caddy Without Cloudflare

**Requirements:** VPS with ports `80` and `443` open, DNS `A`/`AAAA` pointing at the VPS IP.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
./install.sh
```

Expected setup mode prompts for domain, mode (`caddy` for direct Let's Encrypt), admin path, and generates `.env` before running `docker compose --profile caddy up --build -d`.

## Choose a Module Preset

SimpleCMS groups optional features into 4 curated presets selectable in `/setup`, `./install.sh --preset=...`, or `SIMPLECMS_PRESET` (and editable individually anytime at `<ADMIN_PATH>/modules`):

| Preset | Enabled Modules | Default Background | Best For |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` (CSS only) | Lean personal notebook/blog |
| `blog` (default) | `minimal` + `constructs`, `analytics`, `i18n`, `background` | `static` | Full portfolio + analytics without community logins |
| `community` | `blog` + `rbac`, `accounts`, `moderation`, `comments`, `reactions`, `notifications` | `static` | Multi-author editorial & reader community |
| `full` | `community` + `cloudflare` | `scene` (WebGL2) | Public production node behind Cloudflare + WebGL2 engine |

## Setup Wizard and First Datalog Post

1. Navigate to `/setup` (all requests redirect there while `settings.is_installed != "true"`).
2. Fill **Node** (site title, domain, subtitle, UI language), **Profile** (name, stack, bio, optional avatar with Floyd-Steinberg Dither Filter + banner), **Admin** (username and strong password, hashed with Argon2id), **Theme** (`gnome-dark` default or 4 others), **Preset** (`minimal`, `blog`, `community`, or `full`; also available via `./install.sh --preset=...`), and **Feature Flags** (`DATALOGS`, `CONSTRUCTS`, `CLI`, `TELEMETRY`, `ANALYTICS`).
3. Submit the form. `/setup` permanently returns `404` afterward.
4. Sign in at your configured admin path (default `/_sysadmin`, or custom `SIMPLECMS_ADMIN_PATH`).
5. Create a post in **Datalogs**, set status to `published`, and open `/` or `/{lang}/datalogs/<slug>` to see your rendered article, JSON-LD, and RSS/Sitemap entries.

## If Something Went Wrong

1. **Invalid CSRF token on `/setup`:** you opened `http://` while `SIMPLECMS_SECURE_COOKIES=true`. Set `SIMPLECMS_SECURE_COOKIES=false` for local HTTP or serve over HTTPS.
2. **Ports open unexpectedly in Docker:** UFW does not block Docker-published ports; remove port bindings or use `--profile tunnel` and configure `DOCKER-USER`.
3. **HTTP 521 / 522 / 525 / 526 on Cloudflare:** wrong SSL mode (`Flexible` causes redirect loops) or firewall blocking Cloudflare edge IPs on `:443`.
4. **`SIMPLECMS_SECRET` warning in Cloudflare UI:** set a random string of at least 16 characters in `.env` so API tokens encrypt with AES-256-GCM.
5. **Locked out by Turnstile:** run `./simplecms turnstile disable` (or inside Docker with `docker compose exec`) to turn Turnstile back to `off`.
6. **`make quickstart` port conflict:** another service listens on `127.0.0.1:8080`; pass `SIMPLECMS_ADDR=127.0.0.1:8090` or stop the conflicting process.

More fixes: [Troubleshooting Guide](TROUBLESHOOTING.md).

## What Is Next

- Configure metadata, IndexNow, redirects, and inspect SEO issues in [SEO and Multilingual Guide](SEO.md).
- Tune the 5 Cyber-GNOME themes, 14-scene WebGL2 mathematical background (`scene` / `rotate` / `static` / `off`) with event FX, and CLI in [Background Engine Guide](BACKGROUNDS.md).
- Manage user registration, roles, moderation workflows, and notifications in [Accounts & Moderation Guide](ACCOUNTS.md).
- Run `.zip` SQLite `VACUUM INTO` backups, `.md` exports, and version upgrades via [Overview](README.md) and `<ADMIN_PATH>/settings`.
- Validate local changes before contributing: run `make scripts-check` and `make ci`.

## Enabling Registration and RBAC

Select the `community` or `full` preset in `/setup` or `<ADMIN_PATH>/modules`, set registration mode to `invite` (recommended) or `open` at `<ADMIN_PATH>/users`, generate a single-use invite code, and verify sign-up at `/register`.

```bash
# Example invite-enabled boot via environment variables
SIMPLECMS_PRESET=community ./simplecms
```
