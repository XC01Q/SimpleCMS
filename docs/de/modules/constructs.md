[English](../../en/modules/constructs.md) | [Русский](../../ru/modules/constructs.md) | [Français](../../fr/modules/constructs.md) | [Español](../../es/modules/constructs.md) | [Deutsch](../../de/modules/constructs.md) | [Українська](../../uk/modules/constructs.md) | [日本語](../../ja/modules/constructs.md)

# `constructs` — Constructs-Projektschau

Verwaltet Projektkarten, Tech-Stack-Tags, Repository-Links, Latenz-Sparklines und optionale HTTP-Healthcheck-Worker.

## 1. Was das Modul tut

- Verwaltet Projektkarten, Tech-Stack-Tags, Repository-Links, Latenz-Sparklines und optionale HTTP-Healthcheck-Worker.
- Implementiert `module.Module` unter `internal/modules/constructs` ohne direkte Importe anderer Feature-Module.

## 2. Für wen es gedacht ist

- Betreiber und Administratoren, die Profile oder modulare Freischaltungen unter `/_sysadmin/modules` nutzen.

## 3. Aktivierung und Deaktivierung

- Steuerbar über `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` oder `SIMPLECMS_MODULES` (`core` bleibt stets aktiv).

```bash
curl -fsS http://127.0.0.1:8080/constructs
```

## 4. Einstellungen

| Schlüssel | Werte | Standard | Beschreibung |
| :--- | :--- | :--- | :--- |
| `feature_constructs` | `true` / `false` | `true` | Enables project showcase |
| `feature_healthchecks` | `true` / `false` | `true` | Enables periodic outbound HTTP probes |

## 5. Umgebungsvariablen

| Variable | Standard | Pflicht | Beschreibung |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | No | Disables background outbound probes globally |

## 6. Berechtigungen

| Berechtigung | Rollen | Bereich |
| :--- | :--- | :--- |
| `constructs.read` | Admin, Editor | View constructs inventory |
| `constructs.write` | Admin, Editor | Save, probe, or delete constructs |

## 7. Routen

| Methode | Pfad | Zugriff | Bei Deaktivierung |
| :--- | :--- | :--- | :--- |
| `GET` | `/constructs` | Public | Plain `404 Not Found` |
| `GET` | `/_sysadmin/constructs` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/constructs/save` | Admin + Auth + CSRF | Plain `404 Not Found` |
| `POST` | `/_sysadmin/constructs/{id}/probe` | Admin + Auth + CSRF | Plain `404 Not Found` |

## 8. Datenschutz und IP

- Keine Cookies für öffentliche Besucher.
- Keine Speicherung von Roh-IPs.
- Ausgehende Anfragen mit kurzen Timeouts, ohne Weiterleitungen und neutralem `User-Agent`.

## 9. Typische Anwendungsfälle

1. Wende ein Preset (`minimal`, `blog`, `community`, `full`) unter `/_sysadmin/modules` an.
2. Prüfe, ob deaktivierte Endpunkte einheitlich `404 Not Found` liefern.

## 10. Fehlerbehebung

- **Endpunkt liefert `404 Not Found`:** Stelle sicher, dass `constructs` unter `/_sysadmin/modules` aktiv ist.

## 11. Datenlebenszyklus beim Deaktivieren oder Entfernen

Beim Deaktivieren von `constructs` stoppen Worker und Routen, während alle SQLite-Tabellen vollständig erhalten bleiben.

## 12. Verwandte Module

Verwandte Module:

- [`seo`](seo.md)
- [`i18n`](i18n.md)
- [`core`](core.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
