[English](../../en/modules/accounts.md) | [Русский](../../ru/modules/accounts.md) | [Français](../../fr/modules/accounts.md) | [Español](../../es/modules/accounts.md) | [Deutsch](../../de/modules/accounts.md) | [Українська](../../uk/modules/accounts.md) | [日本語](../../ja/modules/accounts.md)

# `accounts` — Accounts and User Portal (`accounts`)

Adds configurable registration (`closed`, `invite`, `open`), separate end-user sessions (`simplecms_user_session`), personal portal `/me`, single-use recovery codes, and GDPR export/deletion.

## 1. What It Does

- Adds configurable registration (`closed`, `invite`, `open`), separate end-user sessions (`simplecms_user_session`), personal portal `/me`, single-use recovery codes, and GDPR export/deletion.
- Extends `users` safely without breaking existing admins, integrates Floyd-Steinberg avatar dithering, dual rate limiting with progressive backoff, Turnstile support, and template slots (`me.dashboard`, `profile.content`).

## 2. Who It Is For

- Communities, multi-author blogs, and private invite-only publishing nodes.

## 3. Enabling and Disabling

- Enabled in `community` and `full` presets; depends on `core` and `rbac` (`module.Registry` auto-enables `rbac` if needed).

```bash
go test -v ./internal/accounts/...
```

## 4. Settings

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `registration_mode` | `closed`, `invite`, `open` | `closed` | Public sign-up mode |
| `smtp_enabled` | `true` / `false` | `false` | Enables outbound email via external SMTP relay |
| `smtp_host` | External hostname | `""` | External SMTP relay host (loopback/private blocked) |
| `smtp_port` | `1..65535` | `587` | External SMTP relay TCP port |
| `smtp_user` | String | `""` | External SMTP authentication username |
| `smtp_pass_enc` | Vault encrypted string | `""` | External SMTP password encrypted with `SIMPLECMS_SECRET` |
| `smtp_from` | Email address | `""` | Sender envelope `From` header |

## 5. Environment Variables

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | External SMTP relay host |
| `SIMPLECMS_SMTP_PORT` | `587` | No | External SMTP relay port |
| `SIMPLECMS_SMTP_USER` | `""` | No | External SMTP username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | External SMTP password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address for relay delivery |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `user.manage` | `admin` | Manage user statuses, registration mode, invites, and SMTP relay settings |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/login`, `/register`, `/recover` | Public (`noindex`, CSRF, rate-limited) | Plain `404 Not Found` |
| `GET/POST` | `/me`, `/me/*` | User session (`simplecms_user_session`) + CSRF | Plain `404 Not Found` |
| `GET` | `/u/{username}` | Public (only when `public_profile=true`) | Plain `404 Not Found` |
| `GET/POST` | `/_sysadmin/users`, `/_sysadmin/invites/*` | Admin + CSRF + `user.manage` | Plain `404 Not Found` |

## 8. Privacy and IP

- Separate `SameSite=Lax` cookie prefix (`simplecms_user_session`) never grants access to `<ADMIN_PATH>`.
- Stores daily-salted SHA-256 IP hashes only for rate limiting (never raw IPs); rounds `last_seen_at` to hours.
- Optional emails require `SIMPLECMS_SECRET` (Vault AES-256-GCM encryption + lookup hash). External SMTP relay only (never origin MTA).

## 9. Common Scenarios

1. Set `registration_mode = invite` in `/setup` or `/_sysadmin/users` and generate a single-use invite code.
2. Visit `/register`, save the 8 recovery codes shown once, customize `/me` profile + dithered avatar, and export JSON or delete account safely.

## 10. Troubleshooting

- **Invite rejected:** invites are single-use and expire at `TTL`; create a new code at `/_sysadmin/users`.
- **SMTP refused:** loopback/private hosts are blocked by OPSEC policy; configure an external SMTP relay.

## 11. Data Lifecycle on Disable or Removal

Disabling `accounts` returns uniform `404 Not Found` across `/login`, `/register`, `/recover`, `/me`, `/u/{username}`, and `/_sysadmin/users` while keeping all user records intact.

## 12. Related Modules

- [`rbac`](rbac.md)
- [`moderation`](moderation.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [ACCOUNTS.md](../ACCOUNTS.md) | [CONFIGURATION.md](../CONFIGURATION.md)
