[English](../../en/modules/comments.md) | [Русский](../../ru/modules/comments.md) | [Français](../../fr/modules/comments.md) | [Español](../../es/modules/comments.md) | [Deutsch](../../de/modules/comments.md) | [Українська](../../uk/modules/comments.md) | [日本語](../../ja/modules/comments.md)

# `comments` — Вложенные комментарии и антиспам (`comments`)

Обеспечивает вложенные комментарии к статьям и проектам со строгой очисткой Markdown, премодерацией, окном редактирования, live SSE, антиспамом и системой жалоб.

## 1. Назначение модуля

- Строит дерево комментариев (`comments_max_depth`, по умолчанию 3) с HTMX-пагинацией, сортировкой `newest`/`oldest`/`popular` и live-обновлением через `/comments/sse`.
- Очищает инлайновый Markdown через Goldmark + Bluemonday (без изображений и raw HTML) и добавляет `rel="nofollow ugc noopener"` ко всем ссылкам.
- Публикует `comment.created` для `notifications` и направляет жалобы в `moderation` (`report.created`) или локальную таблицу `comment_reports`.

## 2. Для кого предназначен

- Сообщества и технические блоги, которым нужны защищённые от спама обсуждения для аккаунтов, проверенных авторов или гостей за Turnstile.

## 3. Включение и отключение

- Включён в пресеты `community` и `full`; требует `core`, `rbac` и `accounts` (`moderation`, `notifications`, `constructs` опциональны).

```bash
go test -cover ./internal/comments/...
```

## 4. Настройки

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `comments_policy` | `all_registered` / `verified_only` / `disabled` | `all_registered` | Global policy |
| `comments_max_depth` | `1..6` | `3` | Reply nesting depth |
| `comments_edit_window_min` | `0..1440` | `15` | Author edit timeout (min) |
| `comments_max_length` | `50..10000` | `2000` | Max comment characters |
| `comments_premod_first_n` | `0..50` | `1` | Premoderate first N user comments |
| `comments_autohide_reports` | `0..100` | `3` | Auto-hide threshold |
| `comments_min_account_age_links_hours` | `0..720` | `24` | Min account age for links |
| `comments_guest_enabled` | `true` / `false` | `false` | Guest commenting (+Turnstile + pending) |
| `comments_max_links` | `0..20` | `2` | Links limit per comment |
| `comments_stop_words` | Comma-separated | `""` | Blocked substrings |

## 5. Переменные окружения

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `comments` |

## 6. Права доступа

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `comment.moderate` | `admin`, `moderator` | Access `/_sysadmin/comments`, approve/hide/delete comments, resolve local reports |

## 7. Маршруты

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/comments`, `/comments/sse` | Public (`target_type`, `target_id`) | `404 Not Found` |
| `POST` | `/comments` | Rate limiter + CSRF + Auth or Guest Turnstile | `404 Not Found` |
| `POST` | `/comments/{id}/edit`, `delete`, `report` | Auth + CSRF + IDOR ownership check | `404 Not Found` |
| `GET/POST` | `/_sysadmin/comments*` | Admin Auth + CSRF + `comment.moderate` / `core.settings` | `404 Not Found` |
| `GET` | `/_sysadmin/comments/export.json` | Admin Auth + `analytics.read` | `404 Not Found` |

## 8. Приватность и IP

- Сырые IP-адреса не сохраняются в БД; лимитер и дедупликация используют только солёные хеши.
- Публичные страницы сохраняют чистый `<link rel="canonical">` без параметров сортировки и не добавляют `Comment` в JSON-LD.

## 9. Типовые сценарии

- Читатель оставляет первый комментарий -> при `comments_premod_first_n > 0` он попадает в `pending` -> после одобрения в `/_sysadmin/comments` следующие публикуются сразу.

## 10. Устранение неполадок

- **Гостевые комментарии недоступны:** включите `comments_guest_enabled` и задайте ключи Cloudflare Turnstile.
- **Ошибка `404` при редактировании:** истекло окно `comments_edit_window_min` или чужой пользователь пытается изменить комментарий.

## 11. Данные при отключении и удалении

- Отключение `comments` переводит `/comments*` и `/_sysadmin/comments*` в `404`, сохраняя таблицы `comments`, `comment_reports` и `comment_target_settings` нетронутыми.

## 12. Связанные модули

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`moderation`](moderation.md) | [`notifications`](notifications.md)
- [`ACCOUNTS.md`](../ACCOUNTS.md) | [`EVENTS.md`](../EVENTS.md)
