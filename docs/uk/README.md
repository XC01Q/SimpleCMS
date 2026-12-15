[English](../en/README.md) | [Русский](../ru/README.md) | [Français](../fr/README.md) | [Español](../es/README.md) | [Deutsch](../de/README.md) | [Українська](../uk/README.md) | [日本語](../ja/README.md)

# Огляд документації SimpleCMS

**SimpleCMS** — швидка self-hosted CMS в єдиному бінарному файлі на Go (`net/http`, pure-Go SQLite `modernc.org/sqlite` у режимі WAL, `html/template`, HTMX та вбудовані ресурси через `//go:embed`).

> **Примітка щодо перекладів:** Документація доступна 7 мовами (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`). Переклади можуть бути додатково вдосконалені носіями мови — див. [Як покращити переклади](../i18n/README.md) та [Глосарій термінів](../i18n/GLOSSARY.md).

## Основні можливості

- **Інтерфейс Cyber-GNOME:** 4 модульні вікна (`00 // IDENT_NODE`, `01 // DATALOGS`, `02 // CONSTRUCTS`, `03 // SYS_ADMIN`), 5 тем оформлення (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), лінивий WebGL2-рушій математичного фону (`scene`, `rotate`, `static`, `off`) та інтерактивний термінал CLI (`/api/cli`).
- **Багатомовність (7 мов):** локалізований інтерфейс, адмін-панель, CLI та SEO-маршрути (`/{lang}/...`) для `en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`, а також пов'язані переклади публікацій та проєктів (`translation_group`).
- **Захист і OPSEC:** хешування паролів Argon2id, підписані HMAC `HttpOnly`-cookie, CSRF-токени, rate limiter за IP, перевірка magic bytes завантажень з опціональним алгоритмом Dither (Floyd-Steinberg), очищення HTML через `bluemonday`, суворий CSP (`script-src 'self'`), змінний шлях адмінки (`SIMPLECMS_ADMIN_PATH`) та Cloudflare Origin Lock (`X-Origin-Auth` + Tunnel + Turnstile).
- **Аналітика без cookie та телеметрія:** добове хешування SHA-256 відвідувачів, асинхронне пакетне збереження у SQLite, живий SSE-потік подій і метрики Prometheus `/metrics` за Bearer-токеном.
- **Вбудоване SEO та бекапи:** метатеги `<head>` OpenGraph/Twitter, JSON-LD, автогенерація OG-карток 1200x630, динамічний `/sitemap.xml` із `xhtml:link`, `/rss.xml`, `/atom.xml`, `/robots.txt`, пінги IndexNow, редиректи 301/302/410, монітор 404, повні бекапи `.zip` (`VACUUM INTO`) та експорт статей у `.md`.

## Мапа документації

1. [Швидкий старт за 5 хвилин](QUICKSTART.md) — локальний запуск за 60 секунд, Tunnel, Proxy та прямий Caddy
2. [Посібник з інтеграції Cloudflare](CLOUDFLARE.md) — Tunnel, Proxy, Origin CA, автоналаштування через API (Plan/Apply), Turnstile, WAF та скидання кешу
3. [Приховування Origin IP та OPSEC](HIDE-ORIGIN-IP.md) — модель загроз, порядок першого запуску, фаєрвол `DOCKER-USER`, пошук витоків і чесні обмеження
4. [Посібник із SEO та багатомовності](SEO.md) — структуровані дані, `hreflang`, генератор OG-зображень, IndexNow, редиректи та SEO-аудит
5. [Довідник конфігурації](CONFIGURATION.md) — усі змінні середовища (`SIMPLECMS_*`, Compose), підкоманди CLI та цілі `Makefile`
6. [Діагностика та вирішення проблем](TROUBLESHOOTING.md) — CSRF/сетап, Docker-профілі, помилки Cloudflare 521/522/525/526, SSE та локальні перевірки
7. [Модульна система та пресети](MODULES.md) — архітектура модулів, пресети (`minimal`/`blog`/`community`/`full`) і гід розробника
8. [Довідник EventBus](EVENTS.md) — каталог типізованих подій, структури, джерела та підписники
9. [Модель безпеки та приватність](SECURITY.md) — поділ сесій, RBAC `Can(...)`, Vault і зовнішній SMTP OPSEC
10. [Акаунти та модерація](ACCOUNTS.md) — ролі, як стати автором, перевірка заявок, скарги та відкати
11. [Рушій фону та сцени](BACKGROUNDS.md) — ліниве WebGL2-ядро, 14 сцен, ефекти подій, експорт PNG і власні сцени

## Структура репозиторію та локальні перевірки

```text
cmd/simplecms/        Single binary entrypoint & subcommands
internal/             Domain, SQLite repo, auth, CMS, Cloudflare, Turnstile, i18n, SEO, handlers
web/                  Embedded templates, locales (web/locales/*.json), CSS, JS
deploy/               Cloudflare CIDR Caddy snippet
scripts/              check-origin.sh, update-cf-ips.sh, check-i18n.sh, check-docs.sh
```

Перед надсиланням змін запускайте локальні перевірки, що повторюють CI GitHub Actions:

```bash
make scripts-check
make ci
```

Див. також [Специфікація OpenAPI](../../api/openapi.yaml) та [Ліцензія MIT](../../LICENSE).
