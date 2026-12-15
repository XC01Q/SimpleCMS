[English](../en/MODULES.md) | [Русский](../ru/MODULES.md) | [Français](../fr/MODULES.md) | [Español](../es/MODULES.md) | [Deutsch](../de/MODULES.md) | [Українська](../uk/MODULES.md) | [日本語](../ja/MODULES.md)

# Модульная система и архитектура SimpleCMS

В SimpleCMS вся функциональность сверх базового ядра оформлена в виде изолированных Go-модулей в `internal/modules/<id>`. Модули никогда не импортируют друг друга напрямую и взаимодействуют только через интерфейсы `internal/domain` и типизированный `EventBus`.

## Архитектура и граф зависимостей

Каждый дополнительный модуль зависит от `core` (`Deps() == []string{"core"}`). Межмодульные сценарии используют `OptionalDeps()` и асинхронные подписки `EventBus`, поэтому при отключении любого модуля его маршруты единообразно возвращают `404 Not Found`.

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

## Пресеты развёртывания и конфигурация

Выбрать профиль можно при установке (`/setup` или `./install.sh --preset=...`), через `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES`, а также позже переключить отдельные модули в `/_sysadmin/modules`.

| Пресет | Включённые модули | Фон по умолчанию | Примечание |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` | Минималистичный блог с RSS/Atom и Sitemap |
| `blog` (по умолчанию) | `core`, `datalogs`, `seo`, `constructs`, `analytics`, `i18n`, `background` | `static` | Полный узел публикаций без Cloudflare API и Origin Lock |
| `community` | Пресет `blog` + будущие модули сообщества (`accounts`, `rbac`, `moderation`, `comments`, `reactions`, `notifications`) | `static` | Совместимый с будущим расширением профиль (незарегистрированные модули пропускаются) |
| `full` | Пресет `community` + `cloudflare` | `scene` | Полный стек, включая Cloudflare Tunnel/Proxy Origin Lock и Turnstile |

```env
SIMPLECMS_PRESET=blog
SIMPLECMS_MODULES=
```

## Как написать модуль за 15 минут

Возьмите за основу рабочий эталон [examples/hello-module](../../examples/hello-module/module.go). Встройте `module.BaseModule`, чтобы переопределять только нужные методы:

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

1. Создайте `internal/modules/<id>/module.go`, реализующий `module.Module` (плюс `//go:embed migrations/*.sql` и `locales/*.json`).
2. Добавьте миграции SQLite в `migrations/0001_<id>.sql` (и опциональный откат `.down.sql`).
3. Зарегистрируйте маршруты в `Routes(r module.Router)` / `AdminRoutes(r module.Router)` — `GuardedRouter` сам вернёт `404` при отключении.
4. Подключите модуль в `internal/server/modules.go` и проверьте изоляцию через `go test ./...` и `make ci`.
5. Добавьте документацию `docs/<lang>/modules/<id>.md` на всех 7 языках по шаблону [`MODULE.md`](../_templates/MODULE.md).

## Контракт module.Module и миграции

SQLite хранит версии в таблице `schema_migrations(module, version)`. `core` занимает версии `1..5`, каждый дополнительный модуль ведёт независимую нумерацию с `1`. При выключении модуля все его таблицы сохраняются.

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

## Каталог встроенных модулей

- [core](modules/core.md) — Базовый узел, мастер `/setup`, auth, медиа, бэкапы, телеметрия, центр модулей
- [datalogs](modules/datalogs.md) — Статьи блога, ревизии, отложенная публикация, Markdown + Chroma
- [constructs](modules/constructs.md) — Витрина проектов и периодические фоновые проверки доступности
- [analytics](modules/analytics.md) — Аналитика без cookie (суточный SHA-256) и SVG-графики
- [seo](modules/seo.md) — Метатеги, JSON-LD, OG-карточки 1200x630, Sitemap, фиды, редиректы, 404, IndexNow
- [cloudflare](modules/cloudflare.md) — Мастер Plan/Apply Cloudflare API, Turnstile, сброс кэша и обновление CIDR
- [i18n](modules/i18n.md) — Движок 7 языков, переключатель локали и SEO-маршруты `/{lang}/...`
- [background](modules/background.md) — Ленивый WebGL2-движок математического фона (14 сцен, эффекты событий, Canvas 2D/статичный фоллбэк, экспорт PNG) | [BACKGROUNDS.md](BACKGROUNDS.md)
- [rbac](modules/rbac.md) — Многоролевой RBAC (`can`) и защита от самоблокировки
- [accounts](modules/accounts.md) — Регистрация, изолированные сессии, кабинет `/me`, recovery-коды и SMTP-релей
- [moderation](modules/moderation.md) — Очередь модерации, кабинет автора `/me`, автопроверки, жалобы и откаты
- [comments](modules/comments.md) — Вложенные комментарии к статьям и проектам, строгий Markdown, премодерация, SSE и антиспам
- [reactions](modules/reactions.md) — Атомарные реакции, сохранённые закладки в `/me` и подписки на авторов и записи
- [notifications](modules/notifications.md) — Live SSE-индикатор, центр `/me/notifications`, агрегация и безопасные SMTP-уведомления
