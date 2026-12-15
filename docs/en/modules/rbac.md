[English](../../en/modules/rbac.md) | [Русский](../../ru/modules/rbac.md) | [Français](../../fr/modules/rbac.md) | [Español](../../es/modules/rbac.md) | [Deutsch](../../de/modules/rbac.md) | [Українська](../../uk/modules/rbac.md) | [日本語](../../ja/modules/rbac.md)

# `rbac` — Role-Based Access Control (`rbac`)

Provides multi-role RBAC permissions (`reader`, `author`, `maintainer`, `moderator`, `admin`), unified `can(ctx, user, perm, res)` enforcement across handlers and templates, and self-lockout protection.

## 1. What It Does

- Provides multi-role RBAC permissions (`reader`, `author`, `maintainer`, `moderator`, `admin`), unified `can(ctx, user, perm, res)` enforcement across handlers and templates, and self-lockout protection.
- Manages `roles`, `permissions`, `role_permissions`, and `user_roles` in SQLite, automatically preserves existing admins, syncs permissions contributed by opt-in modules, and forbids role-name checks bypassing `Can(...)`.

## 2. Who It Is For

- Node operators managing multi-user publishing teams, moderators, and custom editorial roles.

## 3. Enabling and Disabling

- Enabled automatically in `community` and `full` presets, or toggled under `/_sysadmin/modules` and `SIMPLECMS_MODULES`. Depends on `core`.

```bash
go test -v ./internal/rbac/...
```

## 4. Settings

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | Configured via roles & permissions UI at `/_sysadmin/roles` |

## 5. Environment Variables

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | Set `community` or `full` to enable `rbac` by preset |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `role.manage` | `admin` | Create/edit/delete roles and assign or revoke user roles |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/roles` | Admin + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/create` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/update` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/delete` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/assign` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/revoke` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |

## 8. Privacy and IP

- No cookies or tracking.
- Records role mutations (`role_create`, `role_update`, `role_delete`, `role_assign`, `role_revoke`) in `audit_log` without secrets.

## 9. Common Scenarios

1. Switch to `community` preset and create a custom role on `/_sysadmin/roles`.
2. Assign multiple roles to an author (`author` + `moderator`) to combine capabilities.

## 10. Troubleshooting

- **Self-lockout error:** SimpleCMS blocks removing `role.manage` if no other active administrator retains it.

## 11. Data Lifecycle on Disable or Removal

Disabling `rbac` returns `404` on `/_sysadmin/roles`, preserves all role/permission tables in SQLite, and restores legacy core admin checks until re-enabled.

## 12. Related Modules

- [`accounts`](accounts.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [MODULES.md](../MODULES.md)
