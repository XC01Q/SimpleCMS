# SimpleCMS

[![CI](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml/badge.svg)](https://github.com/XC01Q/SimpleCMS/actions/workflows/ci.yml)

[English](README.md) | [Русский](README.ru.md)

Быстрая, автономная и защищённая CMS/нода разработчика на **Go + SQLite (WAL) + HTMX** с кибер-терминальным интерфейсом Cyber-GNOME (5 тем), встроенным SEO «из коробки», приватной аналитикой и защитой origin IP за Cloudflare.

> `[Плейсхолдер скриншота: 00 // IDENT_NODE — GNOME Dark и Blueprint Cyan]`

---

## Возможности

- **Один статический бинарник:** встроенные шаблоны, CSS/JS, миграции SQL и кириллические шрифты скомпилированы в один файл (`CGO_ENABLED=0`).
- **Cyber-GNOME интерфейс:** 5 тем (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), интерактивный CLI (`POST /api/cli`) и отключаемые лёгкие анимации.
- **SQLite (WAL):** Markdown-блог (Goldmark + Chroma + Bluemonday), история ревизий, бэкапы `.zip` и экспорт `.md`, Floyd-Steinberg дизеринг картинок и каталог проектов (`Constructs`) со спарклайнами.
- **Усиленная защита origin и беспалевность:** Argon2id, session CSRF, rate limiter, настраиваемый путь админки (`SIMPLECMS_ADMIN_PATH`), HKDF-токен `X-Origin-Auth` от Caddy, минимальный loopback `/api/health`, без заголовков `Server`/`X-Powered-By`, защита Cloudflare Turnstile.
- **SEO «из коробки»:** контрольная панель (`<admin>/seo`), JSON-LD, XML Sitemap, RSS + Atom 1.0, `robots.txt`, `llms.txt`, `security.txt`, кэшируемые редиректы 301/302/410 + авто-301 при смене slug, 404-монитор, IndexNow и генератор `1200x630` OG PNG-карточек.

---

## Быстрый старт (3 команды)

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env && chmod +x install.sh scripts/*.sh
./install.sh
```

`install.sh` создаёт `.env` с криптографическим `SIMPLECMS_SECRET`, предлагает выбор режима (`caddy`, `proxy`, `tunnel`), при необходимости вычисляет `SIMPLECMS_ORIGIN_AUTH_TOKEN`, выводит чеклист первого запуска и поднимает Docker Compose.

---

## Режимы публикации

| Режим | Профиль Compose | Открытые порты хоста | Скрытие IP origin | Терминация TLS | Документация |
| :--- | :--- | :--- | :--- | :--- | :--- |
| **Прямой Caddy (`caddy`)** | `caddy` | `80`, `443` | Нет | Caddy (Let's Encrypt) | — |
| **Cloudflare Proxy (`proxy`)** | `caddy` + `Caddyfile.cloudflare` | `80`, `443` (белый список CF + `abort`) | Да (с файрволом) | CF Edge + CF Origin Cert | [docs/CLOUDFLARE.md](docs/CLOUDFLARE.md) |
| **Cloudflare Tunnel (`tunnel`)** | `tunnel` | **Нет (0)** | Да (только исходящий) | Cloudflare Edge + `cloudflared` | [docs/CLOUDFLARE.md](docs/CLOUDFLARE.md) |

---

## Переменные окружения

Список полностью синхронизирован с [`.env.example`](.env.example) и [`internal/config/config.go`](internal/config/config.go):

| Переменная | По умолчанию | Назначение |
| :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | Адрес прослушивания HTTP (`127.0.0.1:8080` вне Docker) |
| `SIMPLECMS_DB_PATH` | `./data/simplecms.db` | Путь к файлу SQLite (`/data/simplecms.db` в Docker) |
| `SIMPLECMS_MEDIA_DIR` | `./data/media` | Каталог загруженных и обработанных медиафайлов |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | Базовый URL для sitemap, фидов, JSON-LD и IndexNow |
| `SIMPLECMS_SECRET` | _(пусто)_ | Мастер-секрет (>= 16 символов) для шифрования AES-256-GCM и HKDF `X-Origin-Auth` |
| `SIMPLECMS_SECURE_COOKIES` | `false` | Включите `true` за HTTPS |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | Кастомный префикс админ-панели для скрытности (старый путь отдаёт 404) |
| `SIMPLECMS_METRICS_TOKEN` | _(пусто)_ | Bearer-токен для `GET /metrics` (без токена отдаёт обычный 404) |
| `SIMPLECMS_HEALTHCHECK_INTERVAL` | `5m` | Интервал опроса Healthcheck URL для Constructs |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | Отключить исходящие HTTP-проверки Constructs с IP сервера |
| `SIMPLECMS_CF_MODE` | `off` | Режим Cloudflare: `off`, `proxy` или `tunnel` |
| `SIMPLECMS_CF_ORIGIN_LOCK` | `false` | Блокировать прямой трафик в обход `X-Origin-Auth` / Cloudflare / Tunnel |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | _(пусто)_ | HKDF-токен для заголовка `X-Origin-Auth` от Caddy (`simplecms origin-auth-token`) |
| `SIMPLECMS_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8` | Доверенные подсети прокси / `cloudflared` через запятую |
| `SIMPLECMS_TURNSTILE_SITEKEY` | _(пусто)_ | Переопределение Site Key Cloudflare Turnstile через env |
| `SIMPLECMS_TURNSTILE_SECRET` | _(пусто)_ | Переопределение Secret Key Cloudflare Turnstile через env |
| `CLOUDFLARE_TUNNEL_TOKEN` | _(пусто)_ | Токен Cloudflare Zero Trust Tunnel для `--profile tunnel` |
| `SIMPLECMS_DOMAIN` | `localhost` | Домен, обслуживаемый Caddy |
| `CADDYFILE` | `./Caddyfile` | Файл конфигурации Caddy (`./Caddyfile.cloudflare` для proxy-режима) |
| `SIMPLECMS_AUTO_SETUP` | `false` | Автоматическая установка без веб-мастера при старте |
| `SIMPLECMS_ADMIN_USER` | _(пусто)_ | Логин администратора для headless auto-setup |
| `SIMPLECMS_ADMIN_PASS` | _(пусто)_ | Пароль администратора для headless auto-setup |
| `SIMPLECMS_SITE_NAME` | `SimpleCMS` | Название узла для headless auto-setup |

---

## Архитектура и документация

```text
cmd/simplecms/           Точка входа и CLI (origin-auth-token, turnstile disable)
internal/
  config/                Загрузка env и нормализация SIMPLECMS_ADMIN_PATH
  domain/                Модели, ошибки и интерфейсы репозиториев
  repository/sqlite/     modernc.org/sqlite (WAL, FK, //go:embed миграции)
  auth/                  Argon2id, подписанные сессии, CSRF, rate limiter
  cloudflare/            HKDF Origin Lock, ClientIP, обновление диапазонов CF
  cfapi/                 Cloudflare API v4 Plan/Apply, Origin CA, WAF, Purge Cache
  cms/                   Setup Wizard (+ 404 после установки), Goldmark, Dithering, Zip-бэкапы
  seo/                   Meta, JSON-LD, SEO-аудит, редиректы, 404-монитор, OG PNG, IndexNow
  handler/               Публичные, админ, Cloudflare, SEO, CLI и SSE-хендлеры
  server/                Маршрутизация net/http, заголовки безопасности и E2E-тесты
web/                     //go:embed шаблоны HTML, CSS (5 тем), анимации и vanilla JS
```

- [Руководство по Cloudflare](docs/CLOUDFLARE.md) — Tunnel, Proxy, Origin CA, автонастройка по API, Turnstile, WAF и диагностика ошибок.
- [Гайд по скрытию Origin IP / OPSEC](docs/HIDE-ORIGIN-IP.md) — модель угроз, файрвол (`DOCKER-USER` vs UFW), каналы утечек, `check-origin.sh` и честные ограничения.
- [Спецификация OpenAPI 3.1](api/openapi.yaml) — контракты JSON/SSE/фидов/OG-изображений и метрик.

---

## Разработка и проверки

```bash
make test          # Запуск unit и E2E тестов
make test-race     # Тесты с детектором гонок (CGO_ENABLED=1)
make lint          # Проверка конфига и запуск golangci-lint
make sec-check     # Проверка govulncheck и gosec
make scripts-check # Проверка shell-скриптов (bash/sh + shellcheck) и документации
make ci            # Полный локальный гейт
```

---

## Лицензия

MIT — см. [LICENSE](LICENSE).
