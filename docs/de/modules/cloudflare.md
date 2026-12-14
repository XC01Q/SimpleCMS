[English](../../en/modules/cloudflare.md) | [Русский](../../ru/modules/cloudflare.md) | [Français](../../fr/modules/cloudflare.md) | [Español](../../es/modules/cloudflare.md) | [Deutsch](../../de/modules/cloudflare.md) | [Українська](../../uk/modules/cloudflare.md) | [日本語](../../ja/modules/cloudflare.md)

# `cloudflare` — Cloudflare-Integration

Bietet Cloudflare Tunnel/Proxy Origin Lock (`X-Origin-Auth`), Turnstile, verschlüsselten API Plan/Apply-Assistenten, IP-Leak-Prüfung und Cache-Purge.

## 1. Was das Modul tut

- Bietet Cloudflare Tunnel/Proxy Origin Lock (`X-Origin-Auth`), Turnstile, verschlüsselten API Plan/Apply-Assistenten, IP-Leak-Prüfung und Cache-Purge.
- Implementiert `module.Module` unter `internal/modules/cloudflare` ohne direkte Importe anderer Feature-Module.

## 2. Für wen es gedacht ist

- Betreiber und Administratoren, die Profile oder modulare Freischaltungen unter `/_sysadmin/modules` nutzen.

## 3. Aktivierung und Deaktivierung

- Steuerbar über `/setup`, `/_sysadmin/modules`, `SIMPLECMS_PRESET` oder `SIMPLECMS_MODULES` (`core` bleibt stets aktiv).

```bash
./simplecms turnstile disable
```

## 4. Einstellungen

| Schlüssel | Werte | Standard | Beschreibung |
| :--- | :--- | :--- | :--- |
| `cf_mode` | `off`, `proxy`, `tunnel` | `off` | Active Cloudflare edge mode |
| `cf_origin_lock` | `true` / `false` | `false` | Enforces proxy/tunnel origin protection |
| `cf_turnstile_mode` | `off`, `login`, `login+cli+setup` | `off` | Turnstile CAPTCHA scope |

## 5. Umgebungsvariablen

| Variable | Standard | Pflicht | Beschreibung |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_CF_MODE` | `off` | No | Overrides `cf_mode` (`off`/`proxy`/`tunnel`) |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | No | Shared `X-Origin-Auth` header token in proxy mode |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | No | Turnstile sitekey override |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | No | Turnstile secret override |

## 6. Berechtigungen

| Berechtigung | Rollen | Bereich |
| :--- | :--- | :--- |
| `cloudflare.read` | Admin | View IP leak checklist, Turnstile, and token status |
| `cloudflare.manage` | Admin | Run Cloudflare API Plan/Apply and store encrypted tokens |

## 7. Routen

| Methode | Pfad | Zugriff | Bei Deaktivierung |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/cloudflare` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/cloudflare/plan` | Admin + Auth + CSRF + Password | Plain `404 Not Found` |
| `POST` | `/_sysadmin/cloudflare/apply` | Admin + Auth + CSRF + Password | Plain `404 Not Found` |

## 8. Datenschutz und IP

- Keine Cookies für öffentliche Besucher.
- Keine Speicherung von Roh-IPs.
- Ausgehende Anfragen mit kurzen Timeouts, ohne Weiterleitungen und neutralem `User-Agent`.

## 9. Typische Anwendungsfälle

1. Wende ein Preset (`minimal`, `blog`, `community`, `full`) unter `/_sysadmin/modules` an.
2. Prüfe, ob deaktivierte Endpunkte einheitlich `404 Not Found` liefern.

## 10. Fehlerbehebung

- **Endpunkt liefert `404 Not Found`:** Stelle sicher, dass `cloudflare` unter `/_sysadmin/modules` aktiv ist.

## 11. Datenlebenszyklus beim Deaktivieren oder Entfernen

Beim Deaktivieren von `cloudflare` stoppen Worker und Routen, während alle SQLite-Tabellen vollständig erhalten bleiben.

## 12. Verwandte Module

Verwandte Module:

- [`core`](core.md)
- [`seo`](seo.md)
- [`analytics`](analytics.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
