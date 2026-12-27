[English](../en/CONFIGURATION.md) | [Русский](../ru/CONFIGURATION.md) | [Français](../fr/CONFIGURATION.md) | [Español](../es/CONFIGURATION.md) | [Deutsch](../de/CONFIGURATION.md) | [Українська](../uk/CONFIGURATION.md) | [日本語](../ja/CONFIGURATION.md)

# Konfigurationsreferenz

SimpleCMS konfiguriert Infrastruktur über Umgebungsvariablen (`.env` in Docker Compose oder Shell-Umgebung) und redaktionelle bzw. visuelle Einstellungen in SQLite über `/setup` und `<ADMIN_PATH>/settings`.

## 1. Umgebungsvariablen

| Variable | Standardwert | Zweck |
| :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | HTTP-Listen-Adresse (`127.0.0.1:8080` außerhalb von Container-Bridges empfohlen). |
| `SIMPLECMS_DB_PATH` | `./data/simplecms.db` | Pfad zur SQLite-WAL-Datenbank (`/data/simplecms.db` im Container). |
| `SIMPLECMS_MEDIA_DIR` | `./data/media` | Speicherverzeichnis für hochgeladene und gerasterte Medien. |
| `SIMPLECMS_MAX_UPLOAD_BYTES` | `5242880` (`5 MiB`) | Maximale Upload-Größe in Bytes, begrenzt auf `65536..52428800` (`64 KiB..50 MiB`). |
| `SIMPLECMS_BACKUP_DIR` | `./data/backups` | Verzeichnis für verwaltete Backup-Archive (`0o750`-Rechte). |
| `SIMPLECMS_DB_ENGINE` | `sqlite` | Datenbank-Engine: `sqlite` (Standard), `postgres` oder `mysql`. |
| `SIMPLECMS_DB_HOST` | `""` | Datenbank-Server-Host (erforderlich für `postgres` und `mysql`). |
| `SIMPLECMS_DB_PORT` | `0` | Datenbank-TCP-Port (`0` wählt Standard: `5432` für PostgreSQL, `3306` für MySQL). |
| `SIMPLECMS_DB_NAME` | `""` | Datenbankname (erforderlich für `postgres` und `mysql`). |
| `SIMPLECMS_DB_USER` | `""` | Datenbank-Benutzername (erforderlich für `postgres` und `mysql`). |
| `SIMPLECMS_DB_PASSWORD` | `""` | Datenbank-Passwort (sensibel; in Fehlern und Zusammenfassungen verborgen). |
| `SIMPLECMS_DB_TLS` | `prefer` | TLS-Modus für externe Datenbanken (`disable`, `allow`, `prefer`, `require`, `verify-ca`, `verify-full`). |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | Öffentliche kanonische Basis-URL für OpenGraph, Sitemap, RSS, IndexNow und Weiterleitungen. |
| `SIMPLECMS_SECRET` | `""` | **In Produktion erforderlich** (mind. 16 Zeichen): leitet HMAC-Schlüssel für Cookies/CSRF, AES-256-GCM (HKDF) und `X-Origin-Auth` ab. Ohne Wert pro Start flüchtig. |
| `SIMPLECMS_SECURE_COOKIES` | `false` | Setzt das `Secure`-Flag für Auth-/CSRF-Cookies (`true` hinter HTTPS in Produktion empfohlen; `false` für lokales `http://localhost`). |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | Benutzerdefiniertes Präfix für das Admin-Panel (altes `/_sysadmin` liefert `404`). |
| `SIMPLECMS_ADMIN_CONCEAL` | `false` | Liefert ein einheitliches `404` bei nicht authentifizierten Admin-Anfragen (nur Defense-in-Depth). |
| `SIMPLECMS_ADMIN_IP_ALLOWLIST` | `""` | Komma- oder zeilengetrennte IPv4/IPv6/CIDR-Liste zur Beschränkung des Admin-Zugriffs. |
| `SIMPLECMS_METRICS_TOKEN` | `""` | Bearer-Token zur Aktivierung von `GET /metrics` im Prometheus-Format (`404` wenn leer). |
| `SIMPLECMS_HEALTHCHECK_INTERVAL` | `5m` | Intervall des Hintergrund-Workers für Construct-Healthchecks (`<= 0` deaktiviert). |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | Auf `true` setzen, um ausgehende Healthcheck-Anfragen zum Schutz der Server-IP zu unterbinden. |
| `SIMPLECMS_CF_MODE` | `off` | Cloudflare-Integrationsmodus: `off`, `proxy` oder `tunnel`. |
| `SIMPLECMS_CF_ORIGIN_LOCK` | `false` | Blockiert direkte nicht vertrauenswürdige Anfragen bei `true` (`Hijack+Close` außerhalb von `off`). |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | Gemeinsames HKDF-Secret für `Caddyfile.cloudflare` in `X-Origin-Auth` (vom Server aus `SIMPLECMS_SECRET` abgeleitet; Ausgabe über `simplecms origin-auth-token`). |
| `SIMPLECMS_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8` | Kommagetrennte Proxy-/Bridge-CIDRs für `CF-Connecting-IP` und `X-Origin-Auth`. |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | Env-Überschreibung für den öffentlichen Cloudflare-Turnstile-Schlüssel (Vorrang vor DB). |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | Env-Überschreibung für das Turnstile-`siteverify`-Secret (niemals in HTML, Logs oder Exporten). |
| `CLOUDFLARE_TUNNEL_TOKEN` | `""` | Zero-Trust-Tunnel-Token für den `cloudflared`-Service unter `--profile tunnel`. |
| `SIMPLECMS_DOMAIN` | `localhost` | Domain zur Interpolation in `Caddyfile` und `Caddyfile.cloudflare`. |
| `CADDYFILE` | `./Caddyfile` | Durch `--profile caddy` eingebundene Caddy-Konfiguration (`./Caddyfile` oder `./Caddyfile.cloudflare`). |
| `SIMPLECMS_AUTO_SETUP` | `false` | Aktiviert nicht-interaktives Headless-Setup bei neuer Datenbank. |
| `SIMPLECMS_ADMIN_USER` | `""` | Initialer Admin-Benutzername bei `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_ADMIN_PASS` | `""` | Initiales Admin-Passwort (>= 10 Zeichen) bei `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_SITE_NAME` | `SimpleCMS` | Initialer Seitentitel beim Headless-Auto-Setup. |
| `SIMPLECMS_PRESET` | `blog` | Modul-Bereitstellungspreset (`minimal`, `blog`, `community`, `full`). |
| `SIMPLECMS_MODULES` | `""` | Explizite kommagetrennte Modulliste oder `all` (überschreibt Preset und DB-Flags). |
| `SIMPLECMS_SMTP_HOST` | `""` | Externer SMTP-Relay-Host (lokale Hosts sind zum Schutz der Origin-IP blockiert). |
| `SIMPLECMS_SMTP_PORT` | `587` | TCP-Port des externen SMTP-Relays. |
| `SIMPLECMS_SMTP_USER` | `""` | Benutzername für das externe SMTP-Relay. |
| `SIMPLECMS_SMTP_PASS` | `""` | Passwort für das externe SMTP-Relay (sensibel). |
| `SIMPLECMS_SMTP_FROM` | `""` | Absenderadresse `From` bei aktivem SMTP-Relay. |

