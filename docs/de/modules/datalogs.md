[English](../../en/modules/datalogs.md) | [Русский](../../ru/modules/datalogs.md) | [Français](../../fr/modules/datalogs.md) | [Español](../../es/modules/datalogs.md) | [Deutsch](../../de/modules/datalogs.md) | [Українська](../../uk/modules/datalogs.md) | [日本語](../../ja/modules/datalogs.md)

# `datalogs` — Datalogs-Publikationen

Verwaltet Blogbeiträge (Entwurf, Veröffentlicht, Geplant), Markdown + Chroma-Rendering, `bluemonday`-Bereinigung, Revisionen und EventBus-Benachrichtigungen.

## 1. Was das Modul tut

- Verwaltet Blogbeiträge (Entwurf, Veröffentlicht, Geplant), Markdown + Chroma-Rendering, `bluemonday`-Bereinigung, Revisionen und EventBus-Benachrichtigungen.
- Implementiert `module.Module` unter `internal/modules/datalogs` ohne direkte Importe anderer Feature-Module.

## 2. Für wen es gedacht ist

- Betreiber und Administratoren, die Profile oder modulare Freischaltungen unter `/_sysadmin/modules` nutzen.

## 3. Aktivierung und Deaktivierung

- Steuerbar über `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` oder `SIMPLECMS_MODULES` (`core` bleibt stets aktiv).

```bash
curl -fsS http://127.0.0.1:8080/datalogs
```

## 4. Einstellungen

| Schlüssel | Werte | Standard | Beschreibung |
| :--- | :--- | :--- | :--- |
| `feature_datalogs` | `true` / `false` | `true` | Enables or disables public/admin blog routes |

## 5. Umgebungsvariablen

| Variable | Standard | Pflicht | Beschreibung |
| :--- | :--- | :--- | :--- |
| — | — | — | None (uses `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES`) |

## 6. Berechtigungen

| Berechtigung | Rollen | Bereich |
| :--- | :--- | :--- |
| `datalogs.read` | Admin, Editor | View posts and drafts |
| `datalogs.write` | Admin, Editor | Create, edit, publish, and delete posts |

## 7. Routen

| Methode | Pfad | Zugriff | Bei Deaktivierung |
| :--- | :--- | :--- | :--- |
| `GET` | `/datalogs` | Public | Plain `404 Not Found` |
| `GET` | `/datalogs/{slug}` | Public | Plain `404 Not Found` |
| `GET` | `/_sysadmin/posts` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/posts/save` | Admin + Auth + CSRF | Plain `404 Not Found` |
| `POST` | `/_sysadmin/posts/{id}/delete` | Admin + Auth + CSRF | Plain `404 Not Found` |

## 8. Datenschutz und IP

- Keine Cookies für öffentliche Besucher.
- Keine Speicherung von Roh-IPs.
- Ausgehende Anfragen mit kurzen Timeouts, ohne Weiterleitungen und neutralem `User-Agent`.

## 9. Typische Anwendungsfälle

1. Wende ein Preset (`minimal`, `blog`, `community`, `full`) unter `/_sysadmin/modules` an.
2. Prüfe, ob deaktivierte Endpunkte einheitlich `404 Not Found` liefern.

## 10. Fehlerbehebung

- **Endpunkt liefert `404 Not Found`:** Stelle sicher, dass `datalogs` unter `/_sysadmin/modules` aktiv ist.

## 11. Datenlebenszyklus beim Deaktivieren oder Entfernen

Beim Deaktivieren von `datalogs` stoppen Worker und Routen, während alle SQLite-Tabellen vollständig erhalten bleiben.

## 12. Verwandte Module

Verwandte Module:

- [`seo`](seo.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
