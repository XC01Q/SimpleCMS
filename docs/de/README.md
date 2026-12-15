[English](../en/README.md) | [Русский](../ru/README.md) | [Français](../fr/README.md) | [Español](../es/README.md) | [Deutsch](../de/README.md) | [Українська](../uk/README.md) | [日本語](../ja/README.md)

# Übersicht der SimpleCMS-Dokumentation

**SimpleCMS** ist ein selbstgehostetes Einzelbinary-CMS in Go (`net/http`, Pure-Go-SQLite `modernc.org/sqlite` im WAL-Modus, `html/template`, HTMX und eingebettete Assets über `//go:embed`).

> **Hinweis zur Übersetzung:** Diese Dokumentation ist in 7 Sprachen (`en`, `ru`, `fr`, `es`, `de`, `uk`, `ja`) verfügbar. Übersetzungen können von Muttersprachlern weiter verbessert werden; siehe [Zu Übersetzungen beitragen](../i18n/README.md) und das [Terminologie-Glossar](../i18n/GLOSSARY.md).

## Kernfunktionen

- **Cyber-GNOME-Oberfläche:** modulares 4-Fenster-Layout (`00 // IDENT_NODE`, `01 // DATALOGS`, `02 // CONSTRUCTS`, `03 // SYS_ADMIN`) mit 5 Themes (`gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city`), per Lazy Loading geladener WebGL2-Mathe-Engine (`scene`, `rotate`, `static`, `off`) und interaktiver CLI (`/api/cli`).
- **7-Sprachen-i18n:** lokalisierte Benutzeroberfläche, Admin-Konsole, CLI und SEO-URLs (`/{lang}/...`) für `en`, `ru`, `fr`, `es`, `de`, `uk` und `ja` inklusive verknüpfter Übersetzungen (`translation_group`).
- **Sicherheit und OPSEC:** Argon2id-Passworthashing, HMAC-signierte `HttpOnly`-Cookies, CSRF-Schutz, IP-basiertes Rate-Limiting, Magic-Byte-Uploadprüfung mit optionaler Floyd-Steinberg-Rasterung, HTML-Bereinigung via `bluemonday`, strikte CSP (`script-src 'self'`), anpassbarer Admin-Pfad (`SIMPLECMS_ADMIN_PATH`) und Cloudflare Origin Lock (`X-Origin-Auth` + Tunnel + Turnstile).
- **Cookiefreie Analyse und Telemetrie:** täglich rotierender SHA-256-Besucher-Hash, asynchrone Batch-Inserts in SQLite, Live-SSE-Streams und Bearer-geschützte Prometheus-Metriken unter `/metrics`.
- **Integriertes SEO und Backups:** `<head>`-Metadaten für OpenGraph/Twitter, JSON-LD, automatische 1200x630-OG-Karten, dynamische `/sitemap.xml` mit `xhtml:link`, `/rss.xml`, `/atom.xml`, `/robots.txt`, IndexNow-Pings, 301/302/410-Weiterleitungen, 404-Monitor, vollständige `.zip`-Backups (`VACUUM INTO`) und `.md`-Export.

## Dokumentationsübersicht

1. [5-Minuten-Schnellstart](QUICKSTART.md) — lokaler 60-Sekunden-Test, Tunnel, Proxy und direkter Caddy
2. [Cloudflare-Integrationshandbuch](CLOUDFLARE.md) — Tunnel, Proxy, Origin CA, API-Auto-Setup (Plan/Apply), Turnstile, WAF und Cache-Purge
3. [Origin-IP verbergen und OPSEC](HIDE-ORIGIN-IP.md) — Bedrohungsmodell, Startreihenfolge, `DOCKER-USER`-Firewall, Leak-Prüfungen und Grenzen
4. [SEO- und Mehrsprachigkeits-Guide](SEO.md) — strukturierte Daten, `hreflang`, OG-Bildgenerator, IndexNow, Weiterleitungen und SEO-Audit
5. [Konfigurationsreferenz](CONFIGURATION.md) — alle Umgebungsvariablen (`SIMPLECMS_*`, Compose), CLI-Unterbefehle und `Makefile`-Ziele
6. [Fehlerbehebung](TROUBLESHOOTING.md) — Lösungen für Setup/CSRF, Docker-Profile, 521/522/525/526-Fehler, SSE und lokale CI-Prüfungen
7. [Modulsystem und Presets](MODULES.md) — modulare Architektur, Presets (`minimal`/`blog`/`community`/`full`) und Entwicklerleitfaden
8. [Typisierter EventBus](EVENTS.md) — Event-Katalog, Payloads, Sender und Subscriber
9. [Sicherheitsmodell](SECURITY.md) — Sitzungstrennung, RBAC `Can(...)`, Vault und externes SMTP-OPSEC
10. [Konten und Moderation](ACCOUNTS.md) — Rollen, Autor werden, Warteschlange, Meldungen & Rücknahmen
11. [Hintergrund-Engine & Szenen](BACKGROUNDS.md) — Lazy-WebGL2-Kern, 14 Szenen, App-Event-Effekte, PNG-Export und eigene Szenen

## Repository-Struktur und lokale Prüfungen

```text
cmd/simplecms/        Single binary entrypoint & subcommands
internal/             Domain, SQLite repo, auth, CMS, Cloudflare, Turnstile, i18n, SEO, handlers
web/                  Embedded templates, locales (web/locales/*.json), CSS, JS
deploy/               Cloudflare CIDR Caddy snippet
scripts/              check-origin.sh, update-cf-ips.sh, check-i18n.sh, check-docs.sh
```

Führe vor dem Push die gleichen Prüfungen wie in GitHub Actions lokal aus:

```bash
make scripts-check
make ci
```

Siehe auch die [OpenAPI-Spezifikation](../../api/openapi.yaml) und die [MIT-Lizenz](../../LICENSE).
