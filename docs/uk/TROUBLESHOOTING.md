[English](../en/TROUBLESHOOTING.md) | [Русский](../ru/TROUBLESHOOTING.md) | [Français](../fr/TROUBLESHOOTING.md) | [Español](../es/TROUBLESHOOTING.md) | [Deutsch](../de/TROUBLESHOOTING.md) | [Українська](../uk/TROUBLESHOOTING.md) | [日本語](../ja/TROUBLESHOOTING.md)

# Діагностика та вирішення проблем

Швидкий розбір типових проблем під час встановлення, у Docker, з Cloudflare, інтерфейсом, SEO та локальними перевірками CI.

## 1. Майстер встановлення та авторизація

- **Помилка Invalid CSRF token (`403`) на `/setup` або вході:** сайт відкрито по звичайному `http://`, поки активний `SIMPLECMS_SECURE_COOKIES=true`. Браузер не передає `Secure`-cookie по незашифрованому HTTP. Вкажіть `SIMPLECMS_SECURE_COOKIES=false` для локального HTTP або налаштуйте HTTPS через Caddy/Cloudflare.
- **Маршрут `/setup` повертає `404`:** встановлення вже виконане (`settings.is_installed = "true"`). Усі параметри редагуються в `<ADMIN_PATH>/settings`.
- **Блокування через Turnstile:** якщо капча блокує вхід або недоступний сервіс Cloudflare, вимкніть Turnstile безпосередньо в SQLite:

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Or with local binary:
./simplecms turnstile disable
```

## 2. Docker та Origin Lock

- **Правила UFW не закривають `:80` / `:443` / `:8080`:** Docker додає правила `NAT`/`FORWARD` перед ланцюгом `INPUT`, з яким працює UFW. Використовуйте `--profile tunnel` (0 опублікованих портів) або поєднання хмарного фаєрволу і `DOCKER-USER` (див. [Приховування Origin IP](HIDE-ORIGIN-IP.md)).
- **Попередження про `SIMPLECMS_SECRET` в адмінці Cloudflare:** пропишіть у `.env` випадковий ключ мінімум із 16 символів для AES-256-GCM шифрування та сталого `X-Origin-Auth`.
- **Помилка прав запису SQLite/медіа у Docker:** контейнер запущений у read-only режимі від непривілейованого користувача з томом `/data` (`simplecms_data`). Перевірте права доступу при ручному bind mount.

## 3. Проблеми з Cloudflare (HTTP 5xx і Proxy)

- **Цикл редиректів (`ERR_TOO_MANY_REDIRECTS`):** у Cloudflare обрано режим `Flexible`, а Caddy перенаправляє HTTP на HTTPS. Перемкніть SSL/TLS на `Full (strict)`.
- **Коди `521` або `522`:** фаєрвол або `DOCKER-USER` блокує підмережі Cloudflare на `:443`, або застарів `deploy/cloudflare-ips.caddy`. Виконайте `./scripts/update-cf-ips.sh` і перевірте `docker compose ps`.
- **Коди `525` або `526`:** відсутні або невалідні `./certs/origin.pem` і `./certs/origin.key` при увімкненому `Full (strict)`.
- **`VISIBLE_IP` показує `127.0.0.1` або `172.18.x.x`:** перевірте передавання `header_up X-Origin-Auth` у `Caddyfile.cloudflare`, збіг `SIMPLECMS_ORIGIN_AUTH_TOKEN` та наявність підмережі Docker у `SIMPLECMS_TRUSTED_PROXIES`.

## 4. Інтерфейс, генеративний фон та SSE

- **Генеративний фон автоматично перейшов у `static`:** штатний захист при `prefers-reduced-motion: reduce`, `navigator.connection.saveData`, `hardwareConcurrency <= 2`, помилці Canvas 2D або тривалості кадру > `24 мс`. Перемикання доступне в HUD (`[BG: GEN|STATIC|OFF]`) і CLI (`bg generative`).
- **Розрив SSE-логу раз на ~100 с за Cloudflare:** проксі Cloudflare закриває неактивні потоки після ~100 секунд; браузерний `EventSource` перепідключається автоматично.

- **Коментарі очікують перевірки або немає форми для гостей:** за `comments_premod_first_n > 0` або `comments_guest_enabled=true` схвалюйте їх у `<ADMIN_PATH>/comments`; для гостей потрібні ключі Turnstile.
- **Email-сповіщення не надсилаються:** локальні/приватні SMTP-хости блокуються для захисту IP — налаштуйте публічний зовнішній SMTP-релей (`SIMPLECMS_SMTP_HOST`) і `SIMPLECMS_SECRET`.

## 5. SEO, редиректи та локальні перевірки CI

- **Після зміни URL статті з'явився редирект:** SimpleCMS автоматично створює `301` при зміні слагу опублікованого посту для збереження позицій; керувати правилами можна в `<ADMIN_PATH>/seo` -> Редиректи.
- **Падіння `./scripts/check-docs.sh` або `./scripts/check-i18n.sh`:** зберігайте `.sh`-скрипти строго з перенесеннями рядків LF (`\n`) і перевіряйте код локально перед комітом:

```bash
make scripts-check
make ci
```
