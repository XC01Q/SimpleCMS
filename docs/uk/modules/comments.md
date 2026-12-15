[English](../../en/modules/comments.md) | [Русский](../../ru/modules/comments.md) | [Français](../../fr/modules/comments.md) | [Español](../../es/modules/comments.md) | [Deutsch](../../de/modules/comments.md) | [Українська](../../uk/modules/comments.md) | [日本語](../../ja/modules/comments.md)

# `comments` — Вкладені коментарі та антиспам (`comments`)

Забезпечує вкладені коментарі до дописів і проєктів із суворим очищенням Markdown, премодерацією, вікном редагування, live SSE, антиспамом і скаргами.

## 1. Призначення модуля

- Будує дерево коментарів (`comments_max_depth`, типово 3) з HTMX-пагінацією, сортуванням та live-оновленням через `/comments/sse`.
- Очищає інлайновий Markdown через Goldmark + Bluemonday (без зображень і сирого HTML) та додає `rel="nofollow ugc noopener"`.
- Надсилає `comment.created` для `notifications` і передає скарги до `moderation` або локальної таблиці `comment_reports`.

## 2. Для кого призначений

- Спільноти та технічні блоги, яким потрібні захищені від спаму обговорення.

## 3. Увімкнення та вимкнення

- Включений у пресети `community` та `full`; вимагає `core`, `rbac` та `accounts`.

```bash
go test -cover ./internal/comments/...
```

## 4. Налаштування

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

## 5. Змінні середовища

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `comments` |

## 6. Права доступу

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `comment.moderate` | `admin`, `moderator` | Access `/_sysadmin/comments`, approve/hide/delete comments, resolve local reports |

## 7. Маршрути

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/comments`, `/comments/sse` | Public (`target_type`, `target_id`) | `404 Not Found` |
| `POST` | `/comments` | Rate limiter + CSRF + Auth or Guest Turnstile | `404 Not Found` |
| `POST` | `/comments/{id}/edit`, `delete`, `report` | Auth + CSRF + IDOR ownership check | `404 Not Found` |
| `GET/POST` | `/_sysadmin/comments*` | Admin Auth + CSRF + `comment.moderate` / `core.settings` | `404 Not Found` |
| `GET` | `/_sysadmin/comments/export.json` | Admin Auth + `analytics.read` | `404 Not Found` |

## 8. Приватність та IP

- Сирі IP-адреси не зберігаються; лімітер використовує лише солоні хеші.
- Публічні сторінки зберігають чистий `canonical` без схеми `Comment` у JSON-LD.

## 9. Типові сценарії

- Читач додає коментар -> при `comments_premod_first_n > 0` потрапляє в `pending` -> схвалюється в `/_sysadmin/comments`.

## 10. Усунення несправностей

- **Гостьові коментарі не працюють:** перевірте `comments_guest_enabled = true` та ключі Turnstile.
- **404 при редагуванні:** вийшов час `comments_edit_window_min` або користувач не є автором.

## 11. Дані при вимкненні та видаленні

- Вимкнення повертає `404` на маршрутах коментарів і зберігає всі дані в SQLite.

## 12. Пов'язані модулі

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`moderation`](moderation.md) | [`notifications`](notifications.md)
- [`ACCOUNTS.md`](../ACCOUNTS.md) | [`EVENTS.md`](../EVENTS.md)
