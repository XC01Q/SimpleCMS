[English](../../en/modules/notifications.md) | [Русский](../../ru/modules/notifications.md) | [Français](../../fr/modules/notifications.md) | [Español](../../es/modules/notifications.md) | [Deutsch](../../de/modules/notifications.md) | [Українська](../../uk/modules/notifications.md) | [日本語](../../ja/modules/notifications.md)

# `notifications` — In-App & External SMTP Notifications (`notifications`)

Delivers real-time SSE badge updates, `/me/notifications` inbox management, reaction aggregation (`and N more`), retention pruning, and localized external-SMTP-only email alerts that never leak origin IPs.

## 1. What It Does

- Subscribes on EventBus to `comment.created`, `reaction.added`, `post.published`, and moderation decision events.
- Aggregates repeated unread reactions into a single notification row using localized `notif.and_more` plural forms and caps stored rows per user (`notifications_max_per_user`).
- Broadcasts live updates over `GET /me/notifications/sse` for the HUD bell badge.

## 2. Who It Is For

- Interactive nodes where authors, commenters, and subscribers want immediate feedback without exposing the origin server IP.

## 3. Enabling and Disabling

- Included in `community` and `full` presets; requires `core` and `accounts`.

```bash
go test -cover ./internal/notifications/...
```

## 4. Settings

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `notifications_max_per_user` | `10..2000` | `200` | Max notifications retained per account |
| `notifications_email_enabled` | `true` / `false` | `false` | Allows opt-in email notifications when external SMTP is validated |

## 5. Environment Variables

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | Must be a public external SMTP relay (`localhost`/private IPs blocked) |
| `SIMPLECMS_SMTP_PORT` | `587` | No | Relay TCP port |
| `SIMPLECMS_SMTP_USER` | `""` | No | Relay username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | Relay secret/password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| Authenticated session | Any active account | Manage own `/me/notifications` inbox and preferences (IDOR-isolated) |

## 7. Routes

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/me/notifications`, `/me/notifications/sse` | Authenticated user session (IDOR-scoped) | `404 Not Found` |
| `POST` | `/me/notifications/{id}/read`, `read-all`, `prefs` | Authenticated user session + CSRF + Rate limiter | `404 Not Found` |

## 8. Privacy and IP

- **Zero direct mail from VPS:** loopback and private SMTP hosts (`127.0.0.1`, `localhost`, `10.x`, `192.168.x`, `.local`, `.internal`) are blocked by `ValidateRelayConfig`.
- **Zero internal link leaks:** notification emails strip private `SIMPLECMS_BASE_URL` hosts and never include hidden `SIMPLECMS_ADMIN_PATH` prefixes.

## 9. Common Scenarios

- `reader` comments on `author`'s post -> HUD bell increments in real time -> `author` reads alert at `/me/notifications` or marks all read.

## 10. Troubleshooting

- **Emails not sent / SMTP inactive:** verify `SIMPLECMS_SMTP_HOST` points to an external public relay (not `localhost`/Docker bridge) and `SIMPLECMS_SECRET` is configured so encrypted user emails can be decrypted.

## 11. Data Lifecycle on Disable or Removal

- Disabling `notifications` removes the HUD bell, stops EventBus listeners, and returns `404` on `/me/notifications*` while preserving `notifications` and `notification_prefs` rows.

## 12. Related Modules

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`reactions`](reactions.md) | [`moderation`](moderation.md)
- [`EVENTS.md`](../EVENTS.md) | [`TROUBLESHOOTING.md`](../TROUBLESHOOTING.md)
