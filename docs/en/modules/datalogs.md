[English](../../en/modules/datalogs.md) | [Русский](../../ru/modules/datalogs.md) | [Français](../../fr/modules/datalogs.md) | [Español](../../es/modules/datalogs.md) | [Deutsch](../../de/modules/datalogs.md) | [Українська](../../uk/modules/datalogs.md) | [日本語](../../ja/modules/datalogs.md)

# `datalogs` — Datalogs Publishing

Manages blog articles with Draft/Published/Scheduled states, Markdown + Chroma rendering, `bluemonday` sanitization, revision SHA hashes, and typed EventBus notifications.

## 1. What It Does

- Manages blog articles with Draft/Published/Scheduled states, Markdown + Chroma rendering, `bluemonday` sanitization, revision SHA hashes, and typed EventBus notifications.
- Implements the `module.Module` contract under `internal/modules/datalogs` without direct imports of sibling modules.

## 2. Who It Is For

- Operators and site owners using presets or fine-grained feature selection in `/_sysadmin/modules`.

## 3. Enabling and Disabling

- Enable or disable via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET`, or `SIMPLECMS_MODULES`. `core` remains always enabled.

```bash
curl -fsS http://127.0.0.1:8080/datalogs
```

## 4. Settings

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `feature_datalogs` | `true` / `false` | `true` | Enables or disables public/admin blog routes |

## 5. Environment Variables

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | None (uses `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES`) |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `datalogs.read` | Admin, Editor | View posts and drafts |
| `datalogs.write` | Admin, Editor | Create, edit, publish, and delete posts |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/datalogs` | Public | Plain `404 Not Found` |
| `GET` | `/datalogs/{slug}` | Public | Plain `404 Not Found` |
| `GET` | `/_sysadmin/posts` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/posts/save` | Admin + Auth + CSRF | Plain `404 Not Found` |
| `POST` | `/_sysadmin/posts/{id}/delete` | Admin + Auth + CSRF | Plain `404 Not Found` |

## 8. Privacy and IP

- Zero tracking cookies on public traffic.
- Visitor hashes never persist raw IP addresses.
- Outbound calls (when applicable) enforce short timeouts, disabled redirects, and neutral `User-Agent`.

## 9. Common Scenarios

1. Apply a preset (`minimal`, `blog`, `community`, or `full`) from `/_sysadmin/modules`.
2. Confirm routes return `200 OK` when enabled and uniform `404 Not Found` when disabled.

## 10. Troubleshooting

- **Route returns `404 Not Found`:** confirm `datalogs` is enabled in `/_sysadmin/modules` or `SIMPLECMS_MODULES`.

## 11. Data Lifecycle on Disable or Removal

Disabling `datalogs` stops its routes, hides nav items, and halts its workers while preserving all SQLite rows and settings non-destructively.

## 12. Related Modules

See module docs for related integrations:

- [`seo`](seo.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
