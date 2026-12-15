[English](../en/README.md) | [Русский](../ru/README.md) | [Français](../fr/README.md) | [Español](../es/README.md) | [Deutsch](../de/README.md) | [Українська](../uk/README.md) | [日本語](../ja/README.md)

# SimpleCMS ドキュメント概要

**SimpleCMS** は、`net/http`、ピュア Go 製 SQLite（`modernc.org/sqlite` WAL モード）、`html/template`、HTMX、および埋め込み静的アセット（`//go:embed`）で構成された単一バイナリのセルフホスト CMS です。

> **翻訳に関する注記：** 本ドキュメントは 7 言語（`en`、`ru`、`fr`、`es`、`de`、`uk`、`ja`）に対応しています。自然な表現への改善提案を歓迎します。詳細は [翻訳への貢献](../i18n/README.md) および [用語集](../i18n/GLOSSARY.md) をご覧ください。

## 主な機能

- **Cyber-GNOME デスクトップ UI：** 4 つのモジュラーウィンドウ（`00 // IDENT_NODE`、`01 // DATALOGS`、`02 // CONSTRUCTS`、`03 // SYS_ADMIN`）、5 つのテーマ（`gnome-dark`、`blueprint-cyan`、`gits-phosphor`、`dedsec-crimson`、`night-city`）、遅延読み込み WebGL2 数理バックグラウンドエンジン（`scene`、`rotate`、`static`、`off`）、対話型ターミナル CLI（`/api/cli`）を搭載しています。
- **7 言語対応（i18n）：** 公開 UI、管理コンソール、CLI、SEO URL（`/{lang}/...`）が `en`・`ru`・`fr`・`es`・`de`・`uk`・`ja` に対応し、記事・プロジェクトの翻訳リンク（`translation_group`）もサポートします。
- **セキュリティと OPSEC：** Argon2id パスワードハッシュ、HMAC 署名付き `HttpOnly` Cookie、CSRF 保護、IP 単位のレート制限、マジックバイト検証とオプションのディザ（Floyd-Steinberg）、`bluemonday` HTML サニタイズ、厳格な CSP（`script-src 'self'`）、管理パス変更（`SIMPLECMS_ADMIN_PATH`）、Cloudflare Origin Lock（`X-Origin-Auth` + Tunnel + Turnstile）を備えます。
- **Cookie 不要の解析とテレメトリ：** 日次ローテーションソルトによる SHA-256 ビジター識別、非同期チャネル経由の SQLite バッチ書き込み、SSE ライブストリーム、Bearer 認証付き Prometheus `/metrics` を提供します。
- **標準 SEO とバックアップ：** `<head>` 内 OpenGraph / Twitter タグ、JSON-LD、1200x630 OG カード自動生成、動的 `/sitemap.xml`（`xhtml:link` 付き）、`/rss.xml`、`/atom.xml`、`/robots.txt`、IndexNow 通知、301/302/410 リダイレクト、404 モニター、完全 `.zip` バックアップ（`VACUUM INTO`）、`.md` エクスポートに対応します。

## ドキュメント構成

1. [5 分クイックスタート](QUICKSTART.md) — ローカル 60 秒起動、Tunnel、Proxy、Direct Caddy の各手順
2. [Cloudflare 連携ガイド](CLOUDFLARE.md) — Tunnel、Proxy、Origin CA、API 自動設定（Plan/Apply）、Turnstile、WAF、キャッシュパージ
3. [Origin IP の秘匿と OPSEC](HIDE-ORIGIN-IP.md) — 脅威モデル、初回起動の順序、`DOCKER-USER` ファイアウォール、漏洩検査と限界
4. [SEO と多言語ガイド](SEO.md) — 構造化データ、`hreflang`、OG 画像生成、IndexNow、リダイレクト、SEO 監査
5. [設定リファレンス](CONFIGURATION.md) — 全環境変数（`SIMPLECMS_*`、Compose）、CLI サブコマンド、`Makefile` ターゲット
6. [トラブルシューティング](TROUBLESHOOTING.md) — Setup/CSRF、Docker、521/522/525/526 エラー、SSE、ローカル CI 検証の対処法
7. [モジュールシステムとプリセット](MODULES.md) — モジュール構成、プリセット（`minimal`/`blog`/`community`/`full`）、開発ガイド
8. [型付き EventBus リファレンス](EVENTS.md) — ドメインイベント一覧、ペイロード、発行元と購読者
9. [セキュリティとプライバシー](SECURITY.md) — 二重セッション分離、RBAC `Can(...)`、Vault、外部 SMTP OPSEC
10. [アカウントとモデレーション](ACCOUNTS.md) — ロール、投稿者になる方法、審査キュー、通報と復元
11. [バックグラウンドエンジンとシーン](BACKGROUNDS.md) — 遅延読み込み WebGL2 コア、14 シーン、イベント演出、PNG 出力と独自シーン作成ガイド

## リポジトリ構成とローカル検証

```text
cmd/simplecms/        Single binary entrypoint & subcommands
internal/             Domain, SQLite repo, auth, CMS, Cloudflare, Turnstile, i18n, SEO, handlers
web/                  Embedded templates, locales (web/locales/*.json), CSS, JS
deploy/               Cloudflare CIDR Caddy snippet
scripts/              check-origin.sh, update-cf-ips.sh, check-i18n.sh, check-docs.sh
```

変更をプッシュする前に GitHub Actions と同等のローカルチェックを実行してください：

```bash
make scripts-check
make ci
```

[OpenAPI 仕様](../../api/openapi.yaml) と [MIT ライセンス](../../LICENSE) もあわせて参照してください。
