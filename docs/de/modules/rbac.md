[English](../../en/modules/rbac.md) | [Русский](../../ru/modules/rbac.md) | [Français](../../fr/modules/rbac.md) | [Español](../../es/modules/rbac.md) | [Deutsch](../../de/modules/rbac.md) | [Українська](../../uk/modules/rbac.md) | [日本語](../../ja/modules/rbac.md)

# `rbac` — Rollenbasierte Zugriffskontrolle (`rbac`)

Bietet Multi-Rollen-RBAC (`reader`, `author`, `maintainer`, `moderator`, `admin`), einheitliche Prüfungen über `can(ctx, user, perm, res)` sowie Schutz vor Selbst-Aussperrung.

## 1. Was das Modul tut

- Bietet Multi-Rollen-RBAC (`reader`, `author`, `maintainer`, `moderator`, `admin`), einheitliche Prüfungen über `can(ctx, user, perm, res)` sowie Schutz vor Selbst-Aussperrung.
- Verwaltet `roles`, `permissions`, `role_permissions` und `user_roles` in SQLite, übernimmt bestehende Admins und verbietet direkte Rollennamen-Prüfungen.

## 2. Für wen es gedacht ist

- Betreiber mit mehreren Autoren, Moderatoren und benutzerdefinierten Rechten.

## 3. Aktivierung und Deaktivierung

- Standardmäßig in `community` und `full` aktiv oder über `/_sysadmin/modules` und `SIMPLECMS_MODULES` steuerbar. Benötigt `core`.

```bash
go test -v ./internal/rbac/...
```

## 4. Einstellungen

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| — | — | — | Configured via roles & permissions UI at `/_sysadmin/roles` |

## 5. Umgebungsvariablen

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | Set `community` or `full` to enable `rbac` by preset |

## 6. Berechtigungen

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `role.manage` | `admin` | Create/edit/delete roles and assign or revoke user roles |

## 7. Routen

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/roles` | Admin + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/create` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/update` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/{name}/delete` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/assign` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |
| `POST` | `/_sysadmin/roles/revoke` | Admin + CSRF + `role.manage` | Plain `404 Not Found` |

## 8. Datenschutz und IP

- Keine Cookies und keine IP-Speicherung.
- Alle Änderungen landen im `audit_log`.

## 9. Typische Anwendungsfälle

1. Aktiviere das Preset `community` und erstelle eine eigene Rolle unter `/_sysadmin/roles`.
2. Weise einem Konto mehrere Rollen zu.

## 10. Fehlerbehebung

- **Selbstsperren-Schutz:** Das letzte aktive `role.manage`-Recht kann nicht entzogen werden.

## 11. Datenlebenszyklus beim Deaktivieren oder Entfernen

Beim Deaktivieren liefert `/_sysadmin/roles` ein `404`; alle SQLite-Tabellen bleiben erhalten.

## 12. Verwandte Module

- [`accounts`](accounts.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [MODULES.md](../MODULES.md)
