[English](../en/QUICKSTART.md) | [Русский](../ru/QUICKSTART.md) | [Français](../fr/QUICKSTART.md) | [Español](../es/QUICKSTART.md) | [Deutsch](../de/QUICKSTART.md) | [Українська](../uk/QUICKSTART.md) | [日本語](../ja/QUICKSTART.md)

# Швидкий старт за 5 хвилин

Підніміть робочу систему **SimpleCMS** менш ніж за 5 хвилин. Спочатку оберіть сценарій розгортання і лише потім налаштовуйте DNS або відкривайте порти.

> **Попередження OPSEC (прочитайте до деплою на публічний VPS):** Якщо потрібно приховати реальний IP сервера за Cloudflare, **спочатку перенесіть NS домену на Cloudflare і налаштуйте фаєрвол**. Ніколи не створюйте непроксованих A-записів на новий VPS і не випускайте публічний сертифікат Let's Encrypt напряму, якщо важлива чистота історії DNS та Certificate Transparency. Детальніше див. [Приховування Origin IP та OPSEC](HIDE-ORIGIN-IP.md).

## Вибір шляху розгортання

| Сценарій | Для чого підходить | Вимоги | Відкриті порти на хості | Розділ |
| :--- | :--- | :--- | :--- | :--- |
| **Спробувати локально (60 секунд)** | Тест і перегляд інтерфейсу | Go 1.26+ або Docker | `127.0.0.1:8080` | [Шлях 1](#шлях-1-спробувати-локально-за-60-секунд) |
| **Продакшен через Cloudflare Tunnel (рекомендовано)** | Публічний VPS із прихованим IP | Docker + токен Cloudflare Tunnel | **0 (немає відкритих)** | [Шлях 2](#шлях-2-продакшен-через-cloudflare-tunnel) |
| **Продакшен через Cloudflare Proxy** | Прямий `:443` із білим списком CF IP | Docker + Origin CA cert + CF DNS | `80`, `443` | [Шлях 3](#шлях-3-продакшен-через-cloudflare-proxy) |
| **Без Cloudflare (прямий Caddy)** | Простий HTTPS через Let's Encrypt | Docker + домен на IP сервера | `80`, `443` | [Шлях 4](#шлях-4-прямий-caddy-без-cloudflare) |

## Шлях 1 Спробувати локально за 60 секунд

**Вимоги:** Go `1.26+` та `make`, або Docker із Compose v2.

Запуск із вихідного коду через `make quickstart`:

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
make quickstart
```

Або запуск без локальної збірки на готовому образі GHCR:

```bash
curl -fsSLO https://raw.githubusercontent.com/XC01Q/SimpleCMS/main/docker-compose.quickstart.yml
docker compose -f docker-compose.quickstart.yml up -d
```

Очікуваний вивід:

```text
SimpleCMS quickstart listening at http://127.0.0.1:8080 (open /setup)
```

Перевірка стану (`/api/health`):

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

Очікуваний JSON:

```json
{"status":"ok"}
```

Відкрийте `http://127.0.0.1:8080/setup` у браузері.

## Шлях 2 Продакшен через Cloudflare Tunnel

**Вимоги:** чистий Linux VPS із Docker + Compose v2, NS домену на Cloudflare, вихідний HTTPS (`443`/UDP `7844`) дозволений, а вхідні `:80/:443/:8080` повністю закриті.

1. У **Cloudflare Zero Trust** створіть тунель і спрямуйте Public Hostname (`example.com`) на тип `HTTP` та URL `http://simplecms:8080`.
2. Скопіюйте `.env.example`, згенеруйте секрет і впишіть токен тунелю:

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

Задайте ці параметри у `.env`:

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_SECRET=<64-hex-chars-from-openssl>
SIMPLECMS_ADMIN_PATH=/_opsec-gate
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

3. Запустіть профіль `tunnel` (`caddy` не запускається, порти на хості не публікуються):

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

4. Перевірте роботу всередині контейнера та відсутність витоків IP із зовнішнього хоста:

```bash
docker compose exec simplecms wget -qO- http://127.0.0.1:8080/api/health
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Відкрийте `https://example.com/setup`.

## Шлях 3 Продакшен через Cloudflare Proxy

**Вимоги:** VPS із Docker + Compose v2, правило `DOCKER-USER` / хмарний фаєрвол лише для IP Cloudflare на `80/443`, сертифікат Origin CA у `./certs/origin.pem` і `./certs/origin.key`, режим SSL/TLS `Full (strict)`.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

Після запису `SIMPLECMS_SECRET` у `.env` обчисліть `SIMPLECMS_ORIGIN_AUTH_TOKEN`, оновіть діапазони IP Cloudflare і підготуйте запуск:

```bash
docker compose build simplecms
docker compose run --rm --no-deps -T simplecms origin-auth-token
./scripts/update-cf-ips.sh
```

Заповніть `.env` (`SIMPLECMS_CF_MODE=proxy`, `SIMPLECMS_CF_ORIGIN_LOCK=true`, `SIMPLECMS_ORIGIN_AUTH_TOKEN=<token>`, `CADDYFILE=./Caddyfile.cloudflare`, `SIMPLECMS_DOMAIN=example.com`, `SIMPLECMS_BASE_URL=https://example.com`, `SIMPLECMS_SECURE_COOKIES=true`) і запустіть стек:

```bash
docker compose --profile caddy up -d
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

Деталі щодо автоналаштування через API та Turnstile див. у [Посібник з інтеграції Cloudflare](CLOUDFLARE.md).

## Шлях 4 Прямий Caddy без Cloudflare

**Вимоги:** VPS із відкритими портами `80` та `443`, DNS-записи `A`/`AAAA` спрямовані на IP сервера.

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
./install.sh
```

Інтерактивний інсталятор запитає домен, режим (`caddy` для автоматичного Let's Encrypt), шлях адмінки та сам підніме `docker compose --profile caddy up --build -d`.

## Вибір пресету модулів

SimpleCMS пропонує 4 готові пресети через `/setup`, `./install.sh --preset=...` або `SIMPLECMS_PRESET` (їх можна змінити будь-коли в `<ADMIN_PATH>/modules`):

| Пресет | Увімкнені модулі | Типовий фон | Для чого підходить |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` (лише CSS) | Легкий персональний блог |
| `blog` (типовий) | `minimal` + `constructs`, `analytics`, `i18n`, `background` | `static` | Блог + портфоліо та аналітика без реєстрації |
| `community` | `blog` + `rbac`, `accounts`, `moderation`, `comments`, `reactions`, `notifications` | `static` | Спільнота з авторами, коментарями та ролями |
| `full` | `community` + `cloudflare` | `scene` (WebGL2) | Повна продакшен-збірка з Cloudflare і WebGL2 |

## Майстер встановлення та перша публікація Datalog

1. Перейдіть на `/setup` (поки `settings.is_installed != "true"`, увесь трафік перенаправляється туди).
2. Заповніть розділи **Вузол** (назва, домен, підзаголовок, мова), **Профіль** (ім'я, стек, біо, аватар з опцією Dither (Floyd-Steinberg) і банер), **Адміністратор** (логін і надійний пароль для Argon2id), **Тема** (`gnome-dark` за замовчуванням або 4 інші), **Пресет** (`minimal`, `blog`, `community`, `full` або `./install.sh --preset=...`) та **Модулі** (`DATALOGS`, `CONSTRUCTS`, `CLI`, `TELEMETRY`, `ANALYTICS`).
3. Після збереження `/setup` назавжди починає повертати `404 Not Found`.
4. Авторизуйтесь за вашим шляхом адмінки (за замовчуванням `/_sysadmin` або заданим `SIMPLECMS_ADMIN_PATH`).
5. Створіть статтю у **Datalogs**, переведіть її у статус `published` і відкрийте `/` або `/{lang}/datalogs/<slug>`, щоб побачити готову публікацію, JSON-LD і записи в RSS/Sitemap.

## Якщо щось пішло не так

1. **Invalid CSRF token на `/setup`:** сайт відкрито по `http://`, поки увімкнено `SIMPLECMS_SECURE_COOKIES=true`. Для локального HTTP вкажіть `false` або використовуйте HTTPS.
2. **Порти залишилися відкритими у Docker:** UFW не фільтрує прокинуті Docker-порти; приберіть публікацію портів, перейдіть на `--profile tunnel` або налаштуйте `DOCKER-USER`.
3. **Помилки 521 / 522 / 525 / 526 на Cloudflare:** обрано хибний режим SSL (`Flexible` спричиняє цикл редиректів) або фаєрвол блокує IP Cloudflare на `:443`.
4. **Попередження про `SIMPLECMS_SECRET` в адмінці Cloudflare:** задайте випадковий рядок мінімум із 16 символів у `.env` для шифрування API-токена (AES-256-GCM).
5. **Самоблокування Turnstile:** виконайте `./simplecms turnstile disable` (або через `docker compose exec`) для негайного вимкнення капчі в БД.
6. **Конфлікт порту в `make quickstart`:** на `127.0.0.1:8080` вже працює інший процес; передайте `SIMPLECMS_ADDR=127.0.0.1:8090` або звільніть порт.

Інші рішення зібрані в [Діагностика та вирішення проблем](TROUBLESHOOTING.md).

## Що далі

- Налаштуйте SEO-метадані, IndexNow, редиректи та аудит у [Посібнику із SEO](SEO.md).
- Налаштуйте 5 тем Cyber-GNOME, WebGL2-рушій фону на 14 сцен (`scene` / `rotate` / `static` / `off`) з ефектами подій та CLI у [Посібнику з фону](BACKGROUNDS.md).
- Керуйте реєстрацією, ролями, модерацією та сповіщеннями через [Акаунти та модерацію](ACCOUNTS.md).
- Виконуйте `.zip` бекапи (`VACUUM INTO`), експорт `.md` та оновлення через [Огляд](README.md) і `<ADMIN_PATH>/settings`.
- Перед публікацією змін запускайте `make scripts-check` та `make ci`.

## Як увімкнути реєстрацію та RBAC

Оберіть пресет `community` чи `full` у `/setup` або `<ADMIN_PATH>/modules`, перемкніть режим реєстрації на `invite` чи `open` у `<ADMIN_PATH>/users`, створіть одноразовий інвайт і перевірте `/register`.

```bash
# Example invite-enabled boot via environment variables
SIMPLECMS_PRESET=community ./simplecms
```
