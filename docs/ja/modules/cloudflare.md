[English](../../en/modules/cloudflare.md) | [Русский](../../ru/modules/cloudflare.md) | [Français](../../fr/modules/cloudflare.md) | [Español](../../es/modules/cloudflare.md) | [Deutsch](../../de/modules/cloudflare.md) | [Українська](../../uk/modules/cloudflare.md) | [日本語](../../ja/modules/cloudflare.md)

# `cloudflare` — Cloudflare 連携

Tunnel / Proxy Origin Lock（`X-Origin-Auth`）、Turnstile、暗号化 API トークンによる Plan/Apply ウィザード、IP 漏洩診断、キャッシュ削除を提供します。

## 1. モジュールの役割

- Tunnel / Proxy Origin Lock（`X-Origin-Auth`）、Turnstile、暗号化 API トークンによる Plan/Apply ウィザード、IP 漏洩診断、キャッシュ削除を提供します。
- `internal/modules/cloudflare` 配下で他モジュールを直接 import せず `module.Module` 契約を実装しています。

## 2. 対象ユーザー

- 初期セットアップや `/_sysadmin/modules` から構成を柔軟に制御したい運用者・管理者向けです。

## 3. 有効化と無効化

- `/setup`、`/_sysadmin/modules`、`SIMPLECMS_PRESET`、`SIMPLECMS_MODULES` から切り替え可能です（`core` は常に有効）。

```bash
./simplecms turnstile disable
```

## 4. 設定項目

| キー | 許容値 | 既定値 | 説明 |
| :--- | :--- | :--- | :--- |
| `cf_mode` | `off`, `proxy`, `tunnel` | `off` | Active Cloudflare edge mode |
| `cf_origin_lock` | `true` / `false` | `false` | Enforces proxy/tunnel origin protection |
| `cf_turnstile_mode` | `off`, `login`, `login+cli+setup` | `off` | Turnstile CAPTCHA scope |

## 5. 環境変数

| 環境変数 | 既定値 | 必須 | 説明 |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_CF_MODE` | `off` | No | Overrides `cf_mode` (`off`/`proxy`/`tunnel`) |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | No | Shared `X-Origin-Auth` header token in proxy mode |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | No | Turnstile sitekey override |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | No | Turnstile secret override |

## 6. 権限一覧

| 権限 | ロール | 範囲 |
| :--- | :--- | :--- |
| `cloudflare.read` | Admin | View IP leak checklist, Turnstile, and token status |
| `cloudflare.manage` | Admin | Run Cloudflare API Plan/Apply and store encrypted tokens |

## 7. ルート一覧

| メソッド | パス | アクセス制御 | 無効時の挙動 |
| :--- | :--- | :--- | :--- |
| `GET` | `/_sysadmin/cloudflare` | Admin + Auth | Plain `404 Not Found` |
| `POST` | `/_sysadmin/cloudflare/plan` | Admin + Auth + CSRF + Password | Plain `404 Not Found` |
| `POST` | `/_sysadmin/cloudflare/apply` | Admin + Auth + CSRF + Password | Plain `404 Not Found` |

## 8. プライバシーと IP の扱い

- 公開トラフィックにトラッキング Cookie を設定しません。
- 生 IP アドレスはデータベースに保存されません。
- 外部通信は短いタイムアウト・リダイレクト禁止・中立的 `User-Agent` を強制します。

## 9. よくある利用シナリオ

1. `/_sysadmin/modules` からプリセット（`minimal` / `blog` / `community` / `full`）を適用します。
2. 無効化時にルートが一律 `404 Not Found` を返すことを確認します。

## 10. トラブルシューティング

- **ルートが `404 Not Found` を返す：** `/_sysadmin/modules` または `SIMPLECMS_MODULES` で `cloudflare` が有効か確認してください。

## 11. 無効化・削除時のデータ保護

`cloudflare` を無効化しても SQLite テーブルと既存設定は削除されず安全に保持されます。

## 12. 関連モジュール

関連モジュール：

- [`core`](core.md)
- [`seo`](seo.md)
- [`analytics`](analytics.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
