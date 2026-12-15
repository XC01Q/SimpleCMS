[English](../en/MODULES.md) | [Русский](../ru/MODULES.md) | [Français](../fr/MODULES.md) | [Español](../es/MODULES.md) | [Deutsch](../de/MODULES.md) | [Українська](../uk/MODULES.md) | [日本語](../ja/MODULES.md)

# Модульна система та архітектура SimpleCMS

У SimpleCMS уся функціональність поза базовим ядром реалізована як ізольовані Go-модулі в `internal/modules/<id>`. Модулі ніколи не імпортують один одного напряму й взаємодіють через інтерфейси `internal/domain` та типізовану шину `EventBus`.

## Архітектура та граф залежностей

Кожен додатковий модуль залежить від `core` (`Deps() == []string{"core"}`). Міжмодульна взаємодія відбувається через `OptionalDeps()` та асинхронні підписки `EventBus`, тож вимкнений модуль рівномірно повертає `404 Not Found`.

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

## Пресети розгортання та конфігурація

Профіль обирається під час інсталяції (`/setup` або `./install.sh --preset=...`), через `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES`, або пізніше в адмінці `/_sysadmin/modules`.

| Пресет | Увімкнені модулі | Фон за замовчуванням | Примітка |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` | Легкий блог із RSS/Atom і Sitemap |
| `blog` (типовий) | `core`, `datalogs`, `seo`, `constructs`, `analytics`, `i18n`, `background` | `static` | Повноцінний вузол без Cloudflare API та Origin Lock |
| `community` | Пресет `blog` + майбутні модулі спільноти (`accounts`, `rbac`, `moderation`, `comments`, `reactions`, `notifications`) | `static` | Профіль із запасом на майбутнє (незареєстровані модулі пропускаються) |
| `full` | Пресет `community` + `cloudflare` | `scene` | Повний набір включно з Tunnel/Proxy Origin Lock і Turnstile |

```env
SIMPLECMS_PRESET=blog
SIMPLECMS_MODULES=
```

## Як створити модуль за 15 хвилин

Візьміть за основу робочий зразок [examples/hello-module](../../examples/hello-module/module.go). Вбудуйте `module.BaseModule`, щоб реалізувати лише потрібні методи:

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

1. Створіть `internal/modules/<id>/module.go`, що реалізує `module.Module` (плюс `//go:embed migrations/*.sql` та `locales/*.json`).
2. Додайте міграції SQLite у `migrations/0001_<id>.sql` (та за потреби `.down.sql`).
3. Зареєструйте маршрути в `Routes(r module.Router)` / `AdminRoutes(r module.Router)`.
4. Підключіть модуль у `internal/server/modules.go` й перевірте через `go test ./...` та `make ci`.
5. Створіть документацію `docs/<lang>/modules/<id>.md` усіма 7 мовами за шаблоном [`MODULE.md`](../_templates/MODULE.md).

## Контракт module.Module і міграції

SQLite відстежує версії в `schema_migrations(module, version)`. `core` використовує версії `1..5`; кожен опціональний модуль веде власну нумерацію з `1` і зберігає дані при вимкненні.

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

## Каталог вбудованих модулів

- [core](modules/core.md) — Ядро вузла, майстер `/setup`, auth, медіа, бекапи, телеметрія, керування модулями
- [datalogs](modules/datalogs.md) — Публікації блогу, ревізії, відкладений запуск, Markdown + Chroma
- [constructs](modules/constructs.md) — Вітрина проєктів і періодичний моніторинг доступності
- [analytics](modules/analytics.md) — Приватна аналітика без cookie (добовий SHA-256) і SVG-графіки
- [seo](modules/seo.md) — Метатеги, JSON-LD, OG-картки 1200x630, Sitemap, фіди, редиректи, монітор 404, IndexNow
- [cloudflare](modules/cloudflare.md) — Майстер Plan/Apply Cloudflare API, Turnstile, очищення кешу та CIDR
- [i18n](modules/i18n.md) — Рушій 7 мов, перемикач мови та маршрути `/{lang}/...`
- [background](modules/background.md) — Лінивий WebGL2-рушій математичного фону (14 сцен, ефекти подій, Canvas 2D/статичний фолбек, експорт PNG) | [BACKGROUNDS.md](BACKGROUNDS.md)
- [rbac](modules/rbac.md) — Багаторольовий RBAC (`can`) і захист від самоблокування
- [accounts](modules/accounts.md) — Реєстрація, окремі сесії, кабінет `/me`, recovery-коди та SMTP-релей
- [moderation](modules/moderation.md) — Черга модерації, кабінет `/me`, автоперевірки, скарги та відкати
- [comments](modules/comments.md) — Вкладені коментарі, суворий Markdown, премодерація, live SSE та антиспам
- [reactions](modules/reactions.md) — Атомарні реакції, закладки в `/me` та підписки на авторів і дописи
- [notifications](modules/notifications.md) — Live SSE-бейдж, вхідні `/me/notifications`, агрегація та зовнішній SMTP
