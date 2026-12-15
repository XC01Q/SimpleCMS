[English](../../en/modules/reactions.md) | [Русский](../../ru/modules/reactions.md) | [Français](../../fr/modules/reactions.md) | [Español](../../es/modules/reactions.md) | [Deutsch](../../de/modules/reactions.md) | [Українська](../../uk/modules/reactions.md) | [日本語](../../ja/modules/reactions.md)

# `reactions` — Реакції, закладки та підписки (`reactions`)

Надає атомарні реакції, збережені закладки у `/me` та підписки на авторів і дописи.

## 1. Призначення модуля

- Гарантує одну реакцію від користувача на об'єкт через атомарні транзакції SQLite.
- Дозволяє зберігати закладки в `/me` і підписуватися на авторів.
- Показує анонімним відвідувачам лічильники без cookie.

## 2. Для кого призначений

- Сайти, яким потрібні легкі реакції, закладки та підписки.

## 3. Увімкнення та вимкнення

- Входить до `community` і `full`; потребує `core` та `accounts`.

```bash
go test -cover ./internal/reactions/...
```

## 4. Налаштування

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `reactions_allowed_kinds` | CSV of kinds | `like,heart,fire,rocket,eyes` | Enabled reaction pills |
| `reactions_enable_dislike` | `true` / `false` | `false` | Adds optional `dislike` button |

## 5. Змінні середовища

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `reactions` |

## 6. Права доступу

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `core.admin` | `admin` | Access `/_sysadmin/reactions` and configure allowed reaction types |
| `analytics.read` | `admin` | Export `/_sysadmin/reactions/export.json` |

## 7. Маршрути

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `POST` | `/reactions/toggle`, `/bookmarks/toggle`, `/subscriptions/toggle` | User Auth + CSRF + Rate limiter | `404 Not Found` |
| `GET/POST` | `/_sysadmin/reactions*` | Admin Auth + CSRF | `404 Not Found` |

## 8. Приватність та IP

- Зберігає лише `user_id` без IP; анімації поважають `prefers-reduced-motion: reduce`.

## 9. Типові сценарії

- Читач натискає реакцію через HTMX -> `ToggleReaction` атомарно оновлює лічильник і надсилає `reaction.added`.

## 10. Усунення несправностей

- **Анонімні відвідувачі не можуть голосувати:** потрібна сесія `/login` (`401`).

## 11. Дані при вимкненні та видаленні

- Вимкнення ховає панелі, дає `404` і зберігає дані в SQLite.

## 12. Пов'язані модулі

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`notifications`](notifications.md)