> **Referenzvorlage:** halte `.env` synchron mit [`.env.example`](../../.env.example).

## 2. Laufzeiteinstellungen und Feature-Flags

In `/setup` festgelegt und jederzeit unter `<ADMIN_PATH>/settings` anpassbar:

- **Knoten-Identität:** Seitentitel, Untertitel, Domain, Standardsprache (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`).
- **Eigentümerprofil:** Name/Handle, Stack, Bio, Avatar (optional mit 1-Bit-Floyd-Steinberg-Rasterung) und Bannerbild.
- **Darstellung:** Standard-Theme (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), WebGL2-Hintergrund-Engine (`default_background`: `scene`, `rotate`, `static`, `off`; `background_default_scene`; `background_allowed_scenes`; `background_rotate_interval_sec`; `background_event_effects`) und Animationen.
- **Module:** Schalter für `DATALOGS`, `CONSTRUCTS`, Terminal-`CLI`, HUD-`TELEMETRY` und cookiefreie `ANALYTICS`.
- **SEO und OPSEC:** `meta generator`-Schalter, Titelschema, Standard-Beschreibung/OG-Bild, Verifizierungstoken, `index_site`, `llms_txt_enabled`, `security_contact` und `indexnow_key`.

- **Moderation:** `mod_auto_trust_enabled`, `mod_auto_trust_threshold`, `mod_max_links`, `mod_stop_words`, `mod_show_verified_badge` und `mod_max_image_kb`.
- **Community (`comments`, `reactions`, `notifications`):** `comments_policy`, `comments_max_depth`, `comments_edit_window_min`, `comments_max_length`, `comments_premod_first_n`, `comments_autohide_reports`, `comments_min_account_age_links_hours`, `comments_guest_enabled`, `comments_max_links`, `comments_stop_words`, `reactions_allowed_kinds`, `reactions_enable_dislike`, `notifications_max_per_user`, `notifications_email_enabled`.

## 3. Binary-Unterbefehle und Makefile-Ziele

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

## Grenzen in Unicode-Codepunkten

| | Max |
|---|---:|
| Beitragstitel | 200 |
| URL-Kürzel | 120 |
| Kurzfassung | 500 |
| Text | 200000 |
| Schlagwörter | 20 × 48 |
| Projektname | 120 |
| Beschreibung | 2000 |
| Kommentar | 2000 (50–10000) |
| Anzeigename | 64 |
| Biografie | 500 |
