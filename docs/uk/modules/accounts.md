[English](../../en/modules/accounts.md) | [Русский](../../ru/modules/accounts.md) | [Français](../../fr/modules/accounts.md) | [Español](../../es/modules/accounts.md) | [Deutsch](../../de/modules/accounts.md) | [Українська](../../uk/modules/accounts.md) | [日本語](../../ja/modules/accounts.md)

# `accounts` — Акаунти та особистий кабінет (`accounts`)

Додає налаштовувану реєстрацію (`closed`, `invite`, `open`), окремі сесії (`simplecms_user_session`), кабінет `/me`, одноразові recovery-коди, експорт JSON та каскадне видалення.

## 1. Що робить модуль

- Додає налаштовувану реєстрацію (`closed`, `invite`, `open`), окремі сесії (`simplecms_user_session`), кабінет `/me`, одноразові recovery-коди, експорт JSON та каскадне видалення.
- Безпечно розширює `users` без втрати наявного адміна, підтримує аватари з дизерингом Floyd-Steinberg, подвійний rate limiter із прогресивною затримкою, Turnstile та слоти шаблонів.

## 2. Для кого призначений

- Спільноти, колективні блоги та вузли з доступом за інвайтами.

## 3. Увімкнення та вимкнення

- Увімкнено у пресетах `community` та `full`; залежить від `core` і `rbac`.

```bash
go test -v ./internal/accounts/...
```

## 4. Налаштування

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `registration_mode` | `closed`, `invite`, `open` | `closed` | Public sign-up mode |
| `smtp_enabled` | `true` / `false` | `false` | Enables outbound email via external SMTP relay |
| `smtp_host` | External hostname | `""` | External SMTP relay host (loopback/private blocked) |
| `smtp_port` | `1..65535` | `587` | External SMTP relay TCP port |
| `smtp_user` | String | `""` | External SMTP authentication username |
| `smtp_pass_enc` | Vault encrypted string | `""` | External SMTP password encrypted with `SIMPLECMS_SECRET` |
| `smtp_from` | Email address | `""` | Sender envelope `From` header |

## 5. Змінні середовища

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | External SMTP relay host |
| `SIMPLECMS_SMTP_PORT` | `587` | No | External SMTP relay port |
| `SIMPLECMS_SMTP_USER` | `""` | No | External SMTP username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | External SMTP password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address for relay delivery |

## 6. Права доступу

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `user.manage` | `admin` | Manage user statuses, registration mode, invites, and SMTP relay settings |

## 7. Маршрути

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/login`, `/register`, `/recover` | Public (`noindex`, CSRF, rate-limited) | Plain `404 Not Found` |
| `GET/POST` | `/me`, `/me/*` | User session (`simplecms_user_session`) + CSRF | Plain `404 Not Found` |
| `GET` | `/u/{username}` | Public (only when `public_profile=true`) | Plain `404 Not Found` |
| `GET/POST` | `/_sysadmin/users`, `/_sysadmin/invites/*` | Admin + CSRF + `user.manage` | Plain `404 Not Found` |

## 8. Приватність і IP

- Окрема cookie `simplecms_user_session` (`SameSite=Lax`) ніколи не відкриває `<ADMIN_PATH>`.
- Для лімітів зберігається лише добовий SHA-256 хеш IP (жодних сирих IP); `last_seen_at` округлюється до години.
- Необов'язковий email шифрується через `SIMPLECMS_SECRET`; SMTP працює лише через зовнішній релей.

## 9. Типові сценарії

1. Увімкніть `registration_mode = invite` у `/setup` або `/_sysadmin/users` та створіть інвайт.
2. Зареєструйтеся на `/register`, збережіть 8 recovery-кодів і керуйте сесіями в `/me`.

## 10. Діагностика та вирішення проблем

- **Інвайт відхилено:** код одноразовий і має обмежений термін дії.
- **SMTP заблоковано:** локальні хости заборонені з міркувань OPSEC — вкажіть зовнішній SMTP-релей.

## 11. Життєвий цикл даних після вимкнення або видалення

Вимкнення `accounts` повертає `404 Not Found` на `/login`, `/register`, `/me` та `/_sysadmin/users`, повністю зберігаючи дані користувачів.

## 12. Пов'язані модулі

- [`rbac`](rbac.md)
- [`moderation`](moderation.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [ACCOUNTS.md](../ACCOUNTS.md) | [CONFIGURATION.md](../CONFIGURATION.md)
