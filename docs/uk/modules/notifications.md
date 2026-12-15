[English](../../en/modules/notifications.md) | [Русский](../../ru/modules/notifications.md) | [Français](../../fr/modules/notifications.md) | [Español](../../es/modules/notifications.md) | [Deutsch](../../de/modules/notifications.md) | [Українська](../../uk/modules/notifications.md) | [日本語](../../ja/modules/notifications.md)

# `notifications` — Сповіщення в інтерфейсі та через зовнішній SMTP (`notifications`)

Забезпечує live SSE-бейдж, вхідні `/me/notifications`, агрегацію реакцій, ліміт зберігання та безпечні листи виключно через зовнішній SMTP.

## 1. Призначення модуля

- Підписаний на `comment.created`, `reaction.added`, `post.published` та рішення модерації.
- Агрегує повторні непрочитані реакції з локалізованою множиною (`notif.and_more`) і контролює ліміт рядків.
- Оновлює лічильник дзвоника в HUD через `/me/notifications/sse`.

## 2. Для кого призначений

- Інтерактивні вузли для миттєвого інформування авторів і підписників без розкриття IP.

## 3. Увімкнення та вимкнення

- Входить у `community` і `full`; потребує `core` та `accounts`.

```bash
go test -cover ./internal/notifications/...
```

## 4. Налаштування

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `notifications_max_per_user` | `10..2000` | `200` | Max notifications retained per account |
| `notifications_email_enabled` | `true` / `false` | `false` | Allows opt-in email notifications when external SMTP is validated |

## 5. Змінні середовища

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | Must be a public external SMTP relay (`localhost`/private IPs blocked) |
| `SIMPLECMS_SMTP_PORT` | `587` | No | Relay TCP port |
| `SIMPLECMS_SMTP_USER` | `""` | No | Relay username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | Relay secret/password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address |

## 6. Права доступу

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| Authenticated session | Any active account | Manage own `/me/notifications` inbox and preferences (IDOR-isolated) |

## 7. Маршрути

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/me/notifications`, `/me/notifications/sse` | Authenticated user session (IDOR-scoped) | `404 Not Found` |
| `POST` | `/me/notifications/{id}/read`, `read-all`, `prefs` | Authenticated user session + CSRF + Rate limiter | `404 Not Found` |

## 8. Приватність та IP

- **Жодної прямої пошти з VPS:** локальні й приватні SMTP-хости блокуються у `ValidateRelayConfig`.
- **Жодного витоку внутрішніх посилань:** приватні URL та `SIMPLECMS_ADMIN_PATH` не потрапляють у листи.

## 9. Типові сценарії

- `reader` коментує допис `author` -> бейдж в HUD оновлюється через SSE -> `author` переглядає `/me/notifications`.

## 10. Усунення несправностей

- **Листи не надсилаються:** перевірте, що `SIMPLECMS_SMTP_HOST` вказує на зовнішній публічний релей і задано `SIMPLECMS_SECRET`.

## 11. Дані при вимкненні та видаленні

- Вимкнення ховає дзвоник, зупиняє слухачів і дає `404`, зберігаючи таблиці SQLite.

## 12. Пов'язані модулі

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`reactions`](reactions.md) | [`moderation`](moderation.md)
- [`EVENTS.md`](../EVENTS.md) | [`TROUBLESHOOTING.md`](../TROUBLESHOOTING.md)
