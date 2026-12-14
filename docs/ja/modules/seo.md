[English](../../en/modules/seo.md) | [Русский](../../ru/modules/seo.md) | [Français](../../fr/modules/seo.md) | [Español](../../es/modules/seo.md) | [Deutsch](../../de/modules/seo.md) | [Українська](../../uk/modules/seo.md) | [日本語](../../ja/modules/seo.md)

# `seo` — SEO ツールキット

OpenGraph / Twitter タグ、JSON-LD、1200x630 OG カード、動的 `/sitemap.xml`、RSS/Atom、`/robots.txt`、リダイレクト、404 監視、IndexNow を統合します。

## 1. モジュールの役割

- OpenGraph / Twitter タグ、JSON-LD、1200x630 OG カード、動的 `/sitemap.xml`、RSS/Atom、`/robots.txt`、リダイレクト、404 監視、IndexNow を統合します。
- `internal/modules/seo` 配下で他モジュールを直接 import せず `module.Module` 契約を実装しています。

## 2. 対象ユーザー

- 初期セットアップや `/_sysadmin/modules` から構成を柔軟に制御したい運用者・管理者向けです。

## 3. 有効化と無効化

- `/setup`、`/_sysadmin/modules`、`SIMPLECMS_PRESET`、`SIMPLECMS_MODULES` から切り替え可能です（`core` は常に有効）。

```bash
curl -fsS http://127.0.0.1:8080/sitemap.xml
```

## 4. 設定項目

| キー | 許容値 | 既定値 | 説明 |
| :--- | :--- | :--- | :--- |
| `seo_title_pattern` | String | `%title% — %site%` | HTML `<title>` format |
| `seo_index_site` | `true` / `false` | `true` | Controls global indexing vs `Disallow: /` |
| `seo_show_generator` | `true` / `false` | `false` | Toggles `<meta name="generator">` |
| `seo_llms_txt_enabled` | `true` / `false` | `false` | Exposes `/llms.txt` |
| `seo_indexnow_key` | String | `""` | IndexNow verification key |

## 5. 環境変数

| 環境変数 | 既定値 | 必須 | 説明 |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | No | Base URL for canonicals & sitemaps |

## 6. 権限一覧

| 権限 | ロール | 範囲 |
| :--- | :--- | :--- |
| `seo.read` | Admin, Editor | View SEO audit, redirects, and 404 monitor |
| `seo.write` | Admin | Edit SEO settings, redirects, and trigger IndexNow |

## 7. ルート一覧

| メソッド | パス | アクセス制御 | 無効時の挙動 |
| :--- | :--- | :--- | :--- |
| `GET` | `/sitemap.xml`, `/robots.txt`, `/rss.xml`, `/atom.xml` | Public | Plain `404 Not Found` |
| `GET` | `/og/{slug}` | Public (rate-limited) | Plain `404 Not Found` |
| `GET` | `/_sysadmin/seo` | Admin + Auth | Plain `404 Not Found` |

## 8. プライバシーと IP の扱い

- 公開トラフィックにトラッキング Cookie を設定しません。
- 生 IP アドレスはデータベースに保存されません。
- 外部通信は短いタイムアウト・リダイレクト禁止・中立的 `User-Agent` を強制します。

## 9. よくある利用シナリオ

1. `/_sysadmin/modules` からプリセット（`minimal` / `blog` / `community` / `full`）を適用します。
2. 無効化時にルートが一律 `404 Not Found` を返すことを確認します。

## 10. トラブルシューティング

- **ルートが `404 Not Found` を返す：** `/_sysadmin/modules` または `SIMPLECMS_MODULES` で `seo` が有効か確認してください。

## 11. 無効化・削除時のデータ保護

`seo` を無効化しても SQLite テーブルと既存設定は削除されず安全に保持されます。

## 12. 関連モジュール

関連モジュール：

- [`datalogs`](datalogs.md)
- [`i18n`](i18n.md)
- [`cloudflare`](cloudflare.md)
- [MODULES.md](../MODULES.md) | [CONFIGURATION.md](../CONFIGURATION.md)
