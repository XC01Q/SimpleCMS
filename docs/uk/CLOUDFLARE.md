[English](../en/CLOUDFLARE.md) | [Русский](../ru/CLOUDFLARE.md) | [Français](../fr/CLOUDFLARE.md) | [Español](../es/CLOUDFLARE.md) | [Deutsch](../de/CLOUDFLARE.md) | [Українська](../uk/CLOUDFLARE.md) | [日本語](../ja/CLOUDFLARE.md)

# Посібник з інтеграції Cloudflare

Покрокова інструкція з підключення **SimpleCMS** до Cloudflare: вибір режиму, підготовка домену, Тунель (Tunnel) і Проксі (Proxy), Origin Lock (`X-Origin-Auth`), автоналаштування через API, Turnstile, WAF, скидання кешу, реальний IP та діагностика помилок.

## 1. Порівняння режимів роботи

| Критерій | `tunnel` (Cloudflare Tunnel) | `proxy` (Caddy + Origin Lock) | `off` (Прямий Caddy) |
| :--- | :--- | :--- | :--- |
| **Вхідні порти на сервері** | **0 (усі закриті)** | `80`, `443` | `80`, `443` |
| **Приховування Origin IP** | Максимальне (лише вихідне з'єднання) | Високе (при закритому фаєрволі для не-CF IP) | Немає (IP видно в DNS) |
| **TLS на сервері** | Не потрібен | Сертифікат Cloudflare Origin CA (`/certs`) | Let's Encrypt через Caddy |
| **Складність експлуатації** | Низька (один токен тунелю) | Середня (Origin CA + `update-cf-ips.sh`) | Мінімальна |
| **Ліміти безкоштовного проксі Cloudflare** | Розрив неактивного SSE через ~100 с; завантаження до ~100 МБ | Те саме (~100 с для SSE, ~100 МБ завантаження) | Без обмежень проксі |

> **Про SSE і завантаження:** інтерфейс SimpleCMS автоматично перепідключає `EventSource`, якщо проксі Cloudflare розриває неактивний потік після ~100 секунд. Завантаження медіафайлів в адмінці вже обмежене значно нижче порогу в 100 МБ.

## 2. Підготовка домену та незворотний порядок дій

> **Критично:** перенесіть NS-сервери домену в Cloudflare **до того**, як створите `A`/`AAAA`-записи з реальним IP нового VPS. Історія DNS і журнали Certificate Transparency залишаються публічними назавжди. Детальніше у [Приховування Origin IP та OPSEC](HIDE-ORIGIN-IP.md).

Чого ніколи не можна робити до увімкнення проксування чи Tunnel:

1. Не створюйте запис DNS із сірою хмаринкою (DNS-only) на реальний IP сервера.
2. Не випускайте публічні сертифікати Let's Encrypt по HTTP-01 напряму з цього IP.
3. Не додавайте записи `MX`, `SPF` і піддомени `mail.`, що розкривають IP вебсервера.

## 3. Варіант 1 Cloudflare Tunnel

Режим Tunnel повністю позбавляє сервер відкритих вхідних веб-портів (`docker-compose.yml` запускає `cloudflared` у профілі `--profile tunnel`, а `caddy` залишається вимкненим).

1. У **Cloudflare Zero Trust -> Networks -> Tunnels -> Create a tunnel** оберіть **Cloudflared**, задайте назву та скопіюйте токен.
2. У розділі **Public Hostname** вкажіть домен `example.com`, тип `HTTP` та адресу `simplecms:8080`.
3. Додайте налаштування у `.env`:

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

4. Запустіть профіль `tunnel` і переконайтеся, що порти хоста не опубліковані:

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

5. Якщо токен тунелю втрачено або скомпрометовано, оновіть його у Zero Trust, підставте новий у `.env` і перестворіть `cloudflared`:

```bash
docker compose --profile tunnel up -d --force-recreate cloudflared
```

## 4. Варіант 2 Cloudflare Proxy та Origin Lock

Режим Proxy приймає вхідний трафік по `80`/`443` виключно з підмереж Cloudflare через `Caddyfile.cloudflare`, видаляє підроблений заголовок `X-Origin-Auth` від клієнта та підставляє HKDF-токен `SIMPLECMS_ORIGIN_AUTH_TOKEN`, який SimpleCMS перевіряє за константний час.

1. У **Cloudflare DNS** створіть `A`/`AAAA`/`CNAME` запис для `example.com` із **помаранчевою хмаринкою (Proxied)**.
2. У **SSL/TLS -> Overview** оберіть **Full (strict)**, а в **Edge Certificates** увімкніть **Always Use HTTPS** і **Minimum TLS Version: TLS 1.2**.
3. У **SSL/TLS -> Origin Server -> Create Certificate** збережіть ключі в `./certs/origin.pem` і `./certs/origin.key` (каталог `certs/` ігнорується git).
4. Згенеруйте `SIMPLECMS_ORIGIN_AUTH_TOKEN` на базі `SIMPLECMS_SECRET` (не коротше 16 символів):

```bash
docker compose build simplecms
ORIGIN_TOK=$(docker compose run --rm --no-deps -T simplecms origin-auth-token)
```

5. Пропишіть змінні у `.env`:

```env
SIMPLECMS_CF_MODE=proxy
SIMPLECMS_CF_ORIGIN_LOCK=true
SIMPLECMS_ORIGIN_AUTH_TOKEN=<ORIGIN_TOK>
SIMPLECMS_SECURE_COOKIES=true
CADDYFILE=./Caddyfile.cloudflare
SIMPLECMS_DOMAIN=example.com
SIMPLECMS_BASE_URL=https://example.com
```

6. Оновіть [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy) та запустіть профіль `caddy`:

```bash
./scripts/update-cf-ips.sh
docker compose --profile caddy up -d
```

7. Додайте `./scripts/update-cf-ips.sh` у cron, щоб актуальні підмережі Cloudflare оновлювалися без простою. Сам застосунок також оновлює список CIDR у пам'яті кожні 24 години.

## 5. API-токен та автоналаштування з адмінки

Відкрийте `<SIMPLECMS_ADMIN_PATH>/cloudflare` для перевірки прав токена, аналізу витоків IP, запуску безпечного read-only **Plan** і підтвердженого паролем **Apply**.

Мінімально необхідні права користувацького API-токена Cloudflare:

- `Zone -> Zone -> Read`
- `Zone -> DNS -> Edit`
- `Zone -> Zone Settings -> Edit` (SSL/TLS, Always Use HTTPS, Min TLS, опціональний HSTS)
- `Zone -> SSL and Certificates -> Edit` (випуск сертифіката Origin CA)
- `Zone -> Firewall Services -> Edit` (опціональне правило WAF для адмінки)
- `Zone -> Cache Purge -> Purge` (скидання кешу з розділу SEO)
- `Account -> Cloudflare Tunnel -> Edit` (створення тунелю з адмінки)
- `Account -> Turnstile -> Edit` (створення віджета Turnstile)

Гарантії безпеки:

- Токен зберігається в БД у зашифрованому вигляді (`AES-256-GCM` з HKDF від `SIMPLECMS_SECRET`); його збереження та запуск **Apply** вимагають повторного введення пароля адміністратора.
- **Plan** не надсилає змінних запитів і наочно показує відсутні права.
- Кнопка **Disconnect** видаляє зашифровані дані локально і не чіпає ресурси в Cloudflare (відкличте токен у панелі Cloudflare окремо).

## 6. Turnstile (капча) та аварійне вимкнення

Керування Turnstile розміщене на сторінці `<ADMIN_PATH>/cloudflare`, або задається через пріоритетні змінні `SIMPLECMS_TURNSTILE_SITEKEY` і `SIMPLECMS_TURNSTILE_SECRET`.

- Режими: `off`, `login`, `login+cli+setup`.
- Віджети: `managed`, `non-interactive`, `invisible` (тема наслідує `data-theme`).
- Захист входу працює в режимі **fail-closed**. У разі недоступності Cloudflare або втрати ключів вимкніть капчу локальною командою безпосередньо в SQLite:

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Local binary:
./simplecms turnstile disable
```

## 7. Правила WAF, Rate Limiting і кешування

1. **WAF Custom Rule:** якщо `URI Path starts with <ВАШ_SIMPLECMS_ADMIN_PATH>` -> **Managed Challenge** або обмеження **Block** за IP.
2. **Rate Limiting Rule:** обмежте `POST <ADMIN_PATH>/login` і `POST /api/cli` (наприклад, 10 запитів/хв з IP).
3. **Cache Rules:** кешуйте `/static/*`, `/media/*` і `/og/*` (Edge TTL 1 місяць); увімкніть **Bypass Cache** для `<ADMIN_PATH>*`, `/api/*`, `/setup*`.
4. **Скидання кешу (Purge Cache):** при підключеному токені з правом `Cache Purge` і `cf_zone_id` кеш скидається під час публікації автоматично та вручну на `<ADMIN_PATH>/seo`.

## 8. Перевірка Real IP, аналітики та Prometheus

У блоці `1. CLOUDFLARE_STATUS` на `<ADMIN_PATH>/cloudflare` показуються:

- `VISIBLE_IP`: реальна адреса відвідувача з `CF-Connecting-IP` (у режимах `proxy` та `tunnel` заголовок `X-Forwarded-For` ігнорується).
- `CF_RAY` і `CF_COUNTRY`: вузол edge та код країни.
- `CF_IP_RANGES`: кількість завантажених підмереж і час оновлення.

Ендпоінт `GET /metrics` працює лише за наявності `SIMPLECMS_METRICS_TOKEN`, інакше повертає звичайний `404`.

## 9. Діагностика частих помилок Cloudflare

| Симптом / Код | Ймовірна причина | Рішення |
| :--- | :--- | :--- |
| **HTTP 521 (Web server is down)** | SimpleCMS/Caddy зупинений, порт `:443` закритий або `DOCKER-USER` блокує CF | Перевірте `docker compose ps`, фаєрвол і [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy). |
| **HTTP 522 (Connection timed out)** | Хмарний фаєрвол відкидає вхідні пакети Cloudflare на `:443` | Дозвольте підмережі CF на TCP `443` або перейдіть на `--profile tunnel`. |
| **HTTP 525 / 526 (Помилка SSL)** | Режим `Full (strict)` за відсутності або прострочення `./certs/origin.pem` | Перевірте сертифікат/ключ Origin CA і режим `Full (strict)`. |
| **HTTP 1020 / Access Denied** | Запит заблокований правилом Cloudflare WAF або Zero Trust | Відкрийте **Security -> Events** у панелі Cloudflare. |
| **Цикл редиректів (`ERR_TOO_MANY_REDIRECTS`)** | Увімкнено режим SSL `Flexible`, а Caddy перенаправляє HTTP на HTTPS | Переведіть SSL/TLS у Cloudflare у режим `Full (strict)`. |
| **`VISIBLE_IP` показує `172.18.x.x` або `127.0.0.1`** | Не збігається `X-Origin-Auth` або підмережа Docker відсутня в `SIMPLECMS_TRUSTED_PROXIES` | Звірте `SIMPLECMS_ORIGIN_AUTH_TOKEN` і `SIMPLECMS_TRUSTED_PROXIES`. |
| **Розрив SSE кожні ~100 с** | Таймаут неактивного потоку на проксі Cloudflare (~100 с) | Штатна поведінка; клієнтський `EventSource` перепідключається сам. |
