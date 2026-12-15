[English](../en/QUICKSTART.md) | [Русский](../ru/QUICKSTART.md) | [Français](../fr/QUICKSTART.md) | [Español](../es/QUICKSTART.md) | [Deutsch](../de/QUICKSTART.md) | [Українська](../uk/QUICKSTART.md) | [日本語](../ja/QUICKSTART.md)

# Быстрый старт за 5 минут

Поднимите рабочую систему **SimpleCMS** менее чем за 5 минут. Сначала выберите сценарий развёртывания и только затем настраивайте DNS или открывайте порты.

> **Предупреждение OPSEC (прочитайте до деплоя на публичный VPS):** Если нужно скрыть реальный IP сервера за Cloudflare, **сначала перенесите NS домена на Cloudflare и настройте файрвол**. Никогда не создавайте незапроксированную A-запись на новый VPS и не выпускайте публичный Let's Encrypt сертификат напрямую, если важна чистота истории DNS и Certificate Transparency. Подробнее см. [Скрытие Origin IP и OPSEC](HIDE-ORIGIN-IP.md).

## Выбор пути развёртывания

| Сценарий | Для чего подходит | Требования | Открытые порты на хосте | Раздел |
| :--- | :--- | :--- | :--- | :--- |
| **Попробовать локально (60 секунд)** | Тест и просмотр интерфейса | Go 1.26+ или Docker | `127.0.0.1:8080` | [Путь 1](#путь-1-попробовать-локально-за-60-секунд) |
| **Продакшен через Cloudflare Tunnel (рекомендуется)** | Публичный VPS со скрытым IP | Docker + токен Cloudflare Tunnel | **0 (нет открытых)** | [Путь 2](#путь-2-продакшен-через-cloudflare-tunnel) |
| **Продакшен через Cloudflare Proxy** | Прямой `:443` с белым списком CF IP | Docker + Origin CA cert + CF DNS | `80`, `443` | [Путь 3](#путь-3-продакшен-через-cloudflare-proxy) |
| **Без Cloudflare (прямой Caddy)** | Простой HTTPS через Let's Encrypt | Docker + домен на IP сервера | `80`, `443` | [Путь 4](#путь-4-прямой-caddy-без-cloudflare) |

## Путь 1: Попробовать локально за 60 секунд

**Требования:** Go `1.26+` и `make`, либо Docker с Compose v2.

Запуск из исходников через `make quickstart`:

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
make quickstart
```

Либо запуск без локальной сборки на готовом образе GHCR:

```bash
curl -fsSLO https://raw.githubusercontent.com/XC01Q/SimpleCMS/main/docker-compose.quickstart.yml
docker compose -f docker-compose.quickstart.yml up -d
```

Ожидаемый вывод:

```text
SimpleCMS quickstart listening at http://127.0.0.1:8080 (open /setup)
```

Проверка работоспособности (`/api/health`):

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

Ожидаемый JSON-ответ:

```json
{"status":"ok"}
```

Откройте `http://127.0.0.1:8080/setup` в браузере.

## Путь 2: Продакшен через Cloudflare Tunnel

**Требования:** чистый Linux VPS с Docker + Compose v2, NS домена на Cloudflare, исходящий HTTPS (`443`/UDP `7844`) разрешён, а входящие `:80/:443/:8080` полностью закрыты.

1. В **Cloudflare Zero Trust** создайте туннель и направьте Public Hostname (`example.com`) на тип `HTTP` и URL `http://simplecms:8080`.
2. Скопируйте `.env.example`, сгенерируйте секрет и впишите токен туннеля:

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

Задайте эти параметры в `.env`:

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_SECRET=<64-hex-chars-from-openssl>
SIMPLECMS_ADMIN_PATH=/_opsec-gate
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

3. Запустите профиль `tunnel` (`caddy` не стартует, порты на хосте не публикуются):

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

4. Проверьте работу внутри контейнера и отсутствие утечек IP с внешнего хоста:

```bash
docker compose exec simplecms wget -qO- http://127.0.0.1:8080/api/health
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Откройте `https://example.com/setup`.

## Путь 3: Продакшен через Cloudflare Proxy

**Требования:** VPS с Docker + Compose v2, правило `DOCKER-USER` / облачный файрвол только для IP Cloudflare на `80/443`, сертификат Origin CA в `./certs/origin.pem` и `./certs/origin.key`, режим SSL/TLS `Full (strict)`.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

После записи `SIMPLECMS_SECRET` в `.env` вычислите `SIMPLECMS_ORIGIN_AUTH_TOKEN`, обновите диапазоны IP Cloudflare и подготовьте запуск:

```bash
docker compose build simplecms
docker compose run --rm --no-deps -T simplecms origin-auth-token
./scripts/update-cf-ips.sh
```

Заполните `.env` (`SIMPLECMS_CF_MODE=proxy`, `SIMPLECMS_CF_ORIGIN_LOCK=true`, `SIMPLECMS_ORIGIN_AUTH_TOKEN=<token>`, `CADDYFILE=./Caddyfile.cloudflare`, `SIMPLECMS_DOMAIN=example.com`, `SIMPLECMS_BASE_URL=https://example.com`, `SIMPLECMS_SECURE_COOKIES=true`) и запустите стек:

```bash
docker compose --profile caddy up -d
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Подробности по автонастройке через API и Turnstile см. в [Интеграция с Cloudflare](CLOUDFLARE.md).

## Путь 4: Прямой Caddy без Cloudflare

**Требования:** VPS с открытыми портами `80` и `443`, DNS-записи `A`/`AAAA` направлены на IP сервера.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
./install.sh
```

Интерактивный установщик запросит домен, режим (`caddy` для автоматического Let's Encrypt), путь админки и сам поднимет `docker compose --profile caddy up --build -d`.

## Выбор пресета модулей

В SimpleCMS предусмотрены 4 готовых пресета — их можно выбрать в `/setup`, `./install.sh --preset=...`, через `SIMPLECMS_PRESET` или изменить по отдельности в `<ADMIN_PATH>/modules`:

| Пресет | Включённые модули | Фон по умолчанию | Для кого подходит |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` (только CSS) | Минималистичный личный блог |
| `blog` (по умолчанию) | `minimal` + `constructs`, `analytics`, `i18n`, `background` | `static` | Блог + портфолио и аналитика без регистрации |
| `community` | `blog` + `rbac`, `accounts`, `moderation`, `comments`, `reactions`, `notifications` | `static` | Мультиавторский портал с комментариями и ролями |
| `full` | `community` + `cloudflare` | `scene` (WebGL2) | Полная продакшен-конфигурация с Cloudflare и WebGL2 |

## Мастер установки и первая публикация Datalog

1. Перейдите на `/setup` (пока `settings.is_installed != "true"`, весь трафик перенаправляется туда).
2. Заполните разделы **Узел** (название, домен, подзаголовок, язык), **Профиль** (ник, стек, био, аватар с опцией Floyd-Steinberg Dither и баннер), **Администратор** (логин и надёжный пароль для Argon2id), **Тема** (`gnome-dark` по умолчанию или 4 других), **Пресет** (`minimal`, `blog`, `community` или `full`; также доступен через `./install.sh --preset=...`) и **Модули** (`DATALOGS`, `CONSTRUCTS`, `CLI`, `TELEMETRY`, `ANALYTICS`).
3. После сохранения `/setup` навсегда начинает отдавать `404 Not Found`.
4. Авторизуйтесь по вашему пути админки (по умолчанию `/_sysadmin` или заданному `SIMPLECMS_ADMIN_PATH`).
5. Создайте статью в **Datalogs**, переведите её в статус `published` и откройте `/` или `/{lang}/datalogs/<slug>`, чтобы увидеть готовый пост, JSON-LD и записи в RSS/Sitemap.

## Если что-то пошло не так

1. **Invalid CSRF token на `/setup`:** сайт открыт по `http://`, пока включён `SIMPLECMS_SECURE_COOKIES=true`. Для локального HTTP поставьте `false` или используйте HTTPS.
2. **Порты остались открыты в Docker:** UFW не фильтрует проброшенные Docker-порты; уберите публикацию портов, перейдите на `--profile tunnel` или настройте `DOCKER-USER`.
3. **Ошибки 521 / 522 / 525 / 526 на Cloudflare:** выбран неверный SSL-режим (`Flexible` даёт цикл редиректов) либо файрвол блокирует IP Cloudflare на `:443`.
4. **Предупреждение о `SIMPLECMS_SECRET` в админке Cloudflare:** задайте случайную строку минимум из 16 символов в `.env` для шифрования API-токена (AES-256-GCM).
5. **Самоблокировка Turnstile:** выполните `./simplecms turnstile disable` (или через `docker compose exec`) для немедленного отключения капчи в БД.
6. **Конфликт порта в `make quickstart`:** на `127.0.0.1:8080` уже запущен другой процесс; передайте `SIMPLECMS_ADDR=127.0.0.1:8090` или освободите порт.

Другие решения собраны в [Диагностика и решение проблем](TROUBLESHOOTING.md).

## Что дальше

- Настройте SEO-метаданные, IndexNow, редиректы и аудит в [Руководстве по SEO](SEO.md).
- Настройте 5 тем Cyber-GNOME, WebGL2-движок фона на 14 сцен (`scene` / `rotate` / `static` / `off`) с реакцией на события и CLI в [Руководстве по фону](BACKGROUNDS.md).
- Управляйте регистрацией, ролями, модерацией и уведомлениями через [Аккаунты и модерацию](ACCOUNTS.md).
- Делайте `.zip` бэкапы (`VACUUM INTO`), экспорт `.md` и обновления — см. [Обзор](README.md) и `<ADMIN_PATH>/settings`.
- Перед публикацией правок запускайте `make scripts-check` и `make ci`.

## Как включить регистрацию и RBAC

Выберите пресет `community` или `full` в `/setup` либо `<ADMIN_PATH>/modules`, переключите режим регистрации на `invite` (рекомендуется) или `open` в `<ADMIN_PATH>/users`, сгенерируйте одноразовый инвайт и проверьте `/register`.

```bash
# Example invite-enabled boot via environment variables
SIMPLECMS_PRESET=community ./simplecms
```
