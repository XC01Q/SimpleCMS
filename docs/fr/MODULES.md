[English](../en/MODULES.md) | [Русский](../ru/MODULES.md) | [Français](../fr/MODULES.md) | [Español](../es/MODULES.md) | [Deutsch](../de/MODULES.md) | [Українська](../uk/MODULES.md) | [日本語](../ja/MODULES.md)

# Système modulaire et architecture de SimpleCMS

SimpleCMS structure chaque fonctionnalité au-delà du noyau dans des modules Go isolés sous `internal/modules/<id>`. Les modules ne s'importent jamais directement et communiquent via `internal/domain` et le bus typé `EventBus`.

## Architecture et graphe de dépendances

Chaque module optionnel dépend de `core` (`Deps() == []string{"core"}`). Les interactions transversales utilisent `OptionalDeps()` et `EventBus`, garantissant un retour HTTP `404 Not Found` uniforme dès qu'un module est désactivé.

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

## Préréglages de déploiement et configuration

Choisissez un profil lors de l'installation (`/setup` ou `./install.sh --preset=...`), via `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES`, ou activez chaque module dans `/_sysadmin/modules`.

| Préréglage | Modules activés | Fond par défaut | Notes |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` | Blog minimal avec flux RSS/Atom et Sitemap |
| `blog` (par défaut) | `core`, `datalogs`, `seo`, `constructs`, `analytics`, `i18n`, `background` | `static` | Nœud complet sans verrou Cloudflare Proxy/API |
| `community` | Profil `blog` + futurs modules communautaires (`accounts`, `rbac`, `moderation`, `comments`, `reactions`, `notifications`) | `static` | Profil évolutif (les modules non enregistrés sont ignorés) |
| `full` | Profil `community` + `cloudflare` | `scene` | Suite complète incluant Origin Lock Cloudflare et Turnstile |

```env
SIMPLECMS_PRESET=blog
SIMPLECMS_MODULES=
```

## Créer un module en 15 minutes

Appuyez-vous sur l'exemple fonctionnel [examples/hello-module](../../examples/hello-module/module.go). Intégrez `module.BaseModule` pour ne surcharger que les méthodes utiles :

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

1. Créez `internal/modules/<id>/module.go` implémentant `module.Module` (avec `//go:embed migrations/*.sql` et `locales/*.json`).
2. Ajoutez les migrations SQLite dans `migrations/0001_<id>.sql` (et `.down.sql` optionnel).
3. Déclarez les routes dans `Routes(r module.Router)` et `AdminRoutes(r module.Router)`.
4. Enregistrez le module dans `internal/server/modules.go` et lancez `go test ./...` et `make ci`.
5. Rédigez `docs/<lang>/modules/<id>.md` dans les 7 langues selon [`MODULE.md`](../_templates/MODULE.md).

## Contrat module.Module et migrations

SQLite suit les versions par module dans `schema_migrations(module, version)`. `core` utilise les versions `1..5` ; chaque module optionnel gère sa propre séquence dès `1` et conserve ses tables lorsqu'il est désactivé.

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

## Catalogue des modules intégrés

- [core](modules/core.md) — Noyau, assistant `/setup`, auth, médias, sauvegardes, télémétrie, gestionnaire de modules
- [datalogs](modules/datalogs.md) — Articles de blog, révisions, planification, Markdown + Chroma
- [constructs](modules/constructs.md) — Vitrine de projets et sondes de disponibilité périodiques
- [analytics](modules/analytics.md) — Analytique sans cookie (SHA-256 quotidien) et graphiques SVG
- [seo](modules/seo.md) — Balises meta, JSON-LD, cartes OG 1200x630, sitemaps, flux, redirections, moniteur 404, IndexNow
- [cloudflare](modules/cloudflare.md) — Assistant API Plan/Apply Cloudflare, Turnstile, purge de cache, synchronisation CIDR
- [i18n](modules/i18n.md) — Moteur 7 langues, sélecteur de locale et routes `/{lang}/...`
- [background](modules/background.md) — Moteur mathématique WebGL2 à chargement paresseux (14 scènes, effets d'événements, repli Canvas 2D/statique, export PNG) | [BACKGROUNDS.md](BACKGROUNDS.md)
- [rbac](modules/rbac.md) — Permissions multi-rôles (`can`) et protection anti-verrouillage
- [accounts](modules/accounts.md) — Inscription, sessions séparées, portail `/me`, récupération et relais SMTP
- [moderation](modules/moderation.md) — File de modération, espace `/me`, contrôles automatiques, signalements et annulations
- [comments](modules/comments.md) — Commentaires imbriqués, Markdown strict, prémodération, SSE en direct et anti-spam
- [reactions](modules/reactions.md) — Réactions atomiques, favoris `/me` et abonnements aux auteurs ou articles
- [notifications](modules/notifications.md) — Cloche SSE temps réel, boîte `/me/notifications`, agrégation et alertes SMTP externe
