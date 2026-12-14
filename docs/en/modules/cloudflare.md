[English](../../en/modules/cloudflare.md) | [Русский](../../ru/modules/cloudflare.md) | [Français](../../fr/modules/cloudflare.md) | [Español](../../es/modules/cloudflare.md) | [Deutsch](../../de/modules/cloudflare.md) | [Українська](../../uk/modules/cloudflare.md) | [日本語](../../ja/modules/cloudflare.md)

# `cloudflare` — Cloudflare Integration

Connects Cloudflare Tunnel/Proxy Origin Lock (`X-Origin-Auth`), Turnstile verification, encrypted API token Plan/Apply setup, IP leak diagnostics, and edge cache purging.

## 1. What It Does

- Connects Cloudflare Tunnel/Proxy Origin Lock (`X-Origin-Auth`), Turnstile verification, encrypted API token Plan/Apply setup, IP leak diagnostics, and edge cache purging.
- Implements the `module.Module` contract under `internal/modules/cloudflare` without direct imports of sibling modules.

## 2. Who It Is For

- Operators and site owners using presets or fine-grained feature selection in `/_sysadmin/modules`.

## 3. Enabling and Disabling

- Enable or disable via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET`, or `SIMPLECMS_MODULES`. `core` remains always enabled.

```bash
./simplecms turnstile disable
```

## 4. Settings

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `cf_mode` | `off`, `proxy`, `tunnel` | `off` | Active Cloudflare edge mode |
| `cf_origin_lock` | `true` / `false` | `false` | Enforces proxy/tunnel origin protection |
| `cf_turnstile_mode` | `off`, `login`, `login+cli+setup` | `off` | Turnstile CAPTCHA scope |

## 5. Environment Variables

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_CF_MODE` | `off` | No | Overrides `cf_mode` (`off`/`proxy`/`tunnel`) |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | No | Shared `X-Origin-Auth` header token in proxy mode |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | No | Turnstile sitekey override |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | No | Turnstile secret override |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `cloudflare.read` | Admin | View IP leak checklist, Turnstile, and token status |
| `cloudflare.manage` | Admin | Run Cloudflare API Plan/Apply and store encrypted tokens |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/cloudflare` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/cloudflare/plan` | Admin + Auth + CSRF + Password | Plain `404 Not Found` |
| `POST` | `/_sysadmin/cloudflare/apply` | Admin + Auth + CSRF + Password | Plain `404 Not Found` |

## 8. Privacy and IP

- Zero tracking cookies on public traffic.
- Visitor hashes never persist raw IP addresses.
- Outbound calls (when applicable) enforce short timeouts, disabled redirects, and neutral `User-Agent`.

## 9. Common Scenarios

1. Apply a preset (`minimal`, `blog`, `community`, or `full`) from `/_sysadmin/modules`.
2. Confirm routes return `200 OK` when enabled and uniform `404 Not Found` when disabled.

## 10. Troubleshooting

- **Route returns `404 Not Found`:** confirm `cloudflare` is enabled in `/_sysadmin/modules` or `SIMPLECMS_MODULES`.

## 11. Data Lifecycle on Disable or Removal

Disabling `cloudflare` stops its routes, hides nav items, and halts its workers while preserving all SQLite rows and settings non-destructively.

## 12. Related Modules

See module docs for related integrations:

- [`core`](core.md)
- [`seo`](seo.md)
- [`analytics`](analytics.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
