[English](../../en/modules/moderation.md) | [Русский](../../ru/modules/moderation.md) | [Français](../../fr/modules/moderation.md) | [Español](../../es/modules/moderation.md) | [Deutsch](../../de/modules/moderation.md) | [Українська](../../uk/modules/moderation.md) | [日本語](../../ja/modules/moderation.md)

# `moderation` — Inhaltsmoderation & Prüfschleife (`moderation`)

Steuert Vorab-Prüfungen (`draft -> pending -> changes_requested | rejected | published`), den Autorenbereich `/me`, automatische Vorprüfungen, Meldungen und umkehrbare Aktionen.

## 1. Funktionsumfang

- Erweitert `posts` und `constructs` abwärtskompatibel (`moderation_status`, `publish_status`, `moderator_verified`, `author_id`).
- Stellt `/me/posts/*` und `/me/projects/*` mit HTMX-Vorschau bereit und blockiert Direktveröffentlichungen ohne `*.publish_direct`.
- Hält Änderungen an bereits veröffentlichten Beiträgen als Revision in `moderation_submissions`, bis ein Moderator sie freigibt.

## 2. Zielgruppe

- Mehrbenutzer-Blogs und Communities mit `author`-, `moderator`- und `admin`-Rollen.

## 3. Aktivieren und Deaktivieren

- Aktiv in `community` und `full`; benötigt `core`, `rbac`, `accounts`, `datalogs`.

```bash
go test -cover ./internal/moderation/...
```

## 4. Einstellungen

| Schlüssel | Werte | Standard | Beschreibung |
| :--- | :--- | :--- | :--- |
| `mod_auto_trust_enabled` | `true` / `false` | `false` | Hochstufung zu `maintainer` nach Freigabeschwelle |
| `mod_auto_trust_threshold` | `1..1000` | `5` | Anzahl genehmigter Einreichungen |
| `mod_max_links` | `0..500` | `10` | Link-Obergrenze für Auto-Check |
| `mod_stop_words` | Kommagetrennt | `""` | Stoppwörter für automatische Markierung |
| `mod_show_verified_badge` | `true` / `false` | `true` | Verifiziert-Abzeichen öffentlich anzeigen |
| `mod_max_image_kb` | `64..10240` | `5120` | Maximale Bildgröße (KB) |

## 5. Umgebungsvariablen

| Variable | Standard | Pflicht | Beschreibung |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | Nein | `community` oder `full` aktiviert das Modul |

## 6. Berechtigungen

| Berechtigung | Rollen | Bereich |
| :--- | :--- | :--- |
| `moderation.review` | `moderator`, `admin` | Prüfschleife `/_sysadmin/moderation` und Meldungen |

## 7. Routen

| Methode | Pfad | Auth / Recht | Wenn deaktiviert |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/me/posts/*`, `/me/projects/*` | Benutzersitzung (`*.submit` + IDOR) | Einheitlich `404 Not Found` |
| `POST` | `/reports` | Benutzersitzung + CSRF | Einheitlich `404 Not Found` |
| `GET/POST` | `/_sysadmin/moderation*` | Admin-Sitzung (`moderation.review`) | Einheitlich `404 Not Found` |
| `POST` | `/_sysadmin/moderation/settings` | Admin-Sitzung (`core.settings`) | Einheitlich `404 Not Found` |

## 8. Datenschutz und IP-Schutz

- Keine Speicherung von Roh-IPs; Entwürfe erhalten `X-Robots-Tag: noindex, nofollow`.
- Ungeprüfte Projekte werden vom Healthcheck-Worker ignoriert.

## 9. Typische Abläufe

1. Autoren speichern Entwürfe in `/me/posts/new` und senden sie zur Prüfung ein.
2. Moderatoren prüfen Diffs und Auto-Flags in `/_sysadmin/moderation`.
3. Meldungen (`/reports`) erzeugen umkehrbare Aktionen inklusive Snapshot-Wiederherstellung.

## 10. Fehlerbehebung

- **„Meine Projekte“ fehlt:** Aktivieren Sie das optionale Modul `constructs`.
- **403 beim Direktveröffentlichen:** Nutzen Sie die Einreichung oder `mod_auto_trust_enabled`.

## 11. Datenlebenszyklus beim Deaktivieren

Alle Tabellen (`moderation_*`) bleiben beim Deaktivieren unverändert in SQLite erhalten.

## 12. Verwandte Module

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`datalogs`](datalogs.md) | [`constructs`](constructs.md)
- [ACCOUNTS.md](../ACCOUNTS.md) | [EVENTS.md](../EVENTS.md)
