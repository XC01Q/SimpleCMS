[English](../en/CONFIGURATION.md) | [Русский](../ru/CONFIGURATION.md) | [Français](../fr/CONFIGURATION.md) | [Español](../es/CONFIGURATION.md) | [Deutsch](../de/CONFIGURATION.md) | [Українська](../uk/CONFIGURATION.md) | [日本語](../ja/CONFIGURATION.md)

# Справочник конфигурации

Инфраструктура SimpleCMS настраивается через переменные окружения (файл `.env` в Docker Compose или окружение процесса), а параметры контента и внешнего вида хранятся в SQLite через `/setup` и `<ADMIN_PATH>/settings`.

## 1. Переменные окружения

| Переменная | По умолчанию | Назначение |
| :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | Адрес прослушивания HTTP (`127.0.0.1:8080` рекомендуется вне Docker-сети). |
| `SIMPLECMS_DB_PATH` | `./data/simplecms.db` | Путь к базе SQLite WAL (`/data/simplecms.db` внутри контейнера). |
| `SIMPLECMS_MEDIA_DIR` | `./data/media` | Каталог загруженных и преобразованных медиафайлов. |
| `SIMPLECMS_MAX_UPLOAD_BYTES` | `5242880` (`5 MiB`) | Максимальный размер загрузки в байтах; ограничивается диапазоном `65536..52428800` (`64 KiB..50 MiB`). |
| `SIMPLECMS_BACKUP_DIR` | `./data/backups` | Каталог архивов резервных копий (права `0o750`). |
| `SIMPLECMS_DB_ENGINE` | `sqlite` | Движок базы данных: `sqlite` (по умолчанию), `postgres` или `mysql`. |
| `SIMPLECMS_DB_HOST` | `""` | Хост сервера БД (обязателен для `postgres` и `mysql`). |
| `SIMPLECMS_DB_PORT` | `0` | TCP-порт БД (`0` выбирает порт по умолчанию: `5432` для PostgreSQL, `3306` для MySQL). |
| `SIMPLECMS_DB_NAME` | `""` | Имя базы данных (обязательно для `postgres` и `mysql`). |
| `SIMPLECMS_DB_USER` | `""` | Пользователь БД (обязателен для `postgres` и `mysql`). |
| `SIMPLECMS_DB_PASSWORD` | `""` | Пароль БД (чувствительный параметр; скрывается в ошибках и сводках). |
| `SIMPLECMS_DB_TLS` | `prefer` | Режим TLS для внешних БД (`disable`, `allow`, `prefer`, `require`, `verify-ca`, `verify-full`). |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | Канонический публичный URL для OpenGraph, Sitemap, RSS, IndexNow и редиректов. |
| `SIMPLECMS_SECRET` | `""` | **Обязателен в продакшене** (от 16 символов): ключ HMAC для cookie/CSRF, AES-256-GCM (HKDF) в БД и `X-Origin-Auth`. Без него генерируется временно при запуске. |
| `SIMPLECMS_SECURE_COOKIES` | `false` | Флаг `Secure` для cookie авторизации и CSRF (`true` рекомендуется за HTTPS в продакшене; `false` для локального `http://localhost`). |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | Пользовательский префикс админки (стандартный `/_sysadmin` отдаёт обычный `404` после переопределения). |
| `SIMPLECMS_ADMIN_CONCEAL` | `false` | Возвращает единый `404` на неавторизованные запросы к админке (эшелонированная защита, не замена аутентификации). |
| `SIMPLECMS_ADMIN_IP_ALLOWLIST` | `""` | Список IPv4/IPv6/CIDR через запятую или перевод строки для ограничения доступа к админке. |
| `SIMPLECMS_METRICS_TOKEN` | `""` | Bearer-токен для доступа к `GET /metrics` (Prometheus); если пусто — маршрут возвращает `404`. |
| `SIMPLECMS_HEALTHCHECK_INTERVAL` | `5m` | Интервал фоновых проверок URL проектов Construct (`<= 0` отключает планировщик). |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | При `true` полностью запрещает исходящие healthcheck-запросы для защиты IP origin. |
| `SIMPLECMS_CF_MODE` | `off` | Режим интеграции с Cloudflare: `off`, `proxy` или `tunnel`. |
| `SIMPLECMS_CF_ORIGIN_LOCK` | `false` | Блокирует прямые недоверенные обращения при `true` (`Hijack+Close` вне режима `off`). |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | Общий HKDF-токен для `Caddyfile.cloudflare` в заголовке `X-Origin-Auth` (сервер вычисляет его из `SIMPLECMS_SECRET`; печатается командой `simplecms origin-auth-token`). |
| `SIMPLECMS_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8` | Список доверенных CIDR-прокси и мостов Docker для `CF-Connecting-IP` и `X-Origin-Auth`. |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | Переменная-оверрайд публичного ключа виджета Cloudflare Turnstile (приоритетнее БД). |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | Переменная-оверрайд секрета Turnstile `siteverify` (не попадает в HTML, логи и экспорты). |
| `CLOUDFLARE_TUNNEL_TOKEN` | `""` | Токен Cloudflare Zero Trust Tunnel для сервиса `cloudflared` в `--profile tunnel`. |
| `SIMPLECMS_DOMAIN` | `localhost` | Домен, подставляемый в `Caddyfile` и `Caddyfile.cloudflare`. |
| `CADDYFILE` | `./Caddyfile` | Файл конфигурации Caddy для `--profile caddy` (`./Caddyfile` или `./Caddyfile.cloudflare`). |
| `SIMPLECMS_AUTO_SETUP` | `false` | Включает автоматическую неинтерактивную установку при пустой БД. |
| `SIMPLECMS_ADMIN_USER` | `""` | Логин первого администратора при `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_ADMIN_PASS` | `""` | Пароль администратора (>= 10 символов) при `SIMPLECMS_AUTO_SETUP=true`. |
| `SIMPLECMS_SITE_NAME` | `SimpleCMS` | Название сайта при автоустановке. |
| `SIMPLECMS_PRESET` | `blog` | Пресет развёртывания модулей (`minimal`, `blog`, `community`, `full`). |
| `SIMPLECMS_MODULES` | `""` | Явный список модулей через запятую или `all` (переопределяет пресет и флаги в БД). |
| `SIMPLECMS_SMTP_HOST` | `""` | Хост внешнего SMTP-релея (localhost и приватные сети заблокированы для защиты IP origin). |
| `SIMPLECMS_SMTP_PORT` | `587` | TCP-порт внешнего SMTP-релея. |
| `SIMPLECMS_SMTP_USER` | `""` | Логин внешнего SMTP-релея. |
| `SIMPLECMS_SMTP_PASS` | `""` | Пароль внешнего SMTP-релея (чувствительный параметр). |
| `SIMPLECMS_SMTP_FROM` | `""` | Адрес отправителя `From` при использовании внешнего SMTP-релея. |

