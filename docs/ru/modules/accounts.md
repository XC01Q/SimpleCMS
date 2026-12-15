[English](../../en/modules/accounts.md) | [Русский](../../ru/modules/accounts.md) | [Français](../../fr/modules/accounts.md) | [Español](../../es/modules/accounts.md) | [Deutsch](../../de/modules/accounts.md) | [Українська](../../uk/modules/accounts.md) | [日本語](../../ja/modules/accounts.md)

# `accounts` — Аккаунты и личный кабинет (`accounts`)

Добавляет регистрацию (`closed`, `invite`, `open`), изолированные пользовательские сессии (`simplecms_user_session`), кабинет `/me`, одноразовые recovery-коды, экспорт JSON и каскадное удаление.

## 1. Что делает модуль

- Добавляет регистрацию (`closed`, `invite`, `open`), изолированные пользовательские сессии (`simplecms_user_session`), кабинет `/me`, одноразовые recovery-коды, экспорт JSON и каскадное удаление.
- Безопасно расширяет таблицу `users` без потери админа, поддерживает аватары с дизерингом Floyd-Steinberg, двойной rate limiter с прогрессивной задержкой, Turnstile и слоты шаблонов (`me.dashboard`, `profile.content`).

## 2. Для кого предназначен

- Сообщества, коллективные блоги и закрытые узлы с регистрацией по инвайтам.

## 3. Включение и отключение

- Включён в пресетах `community` и `full`; зависит от `core` и `rbac`.

```bash
go test -v ./internal/accounts/...
```

## 4. Настройки

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `registration_mode` | `closed`, `invite`, `open` | `closed` | Public sign-up mode |
| `smtp_enabled` | `true` / `false` | `false` | Enables outbound email via external SMTP relay |
| `smtp_host` | External hostname | `""` | External SMTP relay host (loopback/private blocked) |
| `smtp_port` | `1..65535` | `587` | External SMTP relay TCP port |
| `smtp_user` | String | `""` | External SMTP authentication username |
| `smtp_pass_enc` | Vault encrypted string | `""` | External SMTP password encrypted with `SIMPLECMS_SECRET` |
| `smtp_from` | Email address | `""` | Sender envelope `From` header |

## 5. Переменные окружения

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | External SMTP relay host |
| `SIMPLECMS_SMTP_PORT` | `587` | No | External SMTP relay port |
| `SIMPLECMS_SMTP_USER` | `""` | No | External SMTP username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | External SMTP password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address for relay delivery |

## 6. Права доступа

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `user.manage` | `admin` | Manage user statuses, registration mode, invites, and SMTP relay settings |

## 7. Маршруты

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/login`, `/register`, `/recover` | Public (`noindex`, CSRF, rate-limited) | Plain `404 Not Found` |
| `GET/POST` | `/me`, `/me/*` | User session (`simplecms_user_session`) + CSRF | Plain `404 Not Found` |
| `GET` | `/u/{username}` | Public (only when `public_profile=true`) | Plain `404 Not Found` |
| `GET/POST` | `/_sysadmin/users`, `/_sysadmin/invites/*` | Admin + CSRF + `user.manage` | Plain `404 Not Found` |

## 8. Приватность и IP

- Отдельная cookie `simplecms_user_session` (`SameSite=Lax`) никогда не пускает в скрытую админку `<ADMIN_PATH>`.
- Для лимитов хранится только суточный SHA-256 хеш IP (без сырых IP); `last_seen_at` округляется до часа.
- Email опционален и шифруется Vault (`SIMPLECMS_SECRET`); SMTP работает строго через внешний релей без раскрытия IP origin.

## 9. Типовые сценарии

1. Выберите `registration_mode = invite` в `/setup` или `/_sysadmin/users` и создайте инвайт.
2. Зарегистрируйтесь на `/register`, сохраните 8 recovery-кодов, настройте `/me` и проверьте `/me/export`.

## 10. Диагностика и устранение неполадок

- **Инвайт не принят:** код одноразовый и имеет срок жизни; создайте новый в `/_sysadmin/users`.
- **SMTP отклонён:** отправка через localhost запрещена правилом OPSEC — укажите внешний SMTP-релей.

## 11. Жизненный цикл данных при отключении или удалении

Отключение `accounts` закрывает `/login`, `/register`, `/recover`, `/me`, `/u/{username}` и `/_sysadmin/users` кодом `404 Not Found`, полностью сохраняя базу пользователей.

## 12. Связанные модули

- [`rbac`](rbac.md)
- [`moderation`](moderation.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [ACCOUNTS.md](../ACCOUNTS.md) | [CONFIGURATION.md](../CONFIGURATION.md)
