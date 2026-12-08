# Cloudflare Integration Guide (SimpleCMS)

Подробное пошаговое руководство по подключению **SimpleCMS** к Cloudflare: от выбора режима и подготовки домена до WAF, Turnstile, Purge Cache и диагностики сбоев.

---

## 1. Выбор режима и сравнение

| Критерий | `tunnel` (Cloudflare Tunnel) | `proxy` (Caddy + Origin Lock) | `off` (Прямой Caddy) |
| :--- | :--- | :--- | :--- |
| **Входящие порты на сервере** | **0 (все закрыты)** | `80`, `443` | `80`, `443` |
| **Скрытие IP origin** | Максимальное (только исходящее соединение) | Высокое (при закрытом файрволе для не-CF IP) | Нет (IP в DNS A/AAAA) |
| **TLS на сервере** | Не требуется | Cloudflare Origin Certificate (`/certs`) | Let's Encrypt через Caddy |
| **Сложность** | Низкая (один токен туннеля) | Средняя (сертификат + `update-cf-ips.sh`) | Минимальная |
| **Ограничения бесплатного Cloudflare Proxy** | SSE-соединения обрываются при простое ~100 с; загрузка файлов через прокси ограничена ~100 МБ | То же (~100 с idle timeout SSE, ~100 МБ upload) | Без ограничений прокси CF |

> **Про SSE и загрузки:** интерфейс SimpleCMS автоматически переподключает `EventSource` при обрыве, однако учитывайте, что Cloudflare ограничивает размер тела запроса (на Free/Pro до 100 МБ) и разрывает неактивные потоки после ~100 секунд. В админке загрузка медиафайлов уже ограничена 8 МБ в HTTP-форме.

---

## 2. Подготовка домена и порядок действий

> **Критично (необратимо для истории DNS):** сначала перенесите DNS-зону на серверы имён Cloudflare **до того**, как добавите A/AAAA-записи с реальным IP вашего нового VPS. Подробнее см. [docs/HIDE-ORIGIN-IP.md](HIDE-ORIGIN-IP.md).

Что **нельзя** делать до включения проксирования/туннеля Cloudflare:
1. Не привязывайте домен к реальному IP без оранжевого облака (`Proxied`).
2. Не выпускайте публичные Let's Encrypt сертификаты по HTTP-01 напрямую с нового сервера, если цель — не попадать в публичные логи Certificate Transparency в связке со старым/текущим IP.
3. Не настраивайте почтовые записи (`MX`, `SPF`, `A mail.`) на IP веб-сервера SimpleCMS.

---

## 3. Вариант 1 — Cloudflare Tunnel (`--profile tunnel`)

Самый безопасный способ: на VPS не открыт ни один входящий HTTP/HTTPS-порт.

1. Откройте **Cloudflare Zero Trust → Networks → Tunnels → Create a tunnel**.
2. Выберите тип **Cloudflared**, дайте имя (например, `simplecms-node`), скопируйте токен `TUNNEL_TOKEN`.
3. В разделе **Public Hostname** укажите:
   - Domain: `example.com`
   - Service Type: `HTTP`
   - URL: `simplecms:8080`
4. Запишите переменные в `.env`:
   ```env
   SIMPLECMS_BASE_URL=https://example.com
   SIMPLECMS_SECURE_COOKIES=true
   SIMPLECMS_CF_MODE=tunnel
   SIMPLECMS_CF_ORIGIN_LOCK=true
   CLOUDFLARE_TUNNEL_TOKEN=<ваш_токен_туннеля>
   ```
5. Запустите профиль `tunnel` (сервис `caddy` не стартует и порты на хосте не публикуются):
   ```bash
   docker compose --profile tunnel up --build -d
   docker compose --profile tunnel ps
   ```
6. **Проверка:** ни один порт хоста не должен слушать снаружи (`docker compose --profile tunnel ps` показывает пустой столбец `PORTS`).
7. **Если токен туннеля скомпрометирован или потерян:** в Cloudflare Zero Trust удалите/отзовите старый туннель или нажмите *Refresh Token*, вставьте новый `CLOUDFLARE_TUNNEL_TOKEN` в `.env` и перезапустите:
   ```bash
   docker compose --profile tunnel up -d --force-recreate cloudflared
   ```

