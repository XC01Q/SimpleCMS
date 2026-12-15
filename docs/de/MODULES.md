[English](../en/MODULES.md) | [Русский](../ru/MODULES.md) | [Français](../fr/MODULES.md) | [Español](../es/MODULES.md) | [Deutsch](../de/MODULES.md) | [Українська](../uk/MODULES.md) | [日本語](../ja/MODULES.md)

# SimpleCMS-Modulsystem und Architektur

SimpleCMS kapselt alle Funktionen jenseits des Kerns in isolierten Go-Modulen unter `internal/modules/<id>`. Module importieren sich niemals gegenseitig, sondern kommunizieren über `internal/domain` und den typisierten `EventBus`.

## Architektur und Abhängigkeitsgraph

Jedes optionale Modul hängt von `core` ab (`Deps() == []string{"core"}`). Modulübergreifende Logik nutzt `OptionalDeps()` und asynchrone `EventBus`-Events, sodass deaktivierte Module einheitlich `404 Not Found` liefern.

```mermaid
flowchart TD
    core["core (v1.0.0)"] --> datalogs["datalogs"]
    core --> constructs["constructs"]
    core --> analytics["analytics"]
    core --> seo["seo"]
    core --> cloudflare["cloudflare"]
    core --> i18n["i18n"]
    core --> background["background"]
    core --> rbac["rbac"]
    rbac --> accounts["accounts"]
    accounts --> moderation["moderation"]
    accounts --> comments["comments"]
    accounts --> reactions["reactions"]
    accounts --> notifications["notifications"]
    datalogs -. optional / EventBus .-> seo
    datalogs -. optional .-> i18n
    datalogs -. optional / EventBus .-> cloudflare
    constructs -. optional .-> seo
    constructs -. optional .-> i18n
    seo -. optional / EventBus .-> cloudflare
```

## Bereitstellungsprofile und Konfiguration

Wähle ein Preset beim Setup (`/setup` oder `./install.sh --preset=...`), per `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES` oder schalte einzelne Module unter `/_sysadmin/modules` um.

| Preset | Aktivierte Module | Standard-Hintergrund | Hinweise |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` | Schlankes Blog mit Feeds und Sitemap |
| `blog` (Standard) | `core`, `datalogs`, `seo`, `constructs`, `analytics`, `i18n`, `background` | `static` | Vollständiger Publikationsknoten ohne Cloudflare-API/Origin-Lock |
| `community` | `blog`-Preset + künftige Community-Module (`accounts`, `rbac`, `moderation`, `comments`, `reactions`, `notifications`) | `static` | Zukunftssicheres Profil (nicht registrierte Module werden übersprungen) |
| `full` | `community`-Preset + `cloudflare` | `scene` | Komplettpaket inkl. Cloudflare Origin Lock und Turnstile |

```env
SIMPLECMS_PRESET=blog
SIMPLECMS_MODULES=
```

## Ein Modul in 15 Minuten erstellen

Starte mit dem lauffähigen Referenzbeispiel [examples/hello-module](../../examples/hello-module/module.go). Bette `module.BaseModule` ein:

```go
type Module struct {
	module.BaseModule
	deps Deps
}

func (m *Module) ID() string        { return "hello" }
func (m *Module) Version() string   { return "1.0.0" }
func (m *Module) Deps() []string    { return []string{"core"} }
func (m *Module) Routes(r module.Router) {
	r.HandleFunc("GET /hello", m.handleHello)
}
```

1. Erstelle `internal/modules/<id>/module.go` mit dem Interface `module.Module` (inkl. `//go:embed migrations/*.sql` und `locales/*.json`).
2. Lege SQLite-Migrationen unter `migrations/0001_<id>.sql` an (optional mit `.down.sql`).
3. Registriere Routen über `Routes(r module.Router)` und `AdminRoutes(r module.Router)`.
4. Registriere das Modul in `internal/server/modules.go` und prüfe mit `go test ./...` sowie `make ci`.
5. Ergänze `docs/<lang>/modules/<id>.md` in allen 7 Sprachen gemäß [`MODULE.md`](../_templates/MODULE.md).

## Schnittstelle module.Module und Migrationen

SQLite protokolliert Versionen in `schema_migrations(module, version)`. `core` nutzt `1..5`; jedes Zusatzmodul beginnt unabhängig bei `1` und behält seine Datenbankdaten bei Deaktivierung.

```go
type Module interface {
	ID() string
	Version() string
	Deps() []string
	OptionalDeps() []string
	Migrations() fs.FS
	Permissions() []Permission
	Settings() []SettingDef
	Routes(r Router)
	AdminRoutes(r Router)
	NavItems() []NavItem
	Jobs() []Job
	Templates() fs.FS
	Funcs() template.FuncMap
	Assets() fs.FS
	Locales() fs.FS
	Health() error
}
```

## Katalog der integrierten Module

- [core](modules/core.md) — Basissystem, `/setup`-Assistent, Auth, Medien, Backups, Telemetrie und Modulverwaltung
- [datalogs](modules/datalogs.md) — Blogbeiträge, Revisionen, geplante Veröffentlichung, Markdown + Chroma
- [constructs](modules/constructs.md) — Projektübersicht und periodische Healthchecks
- [analytics](modules/analytics.md) — Cookiefreie Webanalyse (täglicher SHA-256) und SVG-Diagramme
- [seo](modules/seo.md) — Meta-Tags, JSON-LD, 1200x630-OG-Karten, Sitemaps, Feeds, Weiterleitungen, 404-Monitor, IndexNow
- [cloudflare](modules/cloudflare.md) — Cloudflare-API Plan/Apply-Assistent, Turnstile, Cache-Purge und CIDR-Abgleich
- [i18n](modules/i18n.md) — 7-Sprachen-System, Sprachwechsler und `/{lang}/...`-Routen
- [background](modules/background.md) — Modularer WebGL2-Mathe-Hintergrund per Lazy Loading (14 Szenen, Event-Effekte, Canvas-2D/Static-Fallback, PNG-Export) | [BACKGROUNDS.md](BACKGROUNDS.md)
- [rbac](modules/rbac.md) — Multi-Rollen-RBAC (`can`) und Schutz vor Selbst-Aussperrung
- [accounts](modules/accounts.md) — Registrierung, getrennte Sitzungen, `/me`-Portal, Recovery-Codes und SMTP-Relay
- [moderation](modules/moderation.md) — Moderations-Warteschlange, `/me`-Autorenbereich, Auto-Checks, Meldungen & Rollbacks
- [comments](modules/comments.md) — Verschachtelte Kommentare, striktes Markdown, Vormoderation, Live-SSE und Spamschutz
- [reactions](modules/reactions.md) — Atomare Reaktionen, `/me`-Lesezeichen und Autoren-/Beitrags-Abonnements
- [notifications](modules/notifications.md) — Live-SSE-Glocke, `/me/notifications`-Posteingang, Aggregation und sichere SMTP-Mails
