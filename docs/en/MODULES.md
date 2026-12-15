[English](../en/MODULES.md) | [Русский](../ru/MODULES.md) | [Français](../fr/MODULES.md) | [Español](../es/MODULES.md) | [Deutsch](../de/MODULES.md) | [Українська](../uk/MODULES.md) | [日本語](../ja/MODULES.md)

# SimpleCMS Module System and Architecture

SimpleCMS organizes every feature beyond the core bootstrap into isolated Go modules under `internal/modules/<id>`. Modules never import each other directly; they communicate strictly through `internal/domain` interfaces and the typed `EventBus`.

## Architecture and Dependency Graph

Every opt-in module depends on `core` (`Deps() == []string{"core"}`). Cross-feature interactions use `OptionalDeps()` and asynchronous `EventBus` subscriptions so disabling any module cleanly drops to uniform `404 Not Found` HTTP responses.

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

## Deployment Presets and Configuration

Select a bundle at install time (`/setup` or `./install.sh --preset=...`), via `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES`, or toggle individual modules later in `/_sysadmin/modules`.

| Preset | Enabled Modules | Default Background | Notes |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` | Lightweight personal blog with feeds & sitemaps |
| `blog` (default) | `core`, `datalogs`, `seo`, `constructs`, `analytics`, `i18n`, `background` | `static` | Full publishing node without Cloudflare API/Proxy lock |
| `community` | `blog` preset + future community modules (`accounts`, `rbac`, `moderation`, `comments`, `reactions`, `notifications`) | `static` | Forward-compatible bundle (unregistered modules skipped cleanly) |
| `full` | `community` preset + `cloudflare` | `scene` | Complete feature set including Tunnel/Proxy Origin Lock & Turnstile |

```env
SIMPLECMS_PRESET=blog
SIMPLECMS_MODULES=
```

## How to Write a Module in 15 Minutes

Start from the working reference in [examples/hello-module](../../examples/hello-module/module.go). Embed `module.BaseModule` so you only override the hooks you need:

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

1. Create `internal/modules/<id>/module.go` implementing `module.Module` (and optional `//go:embed migrations/*.sql` + `locales/*.json`).
2. Add SQLite migrations under `migrations/0001_<id>.sql` (with optional `.down.sql`).
3. Register routes on `Routes(r module.Router)` / `AdminRoutes(r module.Router)` — `GuardedRouter` handles runtime `404` gating automatically.
4. Register the module in `internal/server/modules.go` and verify isolation with `go test ./...` and `make ci`.
5. Ship localized documentation in `docs/<lang>/modules/<id>.md` across all 7 languages using [`MODULE.md`](../_templates/MODULE.md).

## The module.Module Contract and Migrations

SQLite tracks versions per module in `schema_migrations(module, version)`. `core` uses versions `1..5`; each opt-in module owns its independent version sequence starting at `1`. Disabling a module preserves all module tables safely.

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

## Built-In Modules Catalog

- [core](modules/core.md) — Core node, setup wizard, auth, media, backups, telemetry, admin control center
- [datalogs](modules/datalogs.md) — Blog posts, revisions, scheduled publishing, Markdown + Chroma
- [constructs](modules/constructs.md) — Project showcase and periodic outbound healthcheck probing
- [analytics](modules/analytics.md) — Zero-cookie daily-salted SHA-256 web analytics and SVG charts
- [seo](modules/seo.md) — Meta tags, JSON-LD, 1200x630 OG cards, sitemaps, feeds, redirects, 404 monitor, IndexNow
- [cloudflare](modules/cloudflare.md) — Cloudflare API Plan/Apply wizard, Turnstile CAPTCHA, edge cache purge, CIDR sync
- [i18n](modules/i18n.md) — 7-language locale engine, switchers, and localized `/{lang}/...` routes
- [background](modules/background.md) — Lazy-loaded WebGL2 mathematical background engine (14 scenes, event FX, Canvas 2D/static fallback, PNG export) | [BACKGROUNDS.md](BACKGROUNDS.md)
- [rbac](modules/rbac.md) — Multi-role RBAC permissions (`can`) and self-lockout guard
- [accounts](modules/accounts.md) — User registration, separate sessions, `/me` portal, recovery codes, SMTP relay
- [moderation](modules/moderation.md) — Pre-publish review queue, `/me` author portal, auto-checks, complaints, reversible actions
- [comments](modules/comments.md) — Nested post & project comments, strict Markdown, premoderation, live SSE, and anti-spam
- [reactions](modules/reactions.md) — Idempotent reactions, `/me` saved bookmarks, and author/post subscriptions
- [notifications](modules/notifications.md) — Real-time SSE notification bell, `/me/notifications` inbox, aggregation, and safe SMTP relay alerts
