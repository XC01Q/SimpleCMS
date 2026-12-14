[English](../../en/modules/constructs.md) | [Русский](../../ru/modules/constructs.md) | [Français](../../fr/modules/constructs.md) | [Español](../../es/modules/constructs.md) | [Deutsch](../../de/modules/constructs.md) | [Українська](../../uk/modules/constructs.md) | [日本語](../../ja/modules/constructs.md)

# `constructs` — Constructs Showcase

Manages software project cards, tech-stack tags, repository links, latency sparklines, and optional background HTTP healthcheck workers.

## 1. What It Does

- Manages software project cards, tech-stack tags, repository links, latency sparklines, and optional background HTTP healthcheck workers.
- Implements the `module.Module` contract under `internal/modules/constructs` without direct imports of sibling modules.

## 2. Who It Is For

- Operators and site owners using presets or fine-grained feature selection in `/_sysadmin/modules`.

## 3. Enabling and Disabling

- Enable or disable via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET`, or `SIMPLECMS_MODULES`. `core` remains always enabled.

```bash
curl -fsS http://127.0.0.1:8080/constructs
```

## 4. Settings

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `feature_constructs` | `true` / `false` | `true` | Enables project showcase |
| `feature_healthchecks` | `true` / `false` | `true` | Enables periodic outbound HTTP probes |

## 5. Environment Variables

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | No | Disables background outbound probes globally |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `constructs.read` | Admin, Editor | View constructs inventory |
| `constructs.write` | Admin, Editor | Save, probe, or delete constructs |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/constructs` | Public | Plain `404 Not Found` |
| `GET` | `/_sysadmin/constructs` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/constructs/save` | Admin + Auth + CSRF | Plain `404 Not Found` |
| `POST` | `/_sysadmin/constructs/{id}/probe` | Admin + Auth + CSRF | Plain `404 Not Found` |

## 8. Privacy and IP

- Zero tracking cookies on public traffic.
- Visitor hashes never persist raw IP addresses.
- Outbound calls (when applicable) enforce short timeouts, disabled redirects, and neutral `User-Agent`.

## 9. Common Scenarios

1. Apply a preset (`minimal`, `blog`, `community`, or `full`) from `/_sysadmin/modules`.
2. Confirm routes return `200 OK` when enabled and uniform `404 Not Found` when disabled.

## 10. Troubleshooting

- **Route returns `404 Not Found`:** confirm `constructs` is enabled in `/_sysadmin/modules` or `SIMPLECMS_MODULES`.

## 11. Data Lifecycle on Disable or Removal

Disabling `constructs` stops its routes, hides nav items, and halts its workers while preserving all SQLite rows and settings non-destructively.

## 12. Related Modules

See module docs for related integrations:

- [`seo`](seo.md)
- [`i18n`](i18n.md)
- [`core`](core.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
