[English](../en/SECURITY.md) | [Русский](../ru/SECURITY.md) | [Français](../fr/SECURITY.md) | [Español](../es/SECURITY.md) | [Deutsch](../de/SECURITY.md) | [Українська](../uk/SECURITY.md) | [日本語](../ja/SECURITY.md)

# Модель безпеки, сесії, RBAC і приватність

SimpleCMS ізолює сесії користувачів від адмін-панелі, забезпечує єдині перевірки RBAC та захищає IP-адресу origin.

## 1. Подвійна ізоляція сесій і прихований шлях адмінки

- **Сесія адміна (`simplecms_session`):** `HttpOnly`, `SameSite=Strict`, діє виключно на `<ADMIN_PATH>`.
- **Сесія користувача (`simplecms_user_session`):** `HttpOnly`, `SameSite=Lax`, має окремий HMAC-ключ і ніколи не відкриває `<ADMIN_PATH>`.
- **Жодного витоку:** `/login`, `/register`, `/recover` та `/me` не розкривають `SIMPLECMS_ADMIN_PATH`.

## 2. Перевірки RBAC і захист від самоблокування

- Усі дозволи перевіряються через `rbac.Service.Can(...)` та `{{if can ...}}` (під контролем AST-тесту).
- Заборонено знімати останнє активне право `role.manage`.

## 3. Паролі, rate limiter, Vault і recovery-коди

- Argon2id (>= 10 символів + словник поширених паролів).
- Подвійне обмеження (добовий SHA-256 хеш IP + акаунт) із прогресивною затримкою та Turnstile.
- Опціональний email шифрується AES-256-GCM (`SIMPLECMS_SECRET`); відновлення без пошти працює через одноразові recovery-коди.

## 4. Зовнішній SMTP (OPSEC) і приватність даних

- Пошта надсилається лише через зовнішній SMTP-релей (локальні хости заблоковано задля приховування IP).
- `/me/export` експортує JSON без секретів; `/me/delete` видаляє акаунт зі збереженням чи видаленням постів на вибір.

## 5. Модель загроз і зона відповідальності оператора

| Загроза / ресурс | Що захищає SimpleCMS | Що залишається на операторові |
| :--- | :--- | :--- |
| Перебір паролів і захоплення акаунта | Argon2id, словник слабких паролів, подвійні лімітери, Turnstile fail-closed, підписані `HttpOnly`-куки | Надійні паролі (`>= 10` симв.), HTTPS і `SIMPLECMS_SECURE_COOKIES=true` |
| XSS, CSRF, SQLi, IDOR, відкритий редирект | Параметризовані запити SQLite, `bluemonday`, суворий CSP `script-src 'self'`, CSRF-токени, RBAC `Can(...)` | Не вимикати захисні middleware; перевіряти власні модулі за `CONTRIBUTING.md` |
| Виявлення IP-адреси origin-сервера | `X-Origin-Auth` Origin Lock, режим Tunnel без портів, приховані заголовки, відсутність сирих IP, зовнішній SMTP | Перенести DNS на Cloudflare до першого запуску, закрити `:80/:443` через `DOCKER-USER` ([Hide Origin IP](HIDE-ORIGIN-IP.md)) |
| Витік секретів і бекапи | Шифрування у Vault (`SIMPLECMS_SECRET`), очищені `/me/export` і SSE, знеособлена телеметрія | Зберігати стійкий `SIMPLECMS_SECRET`, шифрувати зовнішні бекапи, звітувати про вразливості через [SECURITY.md](../../SECURITY.md) |

```bash
go test -v ./internal/rbac ./internal/accounts
go test -v ./internal/server -run TestAccountsRBACFullLifecycleE2E
```
