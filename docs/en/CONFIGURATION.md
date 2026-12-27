[English](../en/CONFIGURATION.md) | [Русский](../ru/CONFIGURATION.md) | [Français](../fr/CONFIGURATION.md) | [Español](../es/CONFIGURATION.md) | [Deutsch](../de/CONFIGURATION.md) | [Українська](../uk/CONFIGURATION.md) | [日本語](../ja/CONFIGURATION.md)

# Configuration Reference

SimpleCMS configures runtime infrastructure through environment variables (loaded from `.env` in Docker Compose or shell environment) and editorial/appearance options stored in SQLite via `/setup` and `<ADMIN_PATH>/settings`.

## 1. Environment Variables

| Variable | Default | Purpose |
| :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | HTTP listen address (`127.0.0.1:8080` recommended outside container bridges). |
| `SIMPLECMS_DB_PATH` | `./data/simplecms.db` | SQLite WAL database file path (`/data/simplecms.db` inside container). |
| `SIMPLECMS_MEDIA_DIR` | `./data/media` | Uploaded and dithered media storage directory. |
| `SIMPLECMS_MAX_UPLOAD_BYTES` | `5242880` (`5 MiB`) | Maximum upload size in bytes, clamped to `65536..52428800` (`64 KiB..50 MiB`). |
| `SIMPLECMS_BACKUP_DIR` | `./data/backups` | Managed backup archive directory created with `0o750` permissions. |
| `SIMPLECMS_DB_ENGINE` | `sqlite` | Database engine selector: `sqlite` (default), `postgres`, or `mysql`. |
| `SIMPLECMS_DB_HOST` | `""` | Database server host (required for `postgres` and `mysql`). |
| `SIMPLECMS_DB_PORT` | `0` | Database TCP port (`0` selects default: `5432` for PostgreSQL, `3306` for MySQL). |
| `SIMPLECMS_DB_NAME` | `""` | Database name (required for `postgres` and `mysql`). |
| `SIMPLECMS_DB_USER` | `""` | Database username (required for `postgres` and `mysql`). |
| `SIMPLECMS_DB_PASSWORD` | `""` | Database password (sensitive; redacted from errors and summaries). |
| `SIMPLECMS_DB_TLS` | `prefer` | TLS mode for external databases (`disable`, `allow`, `prefer`, `require`, `verify-ca`, `verify-full`). |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | Public canonical origin used for OpenGraph, Sitemap, RSS, IndexNow, and redirects. |
| `SIMPLECMS_SECRET` | `""` | **Required in production** (min 16 chars): derives cookie/CSRF HMAC keys, AES-256-GCM DB encryption key (HKDF), and `X-Origin-Auth`. Ephemeral per boot if unset. |
| `SIMPLECMS_SECURE_COOKIES` | `false` | Sets `Secure` attribute on auth/CSRF cookies (`true` recommended behind HTTPS in production; `false` for plain `http://localhost`). |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | Custom prefix for the admin console (legacy `/_sysadmin` returns plain `404` when overridden). |
| `SIMPLECMS_ADMIN_CONCEAL` | `false` | Returns plain uniform `404` on unauthenticated admin requests (defense-in-depth only, not primary auth). |
| `SIMPLECMS_ADMIN_IP_ALLOWLIST` | `""` | Comma- or newline-separated IPv4/IPv6/CIDR allowlist restricting admin access. |
| `SIMPLECMS_METRICS_TOKEN` | `""` | Bearer token enabling `GET /metrics` in Prometheus exposition format; disabled (`404`) when empty. |
| `SIMPLECMS_HEALTHCHECK_INTERVAL` | `5m` | Background worker interval probing Construct healthcheck URLs (`<= 0` disables scheduling). |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | Set `true` to prevent any outbound Construct probe requests from leaking server IP. |
| `SIMPLECMS_CF_MODE` | `off` | Cloudflare integration mode: `off`, `proxy`, or `tunnel`. |
| `SIMPLECMS_CF_ORIGIN_LOCK` | `false` | Drops direct untrusted traffic when `true` (`Hijack+Close` in non-`off` modes). |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | Shared HKDF secret consumed by `Caddyfile.cloudflare` and checked in constant time on `X-Origin-Auth` (derived from `SIMPLECMS_SECRET` by the server; printed by `simplecms origin-auth-token`). |
| `SIMPLECMS_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8` | Comma-separated proxy/bridge CIDRs trusted to forward `CF-Connecting-IP` or `X-Origin-Auth`. |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | Env override for Cloudflare Turnstile widget sitekey (takes precedence over DB setting). |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | Env override for Turnstile `siteverify` secret (never exposed in HTML, logs, or exports). |
| `CLOUDFLARE_TUNNEL_TOKEN` | `""` | Zero Trust Tunnel token consumed by the `cloudflared` service in `--profile tunnel`. |
| `SIMPLECMS_DOMAIN` | `localhost` | Domain interpolated by `Caddyfile` and `Caddyfile.cloudflare`. |
| `CADDYFILE` | `./Caddyfile` | Caddy configuration mounted by `--profile caddy` (`./Caddyfile` or `./Caddyfile.cloudflare`). |
| `SIMPLECMS_AUTO_SETUP` | `false` | Enables headless non-interactive setup on fresh database boot. |
| `SIMPLECMS_ADMIN_USER` | `""` | Initial admin username used when `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_ADMIN_PASS` | `""` | Initial admin password (>= 10 chars) used when `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_SITE_NAME` | `SimpleCMS` | Initial site title set during headless auto-setup. |
| `SIMPLECMS_PRESET` | `blog` | Module deployment preset (`minimal`, `blog`, `community`, `full`). |
| `SIMPLECMS_MODULES` | `""` | Explicit comma-separated module list or `all` (overrides preset/DB module flags). |
| `SIMPLECMS_SMTP_HOST` | `""` | Optional external SMTP relay host (loopback/private hosts blocked to protect origin IP). |
| `SIMPLECMS_SMTP_PORT` | `587` | External SMTP relay TCP port. |
| `SIMPLECMS_SMTP_USER` | `""` | External SMTP relay username. |
| `SIMPLECMS_SMTP_PASS` | `""` | External SMTP relay password (sensitive). |
| `SIMPLECMS_SMTP_FROM` | `""` | Sender `From` header used when external SMTP relay is enabled. |

