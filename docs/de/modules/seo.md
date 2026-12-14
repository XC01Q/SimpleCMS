[English](../../en/modules/seo.md) | [Русский](../../ru/modules/seo.md) | [Français](../../fr/modules/seo.md) | [Español](../../es/modules/seo.md) | [Deutsch](../../de/modules/seo.md) | [Українська](../../uk/modules/seo.md) | [日本語](../../ja/modules/seo.md)

# `seo` — Integriertes SEO

Erzeugt OpenGraph/Twitter-Tags, JSON-LD, 1200x630-OG-Karten, dynamische `/sitemap.xml`, RSS/Atom-Feeds, `/robots.txt`, Weiterleitungen, 404-Monitor und IndexNow.

## 1. Was das Modul tut

- Erzeugt OpenGraph/Twitter-Tags, JSON-LD, 1200x630-OG-Karten, dynamische `/sitemap.xml`, RSS/Atom-Feeds, `/robots.txt`, Weiterleitungen, 404-Monitor und IndexNow.
- Implementiert `module.Module` unter `internal/modules/seo` ohne direkte Importe anderer Feature-Module.

## 2. Für wen es gedacht ist

- Betreiber und Administratoren, die Profile oder modulare Freischaltungen unter `/_sysadmin/modules` nutzen.

## 3. Aktivierung und Deaktivierung

- Steuerbar über `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` oder `SIMPLECMS_MODULES` (`core` bleibt stets aktiv).

```bash
curl -fsS http://127.0.0.1:8080/sitemap.xml
```

## 4. Einstellungen

| Schlüssel | Werte | Standard | Beschreibung |
| :--- | :--- | :--- | :--- |
| `seo_title_pattern` | String | `%title% — %site%` | HTML `<title>` format |
| `seo_index_site` | `true` / `false` | `true` | Controls global indexing vs `Disallow: /` |
| `seo_show_generator` | `true` / `false` | `false` | Toggles `<meta name="generator">` |
| `seo_llms_txt_enabled` | `true` / `false` | `false` | Exposes `/llms.txt` |
| `seo_indexnow_key` | String | `""` | IndexNow verification key |

## 5. Umgebungsvariablen

| Variable | Standard | Pflicht | Beschreibung |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | No | Base URL for canonicals & sitemaps |

## 6. Berechtigungen

| Berechtigung | Rollen | Bereich |
| :--- | :--- | :--- |
| `seo.read` | Admin, Editor | View SEO audit, redirects, and 404 monitor |
| `seo.write` | Admin | Edit SEO settings, redirects, and trigger IndexNow |

## 7. Routen

| Methode | Pfad | Zugriff | Bei Deaktivierung |
| :--- | :--- | :--- | :--- |
| `GET` | `/sitemap.xml`, `/robots.txt`, `/rss.xml`, `/atom.xml` | Public | Plain `404 Not Found` |
| `GET` | `/og/{slug}` | Public (rate-limited) | Plain `404 Not Found` |
| `GET` | `/_sysadmin/seo` | Admin + Auth | Plain `404 Not Found` |

## 8. Datenschutz und IP

- Keine Cookies für öffentliche Besucher.
- Keine Speicherung von Roh-IPs.
- Ausgehende Anfragen mit kurzen Timeouts, ohne Weiterleitungen und neutralem `User-Agent`.

## 9. Typische Anwendungsfälle

1. Wende ein Preset (`minimal`, `blog`, `community`, `full`) unter `/_sysadmin/modules` an.
2. Prüfe, ob deaktivierte Endpunkte einheitlich `404 Not Found` liefern.

## 10. Fehlerbehebung

- **Endpunkt liefert `404 Not Found`:** Stelle sicher, dass `seo` unter `/_sysadmin/modules` aktiv ist.

## 11. Datenlebenszyklus beim Deaktivieren oder Entfernen

Beim Deaktivieren von `seo` stoppen Worker und Routen, während alle SQLite-Tabellen vollständig erhalten bleiben.

## 12. Verwandte Module

Verwandte Module:

- [`datalogs`](datalogs.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
