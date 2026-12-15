[English](../en/MODULES.md) | [Русский](../ru/MODULES.md) | [Français](../fr/MODULES.md) | [Español](../es/MODULES.md) | [Deutsch](../de/MODULES.md) | [Українська](../uk/MODULES.md) | [日本語](../ja/MODULES.md)

# SimpleCMS モジュールシステムとアーキテクチャ

SimpleCMS はコア起動処理以外のすべての機能を `internal/modules/<id>` 配下の独立した Go モジュールとして分離しています。モジュール同士は直接 import せず、`internal/domain` インターフェースと型付き `EventBus` を介して連携します。

## アーキテクチャと依存グラフ

すべてのオプションモジュールは `core` に依存します（`Deps() == []string{"core"}`）。機能間連携は `OptionalDeps()` と非同期 `EventBus` を使うため、無効化されたモジュールのルートは一律で `404 Not Found` を返します。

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

## デプロイプリセットと設定

初期セットアップ（`/setup` または `./install.sh --preset=...`）、環境変数 `SIMPLECMS_PRESET` / `SIMPLECMS_MODULES`、または管理画面 `/_sysadmin/modules` からモジュール構成を切り替えられます。

| プリセット | 有効モジュール | 既定の背景 | 備考 |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static` | フィードとサイトマップを備えた軽量ブログ |
| `blog`（既定） | `core`, `datalogs`, `seo`, `constructs`, `analytics`, `i18n`, `background` | `static` | Cloudflare API / Origin Lock なしの標準構成 |
| `community` | `blog` + 将来のコミュニティモジュール（`accounts`, `rbac`, `moderation`, `comments`, `reactions`, `notifications`） | `static` | 拡張互換プリセット（未登録モジュールは安全にスキップ） |
| `full` | `community` + `cloudflare` | `scene` | Tunnel/Proxy Origin Lock と Turnstile を含む全機能構成 |

```env
SIMPLECMS_PRESET=blog
SIMPLECMS_MODULES=
```

## 15 分でモジュールを作成する手順

動作確認済みのリファレンス実装 [examples/hello-module](../../examples/hello-module/module.go) を出発点にします。`module.BaseModule` を埋め込むことで必要なメソッドだけを上書きできます。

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

1. `module.Module` を実装する `internal/modules/<id>/module.go`（必要に応じ `//go:embed migrations/*.sql` と `locales/*.json`）を作成します。
2. `migrations/0001_<id>.sql`（必要に応じて `.down.sql`）を追加します。
3. `Routes(r module.Router)` / `AdminRoutes(r module.Router)` にルートを登録します。
4. `internal/server/modules.go` へ登録し、`go test ./...` と `make ci` で分離性と挙動を検証します。
5. [`MODULE.md`](../_templates/MODULE.md) に従い 7 言語の `docs/<lang>/modules/<id>.md` を追加します。

## module.Module 契約とマイグレーション

SQLite は `schema_migrations(module, version)` でモジュール別にバージョンを管理します。`core` は `1..5` を使用し、各オプションモジュールは `1` から独立採番され、無効化してもテーブルデータは保持されます。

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

## 組み込みモジュール一覧

- [core](modules/core.md) — コア起動、`/setup`、認証、メディア、バックアップ、テレメトリ、モジュール管理画面
- [datalogs](modules/datalogs.md) — ブログ記事、リビジョン管理、予約投稿、Markdown + Chroma
- [constructs](modules/constructs.md) — プロジェクト一覧と定期ヘルスチェック
- [analytics](modules/analytics.md) — Cookie 不要の日次ソルト SHA-256 解析と SVG チャート
- [seo](modules/seo.md) — メタタグ、JSON-LD、1200x630 OG カード、サイトマップ、フィード、リダイレクト、404 監視、IndexNow
- [cloudflare](modules/cloudflare.md) — Cloudflare API Plan/Apply ウィザード、Turnstile、キャッシュパージ、CIDR 更新
- [i18n](modules/i18n.md) — 7 言語ローカライズ、言語切替、`/{lang}/...` ルート
- [background](modules/background.md) — 遅延読み込み WebGL2 数理バックグラウンドエンジン（14 シーン・イベント演出・Canvas 2D/静的フォールバック・PNG 書き出し） | [BACKGROUNDS.md](BACKGROUNDS.md)
- [rbac](modules/rbac.md) — 複数ロール RBAC（`can`）と自己ロックアウト防止
- [accounts](modules/accounts.md) — 登録、分離セッション、`/me` ポータル、回復コード、外部 SMTP リレー
- [moderation](modules/moderation.md) — 事前審査キュー、`/me` 投稿者ポータル、自動チェック、通報とロールバック
- [comments](modules/comments.md) — 記事・プロジェクト向けスレッドコメント、厳格な Markdown、事前承認、SSE、スパム対策
- [reactions](modules/reactions.md) — 原子的なリアクション、`/me` ブックマーク、著者・記事購読
- [notifications](modules/notifications.md) — リアルタイム SSE 通知ベル、`/me/notifications` 受信トレイ、集約と安全な外部 SMTP 通知