> **Reference template:** keep `.env` synced with [`.env.example`](../../.env.example).

## 2. Runtime Settings and Feature Flags

Configured in `/setup` and editable at runtime in `<ADMIN_PATH>/settings`:

- **Node identity:** site title, subtitle, domain, default language (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`).
- **Owner profile:** name/handle, role/stack, bio, avatar (with optional Floyd-Steinberg 1-bit dither conversion), and banner image.
- **Visual defaults:** default theme (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), WebGL2 background engine (`default_background`: `scene`, `rotate`, `static`, `off`; `background_default_scene`; `background_allowed_scenes`; `background_rotate_interval_sec`; `background_event_effects`), and reduced-motion/animation default.
- **Modules:** toggles for `DATALOGS`, `CONSTRUCTS`, terminal `CLI`, HUD `TELEMETRY`, and cookie-free `ANALYTICS`.
- **SEO & OPSEC:** `meta generator` toggle, title template, default meta description/OG image, verification tokens, `index_site`, `llms_txt_enabled`, `security_contact`, and `indexnow_key`.

- **Moderation:** `mod_auto_trust_enabled`, `mod_auto_trust_threshold`, `mod_max_links`, `mod_stop_words`, `mod_show_verified_badge`, and `mod_max_image_kb`.
- **Community (`comments`, `reactions`, `notifications`):** `comments_policy`, `comments_max_depth`, `comments_edit_window_min`, `comments_max_length`, `comments_premod_first_n`, `comments_autohide_reports`, `comments_min_account_age_links_hours`, `comments_guest_enabled`, `comments_max_links`, `comments_stop_words`, `reactions_allowed_kinds`, `reactions_enable_dislike`, `notifications_max_per_user`, `notifications_email_enabled`.

## 3. Binary Subcommands and Makefile Targets

```bash
# Compute Caddy/SimpleCMS X-Origin-Auth token from SIMPLECMS_SECRET
./simplecms origin-auth-token

# Emergency Turnstile recovery against the local SQLite database
./simplecms turnstile disable

# Emergency 2FA, IP allowlist, and admin route recovery
./simplecms 2fa reset --user <username>
./simplecms ipallow disable
./simplecms admin-path reset

# Local quickstart, shell/docs/i18n checks, and full CI suite
make quickstart
make scripts-check
make ci
```

## Content limits in Unicode code points

| | Max |
|---|---:|
| Post title | 200 |
| Slug | 120 |
| Summary | 500 |
| Body | 200000 |
| Tags | 20 × 48 |
| Project name | 120 |
| Description | 2000 |
| Comment | 2000 (50–10000) |
| Profile name | 64 |
| Bio | 500 |