---

## 4. Вариант 2 — Cloudflare Proxy (`Caddyfile.cloudflare` + `X-Origin-Auth`)

Используется, когда нужен прямой проброс через порты `80`/`443` с жёсткой проверкой IP-адресов Cloudflare и криптографическим токеном `X-Origin-Auth`.

1. В **Cloudflare DNS** создайте `A` (или `CNAME`) запись для `example.com` с **оранжевым облаком (Proxied)**.
2. В **SSL/TLS → Overview** выберите режим **Full (strict)**, в **Edge Certificates** включите **Always Use HTTPS** и **Minimum TLS Version: TLS 1.2**.
3. В **SSL/TLS → Origin Server → Create Certificate** выпустите сертификат и сохраните на сервере в `./certs/origin.pem` и `./certs/origin.key` (каталог `certs/` добавлен в `.gitignore`).
4. Вычислите токен origin-аутентификации из вашего `SIMPLECMS_SECRET` (должен быть не короче 16 символов):
   ```bash
   docker compose build simplecms
   ORIGIN_TOK=$(docker compose run --rm --no-deps -T simplecms origin-auth-token)
   ```
5. В `.env` задайте:
   ```env
   SIMPLECMS_CF_MODE=proxy
   SIMPLECMS_CF_ORIGIN_LOCK=true
   SIMPLECMS_ORIGIN_AUTH_TOKEN=<значение_ORIGIN_TOK>
   SIMPLECMS_SECURE_COOKIES=true
   CADDYFILE=./Caddyfile.cloudflare
   SIMPLECMS_DOMAIN=example.com
   SIMPLECMS_BASE_URL=https://example.com
   ```
6. Актуализируйте [deploy/cloudflare-ips.caddy](../deploy/cloudflare-ips.caddy) и запустите стек:
   ```bash
   ./scripts/update-cf-ips.sh
   docker compose --profile caddy up -d
   ```
7. **Если Cloudflare добавил новые IP-диапазоны:** выполните `./scripts/update-cf-ips.sh` (удобно поставить в cron раз в сутки/неделю) — скрипт скачает `ips-v4`/`ips-v6`, проверит CIDR и без простоя перезагрузит `simplecms-caddy`. В самом приложении фоновый воркер тоже обновляет список каждые 24 часа (либо вручную кнопкой `[REFRESH_RANGES]` в админке).

---

## 5. API-токен и автонастройка через `/_sysadmin/cloudflare`

Страница управления Cloudflare (на вашем `<SIMPLECMS_ADMIN_PATH>/cloudflare`) умеет проводить read-only **Plan** и подтверждаемый паролем **Apply**.

### Минимальные права Cloudflare API Token (Scope: конкретная зона / аккаунт)
- `Zone` → `Zone` → `Read`
- `Zone` → `DNS` → `Edit`
- `Zone` → `Zone Settings` → `Edit` (SSL/TLS, Always Use HTTPS, Min TLS, HSTS)
- `Zone` → `SSL and Certificates` → `Edit` (Origin CA сертификат)
- `Zone` → `Firewall Services` → `Edit` (опциональное WAF-правило для админки)
- `Zone` → `Cache Purge` → `Purge` (кнопка Purge Cache из SEO-панели)
- `Account` → `Cloudflare Tunnel` → `Edit` (если используете автосоздание туннеля)
- `Account` → `Turnstile` → `Edit` (если используете автосоздание виджета Turnstile)

Токен шифруется на диске (`AES-256-GCM` от `SIMPLECMS_SECRET`) и сохраняется только после повторного ввода пароля администратора.
- **Plan (Dry Run):** проверяет доступные права, наличие утечек IP в DNS и показывает таблицу планируемых изменений без записи в Cloudflare.
- **Apply:** применяет только выбранные галочки. Приложение **не удаляет** существующие DNS-записи других поддоменов и не меняет NS-серверы регистратора.
- **Отзыв токена:** нажмите `[DISCONNECT]` в админке и отзовите токен в **Cloudflare Dashboard → My Profile → API Tokens**.

---

## 6. Turnstile (капча) и аварийное восстановление

