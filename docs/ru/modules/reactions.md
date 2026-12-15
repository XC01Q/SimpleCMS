[English](../../en/modules/reactions.md) | [Русский](../../ru/modules/reactions.md) | [Français](../../fr/modules/reactions.md) | [Español](../../es/modules/reactions.md) | [Deutsch](../../de/modules/reactions.md) | [Українська](../../uk/modules/reactions.md) | [日本語](../../ja/modules/reactions.md)

# `reactions` — Реакции, закладки и подписки (`reactions`)

Добавляет атомарные реакции (`like`, `dislike`, `heart`, `fire`, `rocket`, `eyes`), сохранённые закладки в `/me` и подписки на авторов и обсуждения.

## 1. Назначение модуля

- Гарантирует 1 реакцию от пользователя на объект в рамках SQLite-транзакции с атомарным счётчиком.
- Позволяет сохранять закладки в `/me` и подписываться на авторов или статьи.
- Показывает анонимным посетителям счётчики без установки cookie.

## 2. Для кого предназначен

- Узлы, которым нужна обратная связь от читателей, закладки и подписки без тяжёлых фронтенд-фреймворков.

## 3. Включение и отключение

- Входит в пресеты `community` и `full`; требует `core` и `accounts` (`notifications` опционален).

```bash
go test -cover ./internal/reactions/...
```

## 4. Настройки

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `reactions_allowed_kinds` | CSV of kinds | `like,heart,fire,rocket,eyes` | Enabled reaction pills |
| `reactions_enable_dislike` | `true` / `false` | `false` | Adds optional `dislike` button |

## 5. Переменные окружения

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `reactions` |

## 6. Права доступа

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `core.admin` | `admin` | Access `/_sysadmin/reactions` and configure allowed reaction types |
| `analytics.read` | `admin` | Export `/_sysadmin/reactions/export.json` |

## 7. Маршруты

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `POST` | `/reactions/toggle`, `/bookmarks/toggle`, `/subscriptions/toggle` | User Auth + CSRF + Rate limiter | `404 Not Found` |
| `GET/POST` | `/_sysadmin/reactions*` | Admin Auth + CSRF | `404 Not Found` |

## 8. Приватность и IP

- Хранит только `user_id` авторизованного голоса без IP; анимация кнопок уважает `prefers-reduced-motion: reduce`.

## 9. Типовые сценарии

- Читатель нажимает реакцию по HTMX -> `ToggleReaction` атомарно обновляет счётчик -> событие `reaction.added` обновляет счётчик и уведомление автора.

## 10. Устранение неполадок

- **Анонимный пользователь не может голосовать:** для реакций требуется активная сессия `/login` (`401` при прямом `POST`).

## 11. Данные при отключении и удалении

- При отключении `reactions` панели скрываются, маршруты возвращают `404`, а таблицы реакций, закладок и подписок сохраняются.

## 12. Связанные модули

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`notifications`](notifications.md)
