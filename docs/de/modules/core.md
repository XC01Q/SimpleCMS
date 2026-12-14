[English](../../en/modules/core.md) | [Русский](../../ru/modules/core.md) | [Français](../../fr/modules/core.md) | [Español](../../es/modules/core.md) | [Deutsch](../../de/modules/core.md) | [Українська](../../uk/modules/core.md) | [日本語](../../ja/modules/core.md)

# `core` — Kern-Laufzeitumgebung

Stellt HTTP-Start, `/setup`-Assistent, Argon2id-Auth, Medienverwaltung, `.zip`/`.md`-Backups, CLI `/api/cli`, SSE-Telemetrie und `/_sysadmin/modules` bereit.

## 1. Was das Modul tut

- Stellt HTTP-Start, `/setup`-Assistent, Argon2id-Auth, Medienverwaltung, `.zip`/`.md`-Backups, CLI `/api/cli`, SSE-Telemetrie und `/_sysadmin/modules` bereit.
- Implementiert `module.Module` unter `internal/modules/core` ohne direkte Importe anderer Feature-Module.

## 2. Für wen es gedacht ist

- Betreiber und Administratoren, die Profile oder modulare Freischaltungen unter `/_sysadmin/modules` nutzen.

## 3. Aktivierung und Deaktivierung

- Steuerbar über `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` oder `SIMPLECMS_MODULES` (`core` bleibt stets aktiv).

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

## 4. Einstellungen

| Schlüssel | Werte | Standard | Beschreibung |
| :--- | :--- | :--- | :--- |
| `site_name` | String | `SimpleCMS` | Site title |
| `site_domain` | String | `""` | Primary domain |
| `default_theme` | `gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city` | `gnome-dark` | Default UI theme |
| `default_animations` | `on`, `off` | `on` | UI transition toggle |

## 5. Umgebungsvariablen

| Variable | Standard | Pflicht | Beschreibung |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | No | HTTP listen address |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | No | Customizable admin prefix |
| `SIMPLECMS_DB` | `./data/simplecms.db` | No | SQLite database path |
| `SIMPLECMS_SECRET` | `""` | No | Secret for signing & encryption |

## 6. Berechtigungen

| Berechtigung | Rollen | Bereich |
| :--- | :--- | :--- |
| `core.admin` | Admin | Access admin console and module manager |
| `core.settings` | Admin | Update core settings and apply presets |
| `core.media` | Admin | Upload and delete media assets |
| `core.backup` | Admin | Export `.zip` SQLite backups and `.md` archives |

## 7. Routen

| Methode | Pfad | Zugriff | Bei Deaktivierung |
| :--- | :--- | :--- | :--- |
| `GET` | `/` | Public | Always enabled (`core`) |
| `GET/POST` | `/setup` | Pre-install only | `404 Not Found` once installed |
| `POST` | `/api/cli` | Rate-limited public CLI | Always enabled (`core`) |
| `GET` | `/_sysadmin/modules` | Admin + Auth | Always enabled (`core`) |
| `GET` | `/_sysadmin/backup.zip` | Admin + Auth | Always enabled (`core`) |

## 8. Datenschutz und IP

- Keine Cookies für öffentliche Besucher.
- Keine Speicherung von Roh-IPs.
- Ausgehende Anfragen mit kurzen Timeouts, ohne Weiterleitungen und neutralem `User-Agent`.

## 9. Typische Anwendungsfälle

1. Wende ein Preset (`minimal`, `blog`, `community`, `full`) unter `/_sysadmin/modules` an.
2. Prüfe, ob deaktivierte Endpunkte einheitlich `404 Not Found` liefern.

## 10. Fehlerbehebung

- **Endpunkt liefert `404 Not Found`:** Stelle sicher, dass `core` unter `/_sysadmin/modules` aktiv ist.

## 11. Datenlebenszyklus beim Deaktivieren oder Entfernen

Beim Deaktivieren von `core` stoppen Worker und Routen, während alle SQLite-Tabellen vollständig erhalten bleiben.

## 12. Verwandte Module

Verwandte Module:

- [`datalogs`](datalogs.md)
- [`background`](background.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
