[English](../en/ACCOUNTS.md) | [Русский](../ru/ACCOUNTS.md) | [Français](../fr/ACCOUNTS.md) | [Español](../es/ACCOUNTS.md) | [Deutsch](../de/ACCOUNTS.md) | [Українська](../uk/ACCOUNTS.md) | [日本語](../ja/ACCOUNTS.md)

# Accounts, Authors & Moderation Workflow

This guide explains user roles (`reader`, `author`, `maintainer`, `moderator`, `admin`), how visitors become authors, and how moderators review submissions safely.

## 1. Roles and Permission Boundaries

- **`reader`:** Can sign in at `/login`, manage `/me` profile, recovery codes, GDPR export, and file content reports (`POST /reports`). Cannot submit posts or enter `<ADMIN_PATH>`.
- **`author`:** Holds `post.submit` and `project.submit`. Writes drafts in `/me`, previews unpublished entries (`noindex`), and submits them to moderation. Cannot publish directly or review other users.
- **`maintainer`:** Trusted author holding `*.publish_direct` (assigned manually or via `mod_auto_trust_enabled`).
- **`moderator`:** Holds `moderation.review`. Accesses `/_sysadmin/moderation` exclusively; receives `403 Forbidden` on `/_sysadmin/roles`, `/_sysadmin/settings`, `/_sysadmin/modules`, and `/_sysadmin/users`.

## 2. How to Become an Author

1. Ask an administrator for an invite code mapped to the `author` role (or register when `registration_mode = open` and request role assignment in `/_sysadmin/users`).
2. Complete `/register`, save the 8 single-use recovery codes shown once, and open `/me`.
3. Click **New Post** (`/me/posts/new`) or **New Project** (`/me/projects/new` when `constructs` is enabled).
4. Write Markdown (sanitized server-side via Goldmark + Bluemonday), set optional SEO title/description/OG image, check **Live Preview**, and click **Submit for review**.
5. Track review status and moderator feedback inside `/me`. If **Changes requested** appears, update the entry and resubmit; editing an already-published post submits a staged revision while keeping the live article unchanged.

```bash
# Assign author role via SQLite/UI or invite flow, then verify permissions
go test ./internal/rbac/...
```

## 3. How to Review Submissions

1. Sign in at `<ADMIN_PATH>/login` with a `moderator` or `admin` account (`admin` lands on `<ADMIN_PATH>`, `moderator` lands directly on `<ADMIN_PATH>/moderation`).
2. Filter the queue by content type (`post` / `project`), status (`pending`, `changes_requested`, `rejected`), or `@author` username, or navigate using `j`/`k` shortcuts (`a` Approve, `c` Changes, `r` Reject, `?` help).
3. Inspect pre-queue **Auto-Check Flags** (`unsafe_markup_stripped`, `too_many_links`, `stop_words_matched`, `invalid_image_magic`, `duplicate_content`) and expand the **Line Diff** for edits to published items.
4. Decide cleanly: **Approve & Publish** (sets public verified badge if enabled), **Request Changes** (requires explanation comment), or **Reject** (requires reason).
5. Manage user complaints in the **Reports** tab (`hide`, `delete`, `warn`, `mute`, `ban`) — every action snapshots prior state in `moderation_actions` and `audit_log` so mistakes can be undone via **Revert**.

## 4. Related Documentation

- [Module `moderation`](modules/moderation.md) | [Module `accounts`](modules/accounts.md) | [Module `rbac`](modules/rbac.md) | [Module `comments`](modules/comments.md) | [Module `reactions`](modules/reactions.md) | [Module `notifications`](modules/notifications.md)
- [Security & Privacy Model](SECURITY.md) | [Configuration Reference](CONFIGURATION.md)
