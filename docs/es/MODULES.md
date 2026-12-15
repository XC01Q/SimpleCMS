[English](../en/MODULES.md) | [Русский](../ru/MODULES.md) | [Français](../fr/MODULES.md) | [Español](../es/MODULES.md) | [Deutsch](../de/MODULES.md) | [Українська](../uk/MODULES.md) | [日本語](../ja/MODULES.md)

# Sistema modular y arquitectura de SimpleCMS

SimpleCMS encapsula cada capacidad fuera del núcleo en módulos Go aislados dentro de `internal/modules/<id>`. Los módulos nunca se importan entre sí y colaboran mediante interfaces `internal/domain` y el `EventBus` tipado.

## Arquitectura y grafo de dependencias

Todos los módulos opcionales declaran `core` en `Deps()`. Las integraciones entre módulos usan `OptionalDeps()` y suscripciones asíncronas en `EventBus`, devolviendo `404 Not Found` uniforme cuando un módulo está desactivado.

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

## Perfiles de despliegue y configuración

Elige un perfil en `/setup`, con `./install.sh --preset=...`, mediante `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES`, o alterna módulos desde `/_sysadmin/modules`.

| Perfil | Módulos activos | Fondo por defecto | Notas |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` | Blog ligero con RSS/Atom y Sitemap |
| `blog` (predeterminado) | `core`, `datalogs`, `seo`, `constructs`, `analytics`, `i18n`, `background` | `static` | Publicación completa sin bloqueo Cloudflare API/Proxy |
| `community` | Perfil `blog` + futuros módulos comunitarios (`accounts`, `rbac`, `moderation`, `comments`, `reactions`, `notifications`) | `static` | Perfil preparado para crecimiento (módulos no registrados se omiten) |
| `full` | Perfil `community` + `cloudflare` | `scene` | Conjunto completo con Cloudflare Tunnel/Proxy Origin Lock y Turnstile |

```env
SIMPLECMS_PRESET=blog
SIMPLECMS_MODULES=
```

## Cómo crear un módulo en 15 minutos

Usa como plantilla funcional [examples/hello-module](../../examples/hello-module/module.go). Embebe `module.BaseModule` para sobrescribir solo lo necesario:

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

1. Crea `internal/modules/<id>/module.go` implementando `module.Module` (con `//go:embed migrations/*.sql` y `locales/*.json`).
2. Añade migraciones SQLite en `migrations/0001_<id>.sql` (y `.down.sql` opcional).
3. Registra rutas en `Routes(r module.Router)` y `AdminRoutes(r module.Router)`.
4. Conecta el módulo en `internal/server/modules.go` y valida con `go test ./...` y `make ci`.
5. Documenta `docs/<lang>/modules/<id>.md` en los 7 idiomas siguiendo [`MODULE.md`](../_templates/MODULE.md).

## Contrato module.Module y migraciones

SQLite registra versiones en `schema_migrations(module, version)`. `core` usa `1..5`; cada módulo opcional inicia su propia serie en `1` y conserva sus tablas intactas al desactivarse.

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

## Catálogo de módulos incluidos

- [core](modules/core.md) — Núcleo, asistente `/setup`, autenticación, medios, copias, telemetría y panel modular
- [datalogs](modules/datalogs.md) — Entradas de blog, revisiones, publicación programada, Markdown + Chroma
- [constructs](modules/constructs.md) — Catálogo de proyectos y comprobaciones periódicas de salud
- [analytics](modules/analytics.md) — Analítica sin cookies (SHA-256 diario) y gráficas SVG
- [seo](modules/seo.md) — Metadatos, JSON-LD, tarjetas OG 1200x630, sitemaps, feeds, redirecciones, monitor 404 e IndexNow
- [cloudflare](modules/cloudflare.md) — Asistente API Plan/Apply de Cloudflare, Turnstile, purga de caché y rangos CIDR
- [i18n](modules/i18n.md) — Motor de 7 idiomas, selector de idioma y rutas `/{lang}/...`
- [background](modules/background.md) — Motor matemático WebGL2 con carga diferida (14 escenas, efectos de eventos, respaldo Canvas 2D/estático, exportación PNG) | [BACKGROUNDS.md](BACKGROUNDS.md)
- [rbac](modules/rbac.md) — Permisos multi-rol (`can`) y protección contra auto-bloqueo
- [accounts](modules/accounts.md) — Registro, sesiones separadas, portal `/me`, recuperación y SMTP externo
- [moderation](modules/moderation.md) — Cola de moderación, portal `/me`, auto-comprobaciones, reportes y reversiones
- [comments](modules/comments.md) — Comentarios anidados, Markdown estricto, premoderación, SSE en vivo y antispam
- [reactions](modules/reactions.md) — Reacciones atómicas, marcadores en `/me` y suscripciones a autores o entradas
- [notifications](modules/notifications.md) — Campana SSE en vivo, bandeja `/me/notifications`, agregación y alertas por SMTP externo
