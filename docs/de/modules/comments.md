[English](../../en/modules/comments.md) | [Русский](../../ru/modules/comments.md) | [Français](../../fr/modules/comments.md) | [Español](../../es/modules/comments.md) | [Deutsch](../../de/modules/comments.md) | [Українська](../../uk/modules/comments.md) | [日本語](../../ja/modules/comments.md)

# `comments` — Verschachtelte Kommentare und Spamschutz (`comments`)

Stellt verschachtelte Kommentare für Beiträge und Projekte mit strikter Markdown-Bereinigung, Vormoderation, Bearbeitungsfenster, Live-SSE, Spamschutz und Meldungen bereit.

## 1. Funktionsumfang

- Rendert verschachtelte Kommentare (`comments_max_depth`, Standard 3) mit HTMX-Seitenwechsel, Sortierung und Live-Updates über `/comments/sse`.
- Bereinigt Inline-Markdown mit Goldmark + Bluemonday (keine Bilder/Raw-HTML) und setzt `rel="nofollow ugc noopener"`.
- Sendet `comment.created` an `notifications` und leitet Meldungen an `moderation` oder `comment_reports` weiter.

## 2. Zielgruppe

- Community-Blogs und Technik-Sites mit spamsicheren Diskussionen für Konten oder Turnstile-geschützte Gäste.

## 3. Aktivieren und Deaktivieren

- In `community` und `full` enthalten; benötigt `core`, `rbac` und `accounts` (`moderation`, `notifications`, `constructs` optional).

```bash
go test -cover ./internal/comments/...
```

## 4. Einstellungen

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `comments_policy` | `all_registered` / `verified_only` / `disabled` | `all_registered` | Global policy |
| `comments_max_depth` | `1..6` | `3` | Reply nesting depth |
| `comments_edit_window_min` | `0..1440` | `15` | Author edit timeout (min) |
| `comments_max_length` | `50..10000` | `2000` | Max comment characters |
| `comments_premod_first_n` | `0..50` | `1` | Premoderate first N user comments |
| `comments_autohide_reports` | `0..100` | `3` | Auto-hide threshold |
| `comments_min_account_age_links_hours` | `0..720` | `24` | Min account age for links |
| `comments_guest_enabled` | `true` / `false` | `false` | Guest commenting (+Turnstile + pending) |
| `comments_max_links` | `0..20` | `2` | Links limit per comment |
| `comments_stop_words` | Comma-separated | `""` | Blocked substrings |

## 5. Umgebungsvariablen

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `comments` |

## 6. Berechtigungen

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `comment.moderate` | `admin`, `moderator` | Access `/_sysadmin/comments`, approve/hide/delete comments, resolve local reports |

## 7. Routen

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/comments`, `/comments/sse` | Public (`target_type`, `target_id`) | `404 Not Found` |
| `POST` | `/comments` | Rate limiter + CSRF + Auth or Guest Turnstile | `404 Not Found` |
| `POST` | `/comments/{id}/edit`, `delete`, `report` | Auth + CSRF + IDOR ownership check | `404 Not Found` |
| `GET/POST` | `/_sysadmin/comments*` | Admin Auth + CSRF + `comment.moderate` / `core.settings` | `404 Not Found` |
| `GET` | `/_sysadmin/comments/export.json` | Admin Auth + `analytics.read` | `404 Not Found` |

## 8. Datenschutz und IP

- Es werden keine Klartext-IPs gespeichert; Rate-Limiter und Duplikatprüfung nutzen gesalzene Hashes.
- Öffentliche Seiten behalten saubere kanonische URLs ohne `Comment`-JSON-LD.

## 9. Häufige Szenarien

- Ein Leser kommentiert -> landet bei `comments_premod_first_n > 0` in `pending` -> wird unter `/_sysadmin/comments` freigegeben.

## 10. Fehlerbehebung

- **Gastkommentare schlagen fehl:** Prüfen Sie `comments_guest_enabled = true` und gültige Turnstile-Schlüssel.
- **404 beim Bearbeiten:** Bearbeitungsfenster abgelaufen oder fehlende Eigentümerschaft.

## 11. Datenlebenszyklus beim Deaktivieren

- Deaktivieren liefert `404` auf alle Kommentar-Routen und erhält alle SQLite-Datensätze.

## 12. Verwandte Module

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`moderation`](moderation.md) | [`notifications`](notifications.md)
- [`ACCOUNTS.md`](../ACCOUNTS.md) | [`EVENTS.md`](../EVENTS.md)
