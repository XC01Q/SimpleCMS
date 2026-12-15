[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — WebGL2 数理バックグラウンドエンジン

遅延読み込みされる WebGL2 数理バックグラウンドエンジン（`web/static/js/background.js` + `web/static/js/bg/core.js` + 14 シーン）、Canvas 2D フォールバック、CSS 静的背景、HUD パネル、PNG エクスポート、イベント連動エフェクト（`effects.js`）、および `/me/background` 設定保存を提供します（`v2.0.0`）。

## 1. 概要

- `scene` または `rotate` モードが有効なときだけ `web/static/js/background.js`（`<= 4 KB`）および `web/static/js/bg/` 配下のモジュール（`core.js <= 10 KB`、`scenes/*.js <= 6 KB`、`scenes.json`、`input.js`、`math.js`、`post.js`、`panel.js`）を読み込みます。
- 5 テーマの配色に同期した 14 のプロシージャル数理シーン（`calabi-yau`、`clifford-attractor`、`lorenz`、`flow-field`、`torus-knot`、`superformula`、`lissajous-ribbons`、`domain-coloring`、`mandelbrot-julia`、`wave-interference`、`rose-spirograph`、`de-jong`、`aizawa`、`pcb-growth`）を `webgl2 -> canvas2d -> static -> off` で描画し、イベント演出（`effects.js`）に対応します。
- HUD `[BG]` ポップオーバー（`panel.js`）、`#bg=<scene>:<seed>[:<preset>]` による URL ハッシュ共有、`1080p`/`1440p`/`4K` PNG エクスポート、`accounts` 有効時の `POST /me/background` 永続化を提供します。

## 2. 対象ユーザー

- `[BG]` や `/_sysadmin/settings` で背景をカスタマイズするサイト管理者・訪問者、および独自の WebGL2/Canvas 2D シーンを追加する開発者。

## 3. 有効化と無効化

- `/setup`、`/_sysadmin/modules`、`SIMPLECMS_PRESET`、または `SIMPLECMS_MODULES` で制御します。`minimal` は `background` を含まず、`blog`・`community` は既定値 `static`、`full` は既定値 `scene` です。

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
curl -s http://127.0.0.1:8080/static/js/bg/scenes.json
```

## 4. 設定

| キー | 許可値 | 既定値 | 説明 |
| :--- | :--- | :--- | :--- |
| `default_background` | `scene`、`rotate`、`static`、`off` | `static`（`full` は `scene`） | 背景エンジンの動作モード |
| `background_default_scene` | `calabi-yau`、`clifford-attractor`、`lorenz`、`flow-field` | `calabi-yau` | 初期数理シーン |
| `background_allowed_scenes` | カンマ区切りシーン ID または `*` | `calabi-yau,clifford-attractor,lorenz,flow-field` | HUD とローテーションで許可するシーン |
| `background_rotate_interval_sec` | `10`–`3600` | `120` | `rotate` モード時の切り替え間隔（秒） |
| `background_event_effects` | `on`、`off` | `on` | EventBus やフォームエラー連動演出の有効化 |

## 5. 環境変数

| 変数 | 既定値 | 必須 | 説明 |
| :--- | :--- | :--- | :--- |
| — | — | — | DB 設定、CLI `bg`、HUD、`/me/background` から制御 |

## 6. 権限

| 権限 | ロール | 範囲 |
| :--- | :--- | :--- |
| `background.manage` | Admin | 既定の背景モード、初期シーン、許可シーン、ローテーション間隔の管理 |

## 7. ルート

| メソッド | パス | 認証 / 権限 | 無効時の動作 |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | 公開静的アセット | 一律 `404 Not Found` |
| `GET` | `/static/js/bg/*` | 静的モジュール（`scene`/`rotate` で遅延読み込み） | 一律 `404 Not Found` |
| `GET` | `/api/sse/bg-events` | 公開 / ログイン済み（通知は本人のみ） | 一律 `404 Not Found` |
| `POST` | `/me/background` | ログイン済みユーザー（`accounts`）+ CSRF | 一律 `404 Not Found` |

## 8. プライバシーと IP

- 公開トラフィックでトラッキング Cookie を一切使用せず、設定はブラウザの `localStorage` またはログインユーザーの `/me/background` に保存されます。
- 外部 CDN や外部リクエスト、インラインスクリプト/`eval` を使わず、`script-src 'self'` CSP を厳密に満たします。
- モバイルの加速度センサー入力は既定で無効であり、HUD 上の明示操作でのみ有効になります。

## 9. 主な利用シナリオ

1. `blog` プリセット（`static`）の DevTools `Network` で、`scene` に切り替えるまで `bg/core.js` が取得されないことを確認する。
2. `[BG]`（`#bg-toggle`）でシーン・プリセット・シード・Bloom・ブレンドモードを変更し、`#bg=lorenz:node42:classical` を共有する。

## 10. トラブルシューティング

- **`/static/js/background.js` または `/static/js/bg/*` が `404 Not Found` を返す：** `/_sysadmin/modules` または `SIMPLECMS_MODULES` で `background` を有効にしてください。
- **自動的に `static` へ切り替わる：** `prefers-reduced-motion: reduce`、`saveData`、`hardwareConcurrency <= 2`、または WebGL2/Canvas 2D 非対応のため安全ガードが働いています。

## 11. 無効化・削除時のデータ保護

`background` を無効にすると `/static/js/background.js`、`/static/js/bg/*`、`/me/background` は `404 Not Found` を返しますが、`user_bg_prefs` 行と `settings` の設定値は保持されます。

## 12. 関連モジュール

エンジン仕様およびカスタムシーン追加手順は [`BACKGROUNDS.md`](../BACKGROUNDS.md) を参照してください：

- [`core`](core.md)
- [`accounts`](accounts.md)
- [`i18n`](i18n.md)
- [BACKGROUNDS.md](../BACKGROUNDS.md) | [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
