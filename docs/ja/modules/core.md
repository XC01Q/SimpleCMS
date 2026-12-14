[English](../../en/modules/core.md) | [Русский](../../ru/modules/core.md) | [Français](../../fr/modules/core.md) | [Español](../../es/modules/core.md) | [Deutsch](../../de/modules/core.md) | [Українська](../../uk/modules/core.md) | [日本語](../../ja/modules/core.md)

# `core` — コアランタイム

HTTP 起動、`/setup`、Argon2id 認証、メディア管理、`.zip`/`.md` バックアップ、`/api/cli`、SSE テレメトリ、モジュール管理画面 `/_sysadmin/modules` を提供します。

## 1. モジュールの役割

- HTTP 起動、`/setup`、Argon2id 認証、メディア管理、`.zip`/`.md` バックアップ、`/api/cli`、SSE テレメトリ、モジュール管理画面 `/_sysadmin/modules` を提供します。
- `internal/modules/core` 配下で他モジュールを直接 import せず `module.Module` 契約を実装しています。

## 2. 対象ユーザー

- 初期セットアップや `/_sysadmin/modules` から構成を柔軟に制御したい運用者・管理者向けです。

## 3. 有効化と無効化

- `/setup`、`/_sysadmin/modules`、`SIMPLECMS_PRESET`、`SIMPLECMS_MODULES` から切り替え可能です（`core` は常に有効）。

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

## 4. 設定項目

| キー | 許容値 | 既定値 | 説明 |
| :--- | :--- | :--- | :--- |
| `site_name` | String | `SimpleCMS` | Site title |
| `site_domain` | String | `""` | Primary domain |
| `default_theme` | `gnome-dark`, `blueprint-cyan`, `gits-phosphor`, `dedsec-crimson`, `night-city` | `gnome-dark` | Default UI theme |
| `default_animations` | `on`, `off` | `on` | UI transition toggle |

## 5. 環境変数

| 環境変数 | 既定値 | 必須 | 説明 |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | No | HTTP listen address |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | No | Customizable admin prefix |
| `SIMPLECMS_DB` | `./data/simplecms.db` | No | SQLite database path |
| `SIMPLECMS_SECRET` | `""` | No | Secret for signing & encryption |

## 6. 権限一覧

| 権限 | ロール | 範囲 |
| :--- | :--- | :--- |
| `core.admin` | Admin | Access admin console and module manager |
| `core.settings` | Admin | Update core settings and apply presets |
| `core.media` | Admin | Upload and delete media assets |
| `core.backup` | Admin | Export `.zip` SQLite backups and `.md` archives |

## 7. ルート一覧

| メソッド | パス | アクセス制御 | 無効時の挙動 |
| :--- | :--- | :--- | :--- |
| `GET` | `/` | Public | Always enabled (`core`) |
| `GET/POST` | `/setup` | Pre-install only | `404 Not Found` once installed |
| `POST` | `/api/cli` | Rate-limited public CLI | Always enabled (`core`) |
| `GET` | `/_sysadmin/modules` | Admin + Auth | Always enabled (`core`) |
| `GET` | `/_sysadmin/backup.zip` | Admin + Auth | Always enabled (`core`) |

## 8. プライバシーと IP の扱い

- 公開トラフィックにトラッキング Cookie を設定しません。
- 生 IP アドレスはデータベースに保存されません。
- 外部通信は短いタイムアウト・リダイレクト禁止・中立的 `User-Agent` を強制します。

## 9. よくある利用シナリオ

1. `/_sysadmin/modules` からプリセット（`minimal` / `blog` / `community` / `full`）を適用します。
2. 無効化時にルートが一律 `404 Not Found` を返すことを確認します。

## 10. トラブルシューティング

- **ルートが `404 Not Found` を返す：** `/_sysadmin/modules` または `SIMPLECMS_MODULES` で `core` が有効か確認してください。

## 11. 無効化・削除時のデータ保護

`core` を無効化しても SQLite テーブルと既存設定は削除されず安全に保持されます。

## 12. 関連モジュール

関連モジュール：

- [`datalogs`](datalogs.md)
- [`background`](background.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
