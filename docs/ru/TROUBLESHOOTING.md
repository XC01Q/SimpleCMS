[English](../en/TROUBLESHOOTING.md) | [Русский](../ru/TROUBLESHOOTING.md) | [Français](../fr/TROUBLESHOOTING.md) | [Español](../es/TROUBLESHOOTING.md) | [Deutsch](../de/TROUBLESHOOTING.md) | [Українська](../uk/TROUBLESHOOTING.md) | [日本語](../ja/TROUBLESHOOTING.md)

# Диагностика и решение проблем

Быстрый разбор типичных проблем при установке, в Docker, с Cloudflare, интерфейсом, SEO и локальными проверками CI.

## 1. Мастер установки и авторизация

- **Ошибка Invalid CSRF token (`403`) на `/setup` или входе:** сайт открыт по обычному `http://`, пока активен `SIMPLECMS_SECURE_COOKIES=true`. Браузер не передаёт `Secure`-cookie по незашифрованному HTTP. Поставьте `SIMPLECMS_SECURE_COOKIES=false` для локального HTTP либо настройте HTTPS через Caddy/Cloudflare.
- **Маршрут `/setup` отдаёт `404`:** установка уже выполнена (`settings.is_installed = "true"`). Все параметры редактируются в `<ADMIN_PATH>/settings`.
- **Блокировка из-за Turnstile:** если капча блокирует вход или недоступен сервис Cloudflare, отключите Turnstile напрямую в SQLite:

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Or with local binary:
./simplecms turnstile disable
```

## 2. Docker и Origin Lock

- **Правила UFW не закрывают `:80` / `:443` / `:8080`:** Docker добавляет правила `NAT`/`FORWARD` до цепочки `INPUT`, с которой работает UFW. Используйте `--profile tunnel` (0 опубликованных портов) либо связку облачного файрвола и `DOCKER-USER` (см. [Скрытие Origin IP](HIDE-ORIGIN-IP.md)).
- **Предупреждение о `SIMPLECMS_SECRET` в админке Cloudflare:** пропишите в `.env` случайный ключ минимум из 16 символов для AES-256-GCM шифрования и постоянного `X-Origin-Auth`.
- **Ошибка прав записи SQLite/медиа в Docker:** контейнер запущен в read-only режиме от непривилегированного пользователя с томом `/data` (`simplecms_data`). Проверьте права доступа при ручном bind mount.

## 3. Проблемы с Cloudflare (HTTP 5xx и Proxy)

- **Цикл редиректов (`ERR_TOO_MANY_REDIRECTS`):** в Cloudflare выбран режим `Flexible`, а Caddy перенаправляет HTTP на HTTPS. Переключите SSL/TLS на `Full (strict)`.
- **Коды `521` или `522`:** файрвол или `DOCKER-USER` блокирует подсети Cloudflare на `:443`, либо устарел `deploy/cloudflare-ips.caddy`. Выполните `./scripts/update-cf-ips.sh` и проверьте `docker compose ps`.
- **Коды `525` или `526`:** отсутствуют или невалидны `./certs/origin.pem` и `./certs/origin.key` при включённом `Full (strict)`.
- **`VISIBLE_IP` показывает `127.0.0.1` или `172.18.x.x`:** проверьте передачу `header_up X-Origin-Auth` в `Caddyfile.cloudflare`, совпадение `SIMPLECMS_ORIGIN_AUTH_TOKEN` и наличие подсети Docker в `SIMPLECMS_TRUSTED_PROXIES`.

## 4. Интерфейс, генеративный фон и SSE

- **Генеративный фон автоматически перешёл в `static`:** штатная защита при `prefers-reduced-motion: reduce`, `navigator.connection.saveData`, `hardwareConcurrency <= 2`, ошибке Canvas 2D или длительности кадра > `24 мс`. Переключение доступно в HUD (`[BG: GEN|STATIC|OFF]`) и CLI (`bg generative`).
- **Разрыв SSE-лога раз в ~100 с за Cloudflare:** прокси Cloudflare закрывает неактивные потоки после ~100 секунд; браузерный `EventSource` переподключается автоматически.

- **Комментарии попадают на премодерацию или скрыта форма для гостей:** при `comments_premod_first_n > 0` или `comments_guest_enabled=true` новые/гостевые сообщения ждут одобрения в `<ADMIN_PATH>/comments`; гостям также нужны ключи Turnstile.
- **Email-уведомления не уходят:** loopback и приватные SMTP-хосты (`127.0.0.1`, `localhost`, частные сети) блокируются для защиты IP origin — укажите публичный внешний SMTP-релей (`SIMPLECMS_SMTP_HOST`) и `SIMPLECMS_SECRET`.

## 5. SEO, редиректы и локальные проверки CI

- **После смены URL статьи появился редирект:** SimpleCMS автоматически создаёт `301` при изменении слага опубликованного поста для сохранения позиций; управлять правилами можно в `<ADMIN_PATH>/seo` -> Редиректы.
- **Падение `./scripts/check-docs.sh` или `./scripts/check-i18n.sh`:** сохраняйте `.sh`-скрипты строго с переводами строк LF (`\n`) и проверяйте код локально перед коммитом:

```bash
make scripts-check
make ci
```
