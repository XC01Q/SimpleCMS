[English](../en/CLOUDFLARE.md) | [Русский](../ru/CLOUDFLARE.md) | [Français](../fr/CLOUDFLARE.md) | [Español](../es/CLOUDFLARE.md) | [Deutsch](../de/CLOUDFLARE.md) | [Українська](../uk/CLOUDFLARE.md) | [日本語](../ja/CLOUDFLARE.md)

# Cloudflare Integration Guide

Step-by-step instructions for connecting **SimpleCMS** to Cloudflare: mode selection, domain prep, Tunnel vs Proxy, Origin Lock (`X-Origin-Auth`), API auto-setup, Turnstile, WAF, cache purge, Real IP telemetry, and diagnostics.

## 1. Mode Comparison

| Criterion | `tunnel` (Cloudflare Tunnel) | `proxy` (Caddy + Origin Lock) | `off` (Direct Caddy) |
| :--- | :--- | :--- | :--- |
| **Inbound ports on server** | **0 (all closed)** | `80`, `443` | `80`, `443` |
| **Origin IP protection** | Maximum (outbound connection only) | High (firewall must restrict to CF CIDRs) | None (IP published in DNS) |
| **TLS on origin** | Not required | Cloudflare Origin Certificate (`/certs`) | Let's Encrypt via Caddy |
| **Operational complexity** | Low (single tunnel token) | Medium (Origin CA + `update-cf-ips.sh`) | Minimal |
| **Free Cloudflare proxy limits** | Idle SSE drops around ~100s; upload limit ~100 MB | Same (~100s SSE idle timeout, ~100 MB upload) | No proxy limits |

> **SSE and Upload Note:** The SimpleCMS frontend automatically reconnects `EventSource` when Cloudflare terminates idle streams after ~100 seconds. Media uploads in the admin UI are already bounded below Cloudflare's 100 MB proxy cap.

## 2. Domain Preparation and Irreversible Order

> **Critical:** Transfer your domain nameservers to Cloudflare **before** creating DNS `A`/`AAAA` records with your new VPS IP. Historical DNS logs and Certificate Transparency entries are permanent. See [Hide Origin IP and OPSEC](HIDE-ORIGIN-IP.md).

Never do these before Cloudflare proxying or Tunnel is active:

1. Never point a grey-cloud (DNS-only) record at your origin VPS IP.
2. Never issue public Let's Encrypt HTTP-01 certificates directly from that IP for your target domain.
3. Never publish `MX`, `SPF`, or `mail.` DNS records pointing to your web server IP.

## 3. Option 1: Cloudflare Tunnel

Tunnel mode opens zero inbound web ports on your host (`docker-compose.yml` isolates `cloudflared` under `--profile tunnel` and leaves `caddy` stopped).

1. In **Cloudflare Zero Trust -> Networks -> Tunnels -> Create a tunnel**, choose **Cloudflared**, name the node, and copy the tunnel token.
2. Under **Public Hostname**, configure domain `example.com`, service type `HTTP`, and URL `simplecms:8080`.
3. Add these variables to `.env`:

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

4. Start the `tunnel` profile and confirm zero published host ports:

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

5. If your tunnel token is lost or rotated, refresh the token in Cloudflare Zero Trust, update `.env`, and recreate `cloudflared`:

```bash
docker compose --profile tunnel up -d --force-recreate cloudflared
```

## 4. Option 2: Cloudflare Proxy with Origin Lock

Proxy mode accepts traffic over `80`/`443` exclusively from Cloudflare IP ranges via `Caddyfile.cloudflare`, stripping untrusted `X-Origin-Auth` headers and injecting the HKDF-derived `SIMPLECMS_ORIGIN_AUTH_TOKEN` verified in constant time by SimpleCMS.

1. In **Cloudflare DNS**, create a proxied (orange cloud) `A`/`AAAA`/`CNAME` record for `example.com`.
2. In **SSL/TLS -> Overview**, set encryption to **Full (strict)**. Under **Edge Certificates**, enable **Always Use HTTPS** and **Minimum TLS Version: TLS 1.2**.
3. Under **SSL/TLS -> Origin Server -> Create Certificate**, save `./certs/origin.pem` and `./certs/origin.key` (`certs/` is git-ignored).
4. Compute `SIMPLECMS_ORIGIN_AUTH_TOKEN` from `SIMPLECMS_SECRET` (at least 16 chars):

```bash
docker compose build simplecms
ORIGIN_TOK=$(docker compose run --rm --no-deps -T simplecms origin-auth-token)
```

5. Set `.env`:

```env
SIMPLECMS_CF_MODE=proxy
SIMPLECMS_CF_ORIGIN_LOCK=true
SIMPLECMS_ORIGIN_AUTH_TOKEN=<ORIGIN_TOK>
SIMPLECMS_SECURE_COOKIES=true
CADDYFILE=./Caddyfile.cloudflare
SIMPLECMS_DOMAIN=example.com
SIMPLECMS_BASE_URL=https://example.com
```

6. Refresh [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy) and start the `caddy` profile:

```bash
./scripts/update-cf-ips.sh
docker compose --profile caddy up -d
```

