[English](../en/CONFIGURATION.md) | [Русский](../ru/CONFIGURATION.md) | [Français](../fr/CONFIGURATION.md) | [Español](../es/CONFIGURATION.md) | [Deutsch](../de/CONFIGURATION.md) | [Українська](../uk/CONFIGURATION.md) | [日本語](../ja/CONFIGURATION.md)

# Довідник конфігурації

Інфраструктура SimpleCMS налаштовується через змінні середовища (файл `.env` у Docker Compose або оточення процесу), а параметри контенту та вигляду зберігаються у SQLite через `/setup` та `<ADMIN_PATH>/settings`.

## 1. Змінні середовища

| Змінна | За замовчуванням | Призначення |
| :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | Адреса прослуховування HTTP (`127.0.0.1:8080` рекомендовано поза Docker-мережею). |
| `SIMPLECMS_DB_PATH` | `./data/simplecms.db` | Шлях до бази SQLite WAL (`/data/simplecms.db` усередині контейнера). |
| `SIMPLECMS_MEDIA_DIR` | `./data/media` | Каталог завантажених і оброблених медіафайлів. |
| `SIMPLECMS_MAX_UPLOAD_BYTES` | `5242880` (`5 MiB`) | Максимальний розмір завантаження у байтах, обмежений діапазоном `65536..52428800` (`64 KiB..50 MiB`). |
| `SIMPLECMS_BACKUP_DIR` | `./data/backups` | Каталог архівів резервних копій (права `0o750`). |
| `SIMPLECMS_DB_ENGINE` | `sqlite` | Рушій бази даних: `sqlite` (за замовчуванням), `postgres` або `mysql`. |
| `SIMPLECMS_DB_HOST` | `""` | Хост сервера БД (обов'язковий для `postgres` та `mysql`). |
| `SIMPLECMS_DB_PORT` | `0` | TCP-порт БД (`0` вибирає порт за замовчуванням: `5432` для PostgreSQL, `3306` для MySQL). |
| `SIMPLECMS_DB_NAME` | `""` | Назва бази даних (обов'язкова для `postgres` та `mysql`). |
| `SIMPLECMS_DB_USER` | `""` | Користувач БД (обов'язковий для `postgres` та `mysql`). |
| `SIMPLECMS_DB_PASSWORD` | `""` | Пароль БД (чутливий параметр; приховується в помилках і зведеннях). |
| `SIMPLECMS_DB_TLS` | `prefer` | Режим TLS для зовнішніх БД (`disable`, `allow`, `prefer`, `require`, `verify-ca`, `verify-full`). |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | Канонічний публічний URL для OpenGraph, Sitemap, RSS, IndexNow та редиректів. |
| `SIMPLECMS_SECRET` | `""` | **Обов'язковий у продакшені** (від 16 символів): ключ HMAC для cookie/CSRF, AES-256-GCM (HKDF) у БД та `X-Origin-Auth`. Без нього генерується тимчасово під час запуску. |
| `SIMPLECMS_SECURE_COOKIES` | `false` | Прапорець `Secure` для cookie авторизації та CSRF (`true` рекомендовано за HTTPS у продакшені; `false` для локального `http://localhost`). |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | Користувацький префікс адмінки (стандартний `/_sysadmin` повертає звичайний `404` після перевизначення). |
| `SIMPLECMS_ADMIN_CONCEAL` | `false` | Повертає єдиний `404` на неавтентифіковані запити до адмінки (лише додатковий рівень захисту). |
| `SIMPLECMS_ADMIN_IP_ALLOWLIST` | `""` | Список IPv4/IPv6/CIDR через кому або перенос рядка для обмеження доступу до адмінки. |
| `SIMPLECMS_METRICS_TOKEN` | `""` | Bearer-токен для доступу до `GET /metrics` (Prometheus); якщо порожньо — маршрут повертає `404`. |
| `SIMPLECMS_HEALTHCHECK_INTERVAL` | `5m` | Інтервал фонових перевірок URL проєктів Construct (`<= 0` вимикає планувальник). |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | За `true` повністю забороняє вихідні healthcheck-запити для захисту IP origin. |
| `SIMPLECMS_CF_MODE` | `off` | Режим інтеграції з Cloudflare: `off`, `proxy` або `tunnel`. |
| `SIMPLECMS_CF_ORIGIN_LOCK` | `false` | Блокує прямі недовірені звернення при `true` (`Hijack+Close` поза режимом `off`). |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | Спільний HKDF-токен для `Caddyfile.cloudflare` у заголовку `X-Origin-Auth` (сервер виводить його з `SIMPLECMS_SECRET`; друкується командою `simplecms origin-auth-token`). |
| `SIMPLECMS_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8` | Список довірених CIDR-проксі та мостів Docker для `CF-Connecting-IP` і `X-Origin-Auth`. |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | Змінна-оверрайд публічного ключа віджета Cloudflare Turnstile (пріоритетніша за БД). |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | Змінна-оверрайд секрету Turnstile `siteverify` (не потрапляє в HTML, логи та експорти). |
| `CLOUDFLARE_TUNNEL_TOKEN` | `""` | Токен Cloudflare Zero Trust Tunnel для сервісу `cloudflared` у `--profile tunnel`. |
| `SIMPLECMS_DOMAIN` | `localhost` | Домен, що підставляється в `Caddyfile` та `Caddyfile.cloudflare`. |
| `CADDYFILE` | `./Caddyfile` | Файл конфігурації Caddy для `--profile caddy` (`./Caddyfile` або `./Caddyfile.cloudflare`). |
| `SIMPLECMS_AUTO_SETUP` | `false` | Вмикає автоматичне неінтерактивне встановлення на порожній БД. |
| `SIMPLECMS_ADMIN_USER` | `""` | Логін першого адміністратора при `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_ADMIN_PASS` | `""` | Пароль адміністратора (>= 10 символів) при `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_SITE_NAME` | `SimpleCMS` | Назва сайту під час автовстановлення. |
| `SIMPLECMS_PRESET` | `blog` | Пресет розгортання модулів (`minimal`, `blog`, `community`, `full`). |
| `SIMPLECMS_MODULES` | `""` | Явний список модулів через кому або `all` (перевизначає пресет і прапорці в БД). |
| `SIMPLECMS_SMTP_HOST` | `""` | Хост зовнішнього SMTP-релея (локальні хости заблоковано для захисту IP origin). |
| `SIMPLECMS_SMTP_PORT` | `587` | TCP-порт зовнішнього SMTP-релея. |
| `SIMPLECMS_SMTP_USER` | `""` | Логін зовнішнього SMTP-релея. |
| `SIMPLECMS_SMTP_PASS` | `""` | Пароль зовнішнього SMTP-релея (чутливий параметр). |
| `SIMPLECMS_SMTP_FROM` | `""` | Адреса відправника `From` для зовнішнього релея. |

> **Еталонний шаблон:** тримайте `.env` узгодженим із [`.env.example`](../../.env.example).

## 2. Налаштування в рантаймі та прапорці модулів

Задаються у майстрі `/setup` і змінюються на льоту в `<ADMIN_PATH>/settings`:

- **Вузол:** назва, підзаголовок, домен, мова за замовчуванням (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`).
- **Профіль власника:** ім'я/нік, стек, біографія, аватар (з опцією 1-бітного фільтра Dither Floyd-Steinberg) і банер.
- **Оформлення за замовчуванням:** кольорова тема (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), WebGL2-рушій фону (`default_background`: `scene`, `rotate`, `static`, `off`; `background_default_scene`; `background_allowed_scenes`; `background_rotate_interval_sec`; `background_event_effects`) та налаштування анімацій.
- **Модулі:** незалежне увімкнення `DATALOGS`, `CONSTRUCTS`, термінала `CLI`, `TELEMETRY` та веб-аналітики `ANALYTICS`.
- **SEO та OPSEC:** відображення `meta generator`, шаблон заголовків, дефолтний опис і OG, коди верифікації, `index_site`, `llms_txt_enabled`, `security_contact`, ключ `indexnow_key`.

- **Модерація:** `mod_auto_trust_enabled`, `mod_auto_trust_threshold`, `mod_max_links`, `mod_stop_words`, `mod_show_verified_badge` та `mod_max_image_kb`.
- **Спільнота (`comments`, `reactions`, `notifications`):** `comments_policy`, `comments_max_depth`, `comments_edit_window_min`, `comments_max_length`, `comments_premod_first_n`, `comments_autohide_reports`, `comments_min_account_age_links_hours`, `comments_guest_enabled`, `comments_max_links`, `comments_stop_words`, `reactions_allowed_kinds`, `reactions_enable_dislike`, `notifications_max_per_user`, `notifications_email_enabled`.

## 3. Підкоманди бінарника та цілі Makefile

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

## Обмеження в символах Unicode

| | Max |
|---|---:|
| Заголовок допису | 200 |
| Частина адреси | 120 |
| Короткий опис | 500 |
| Текст | 200000 |
| Теги | 20 × 48 |
| Назва проєкту | 120 |
| Опис | 2000 |
| Коментар | 2000 (50–10000) |
| Ім’я у профілі | 64 |
| Про себе | 500 |
