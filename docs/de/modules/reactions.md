[English](../../en/modules/reactions.md) | [Русский](../../ru/modules/reactions.md) | [Français](../../fr/modules/reactions.md) | [Español](../../es/modules/reactions.md) | [Deutsch](../../de/modules/reactions.md) | [Українська](../../uk/modules/reactions.md) | [日本語](../../ja/modules/reactions.md)

# `reactions` — Reaktionen, Lesezeichen und Abonnements (`reactions`)

Bietet atomare Reaktionen, Lesezeichen unter `/me` und Abonnements für Autoren oder Beiträge.

## 1. Funktionsumfang

- Erlaubt genau eine Reaktion pro Benutzer und Ziel mittels atomarer SQLite-Transaktion.
- Ermöglicht Lesezeichen in `/me` und Autoren-Abonnements.
- Zeigt anonymen Besuchern schreibgeschützte Zähler ohne Cookies.

## 2. Zielgruppe

- Nodes mit leichtgewichtigem Leser-Engagement, Lesezeichen und Abos.

## 3. Aktivieren und Deaktivieren

- In `community` und `full` enthalten; benötigt `core` und `accounts`.

```bash
go test -cover ./internal/reactions/...
```

## 4. Einstellungen

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `reactions_allowed_kinds` | CSV of kinds | `like,heart,fire,rocket,eyes` | Enabled reaction pills |
| `reactions_enable_dislike` | `true` / `false` | `false` | Adds optional `dislike` button |

## 5. Umgebungsvariablen

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `reactions` |

## 6. Berechtigungen

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `core.admin` | `admin` | Access `/_sysadmin/reactions` and configure allowed reaction types |
| `analytics.read` | `admin` | Export `/_sysadmin/reactions/export.json` |

## 7. Routen

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `POST` | `/reactions/toggle`, `/bookmarks/toggle`, `/subscriptions/toggle` | User Auth + CSRF + Rate limiter | `404 Not Found` |
| `GET/POST` | `/_sysadmin/reactions*` | Admin Auth + CSRF | `404 Not Found` |

## 8. Datenschutz und IP

- Speichert nur die `user_id` angemeldeter Benutzer ohne IP; Animationen beachten `prefers-reduced-motion: reduce`.

## 9. Häufige Szenarien

- Ein Leser klickt per HTMX auf eine Reaktion -> `ToggleReaction` aktualisiert atomar den Zähler und sendet `reaction.added`.

## 10. Fehlerbehebung

- **Anonyme Besucher können nicht abstimmen:** Anmeldung über `/login` erforderlich (`401`).

## 11. Datenlebenszyklus beim Deaktivieren

- Deaktivieren blendet Bars aus, liefert `404` und behält alle Tabellen.

## 12. Verwandte Module

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`notifications`](notifications.md)
