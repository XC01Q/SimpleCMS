[English](../../en/modules/seo.md) | [Русский](../../ru/modules/seo.md) | [Français](../../fr/modules/seo.md) | [Español](../../es/modules/seo.md) | [Deutsch](../../de/modules/seo.md) | [Українська](../../uk/modules/seo.md) | [日本語](../../ja/modules/seo.md)

# `seo` — SEO Toolkit

Generates `<head>` OpenGraph/Twitter meta tags, JSON-LD, 1200x630 OG cards, dynamic `/sitemap.xml`, RSS/Atom feeds, `/robots.txt`, redirects, 404 tracking, and IndexNow pings.

## 1. What It Does

- Generates `<head>` OpenGraph/Twitter meta tags, JSON-LD, 1200x630 OG cards, dynamic `/sitemap.xml`, RSS/Atom feeds, `/robots.txt`, redirects, 404 tracking, and IndexNow pings.
- Implements the `module.Module` contract under `internal/modules/seo` without direct imports of sibling modules.

## 2. Who It Is For

- Operators and site owners using presets or fine-grained feature selection in `/_sysadmin/modules`.

## 3. Enabling and Disabling

- Enable or disable via `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET`, or `SIMPLECMS_MODULES`. `core` remains always enabled.

```bash
curl -fsS http://127.0.0.1:8080/sitemap.xml
```

## 4. Settings

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `seo_title_pattern` | String | `%title% — %site%` | HTML `<title>` format |
| `seo_index_site` | `true` / `false` | `true` | Controls global indexing vs `Disallow: /` |
| `seo_show_generator` | `true` / `false` | `false` | Toggles `<meta name="generator">` |
| `seo_llms_txt_enabled` | `true` / `false` | `false` | Exposes `/llms.txt` |
| `seo_indexnow_key` | String | `""` | IndexNow verification key |

## 5. Environment Variables

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | No | Base URL for canonicals & sitemaps |

## 6. Permissions

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `seo.read` | Admin, Editor | View SEO audit, redirects, and 404 monitor |
| `seo.write` | Admin | Edit SEO settings, redirects, and trigger IndexNow |

## 7. Routes

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/sitemap.xml`, `/robots.txt`, `/rss.xml`, `/atom.xml` | Public | Plain `404 Not Found` |
| `GET` | `/og/{slug}` | Public (rate-limited) | Plain `404 Not Found` |
| `GET` | `/_sysadmin/seo` | Admin + Auth | Plain `404 Not Found` |

## 8. Privacy and IP

- Zero tracking cookies on public traffic.
- Visitor hashes never persist raw IP addresses.
- Outbound calls (when applicable) enforce short timeouts, disabled redirects, and neutral `User-Agent`.

## 9. Common Scenarios

1. Apply a preset (`minimal`, `blog`, `community`, or `full`) from `/_sysadmin/modules`.
2. Confirm routes return `200 OK` when enabled and uniform `404 Not Found` when disabled.

## 10. Troubleshooting

- **Route returns `404 Not Found`:** confirm `seo` is enabled in `/_sysadmin/modules` or `SIMPLECMS_MODULES`.

## 11. Data Lifecycle on Disable or Removal

Disabling `seo` stops its routes, hides nav items, and halts its workers while preserving all SQLite rows and settings non-destructively.

## 12. Related Modules

See module docs for related integrations:

- [`datalogs`](datalogs.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