Настройка в `<ADMIN_PATH>/cloudflare` или через `SIMPLECMS_TURNSTILE_SITEKEY` / `SIMPLECMS_TURNSTILE_SECRET` (env приоритетнее БД):
- Режимы: `off`, `login`, `login+cli+setup`.
- Виджеты: `managed`, `non-interactive`, `invisible`.
- **Аварийное отключение при самоблокировке / недоступности Cloudflare:**
  ```bash
  docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
  # или для локального бинарника:
  ./simplecms turnstile disable
  ```

---

## 7. Рекомендации по Cloudflare WAF и Cache Rules

1. **WAF Custom Rule для админки:**
   - If `URI Path` starts with `<ВАШ_SIMPLECMS_ADMIN_PATH>` (например `/_opsec-gate`), Action: **Managed Challenge** (или **Block** по вашему списку IP / Country).
2. **Rate Limiting Rule:**
   - Ограничьте `POST <ADMIN_PATH>/login` и `POST /api/cli` (например, 10 запросов за 1 минуту с IP).
3. **Cache Rules:**
   - Кэшируйте `/static/*`, `/media/*` и `/og/*` (Edge Cache TTL: 1 month).
   - Установите **Bypass Cache** для `<ADMIN_PATH>*`, `/api/*`, `/setup*`.
4. **Purge Cache из админки:** при подключённом API-токене и `cf_zone_id` на вкладке `<ADMIN_PATH>/seo` появляется блок `#tab-cloudflare` (сброс кэша при публикации статей происходит автоматически, а также вручную кнопкой `[PURGE_CORE_ROUTES]`).

---

## 8. Проверка Real IP, аналитики и Prometheus

Откройте `<ADMIN_PATH>/cloudflare` — блок `1. CLOUDFLARE_STATUS` отображает:
- `VISIBLE_IP` — реальный IP посетителя из `CF-Connecting-IP` (в режимах `proxy`/`tunnel` `X-Forwarded-For` не принимается);
- `CF_RAY` и `CF_COUNTRY`;
- `CF_IP_RANGES` — количество активных CIDR и дату последнего обновления.

Метрики `GET /metrics` доступны только по `Authorization: Bearer <SIMPLECMS_METRICS_TOKEN>` (без токена или с неверным токеном маршрут отдаёт обычный `404`).

---

## 9. Диагностика типовых проблем

| Симптом / Код | Вероятная причина | Решение |
| :--- | :--- | :--- |
| **HTTP 521 (Web server is down)** | Caddy/SimpleCMS не запущен, не открыт порт для CF IP (в Proxy) или несовместимые правила `DOCKER-USER` | Проверьте `docker compose ps`, файрвол и разрешённые IP в `deploy/cloudflare-ips.caddy`. |
| **HTTP 522 (Connection timed out)** | Хост-файрвол отбрасывает пакеты Cloudflare на `:443` | Разрешите входящий `443` от Cloudflare IP или перейдите на режим `tunnel`. |
| **HTTP 525 / 526 (SSL handshake / Invalid cert)** | Режим SSL `Full (strict)` при отсутствующем/просроченном `./certs/origin.pem` или при прокси без TLS | Проверьте наличие валидных `./certs/origin.pem` и `./certs/origin.key` и настройки SSL `Full (strict)`. |
| **HTTP 1020 / Access Denied** | Сработало правило WAF Cloudflare или заблокирован сам запрос на уровне Zero Trust | Проверьте **Security → Events** в Cloudflare Dashboard. |
| **Redirect Loop (`ERR_TOO_MANY_REDIRECTS`)** | В Cloudflare выбран режим **Flexible**, а Caddy перенаправляет HTTP→HTTPS | Переключите SSL/TLS в Cloudflare на **Full (strict)**. |
| **В `VISIBLE_IP` отображается `172.18.x.x` / `127.0.0.1`** | Не передаётся `X-Origin-Auth`, либо IP Docker-моста не входит в `SIMPLECMS_TRUSTED_PROXIES` | Проверьте совпадение `SIMPLECMS_ORIGIN_AUTH_TOKEN` и `SIMPLECMS_TRUSTED_PROXIES`. |
| **SSE-лог обрывается каждые ~100 с** | Таймаут неактивных прокси-соединений Cloudflare (~100 с) | Это штатное ограничение Cloudflare; клиентский `EventSource` переподключается автоматически. |
