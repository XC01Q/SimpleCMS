[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — Generative Background

Serves the Canvas 2D procedural neuro-field animation (`web/static/js/background.js`) with adaptive FPS throttling, `prefers-reduced-motion` compliance, and static fallback.

## 1. What It Does

- Serves the Canvas 2D procedural neuro-field animation (`web/static/js/background.js`) with adaptive FPS throttling, `prefers-reduced-motion` compliance, and static fallback.
- Implements the `module.Module` contract under `internal/modules/background` without direct imports of sibling modules.

## 2. Who It Is For

- Operators and site owners using presets or fine-grained feature selection in `/_sysadmin/modules`.

## 3. Enabling and Disabling

- Enable or disable via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET`, or `SIMPLECMS_MODULES`. `core` remains always enabled.

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
```

## 4. Settings

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `default_background` | `generative`, `static`, `off` | `static` (`generative` in `full`) | Background rendering mode |

## 5. Environment Variables

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | None |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `background.manage` | Admin | Configure default background rendering mode |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Public static asset | Plain `404 Not Found` |

## 8. Privacy and IP

- Zero tracking cookies on public traffic.
- Visitor hashes never persist raw IP addresses.
- Outbound calls (when applicable) enforce short timeouts, disabled redirects, and neutral `User-Agent`.

## 9. Common Scenarios

1. Apply a preset (`minimal`, `blog`, `community`, or `full`) from `/_sysadmin/modules`.
2. Confirm routes return `200 OK` when enabled and uniform `404 Not Found` when disabled.

## 10. Troubleshooting

- **Route returns `404 Not Found`:** confirm `background` is enabled in `/_sysadmin/modules` or `SIMPLECMS_MODULES`.

## 11. Data Lifecycle on Disable or Removal

Disabling `background` stops its routes, hides nav items, and halts its workers while preserving all SQLite rows and settings non-destructively.

## 12. Related Modules

See module docs for related integrations:

- [`core`](core.md)
- [`datalogs`](datalogs.md)
- [`constructs`](constructs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
