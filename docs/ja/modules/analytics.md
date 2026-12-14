[English](../../en/modules/analytics.md) | [Русский](../../ru/modules/analytics.md) | [Français](../../fr/modules/analytics.md) | [Español](../../es/modules/analytics.md) | [Deutsch](../../de/modules/analytics.md) | [Українська](../../uk/modules/analytics.md) | [日本語](../../ja/modules/analytics.md)

# `analytics` — プライバシー優先アナリティクス

日次ローテーション SHA-256 ハッシュと非同期 Go チャネルにより、Cookie や生 IP を保存せず SVG チャートを提供します。

## 1. モジュールの役割

- 日次ローテーション SHA-256 ハッシュと非同期 Go チャネルにより、Cookie や生 IP を保存せず SVG チャートを提供します。
- `internal/modules/analytics` 配下で他モジュールを直接 import せず `module.Module` 契約を実装しています。

## 2. 対象ユーザー

- 初期セットアップや `/_sysadmin/modules` から構成を柔軟に制御したい運用者・管理者向けです。

## 3. 有効化と無効化

- `/setup`、`/_sysadmin/modules`、`SIMPLECMS_PRESET`、`SIMPLECMS_MODULES` から切り替え可能です（`core` は常に有効）。

```bash
sqlite3 ./data/simplecms.db "SELECT COUNT(*) FROM pageviews;"
```

## 4. 設定項目

| キー | 許容値 | 既定値 | 説明 |
| :--- | :--- | :--- | :--- |
| `feature_analytics` | `true` / `false` | `true` | Enables async pageview collection & SVG charts |

## 5. 環境変数

| 環境変数 | 既定値 | 必須 | 説明 |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_METRICS_TOKEN` | `""` | No | Optional Bearer token for `/metrics` |

## 6. 権限一覧

| 権限 | ロール | 範囲 |
| :--- | :--- | :--- |
| `analytics.read` | Admin | View aggregated traffic charts and active readers |

## 7. ルート一覧

| メソッド | パス | アクセス制御 | 無効時の挙動 |
| :--- | :--- | :--- | :--- |
| Middleware | All public `GET` routes | Automatic | Skips collection cleanly |

## 8. プライバシーと IP の扱い

- 公開トラフィックにトラッキング Cookie を設定しません。
- 生 IP アドレスはデータベースに保存されません。
- 外部通信は短いタイムアウト・リダイレクト禁止・中立的 `User-Agent` を強制します。

## 9. よくある利用シナリオ

1. `/_sysadmin/modules` からプリセット（`minimal` / `blog` / `community` / `full`）を適用します。
2. 無効化時にルートが一律 `404 Not Found` を返すことを確認します。

## 10. トラブルシューティング

- **ルートが `404 Not Found` を返す：** `/_sysadmin/modules` または `SIMPLECMS_MODULES` で `analytics` が有効か確認してください。

## 11. 無効化・削除時のデータ保護

`analytics` を無効化しても SQLite テーブルと既存設定は削除されず安全に保持されます。

## 12. 関連モジュール

関連モジュール：

- [`core`](core.md)
- [`cloudflare`](cloudflare.md)
- [`datalogs`](datalogs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
