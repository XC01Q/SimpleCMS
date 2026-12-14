[English](../../en/modules/analytics.md) | [Русский](../../ru/modules/analytics.md) | [Français](../../fr/modules/analytics.md) | [Español](../../es/modules/analytics.md) | [Deutsch](../../de/modules/analytics.md) | [Українська](../../uk/modules/analytics.md) | [日本語](../../ja/modules/analytics.md)

# `analytics` — Privacy Analytics

Collects cookieless pageviews using daily-rotated SHA-256 hashes over an async buffered Go channel and renders SVG traffic charts without storing raw IPs.

## 1. What It Does

- Collects cookieless pageviews using daily-rotated SHA-256 hashes over an async buffered Go channel and renders SVG traffic charts without storing raw IPs.
- Implements the `module.Module` contract under `internal/modules/analytics` without direct imports of sibling modules.

## 2. Who It Is For

- Operators and site owners using presets or fine-grained feature selection in `/_sysadmin/modules`.

## 3. Enabling and Disabling

- Enable or disable via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET`, or `SIMPLECMS_MODULES`. `core` remains always enabled.

```bash
sqlite3 ./data/simplecms.db "SELECT COUNT(*) FROM pageviews;"
```

## 4. Settings

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `feature_analytics` | `true` / `false` | `true` | Enables async pageview collection & SVG charts |

## 5. Environment Variables

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_METRICS_TOKEN` | `""` | No | Optional Bearer token for `/metrics` |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `analytics.read` | Admin | View aggregated traffic charts and active readers |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| Middleware | All public `GET` routes | Automatic | Skips collection cleanly |

## 8. Privacy and IP

- Zero tracking cookies on public traffic.
- Visitor hashes never persist raw IP addresses.
- Outbound calls (when applicable) enforce short timeouts, disabled redirects, and neutral `User-Agent`.

## 9. Common Scenarios

1. Apply a preset (`minimal`, `blog`, `community`, or `full`) from `/_sysadmin/modules`.
2. Confirm routes return `200 OK` when enabled and uniform `404 Not Found` when disabled.

## 10. Troubleshooting

- **Route returns `404 Not Found`:** confirm `analytics` is enabled in `/_sysadmin/modules` or `SIMPLECMS_MODULES`.

## 11. Data Lifecycle on Disable or Removal

Disabling `analytics` stops its routes, hides nav items, and halts its workers while preserving all SQLite rows and settings non-destructively.

## 12. Related Modules

See module docs for related integrations:

- [`core`](core.md)
- [`cloudflare`](cloudflare.md)
- [`datalogs`](datalogs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
