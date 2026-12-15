[English](../en/TROUBLESHOOTING.md) | [Русский](../ru/TROUBLESHOOTING.md) | [Français](../fr/TROUBLESHOOTING.md) | [Español](../es/TROUBLESHOOTING.md) | [Deutsch](../de/TROUBLESHOOTING.md) | [Українська](../uk/TROUBLESHOOTING.md) | [日本語](../ja/TROUBLESHOOTING.md)

# Troubleshooting Guide

Diagnose and resolve common setup, Docker, Cloudflare, frontend, SEO, and CI problems quickly.

## 1. Setup Wizard and Auth Issues

- **Invalid CSRF token (`403`) on `/setup` or login:** You accessed the app over plain `http://` while `SIMPLECMS_SECURE_COOKIES=true`. Browsers drop `Secure` CSRF cookies on non-HTTPS origins (`127.0.0.1` exceptions vary by browser/proxy). Set `SIMPLECMS_SECURE_COOKIES=false` for local HTTP tests, or enable HTTPS via Caddy/Cloudflare.
- **`/setup` returns `404`:** Setup already completed (`settings.is_installed = "true"`). Edit runtime settings in `<ADMIN_PATH>/settings`.
- **Locked out by Cloudflare Turnstile:** If Cloudflare is unreachable or widget keys fail, disable Turnstile locally against SQLite:

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Or with local binary:
./simplecms turnstile disable
```

## 2. Docker and Origin Lock Issues

- **UFW rules appear ignored for `:80` / `:443` / `:8080`:** Docker inserts `NAT`/`FORWARD` rules before UFW's `INPUT` chain. Use `--profile tunnel` (zero published ports) or enforce provider firewall + `DOCKER-USER` rules (see [Hide Origin IP](HIDE-ORIGIN-IP.md)).
- **`SIMPLECMS_SECRET` missing warning in Cloudflare admin:** Set a random 16+ char `SIMPLECMS_SECRET` in `.env` so API tokens encrypt properly with AES-256-GCM and `X-Origin-Auth` stays consistent across restarts.
- **Permission denied writing SQLite or media inside Docker:** The container runs read-only with a non-root user and persistent `/data` mount (`simplecms_data`). Ensure custom bind mounts allow container UID write access to `/data`.

## 3. Cloudflare HTTP 5xx and Proxy Issues

- **Redirect loop (`ERR_TOO_MANY_REDIRECTS`):** Cloudflare SSL/TLS mode is `Flexible` while Caddy redirects HTTP->HTTPS. Switch Cloudflare SSL/TLS to `Full (strict)`.
- **HTTP `521` or `522`:** Firewall or `DOCKER-USER` drops Cloudflare edge IPs on `:443`, or `deploy/cloudflare-ips.caddy` is stale. Run `./scripts/update-cf-ips.sh` and check `docker compose ps`.
- **HTTP `525` or `526`:** Origin CA cert/key missing in `./certs/origin.pem` and `./certs/origin.key` under `Full (strict)`.
- **`VISIBLE_IP` shows `127.0.0.1` or `172.18.x.x`:** Verify `Caddyfile.cloudflare` passes `header_up X-Origin-Auth` matching `SIMPLECMS_ORIGIN_AUTH_TOKEN` and the Docker subnet is in `SIMPLECMS_TRUSTED_PROXIES`.

## 4. UI, Generative Background, and SSE

- **Generative background falls back to `static`:** Expected automatically when `prefers-reduced-motion: reduce`, `navigator.connection.saveData`, `hardwareConcurrency <= 2`, Canvas 2D fails, or average frame duration stays above `24 ms`. Override in HUD (`[BG: GEN|STATIC|OFF]`) or CLI (`bg generative`).
- **Admin live SSE stream drops every ~100 seconds behind Cloudflare:** Cloudflare edge closes idle HTTP streams after ~100s; browser `EventSource` reconnects transparently.

- **Comments stuck in pending or guest form missing:** when `comments_premod_first_n > 0` or `comments_guest_enabled=true`, new/guest submissions enter `pending` until approved in `<ADMIN_PATH>/comments`; guest comments also require configured Turnstile keys.
- **Notification emails never leave the node:** loopback/private SMTP hosts (`127.0.0.1`, `localhost`, private ranges) are refused to protect the origin IP — configure a public external SMTP relay (`SIMPLECMS_SMTP_HOST`) and `SIMPLECMS_SECRET`.

## 5. SEO, Redirects, and Local CI Checks

- **Post URL change created unexpected redirect:** SimpleCMS automatically creates a `301` redirect when changing a published slug to preserve search equity; remove or edit rules in `<ADMIN_PATH>/seo` -> Redirects.
- **`./scripts/check-docs.sh` or `./scripts/check-i18n.sh` fails on Windows or CI:** Always save `.sh` files with LF (`\n`) endings and run local validation before committing:

```bash
make scripts-check
make ci
```
