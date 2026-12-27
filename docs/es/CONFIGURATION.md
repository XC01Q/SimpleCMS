[English](../en/CONFIGURATION.md) | [Русский](../ru/CONFIGURATION.md) | [Français](../fr/CONFIGURATION.md) | [Español](../es/CONFIGURATION.md) | [Deutsch](../de/CONFIGURATION.md) | [Українська](../uk/CONFIGURATION.md) | [日本語](../ja/CONFIGURATION.md)

# Referencia de configuración

SimpleCMS configura la infraestructura mediante variables de entorno (`.env` con Docker Compose o entorno del sistema) y las opciones editoriales/visuales en SQLite desde `/setup` y `<ADMIN_PATH>/settings`.

## 1. Variables de entorno

| Variable | Valor por defecto | Propósito |
| :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | Dirección HTTP de escucha (`127.0.0.1:8080` recomendado fuera de red Docker). |
| `SIMPLECMS_DB_PATH` | `./data/simplecms.db` | Ruta de la base SQLite WAL (`/data/simplecms.db` dentro del contenedor). |
| `SIMPLECMS_MEDIA_DIR` | `./data/media` | Directorio de archivos multimedia subidos y procesados. |
| `SIMPLECMS_MAX_UPLOAD_BYTES` | `5242880` (`5 MiB`) | Tamaño máximo de carga en bytes, limitado al rango `65536..52428800` (`64 KiB..50 MiB`). |
| `SIMPLECMS_BACKUP_DIR` | `./data/backups` | Directorio de archivos de respaldo gestionados (permisos `0o750`). |
| `SIMPLECMS_DB_ENGINE` | `sqlite` | Selector de motor de base de datos: `sqlite` (defecto), `postgres` o `mysql`. |
| `SIMPLECMS_DB_HOST` | `""` | Host del servidor de base de datos (requerido para `postgres` y `mysql`). |
| `SIMPLECMS_DB_PORT` | `0` | Puerto TCP de la BD (`0` usa el predeterminado: `5432` PostgreSQL, `3306` MySQL). |
| `SIMPLECMS_DB_NAME` | `""` | Nombre de la base de datos (requerido para `postgres` y `mysql`). |
| `SIMPLECMS_DB_USER` | `""` | Usuario de la base de datos (requerido para `postgres` y `mysql`). |
| `SIMPLECMS_DB_PASSWORD` | `""` | Contraseña de la base de datos (sensible; oculta en errores y resúmenes). |
| `SIMPLECMS_DB_TLS` | `prefer` | Modo TLS para bases externas (`disable`, `allow`, `prefer`, `require`, `verify-ca`, `verify-full`). |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | Origen canónico público para OpenGraph, Sitemap, RSS, IndexNow y redirecciones. |
| `SIMPLECMS_SECRET` | `""` | **Obligatoria en producción** (mín. 16 car.): deriva HMAC cookies/CSRF, AES-256-GCM (HKDF) en BD y `X-Origin-Auth`. Efímera al iniciar si está vacía. |
| `SIMPLECMS_SECURE_COOKIES` | `false` | Marca `Secure` en cookies auth/CSRF (`true` recomendado tras HTTPS en producción; `false` para `http://localhost`). |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | Prefijo personalizado de administración (la ruta antigua `/_sysadmin` devuelve `404`). |
| `SIMPLECMS_ADMIN_CONCEAL` | `false` | Devuelve `404` uniforme en peticiones de administración no autenticadas (solo defensa en profundidad). |
| `SIMPLECMS_ADMIN_IP_ALLOWLIST` | `""` | Lista IPv4/IPv6/CIDR separada por comas o saltos de línea para restringir el acceso de administración. |
| `SIMPLECMS_METRICS_TOKEN` | `""` | Token Bearer que habilita `GET /metrics` para Prometheus (`404` si vacío). |
| `SIMPLECMS_HEALTHCHECK_INTERVAL` | `5m` | Intervalo de sondeo para URLs de Constructs (`<= 0` desactiva el planificador). |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | Pon `true` para evitar cualquier petición saliente que pueda filtrar la IP del servidor. |
| `SIMPLECMS_CF_MODE` | `off` | Modo de integración con Cloudflare: `off`, `proxy` o `tunnel`. |
| `SIMPLECMS_CF_ORIGIN_LOCK` | `false` | Rechaza tráfico directo no confiable cuando es `true` (`Hijack+Close` fuera de `off`). |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | Secreto HKDF consumido por `Caddyfile.cloudflare` en `X-Origin-Auth` (derivado de `SIMPLECMS_SECRET` por el servidor; mostrado con `simplecms origin-auth-token`). |
| `SIMPLECMS_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8` | CIDRs confiables autorizados a reenviar `CF-Connecting-IP` o `X-Origin-Auth`. |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | Anulación por entorno del sitekey de Cloudflare Turnstile (prevalece sobre la BD). |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | Anulación por entorno del secreto `siteverify` de Turnstile (nunca expuesto). |
| `CLOUDFLARE_TUNNEL_TOKEN` | `""` | Token Zero Trust Tunnel usado por `cloudflared` en `--profile tunnel`. |
| `SIMPLECMS_DOMAIN` | `localhost` | Dominio interpolado en `Caddyfile` y `Caddyfile.cloudflare`. |
| `CADDYFILE` | `./Caddyfile` | Archivo Caddy montado por `--profile caddy` (`./Caddyfile` o `./Caddyfile.cloudflare`). |
| `SIMPLECMS_AUTO_SETUP` | `false` | Habilita configuración automática sin interfaz al iniciar una BD nueva. |
| `SIMPLECMS_ADMIN_USER` | `""` | Usuario administrador inicial cuando `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_ADMIN_PASS` | `""` | Contraseña inicial de administrador (>= 10 car.) cuando `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_SITE_NAME` | `SimpleCMS` | Título inicial del sitio durante el autodespliegue. |
| `SIMPLECMS_PRESET` | `blog` | Perfil predefinido de módulos (`minimal`, `blog`, `community`, `full`). |
| `SIMPLECMS_MODULES` | `""` | Lista explícita de módulos separados por comas o `all` (anula perfil/BD). |
| `SIMPLECMS_SMTP_HOST` | `""` | Servidor SMTP externo (se bloquean hosts locales para proteger la IP de origen). |
| `SIMPLECMS_SMTP_PORT` | `587` | Puerto TCP del relé SMTP externo. |
| `SIMPLECMS_SMTP_USER` | `""` | Usuario del relé SMTP externo. |
| `SIMPLECMS_SMTP_PASS` | `""` | Contraseña del relé SMTP externo (sensible). |
| `SIMPLECMS_SMTP_FROM` | `""` | Dirección remitente `From` al enviar mediante relé externo. |

