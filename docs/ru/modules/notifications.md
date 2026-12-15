[English](../../en/modules/notifications.md) | [Русский](../../ru/modules/notifications.md) | [Français](../../fr/modules/notifications.md) | [Español](../../es/modules/notifications.md) | [Deutsch](../../de/modules/notifications.md) | [Українська](../../uk/modules/notifications.md) | [日本語](../../ja/modules/notifications.md)

# `notifications` — Уведомления в интерфейсе и через внешний SMTP (`notifications`)

Обеспечивает live-индикатор уведомлений по SSE, центр `/me/notifications`, агрегацию однотипных реакций («и ещё N»), лимит хранения и безопасные email-уведомления строго через внешний SMTP.

## 1. Назначение модуля

- Подписан на события `comment.created`, `reaction.added`, `post.published` и решения модерации.
- Агрегирует повторяющиеся непрочитанные реакции в одну строку с локализованной плюрализацией (`notif.and_more`) и ограничивает историю на пользователя (`notifications_max_per_user`).
- Передаёт счётчик непрочитанных по SSE (`GET /me/notifications/sse`) в HUD-колокольчик.

## 2. Для кого предназначен

- Интерактивные сайты, где авторам и подписчикам нужна мгновенная обратная связь без утечки IP сервера.

## 3. Включение и отключение

- Входит в пресеты `community` и `full`; требует `core` и `accounts`.

```bash
go test -cover ./internal/notifications/...
```

## 4. Настройки

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `notifications_max_per_user` | `10..2000` | `200` | Max notifications retained per account |
| `notifications_email_enabled` | `true` / `false` | `false` | Allows opt-in email notifications when external SMTP is validated |

## 5. Переменные окружения

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | Must be a public external SMTP relay (`localhost`/private IPs blocked) |
| `SIMPLECMS_SMTP_PORT` | `587` | No | Relay TCP port |
| `SIMPLECMS_SMTP_USER` | `""` | No | Relay username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | Relay secret/password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address |

## 6. Права доступа

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| Authenticated session | Any active account | Manage own `/me/notifications` inbox and preferences (IDOR-isolated) |

## 7. Маршруты

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/me/notifications`, `/me/notifications/sse` | Authenticated user session (IDOR-scoped) | `404 Not Found` |
| `POST` | `/me/notifications/{id}/read`, `read-all`, `prefs` | Authenticated user session + CSRF + Rate limiter | `404 Not Found` |

## 8. Приватность и IP

- **Никакой прямой отправки почты с VPS:** loopback и приватные SMTP-хосты (`127.0.0.1`, `localhost`, `10.x`, `.internal`) отклоняются проверкой `ValidateRelayConfig`.
- **Никаких внутренних ссылок:** в письмах отфильтровываются приватные базовые URL и скрытый путь админки `SIMPLECMS_ADMIN_PATH`.

## 9. Типовые сценарии

- `reader` комментирует статью `author` -> колокольчик в HUD обновляется по SSE -> `author` читает уведомление в `/me/notifications`.

## 10. Устранение неполадок

- **Не приходят email-уведомления:** убедитесь, что `SIMPLECMS_SMTP_HOST` указывает на публичный внешний релей (не `127.0.0.1`), а `SIMPLECMS_SECRET` задан для расшифровки email пользователей.

## 11. Данные при отключении и удалении

- Отключение `notifications` скрывает колокольчик в HUD, останавливает слушателей EventBus и возвращает `404` на `/me/notifications*`, сохраняя таблицы в SQLite.

## 12. Связанные модули

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`reactions`](reactions.md) | [`moderation`](moderation.md)
- [`EVENTS.md`](../EVENTS.md) | [`TROUBLESHOOTING.md`](../TROUBLESHOOTING.md)
