[English](../en/ACCOUNTS.md) | [Русский](../ru/ACCOUNTS.md) | [Français](../fr/ACCOUNTS.md) | [Español](../es/ACCOUNTS.md) | [Deutsch](../de/ACCOUNTS.md) | [Українська](../uk/ACCOUNTS.md) | [日本語](../ja/ACCOUNTS.md)

# Konten, Autoren und Moderationsablauf

Leitfaden zu Benutzerrollen (`reader`, `author`, `maintainer`, `moderator`, `admin`), dem Autoren-Onboarding und der sicheren Prüfung eingereichter Inhalte.

## 1. Rollen und Berechtigungsgrenzen

- **`reader`:** Verwaltet `/me` und meldet Inhalte (`POST /reports`), ohne Zugang zu `<ADMIN_PATH>`.
- **`author`:** Besitzt `post.submit` und `project.submit`. Schreibt Entwürfe in `/me` und reicht sie zur Prüfung ein.
- **`maintainer`:** Vertrauenswürdiger Autor mit `*.publish_direct`.
- **`moderator`:** Besitzt `moderation.review` ausschließlich für `/_sysadmin/moderation` (`403` bei Rollen, Einstellungen, Modulen und Benutzern).

## 2. Wie man Autor wird

1. Fordern Sie vom Administrator einen Einladungscode für `author` an oder registrieren Sie sich bei `registration_mode = open`.
2. Speichern Sie nach `/register` Ihre 8 einmaligen Wiederherstellungscodes und öffnen Sie `/me`.
3. Erstellen Sie einen Entwurf unter `/me/posts/new` (bzw. `/me/projects/new` bei aktiviertem `constructs`).
4. Prüfen Sie die Markdown-Vorschau, ergänzen Sie die kompakten SEO-Felder und klicken Sie auf **Zur Prüfung senden**.
5. Verfolgen Sie Feedback in `/me`. Bearbeitungen an veröffentlichten Beiträgen erzeugen eine Revision, ohne die Live-Seite vorab zu verändern.

```bash
# Assign author role via SQLite/UI or invite flow, then verify permissions
go test ./internal/rbac/...
```

## 3. Wie man Einreichungen prüft

1. Melden Sie sich als `moderator` oder `admin` unter `<ADMIN_PATH>/login` an.
2. Filtern Sie die Warteschlange oder nutzen Sie Tastaturkürzel (`j`/`k`, `a`, `c`, `r`, `?`).
3. Prüfen Sie automatische Hinweise und den Zeilen-Diff bei geänderten Beiträgen.
4. Entscheiden Sie per **Freigeben**, **Änderungen anfordern** (Kommentar Pflicht) oder **Ablehnen** (Grund Pflicht).
5. Bearbeiten Sie Meldungen im Tab **Meldungen** – jede Aktion speichert einen Snapshot und lässt sich rückgängig machen.

## 4. Weiterführende Dokumentation

- [Modul `moderation`](modules/moderation.md) | [Modul `accounts`](modules/accounts.md) | [Modul `rbac`](modules/rbac.md) | [Modul `comments`](modules/comments.md) | [Modul `reactions`](modules/reactions.md) | [Modul `notifications`](modules/notifications.md)
- [Sicherheitsmodell](SECURITY.md) | [Konfiguration](CONFIGURATION.md)
