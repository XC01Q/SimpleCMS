[English](../../en/modules/accounts.md) | [Русский](../../ru/modules/accounts.md) | [Français](../../fr/modules/accounts.md) | [Español](../../es/modules/accounts.md) | [Deutsch](../../de/modules/accounts.md) | [Українська](../../uk/modules/accounts.md) | [日本語](../../ja/modules/accounts.md)

# `accounts` — Konten und Benutzerportal (`accounts`)

Ergänzt konfigurierbare Registrierung (`closed`, `invite`, `open`), getrennte Sitzungen (`simplecms_user_session`), das `/me`-Portal, Einmal-Recovery-Codes sowie JSON-Export und Kontolöschung.

## 1. Was das Modul tut

- Ergänzt konfigurierbare Registrierung (`closed`, `invite`, `open`), getrennte Sitzungen (`simplecms_user_session`), das `/me`-Portal, Einmal-Recovery-Codes sowie JSON-Export und Kontolöschung.
- Erweitert `users` rückwärtskompatibel, bindet Floyd-Steinberg-Avatare, duales Rate-Limiting mit progressivem Backoff, Turnstile und Template-Slots (`me.dashboard`, `profile.content`) ein.

## 2. Für wen es gedacht ist

- Communitys, Multi-Autoren-Blogs und geschlossene Einladungsknoten.

## 3. Aktivierung und Deaktivierung

- In `community` und `full` aktiv; benötigt `core` und `rbac`.

```bash
go test -v ./internal/accounts/...
```

## 4. Einstellungen

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `registration_mode` | `closed`, `invite`, `open` | `closed` | Public sign-up mode |
| `smtp_enabled` | `true` / `false` | `false` | Enables outbound email via external SMTP relay |
| `smtp_host` | External hostname | `""` | External SMTP relay host (loopback/private blocked) |
| `smtp_port` | `1..65535` | `587` | External SMTP relay TCP port |
| `smtp_user` | String | `""` | External SMTP authentication username |
| `smtp_pass_enc` | Vault encrypted string | `""` | External SMTP password encrypted with `SIMPLECMS_SECRET` |
| `smtp_from` | Email address | `""` | Sender envelope `From` header |

## 5. Umgebungsvariablen

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | External SMTP relay host |
| `SIMPLECMS_SMTP_PORT` | `587` | No | External SMTP relay port |
| `SIMPLECMS_SMTP_USER` | `""` | No | External SMTP username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | External SMTP password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address for relay delivery |

## 6. Berechtigungen

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `user.manage` | `admin` | Manage user statuses, registration mode, invites, and SMTP relay settings |

## 7. Routen

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/login`, `/register`, `/recover` | Public (`noindex`, CSRF, rate-limited) | Plain `404 Not Found` |
| `GET/POST` | `/me`, `/me/*` | User session (`simplecms_user_session`) + CSRF | Plain `404 Not Found` |
| `GET` | `/u/{username}` | Public (only when `public_profile=true`) | Plain `404 Not Found` |
| `GET/POST` | `/_sysadmin/users`, `/_sysadmin/invites/*` | Admin + CSRF + `user.manage` | Plain `404 Not Found` |

## 8. Datenschutz und IP

- Das Cookie `simplecms_user_session` (`SameSite=Lax`) bleibt strikt von `<ADMIN_PATH>` getrennt.
- Rate-Limits nutzen nur täglich rotierende SHA-256-IP-Hashes; `last_seen_at` wird auf volle Stunden gerundet.
- Optionale E-Mails erfordern `SIMPLECMS_SECRET`; SMTP erzwingt ein externes Relay.

## 9. Typische Anwendungsfälle

1. Aktiviere `registration_mode = invite` unter `/_sysadmin/users` und erzeuge einen Einladungscode.
2. Registriere dich unter `/register`, sichere die 8 Recovery-Codes und verwalte dein Konto in `/me`.

## 10. Fehlerbehebung

- **Einladung abgelehnt:** Einladungen sind einmalig und zeitlich begrenzt.
- **SMTP verweigert:** Lokale Hosts sind zum Schutz der Origin-IP blockiert.

## 11. Datenlebenszyklus beim Deaktivieren oder Entfernen

Beim Deaktivieren liefern `/login`, `/register`, `/me` und `/_sysadmin/users` einheitlich `404` bei voller Datenerhaltung.

## 12. Verwandte Module

- [`rbac`](rbac.md)
- [`moderation`](moderation.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [ACCOUNTS.md](../ACCOUNTS.md) | [CONFIGURATION.md](../CONFIGURATION.md)
