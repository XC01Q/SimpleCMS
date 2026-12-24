[English](../en/SECURITY.md) | [Русский](../ru/SECURITY.md) | [Français](../fr/SECURITY.md) | [Español](../es/SECURITY.md) | [Deutsch](../de/SECURITY.md) | [Українська](../uk/SECURITY.md) | [日本語](../ja/SECURITY.md)

# Модель безопасности, сессии, RBAC и приватность

SimpleCMS полностью изолирует пользовательские сессии от админ-консоли, проверяет права через единую модель RBAC и защищает IP-адрес origin-сервера.

## 1. Разделение сессий и скрытый путь админки

- **Сессия администратора (`simplecms_session`):** `HttpOnly`, `SameSite=Strict`, действует строго на `<ADMIN_PATH>` (`SIMPLECMS_ADMIN_PATH`).
- **Сессия пользователя (`simplecms_user_session`):** `HttpOnly`, `SameSite=Lax`, подписывается отдельным ключом (`user_session_secret`). Кука пользователя не открывает `<ADMIN_PATH>`.
- **Отсутствие утечек:** экраны `/login`, `/register`, `/recover` и `/me` никогда не раскрывают и не редиректят на `SIMPLECMS_ADMIN_PATH`.

## 2. RBAC и защита от самоблокировки

- Все проверки прав проходят через `rbac.Service.Can(ctx, user, perm, resource)` и хелпер `{{if can .User "perm"}}`; прямое сравнение `.Role` запрещено AST-тестом.
- Система блокирует отзыв последнего активного права `role.manage` (`ErrSelfLockout`).

## 3. Пароли, rate limiter, Vault и recovery-коды

- Пароли (Argon2id) требуют длину от 10 символов, разные регистры, цифры и проверку по встроенному словарю слабых паролей.
- Вход и регистрация защищены двойным лимитером (суточный SHA-256 хеш IP + имя аккаунта) с прогрессивной задержкой и опциональной капчей Turnstile.
- Email опционален и шифруется AES-256-GCM (`SIMPLECMS_SECRET`); сброс пароля без почты работает через одноразовые recovery-коды.

## 4. Внешний SMTP и приватность данных (GDPR)

- Отправка почты возможна только через внешний SMTP-релей (`SIMPLECMS_SMTP_HOST`); локальные хосты блокируются для защиты IP сервера.
- `/me/export` выгружает JSON без хешей паролей и секретов; `/me/delete` каскадно удаляет аккаунт с выбором сохранения или удаления статей.

## 5. Модель угроз и зона ответственности оператора

| Угроза / ресурс | Что защищает SimpleCMS | Что остаётся на операторе |
| :--- | :--- | :--- |
| Перебор паролей и захват аккаунта | Argon2id, словарь слабых паролей, двойные лимитеры, Turnstile fail-closed, подписанные `HttpOnly`-куки | Использовать надёжные пароли (`>= 10` симв.), HTTPS и `SIMPLECMS_SECURE_COOKIES=true` |
| XSS, CSRF, SQLi, IDOR, открытый редирект | Параметризованные запросы SQLite, очистка `bluemonday`, строгий CSP `script-src 'self'`, CSRF-токены, RBAC `Can(...)` | Не отключать базовые middleware; проверять свои модули и сцены по `CONTRIBUTING.md` |
| Раскрытие IP-адреса origin-сервера | `X-Origin-Auth` Origin Lock, поддержка Tunnel без портов, скрытие заголовков сервера, отсутствие сырых IP, внешний SMTP | Перенести DNS в Cloudflare до первого старта, закрыть `:80/:443` через `DOCKER-USER`, проверять по [Hide Origin IP](HIDE-ORIGIN-IP.md) |
| Утечка секретов и бэкапы | Шифрование в Vault (`SIMPLECMS_SECRET`), очистка `/me/export` и SSE, обезличенная телеметрия | Хранить стойкий `SIMPLECMS_SECRET`, шифровать внешние бэкапы, сообщать об уязвимостях по [SECURITY.md](../../SECURITY.md) |

```bash
go test -v ./internal/rbac ./internal/accounts
go test -v ./internal/server -run TestAccountsRBACFullLifecycleE2E
```