7. Schedule `./scripts/update-cf-ips.sh` via cron so new Cloudflare CIDRs reload Caddy cleanly without downtime. SimpleCMS also refreshes its in-memory IP list every 24 hours.

## 5. API Token and Admin Auto-Setup

Open `<SIMPLECMS_ADMIN_PATH>/cloudflare` to verify credentials, inspect IP leak warnings, run read-only **Plan**, and apply selected changes with password re-authentication (**Apply**).

Required minimum scoped Cloudflare API token permissions:

- `Zone -> Zone -> Read`
- `Zone -> DNS -> Edit`
- `Zone -> Zone Settings -> Edit` (SSL/TLS, Always Use HTTPS, Min TLS, optional HSTS)
- `Zone -> SSL and Certificates -> Edit` (Origin CA generation)
- `Zone -> Firewall Services -> Edit` (optional admin WAF rule)
- `Zone -> Cache Purge -> Purge` (Purge Cache from SEO panel)
- `Account -> Cloudflare Tunnel -> Edit` (automated Tunnel setup)
- `Account -> Turnstile -> Edit` (automated Turnstile widget creation)

Security properties:

- The API token is encrypted at rest using AES-256-GCM derived via HKDF from `SIMPLECMS_SECRET`; saving or applying requires admin password confirmation.
- **Plan** performs zero mutating requests and reports missing permissions cleanly.
- Clicking **Disconnect** wipes encrypted credentials locally without deleting your Cloudflare DNS records or tunnels (revoke the token in Cloudflare Dashboard separately).

## 6. Turnstile Captcha and Emergency Recovery

Turnstile settings live in `<ADMIN_PATH>/cloudflare` or environment overrides `SIMPLECMS_TURNSTILE_SITEKEY` and `SIMPLECMS_TURNSTILE_SECRET`.

- Protection modes: `off`, `login`, `login+cli+setup`.
- Widget styles: `managed`, `non-interactive`, `invisible` (theme automatically follows `data-theme`).
- Login protection is fail-closed when Cloudflare verification fails. To recover from self-lockout or outage without UI access, disable Turnstile directly against the SQLite DB:

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Local binary:
./simplecms turnstile disable
```

## 7. WAF, Rate Limiting, and Cache Rules

1. **WAF Custom Rule:** match `URI Path starts with <YOUR_SIMPLECMS_ADMIN_PATH>` -> **Managed Challenge** or IP allowlist **Block**.
2. **Rate Limiting Rule:** rate-limit `POST <ADMIN_PATH>/login` and `POST /api/cli` (for example 10 req/min per IP).
3. **Cache Rules:** cache `/static/*`, `/media/*`, and `/og/*` (Edge TTL 1 month); set **Bypass Cache** on `<ADMIN_PATH>*`, `/api/*`, and `/setup*`.
4. **Purge Cache:** when an API token with `Cache Purge` and `cf_zone_id` is connected, published posts purge automatically and manual purge is available on `<ADMIN_PATH>/seo`.

## 8. Real IP, Analytics, and Prometheus Check

Block `1. CLOUDFLARE_STATUS` on `<ADMIN_PATH>/cloudflare` shows:

- `VISIBLE_IP`: client IP from `CF-Connecting-IP` (`X-Forwarded-For` is ignored in `proxy` and `tunnel` modes).
- `CF_RAY` and `CF_COUNTRY`: edge PoP & country code.
- `CF_IP_RANGES`: loaded CIDR count and refresh timestamp.

Prometheus `GET /metrics` activates only when `SIMPLECMS_METRICS_TOKEN` is set and returns plain `404` without a valid `Authorization: Bearer` header.

## 9. Common Cloudflare Errors

| Symptom / Status | Likely Cause | Fix |
| :--- | :--- | :--- |
| **HTTP 521 (Web server is down)** | SimpleCMS/Caddy stopped, `:443` blocked, or `DOCKER-USER` drops CF packets | Check `docker compose ps`, firewall, and [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy). |
| **HTTP 522 (Connection timed out)** | Cloud firewall drops Cloudflare ingress to `:443` | Allow CF IPv4/IPv6 ranges on TCP `443` or switch to `--profile tunnel`. |
| **HTTP 525 / 526 (SSL error)** | `Full (strict)` with missing or invalid `./certs/origin.pem` | Verify valid Origin CA cert/key and `Full (strict)` SSL setting. |
| **HTTP 1020 / Access Denied** | Cloudflare WAF or Zero Trust access rule blocked request | Review **Security -> Events** in Cloudflare Dashboard. |
| **Redirect Loop (`ERR_TOO_MANY_REDIRECTS`)** | SSL set to `Flexible` while Caddy redirects HTTP to HTTPS | Switch Cloudflare SSL/TLS mode to `Full (strict)`. |
| **`VISIBLE_IP` shows `172.18.x.x` or `127.0.0.1`** | Missing/mismatched `X-Origin-Auth` or Docker bridge not in `SIMPLECMS_TRUSTED_PROXIES` | Match `SIMPLECMS_ORIGIN_AUTH_TOKEN` and `SIMPLECMS_TRUSTED_PROXIES`. |
| **SSE log drops every ~100s** | Cloudflare proxy idle stream timeout (~100s) | Normal Cloudflare behavior; frontend `EventSource` reconnects automatically. |
