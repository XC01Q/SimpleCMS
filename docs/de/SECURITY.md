[English](../en/SECURITY.md) | [Русский](../ru/SECURITY.md) | [Français](../fr/SECURITY.md) | [Español](../es/SECURITY.md) | [Deutsch](../de/SECURITY.md) | [Українська](../uk/SECURITY.md) | [日本語](../ja/SECURITY.md)

# Sicherheitsmodell, Sitzungen, RBAC und Datenschutz

SimpleCMS trennt Endbenutzer-Sitzungen strikt vom Admin-Bereich, erzwingt einheitliches RBAC und verhindert IP- sowie Pfad-Leaks.

## 1. Getrennte Sitzungen und versteckter Admin-Pfad

- **Admin-Sitzung (`simplecms_session`):** `HttpOnly`, `SameSite=Strict`, strikt auf `<ADMIN_PATH>` begrenzt.
- **Benutzer-Sitzung (`simplecms_user_session`):** `HttpOnly`, `SameSite=Lax` mit eigenem Secret; gewährt niemals Zugriff auf `<ADMIN_PATH>`.
- **Kein Pfad-Leak:** `/login`, `/register` und `/me` verlinken oder verweisen niemals auf `SIMPLECMS_ADMIN_PATH`.

## 2. RBAC-Durchsetzung und Schutz vor Selbst-Aussperrung

- Alle Berechtigungen laufen über `rbac.Service.Can(...)` und `{{if can ...}}` (per AST-Test erzwungen).
- Das Entfernen der letzten aktiven `role.manage`-Zuweisung wird blockiert.

## 3. Passwörter, Rate-Limits, Vault und Recovery-Codes

- Argon2id-Passwörter (>= 10 Zeichen + Sperrliste häufiger Passwörter).
- Duales Rate-Limiting (täglicher SHA-256-IP-Hash + Konto) mit exponentiellem Cooldown und Turnstile.
- Optionale E-Mails AES-256-GCM-verschlüsselt; Einmal-Recovery-Codes ohne SMTP.

## 4. Externes SMTP-Relay und Datenportabilität

- Ausschließlich externes SMTP-Relay erlaubt (kein lokaler MTA, um Origin-IP-Header zu vermeiden).
- `/me/export` liefert JSON ohne Hashes; `/me/delete` löscht sauber inklusive Beitrags-Wahl.

```bash
go test -v ./internal/rbac ./internal/accounts
go test -v ./internal/server -run TestAccountsRBACFullLifecycleE2E
```
