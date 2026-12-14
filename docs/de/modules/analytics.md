[English](../../en/modules/analytics.md) | [Русский](../../ru/modules/analytics.md) | [Français](../../fr/modules/analytics.md) | [Español](../../es/modules/analytics.md) | [Deutsch](../../de/modules/analytics.md) | [Українська](../../uk/modules/analytics.md) | [日本語](../../ja/modules/analytics.md)

# `analytics` — Datenschutzfreundliche Webanalyse

Erfasst Seitenaufrufe cookiefrei per täglich rotiertem SHA-256-Hash über einen asynchronen Go-Kanal und erstellt SVG-Diagramme ohne Roh-IPs.

## 1. Was das Modul tut

- Erfasst Seitenaufrufe cookiefrei per täglich rotiertem SHA-256-Hash über einen asynchronen Go-Kanal und erstellt SVG-Diagramme ohne Roh-IPs.
- Implementiert `module.Module` unter `internal/modules/analytics` ohne direkte Importe anderer Feature-Module.

## 2. Für wen es gedacht ist

- Betreiber und Administratoren, die Profile oder modulare Freischaltungen unter `/_sysadmin/modules` nutzen.

## 3. Aktivierung und Deaktivierung

- Steuerbar über `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` oder `SIMPLECMS_MODULES` (`core` bleibt stets aktiv).

```bash
sqlite3 ./data/simplecms.db "SELECT COUNT(*) FROM pageviews;"
```

## 4. Einstellungen

| Schlüssel | Werte | Standard | Beschreibung |
| :--- | :--- | :--- | :--- |
| `feature_analytics` | `true` / `false` | `true` | Enables async pageview collection & SVG charts |

## 5. Umgebungsvariablen

| Variable | Standard | Pflicht | Beschreibung |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_METRICS_TOKEN` | `""` | No | Optional Bearer token for `/metrics` |

## 6. Berechtigungen

| Berechtigung | Rollen | Bereich |
| :--- | :--- | :--- |
| `analytics.read` | Admin | View aggregated traffic charts and active readers |

## 7. Routen

| Methode | Pfad | Zugriff | Bei Deaktivierung |
| :--- | :--- | :--- | :--- |
| Middleware | All public `GET` routes | Automatic | Skips collection cleanly |

## 8. Datenschutz und IP

- Keine Cookies für öffentliche Besucher.
- Keine Speicherung von Roh-IPs.
- Ausgehende Anfragen mit kurzen Timeouts, ohne Weiterleitungen und neutralem `User-Agent`.

## 9. Typische Anwendungsfälle

1. Wende ein Preset (`minimal`, `blog`, `community`, `full`) unter `/_sysadmin/modules` an.
2. Prüfe, ob deaktivierte Endpunkte einheitlich `404 Not Found` liefern.

## 10. Fehlerbehebung

- **Endpunkt liefert `404 Not Found`:** Stelle sicher, dass `analytics` unter `/_sysadmin/modules` aktiv ist.

## 11. Datenlebenszyklus beim Deaktivieren oder Entfernen

Beim Deaktivieren von `analytics` stoppen Worker und Routen, während alle SQLite-Tabellen vollständig erhalten bleiben.

## 12. Verwandte Module

Verwandte Module:

- [`core`](core.md)
- [`cloudflare`](cloudflare.md)
- [`datalogs`](datalogs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
