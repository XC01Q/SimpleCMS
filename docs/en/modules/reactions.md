[English](../../en/modules/reactions.md) | [Русский](../../ru/modules/reactions.md) | [Français](../../fr/modules/reactions.md) | [Español](../../es/modules/reactions.md) | [Deutsch](../../de/modules/reactions.md) | [Українська](../../uk/modules/reactions.md) | [日本語](../../ja/modules/reactions.md)

# `reactions` — Reactions, Bookmarks & Subscriptions (`reactions`)

Provides atomic idempotent reactions (`like`, `dislike`, `heart`, `fire`, `rocket`, `eyes`), saved bookmarks in `/me`, and subscriptions to authors or post discussions.

## 1. What It Does

- Enforces one reaction per user per target (`like`, `heart`, `fire`, `rocket`, `eyes`, optional `dislike`) via atomic transactions and denormalized counts.
- Lets logged-in users bookmark posts/projects (`bookmarks` slot in `/me`) and subscribe to authors/posts (`author` / `post`).
- Shows read-only reaction totals to anonymous visitors without cookies.

## 2. Who It Is For

- Nodes needing lightweight reader engagement, bookmarking, and follow notifications without heavy client-side JS frameworks.

## 3. Enabling and Disabling

- Included in `community` and `full` presets; requires `core` and `accounts` (`notifications` is optional).

```bash
go test -cover ./internal/reactions/...
```

## 4. Settings

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `reactions_allowed_kinds` | CSV of kinds | `like,heart,fire,rocket,eyes` | Enabled reaction pills |
| `reactions_enable_dislike` | `true` / `false` | `false` | Adds optional `dislike` button |

## 5. Environment Variables

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `reactions` |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `core.admin` | `admin` | Access `/_sysadmin/reactions` and configure allowed reaction types |
| `analytics.read` | `admin` | Export `/_sysadmin/reactions/export.json` |

## 7. Routes

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `POST` | `/reactions/toggle`, `/bookmarks/toggle`, `/subscriptions/toggle` | User Auth + CSRF + Rate limiter | `404 Not Found` |
| `GET/POST` | `/_sysadmin/reactions*` | Admin Auth + CSRF | `404 Not Found` |

## 8. Privacy and IP

- Stores user IDs per vote only inside SQLite; zero cookies or IP fingerprints for passive visitors. Button pop transitions respect `prefers-reduced-motion: reduce`.

## 9. Common Scenarios

- Reader clicks a reaction pill via HTMX -> `ToggleReaction` updates count atomically -> emits `reaction.added` -> updates comment likes & author notification.

## 10. Troubleshooting

- **Anonymous click shows hint only:** reactions require an authenticated `/login` session (`401` on direct `POST` without session).

## 11. Data Lifecycle on Disable or Removal

- Disabling `reactions` hides bars and returns `404` on toggle endpoints while retaining `reactions`, `reaction_counts`, `bookmarks`, and `subscriptions` tables in SQLite.

## 12. Related Modules

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`notifications`](notifications.md)