> **Эталонный шаблон:** держите `.env` согласованным с [`.env.example`](../../.env.example).

## 2. Настройки в рантайме и флаги модулей

Задаются в мастере `/setup` и меняются на лету в `<ADMIN_PATH>/settings`:

- **Узел:** название, подзаголовок, домен, язык по умолчанию (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`).
- **Профиль владельца:** имя/ник, стек, биография, аватар (с опцией 1-битного фильтра Floyd-Steinberg Dither) и баннер.
- **Оформление по умолчанию:** цветовая тема (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), WebGL2-движок фона (`default_background`: `scene`, `rotate`, `static`, `off`; `background_default_scene`; `background_allowed_scenes`; `background_rotate_interval_sec`; `background_event_effects`) и настройки анимаций.
- **Модули:** независимое включение `DATALOGS`, `CONSTRUCTS`, терминала `CLI`, `TELEMETRY` и веб-аналитики `ANALYTICS`.
- **SEO и OPSEC:** отображение `meta generator`, шаблон заголовков, дефолтное описание и OG, коды верификации, `index_site`, `llms_txt_enabled`, `security_contact`, ключ `indexnow_key`.

- **Модерация:** `mod_auto_trust_enabled`, `mod_auto_trust_threshold`, `mod_max_links`, `mod_stop_words`, `mod_show_verified_badge` и `mod_max_image_kb`.
- **Сообщество (`comments`, `reactions`, `notifications`):** `comments_policy`, `comments_max_depth`, `comments_edit_window_min`, `comments_max_length`, `comments_premod_first_n`, `comments_autohide_reports`, `comments_min_account_age_links_hours`, `comments_guest_enabled`, `comments_max_links`, `comments_stop_words`, `reactions_allowed_kinds`, `reactions_enable_dislike`, `notifications_max_per_user`, `notifications_email_enabled`.

## 3. Подкоманды бинарника и цели Makefile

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

## Ограничения в символах Unicode

| | Max |
|---|---:|
| Заголовок поста | 200 |
| Адресная часть | 120 |
| Краткое описание | 500 |
| Текст | 200000 |
| Теги | 20 × 48 |
| Название проекта | 120 |
| Описание | 2000 |
| Комментарий | 2000 (50–10000) |
| Имя в профиле | 64 |
| О себе | 500 |
