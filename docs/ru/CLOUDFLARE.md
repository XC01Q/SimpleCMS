[English](../en/CLOUDFLARE.md) | [Русский](../ru/CLOUDFLARE.md) | [Français](../fr/CLOUDFLARE.md) | [Español](../es/CLOUDFLARE.md) | [Deutsch](../de/CLOUDFLARE.md) | [Українська](../uk/CLOUDFLARE.md) | [日本語](../ja/CLOUDFLARE.md)

# Руководство по интеграции с Cloudflare

Пошаговая инструкция по подключению **SimpleCMS** к Cloudflare: выбор режима, подготовка домена, Tunnel и Proxy, Origin Lock (`X-Origin-Auth`), автонастройка по API, Turnstile, WAF, сброс кэша, реальный IP и диагностика ошибок.

## 1. Сравнение режимов работы

| Критерий | `tunnel` (Cloudflare Tunnel) | `proxy` (Caddy + Origin Lock) | `off` (Прямой Caddy) |
| :--- | :--- | :--- | :--- |
| **Входящие порты на сервере** | **0 (все закрыты)** | `80`, `443` | `80`, `443` |
| **Скрытие Origin IP** | Максимальное (только исходящее подключение) | Высокое (при закрытом файрволе для не-CF IP) | Нет (IP виден в DNS) |
| **TLS на сервере** | Не требуется | Сертификат Cloudflare Origin CA (`/certs`) | Let's Encrypt через Caddy |
| **Сложность эксплуатации** | Низкая (один токен туннеля) | Средняя (Origin CA + `update-cf-ips.sh`) | Минимальная |
| **Лимиты бесплатного прокси Cloudflare** | Разрыв неактивного SSE через ~100 с; загрузка до ~100 МБ | То же (~100 с для SSE, ~100 МБ для загрузки) | Без ограничений прокси |

> **Про SSE и загрузки:** интерфейс SimpleCMS автоматически переподключает `EventSource`, если прокси Cloudflare разрывает неактивный поток после ~100 секунд. Загрузка медиафайлов в админке уже ограничена заметно ниже порога в 100 МБ.

## 2. Подготовка домена и необратимый порядок действий

> **Критично:** перенесите NS-серверы домена в Cloudflare **до того**, как создадите `A`/`AAAA` записи с реальным IP нового VPS. История DNS и журналы Certificate Transparency остаются публичными навсегда. Подробнее в [Скрытие Origin IP и OPSEC](HIDE-ORIGIN-IP.md).

Чего никогда нельзя делать до включения проксирования или Tunnel:

1. Не создавайте запись DNS с серым облаком (DNS-only) на реальный IP сервера.
2. Не выпускайте публичные сертификаты Let's Encrypt по HTTP-01 напрямую с этого IP.
3. Не добавляйте записи `MX`, `SPF` и поддомены `mail.`, раскрывающие IP веб-сервера.

## 3. Вариант 1: Cloudflare Tunnel

Режим Tunnel полностью избавляет сервер от открытых входящих веб-портов (`docker-compose.yml` запускает `cloudflared` в профиле `--profile tunnel`, а `caddy` остаётся выключенным).

1. В **Cloudflare Zero Trust -> Networks -> Tunnels -> Create a tunnel** выберите **Cloudflared**, задайте имя и скопируйте токен.
2. В разделе **Public Hostname** укажите домен `example.com`, тип `HTTP` и адрес `simplecms:8080`.
3. Добавьте настройки в `.env`:

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

4. Запустите профиль `tunnel` и убедитесь, что порты хоста не опубликованы:

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

5. Если токен туннеля потерян или скомпрометирован, обновите его в Zero Trust, подставьте новый в `.env` и пересоздайте `cloudflared`:

```bash
docker compose --profile tunnel up -d --force-recreate cloudflared
```

## 4. Вариант 2: Cloudflare Proxy и Origin Lock

Режим Proxy принимает входящий трафик по `80`/`443` исключительно из подсетей Cloudflare через `Caddyfile.cloudflare`, удаляет поддельный заголовок `X-Origin-Auth` от клиента и подставляет HKDF-токен `SIMPLECMS_ORIGIN_AUTH_TOKEN`, который SimpleCMS проверяет за константное время.

1. В **Cloudflare DNS** создайте `A`/`AAAA`/`CNAME` запись для `example.com` с **оранжевым облаком (Proxied)**.
2. В **SSL/TLS -> Overview** выберите **Full (strict)**, а в **Edge Certificates** включите **Always Use HTTPS** и **Minimum TLS Version: TLS 1.2**.
3. В **SSL/TLS -> Origin Server -> Create Certificate** сохраните ключи в `./certs/origin.pem` и `./certs/origin.key` (каталог `certs/` игнорируется git).
4. Сгенерируйте `SIMPLECMS_ORIGIN_AUTH_TOKEN` на базе `SIMPLECMS_SECRET` (не короче 16 символов):

```bash
docker compose build simplecms
ORIGIN_TOK=$(docker compose run --rm --no-deps -T simplecms origin-auth-token)
```

5. Пропишите переменные в `.env`:

```env
SIMPLECMS_CF_MODE=proxy
SIMPLECMS_CF_ORIGIN_LOCK=true
SIMPLECMS_ORIGIN_AUTH_TOKEN=<ORIGIN_TOK>
SIMPLECMS_SECURE_COOKIES=true
CADDYFILE=./Caddyfile.cloudflare
SIMPLECMS_DOMAIN=example.com
SIMPLECMS_BASE_URL=https://example.com
```

6. Обновите [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy) и запустите профиль `caddy`:

```bash
./scripts/update-cf-ips.sh
docker compose --profile caddy up -d
```

