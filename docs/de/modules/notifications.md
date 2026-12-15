[English](../../en/modules/notifications.md) | [Русский](../../ru/modules/notifications.md) | [Français](../../fr/modules/notifications.md) | [Español](../../es/modules/notifications.md) | [Deutsch](../../de/modules/notifications.md) | [Українська](../../uk/modules/notifications.md) | [日本語](../../ja/modules/notifications.md)

# `notifications` — In-App- und externe SMTP-Benachrichtigungen (`notifications`)

Liefert Live-SSE-Zähler, Posteingang unter `/me/notifications`, Reaktions-Aggregation, Aufbewahrungslimit und sichere E-Mails ausschließlich über externes SMTP.

## 1. Funktionsumfang

- Abonniert `comment.created`, `reaction.added`, `post.published` sowie Moderationsentscheidungen.
- Fasst wiederholte ungelesene Reaktionen lokalisiert zusammen (`notif.and_more`) und begrenzt Einträge pro Nutzer.
- Aktualisiert die HUD-Glocke live per `/me/notifications/sse`.

## 2. Zielgruppe

- Interaktive Nodes für sofortige Benachrichtigungen ohne Preisgabe der Origin-IP.

## 3. Aktivieren und Deaktivieren

- In `community` und `full` enthalten; benötigt `core` und `accounts`.

```bash
go test -cover ./internal/notifications/...
```

## 4. Einstellungen

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `notifications_max_per_user` | `10..2000` | `200` | Max notifications retained per account |
| `notifications_email_enabled` | `true` / `false` | `false` | Allows opt-in email notifications when external SMTP is validated |

## 5. Umgebungsvariablen

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | Must be a public external SMTP relay (`localhost`/private IPs blocked) |
| `SIMPLECMS_SMTP_PORT` | `587` | No | Relay TCP port |
| `SIMPLECMS_SMTP_USER` | `""` | No | Relay username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | Relay secret/password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address |

## 6. Berechtigungen

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| Authenticated session | Any active account | Manage own `/me/notifications` inbox and preferences (IDOR-isolated) |

## 7. Routen

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/me/notifications`, `/me/notifications/sse` | Authenticated user session (IDOR-scoped) | `404 Not Found` |
| `POST` | `/me/notifications/{id}/read`, `read-all`, `prefs` | Authenticated user session + CSRF + Rate limiter | `404 Not Found` |

## 8. Datenschutz und IP

- **Kein direkter Mailversand vom VPS:** Loopback- und private SMTP-Hosts werden durch `ValidateRelayConfig` blockiert.
- **Keine internen Links:** Private URLs und `SIMPLECMS_ADMIN_PATH` erscheinen nie in E-Mails.

## 9. Häufige Szenarien

- `reader` kommentiert bei `author` -> die HUD-Glocke erhöht sich per SSE -> `author` öffnet `/me/notifications`.

## 10. Fehlerbehebung

- **Keine E-Mails versendet:** Prüfen Sie, ob `SIMPLECMS_SMTP_HOST` auf ein öffentliches externes Relay zeigt und `SIMPLECMS_SECRET` gesetzt ist.

## 11. Datenlebenszyklus beim Deaktivieren

- Deaktivieren entfernt die Glocke, stoppt EventBus-Listener und liefert `404` bei Erhalt der Tabellen.

## 12. Verwandte Module

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`reactions`](reactions.md) | [`moderation`](moderation.md)
- [`EVENTS.md`](../EVENTS.md) | [`TROUBLESHOOTING.md`](../TROUBLESHOOTING.md)
