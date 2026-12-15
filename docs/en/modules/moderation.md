[English](../../en/modules/moderation.md) | [Русский](../../ru/modules/moderation.md) | [Français](../../fr/modules/moderation.md) | [Español](../../es/modules/moderation.md) | [Deutsch](../../de/modules/moderation.md) | [Українська](../../uk/modules/moderation.md) | [日本語](../../ja/modules/moderation.md)

# `moderation` — Content Moderation & Review Queue (`moderation`)

Provides pre-publish review workflows (`draft -> pending -> changes_requested | rejected | published`), `/me` author workspaces, automated pre-queue checks, content complaints, reversible moderation actions, and optional auto-trust promotion.

## 1. What It Does

- Extends `posts` and `constructs` non-destructively (`moderation_status`, `publish_status`, `moderator_verified`, `author_id`) so existing `blog` and `minimal` databases migrate safely.
- Gives authors `/me/posts/*` and `/me/projects/*` Markdown editors with live HTMX preview and moderator feedback while preventing direct publication without `post.publish_direct` / `project.publish_direct`.
- Stages edits to already-published entries into `moderation_submissions` so the public version remains live until a moderator approves the revision.

## 2. Who It Is For

- Community publishing nodes accepting posts or project submissions from registered authors (`author` role) reviewed by `moderator` or `admin` users.

## 3. Enabling and Disabling

- Included in `community` and `full` presets; requires `core`, `rbac`, `accounts`, and `datalogs` (`constructs` and `notifications` are optional dependencies).

```bash
go test -cover ./internal/moderation/...
```

## 4. Settings

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `mod_auto_trust_enabled` | `true` / `false` | `false` | Auto-promotes authors to `maintainer` after threshold approvals |
| `mod_auto_trust_threshold` | `1..1000` | `5` | Number of approved submissions before auto-trust promotion |
| `mod_max_links` | `0..500` | `10` | Distinct links per submission before flagging `too_many_links` |
| `mod_stop_words` | Comma-separated | `""` | Case-insensitive words flagged by pre-queue auto-checks |
| `mod_show_verified_badge` | `true` / `false` | `true` | Shows `[✓ Verified by moderator]` badge on approved public pages |
| `mod_max_image_kb` | `64..10240` | `5120` | Maximum allowed referenced image asset size (KB) |

## 5. Environment Variables

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | Set to `community` or `full` to enable `moderation` automatically |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `moderation.review` | `moderator`, `admin` | Review `/_sysadmin/moderation` queue, diff revisions, and apply/revert actions |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/me/posts/*`, `/me/projects/*` | User session (`post.submit` / `project.submit` + IDOR) | Plain `404 Not Found` |
| `POST` | `/reports` | Authenticated user session + CSRF + rate limiter | Plain `404 Not Found` |
| `GET/POST` | `/_sysadmin/moderation*` | Admin session (`moderation.review` + CSRF) | Plain `404 Not Found` |
| `POST` | `/_sysadmin/moderation/settings` | Admin session (`core.settings` + CSRF) | Plain `404 Not Found` |

## 8. Privacy and IP

- Moderation audits (`audit_log`), submissions, reports, and reversible actions store actor user IDs only without recording visitor IPs.
- Unapproved `draft`, `pending`, `changes_requested`, and `rejected` records return `404` to unauthenticated visitors and include `X-Robots-Tag: noindex, nofollow` + `<meta name="robots" content="noindex, nofollow">` on author/moderator previews.
- Project healthcheck probes run only on approved `publish_status = 'published'` constructs.

## 9. Common Scenarios

1. An `author` writes a draft in `/me/posts/new`, verifies live Markdown output, and clicks **Submit for review**.
2. A `moderator` opens `/_sysadmin/moderation`, checks auto-check flags and line diffs, and selects **Approve**, **Request Changes**, or **Reject**.
3. Readers file a report via `POST /reports`, and moderators apply `hide`, `delete`, `warn`, `mute`, or `ban` with single-click snapshot rollback.

## 10. Troubleshooting

- **Missing `My Projects` in `/me`:** confirm the optional `constructs` module is enabled in `/_sysadmin/modules`.
- **403 when trying to publish directly:** `author` holds `post.submit`, not `post.publish_direct`; submit for moderation or enable `mod_auto_trust_enabled`.

## 11. Data Lifecycle on Disable or Removal

Disabling `moderation` returns uniform `404 Not Found` on `/_sysadmin/moderation*`, `/me/posts/*`, `/me/projects/*`, and `/reports` while keeping `moderation_submissions`, `moderation_reports`, and `moderation_actions` intact in SQLite.

## 12. Related Modules

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`datalogs`](datalogs.md) | [`constructs`](constructs.md)
- [ACCOUNTS.md](../ACCOUNTS.md) | [EVENTS.md](../EVENTS.md)
