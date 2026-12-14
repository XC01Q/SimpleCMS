[English](../../en/modules/background.md) | [Русский](../../ru/modules/background.md) | [Français](../../fr/modules/background.md) | [Español](../../es/modules/background.md) | [Deutsch](../../de/modules/background.md) | [Українська](../../uk/modules/background.md) | [日本語](../../ja/modules/background.md)

# `background` — 生成ニューロ背景

Canvas 2D 生成背景（`web/static/js/background.js`）を制御し、FPS 自動制限、`prefers-reduced-motion` 準拠、静的フォールバックを備えます。

## 1. モジュールの役割

- Canvas 2D 生成背景（`web/static/js/background.js`）を制御し、FPS 自動制限、`prefers-reduced-motion` 準拠、静的フォールバックを備えます。
- `internal/modules/background` 配下で他モジュールを直接 import せず `module.Module` 契約を実装しています。

## 2. 対象ユーザー

- 初期セットアップや `/_sysadmin/modules` から構成を柔軟に制御したい運用者・管理者向けです。

## 3. 有効化と無効化

- `/setup`、`/_sysadmin/modules`、`SIMPLECMS_PRESET`、`SIMPLECMS_MODULES` から切り替え可能です（`core` は常に有効）。

```bash
curl -I http://127.0.0.1:8080/static/js/background.js
```

## 4. 設定項目

| キー | 許容値 | 既定値 | 説明 |
| :--- | :--- | :--- | :--- |
| `default_background` | `generative`, `static`, `off` | `static` (`generative` in `full`) | Background rendering mode |

## 5. 環境変数

| 環境変数 | 既定値 | 必須 | 説明 |
| :--- | :--- | :--- | :--- |
| — | — | — | None |

## 6. 権限一覧

| 権限 | ロール | 範囲 |
| :--- | :--- | :--- |
| `background.manage` | Admin | Configure default background rendering mode |

## 7. ルート一覧

| メソッド | パス | アクセス制御 | 無効時の挙動 |
| :--- | :--- | :--- | :--- |
| `GET` | `/static/js/background.js` | Public static asset | Plain `404 Not Found` |

## 8. プライバシーと IP の扱い

- 公開トラフィックにトラッキング Cookie を設定しません。
- 生 IP アドレスはデータベースに保存されません。
- 外部通信は短いタイムアウト・リダイレクト禁止・中立的 `User-Agent` を強制します。

## 9. よくある利用シナリオ

1. `/_sysadmin/modules` からプリセット（`minimal` / `blog` / `community` / `full`）を適用します。
2. 無効化時にルートが一律 `404 Not Found` を返すことを確認します。

## 10. トラブルシューティング

- **ルートが `404 Not Found` を返す：** `/_sysadmin/modules` または `SIMPLECMS_MODULES` で `background` が有効か確認してください。

## 11. 無効化・削除時のデータ保護

`background` を無効化しても SQLite テーブルと既存設定は削除されず安全に保持されます。

## 12. 関連モジュール

関連モジュール：

- [`core`](core.md)
- [`datalogs`](datalogs.md)
- [`constructs`](constructs.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