> **Plantilla de referencia:** mantén `.env` sincronizado con [`.env.example`](../../.env.example).

## 2. Ajustes en tiempo de ejecución y módulos

Configurados en `/setup` y editables luego en `<ADMIN_PATH>/settings`:

- **Identidad del nodo:** título, subtítulo, dominio, idioma predeterminado (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`).
- **Perfil del propietario:** nombre/alias, stack, biografía, avatar (con filtro 1-bit Floyd-Steinberg opcional) y banner.
- **Apariencia predeterminada:** tema (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), motor de fondo WebGL2 (`default_background`: `scene`, `rotate`, `static`, `off`; `background_default_scene`; `background_allowed_scenes`; `background_rotate_interval_sec`; `background_event_effects`) y animaciones.
- **Módulos:** interruptores independientes para `DATALOGS`, `CONSTRUCTS`, terminal `CLI`, `TELEMETRY` y `ANALYTICS` sin cookies.
- **SEO y OPSEC:** visibilidad de `meta generator`, plantilla de título, meta descripción/OG por defecto, códigos de verificación, `index_site`, `llms_txt_enabled`, `security_contact` e `indexnow_key`.

- **Moderación:** `mod_auto_trust_enabled`, `mod_auto_trust_threshold`, `mod_max_links`, `mod_stop_words`, `mod_show_verified_badge` y `mod_max_image_kb`.
- **Comunidad (`comments`, `reactions`, `notifications`):** `comments_policy`, `comments_max_depth`, `comments_edit_window_min`, `comments_max_length`, `comments_premod_first_n`, `comments_autohide_reports`, `comments_min_account_age_links_hours`, `comments_guest_enabled`, `comments_max_links`, `comments_stop_words`, `reactions_allowed_kinds`, `reactions_enable_dislike`, `notifications_max_per_user`, `notifications_email_enabled`.

## 3. Subcomandos del binario y objetivos Makefile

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

## Límites en puntos de código Unicode

| | Max |
|---|---:|
| Título de la publicación | 200 |
| Identificador URL | 120 |
| Resumen | 500 |
| Texto | 200000 |
| Etiquetas | 20 × 48 |
| Nombre del proyecto | 120 |
| Descripción | 2000 |
| Comentario | 2000 (50–10000) |
| Nombre visible | 64 |
| Biografía | 500 |
