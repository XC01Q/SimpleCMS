[English](../../en/modules/comments.md) | [Русский](../../ru/modules/comments.md) | [Français](../../fr/modules/comments.md) | [Español](../../es/modules/comments.md) | [Deutsch](../../de/modules/comments.md) | [Українська](../../uk/modules/comments.md) | [日本語](../../ja/modules/comments.md)

# `comments` — Nested Comments & Anti-Spam (`comments`)

Provides nested discussion threads for posts and projects with strict inline Markdown sanitization, configurable premoderation, edit windows, live SSE updates, anti-spam limits, and abuse reporting.

## 1. What It Does

- Renders nested comment trees (`comments_max_depth`, default 3) with HTMX pagination, `newest`/`oldest`/`popular` sorting, and real-time `/comments/sse` frames.
- Sanitizes inline Markdown via Goldmark + Bluemonday (no images or raw HTML) and forces `rel="nofollow ugc noopener"` on links.
- Emits `comment.created` on EventBus for `notifications` and forwards complaints to `moderation` (`report.created`) or local `comment_reports`.

## 2. Who It Is For

- Community blogs and technical sites requiring spam-resistant discussions for registered accounts, verified authors, or Turnstile-guarded guests.

## 3. Enabling and Disabling

- Included in `community` and `full` presets; requires `core`, `rbac`, and `accounts` (`moderation`, `notifications`, and `constructs` are optional).

```bash
go test -cover ./internal/comments/...
```

## 4. Settings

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

## 5. Environment Variables

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `comments` |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `comment.moderate` | `admin`, `moderator` | Access `/_sysadmin/comments`, approve/hide/delete comments, resolve local reports |

## 7. Routes

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/comments`, `/comments/sse` | Public (`target_type`, `target_id`) | `404 Not Found` |
| `POST` | `/comments` | Rate limiter + CSRF + Auth or Guest Turnstile | `404 Not Found` |
| `POST` | `/comments/{id}/edit`, `delete`, `report` | Auth + CSRF + IDOR ownership check | `404 Not Found` |
| `GET/POST` | `/_sysadmin/comments*` | Admin Auth + CSRF + `comment.moderate` / `core.settings` | `404 Not Found` |
| `GET` | `/_sysadmin/comments/export.json` | Admin Auth + `analytics.read` | `404 Not Found` |

## 8. Privacy and IP

- Raw visitor IPs are never persisted; duplicate hashes and rate-limit buckets store salted hashes only.
- Public pages emit clean canonical URLs without comment sort/offset parameters and avoid `Comment` JSON-LD.

## 9. Common Scenarios

- Authenticated reader comments on an article -> moderator approves first pending comment if `comments_premod_first_n > 0` -> subsequent comments publish immediately.

## 10. Troubleshooting

- **Guest commenting fails cleanly:** confirm `comments_guest_enabled = true` AND valid Turnstile keys exist.
- **User sees `404` on edit:** edit is blocked cleanly outside `comments_edit_window_min` or when non-owner attempts IDOR modification.

## 11. Data Lifecycle on Disable or Removal

- Disabling `comments` immediately returns `404` on `/comments*` and `/_sysadmin/comments*` while keeping `comments`, `comment_reports`, and `comment_target_settings` rows intact in SQLite.

## 12. Related Modules

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`moderation`](moderation.md) | [`notifications`](notifications.md)
- [`ACCOUNTS.md`](../ACCOUNTS.md) | [`EVENTS.md`](../EVENTS.md)
