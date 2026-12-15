[English](../en/README.md) | [Русский](../ru/README.md) | [Français](../fr/README.md) | [Español](../es/README.md) | [Deutsch](../de/README.md) | [Українська](../uk/README.md) | [日本語](../ja/README.md)

# Обзор документации SimpleCMS

**SimpleCMS** — быстрая self-hosted CMS в едином бинарнике на Go (`net/http`, pure-Go SQLite `modernc.org/sqlite` в режиме WAL, `html/template`, HTMX и встроенные ресурсы `//go:embed`).

> **Примечание о переводах:** Документация доступна на 7 языках (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`). Формулировки в переводах могут быть улучшены носителями языка — см. [Как улучшить переводы](../i18n/README.md) и [Глоссарий терминов](../i18n/GLOSSARY.md).

## Основные возможности

- **Интерфейс Cyber-GNOME:** 4 модульных окна (`00 // IDENT_NODE`, `01 // DATALOGS`, `02 // CONSTRUCTS`, `03 // SYS_ADMIN`), 5 цветовых тем (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), ленивый WebGL2-движок математического фона (`scene`, `rotate`, `static`, `off`) и интерактивный терминал CLI (`/api/cli`).
- **Мультиязычность (7 языков):** локализованный интерфейс, админ-панель, CLI и SEO-маршруты (`/{lang}/...`) для `en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`, а также связанные переводы записей и проектов (`translation_group`).
- **Защита и OPSEC:** хеширование паролей Argon2id, подписанные HMAC `HttpOnly`-cookie, CSRF-токены, rate limiter по IP, проверка magic bytes загрузок с опциональным алгоритмом Floyd-Steinberg Dither, очистка HTML через `bluemonday`, строгий CSP (`script-src 'self'`), переименование админки (`SIMPLECMS_ADMIN_PATH`) и Cloudflare Origin Lock (`X-Origin-Auth` + Tunnel + Turnstile).
- **Аналитика без cookie и телеметрия:** суточное хеширование SHA-256 посетителей, асинхронная пакетная запись в SQLite, живой SSE-поток событий и метрики Prometheus `/metrics` под Bearer-токеном.
- **Встроенное SEO и резервное копирование:** метатеги `<head>` OpenGraph/Twitter, JSON-LD, автогенерация карточек OG 1200x630, динамический `/sitemap.xml` с `xhtml:link`, `/rss.xml`, `/atom.xml`, `/robots.txt`, пинги IndexNow, редиректы 301/302/410, монитор 404, полные бэкапы `.zip` (`VACUUM INTO`) и экспорт статей в `.md`.

## Карта документации

1. [Быстрый старт за 5 минут](QUICKSTART.md) — локальный запуск за 60 секунд, Tunnel, Proxy и прямой Caddy
2. [Интеграция с Cloudflare](CLOUDFLARE.md) — Tunnel, Proxy, Origin CA, автонастройка по API (Plan/Apply), Turnstile, WAF и сброс кэша
3. [Скрытие Origin IP и OPSEC](HIDE-ORIGIN-IP.md) — модель угроз, порядок первого запуска, файрвол `DOCKER-USER`, поиск утечек и честные ограничения
4. [Руководство по SEO и мультиязычности](SEO.md) — микроразметка, `hreflang`, генератор OG-картинок, IndexNow, редиректы и SEO-аудит
5. [Справочник конфигурации](CONFIGURATION.md) — все переменные окружения (`SIMPLECMS_*`, Compose), подкоманды CLI и цели `Makefile`
6. [Диагностика и решение проблем](TROUBLESHOOTING.md) — CSRF/сетап, Docker-профили, ошибки Cloudflare 521/522/525/526, SSE и локальные проверки
7. [Модульная система и пресеты](MODULES.md) — архитектура модулей, пресеты (`minimal`/`blog`/`community`/`full`) и гайд разработчика
8. [Справочник EventBus](EVENTS.md) — каталог типизированных событий, структуры, источники и подписчики
9. [Безопасность и приватность](SECURITY.md) — разделение сессий, RBAC `Can(...)`, лимитеры, Vault и внешний SMTP OPSEC
10. [Аккаунты и модерация](ACCOUNTS.md) — роли, как стать автором, проверка заявок, жалобы и откаты
11. [Движок фона и сцены](BACKGROUNDS.md) — ядро WebGL2 с ленивой загрузкой, 14 сцен, эффекты событий, экспорт PNG и добавление своей сцены

## Структура репозитория и локальные проверки

```text
cmd/simplecms/        Single binary entrypoint & subcommands
internal/             Domain, SQLite repo, auth, CMS, Cloudflare, Turnstile, i18n, SEO, handlers
web/                  Embedded templates, locales (web/locales/*.json), CSS, JS
deploy/               Cloudflare CIDR Caddy snippet
scripts/              check-origin.sh, update-cf-ips.sh, check-i18n.sh, check-docs.sh
```

Перед отправкой изменений запускайте проверки, повторяющие CI GitHub Actions:

```bash
make scripts-check
make ci
```

См. также [Спецификация OpenAPI](../../api/openapi.yaml) и [Лицензия MIT](../../LICENSE).
