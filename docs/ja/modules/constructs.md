[English](../../en/modules/constructs.md) | [Русский](../../ru/modules/constructs.md) | [Français](../../fr/modules/constructs.md) | [Español](../../es/modules/constructs.md) | [Deutsch](../../de/modules/constructs.md) | [Українська](../../uk/modules/constructs.md) | [日本語](../../ja/modules/constructs.md)

# `constructs` — Constructs プロジェクト管理

プロジェクトカード、技術タグ、リポジトリリンク、レイテンシスパークライン、任意の HTTP ヘルスチェックワーカーを提供します。

## 1. モジュールの役割

- プロジェクトカード、技術タグ、リポジトリリンク、レイテンシスパークライン、任意の HTTP ヘルスチェックワーカーを提供します。
- `internal/modules/constructs` 配下で他モジュールを直接 import せず `module.Module` 契約を実装しています。

## 2. 対象ユーザー

- 初期セットアップや `/_sysadmin/modules` から構成を柔軟に制御したい運用者・管理者向けです。

## 3. 有効化と無効化

- `/setup`、`/_sysadmin/modules`、`SIMPLECMS_PRESET`、`SIMPLECMS_MODULES` から切り替え可能です（`core` は常に有効）。

```bash
curl -fsS http://127.0.0.1:8080/constructs
```

## 4. 設定項目

| キー | 許容値 | 既定値 | 説明 |
| :--- | :--- | :--- | :--- |
| `feature_constructs` | `true` / `false` | `true` | Enables project showcase |
| `feature_healthchecks` | `true` / `false` | `true` | Enables periodic outbound HTTP probes |

## 5. 環境変数

| 環境変数 | 既定値 | 必須 | 説明 |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | No | Disables background outbound probes globally |

## 6. 権限一覧

| 権限 | ロール | 範囲 |
| :--- | :--- | :--- |
| `constructs.read` | Admin, Editor | View constructs inventory |
| `constructs.write` | Admin, Editor | Save, probe, or delete constructs |

## 7. ルート一覧

| メソッド | パス | アクセス制御 | 無効時の挙動 |
| :--- | :--- | :--- | :--- |
| `GET` | `/constructs` | Public | Plain `404 Not Found` |
| `GET` | `/_sysadmin/constructs` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/constructs/save` | Admin + Auth + CSRF | Plain `404 Not Found` |
| `POST` | `/_sysadmin/constructs/{id}/probe` | Admin + Auth + CSRF | Plain `404 Not Found` |

## 8. プライバシーと IP の扱い

- 公開トラフィックにトラッキング Cookie を設定しません。
- 生 IP アドレスはデータベースに保存されません。
- 外部通信は短いタイムアウト・リダイレクト禁止・中立的 `User-Agent` を強制します。

## 9. よくある利用シナリオ

1. `/_sysadmin/modules` からプリセット（`minimal` / `blog` / `community` / `full`）を適用します。
2. 無効化時にルートが一律 `404 Not Found` を返すことを確認します。

## 10. トラブルシューティング

- **ルートが `404 Not Found` を返す：** `/_sysadmin/modules` または `SIMPLECMS_MODULES` で `constructs` が有効か確認してください。

## 11. 無効化・削除時のデータ保護

`constructs` を無効化しても SQLite テーブルと既存設定は削除されず安全に保持されます。

## 12. 関連モジュール

関連モジュール：

- [`seo`](seo.md)
- [`i18n`](i18n.md)
- [`core`](core.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