7. Добавьте `./scripts/update-cf-ips.sh` в cron, чтобы актуальные подсети Cloudflare обновлялись без простоя. Само приложение также обновляет список CIDR в памяти каждые 24 часа.

## 5. API-токен и автонастройка из админки

Откройте `<SIMPLECMS_ADMIN_PATH>/cloudflare` для проверки прав токена, анализа утечек IP, запуска безопасного read-only **Plan** и подтверждённого паролем **Apply**.

Минимально необходимые права пользовательского API-токена Cloudflare:

- `Zone -> Zone -> Read`
- `Zone -> DNS -> Edit`
- `Zone -> Zone Settings -> Edit` (SSL/TLS, Always Use HTTPS, Min TLS, опциональный HSTS)
- `Zone -> SSL and Certificates -> Edit` (выпуск сертификата Origin CA)
- `Zone -> Firewall Services -> Edit` (опциональное правило WAF для админки)
- `Zone -> Cache Purge -> Purge` (сброс кэша из раздела SEO)
- `Account -> Cloudflare Tunnel -> Edit` (создание туннеля из админки)
- `Account -> Turnstile -> Edit` (создание виджета Turnstile)

Гарантии безопасности:

- Токен хранится в БД в зашифрованном виде (`AES-256-GCM` с HKDF от `SIMPLECMS_SECRET`); его сохранение и запуск **Apply** требуют повторного ввода пароля администратора.
- **Plan** не отправляет изменяющих запросов и наглядно показывает недостающие права.
- Кнопка **Disconnect** удаляет зашифрованные данные локально и не трогает ресурсы в Cloudflare (отзовите токен в панели Cloudflare отдельно).

## 6. Turnstile (капча) и аварийное отключение

Управление Turnstile находится на странице `<ADMIN_PATH>/cloudflare`, либо задаётся через приоритетные переменные `SIMPLECMS_TURNSTILE_SITEKEY` и `SIMPLECMS_TURNSTILE_SECRET`.

- Режимы: `off`, `login`, `login+cli+setup`.
- Виджеты: `managed`, `non-interactive`, `invisible` (тема следует `data-theme`).
- Защита входа работает в режиме **fail-closed**. При недоступности Cloudflare или потере ключей отключите капчу локальной командой по SQLite:

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Local binary:
./simplecms turnstile disable
```

## 7. Правила WAF, Rate Limiting и кэширование

1. **WAF Custom Rule:** если `URI Path starts with <ВАШ_SIMPLECMS_ADMIN_PATH>` -> **Managed Challenge** или ограничение **Block** по IP.
2. **Rate Limiting Rule:** ограничьте `POST <ADMIN_PATH>/login` и `POST /api/cli` (например, 10 запросов/мин с IP).
3. **Cache Rules:** кэшируйте `/static/*`, `/media/*` и `/og/*` (Edge TTL 1 месяц); включите **Bypass Cache** для `<ADMIN_PATH>*`, `/api/*`, `/setup*`.
4. **Сброс кэша (Purge Cache):** при подключённом токене с правом `Cache Purge` и `cf_zone_id` кэш сбрасывается при публикации автоматически и вручную на `<ADMIN_PATH>/seo`.

## 8. Проверка Real IP, аналитики и Prometheus

В блоке `1. CLOUDFLARE_STATUS` на `<ADMIN_PATH>/cloudflare` отображаются:

- `VISIBLE_IP`: реальный адрес посетителя из `CF-Connecting-IP` (в режимах `proxy` и `tunnel` заголовок `X-Forwarded-For` игнорируется).
- `CF_RAY` и `CF_COUNTRY`: точка присутствия и код страны.
- `CF_IP_RANGES`: число загруженных подсетей и время обновления.

Эндпоинт `GET /metrics` работает только при заданном `SIMPLECMS_METRICS_TOKEN`, иначе возвращает обычный `404`.

## 9. Диагностика частых ошибок Cloudflare

| Симптом / Код | Вероятная причина | Решение |
| :--- | :--- | :--- |
| **HTTP 521 (Web server is down)** | SimpleCMS/Caddy остановлен, порт `:443` закрыт или `DOCKER-USER` режет CF | Проверьте `docker compose ps`, файрвол и [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy). |
| **HTTP 522 (Connection timed out)** | Облачный файрвол отбрасывает входящие пакеты Cloudflare на `:443` | Разрешите подсети CF на TCP `443` или перейдите на `--profile tunnel`. |
| **HTTP 525 / 526 (Ошибка SSL)** | Режим `Full (strict)` при отсутствии или истечении `./certs/origin.pem` | Проверьте сертификат/ключ Origin CA и режим `Full (strict)`. |
| **HTTP 1020 / Access Denied** | Запрос заблокирован правилом Cloudflare WAF или Zero Trust | Откройте **Security -> Events** в панели Cloudflare. |
| **Цикл редиректов (`ERR_TOO_MANY_REDIRECTS`)** | Включён режим SSL `Flexible`, а Caddy перенаправляет HTTP на HTTPS | Переведите SSL/TLS в Cloudflare в режим `Full (strict)`. |
| **`VISIBLE_IP` показывает `172.18.x.x` или `127.0.0.1`** | Не совпадает `X-Origin-Auth` либо подсеть Docker не в `SIMPLECMS_TRUSTED_PROXIES` | Сверьте `SIMPLECMS_ORIGIN_AUTH_TOKEN` и `SIMPLECMS_TRUSTED_PROXIES`. |
| **Обрыв SSE каждые ~100 с** | Таймаут неактивного потока на прокси Cloudflare (~100 с) | Штатное поведение; клиентский `EventSource` переподключается сам. |
