[English](../en/CONFIGURATION.md) | [Русский](../ru/CONFIGURATION.md) | [Français](../fr/CONFIGURATION.md) | [Español](../es/CONFIGURATION.md) | [Deutsch](../de/CONFIGURATION.md) | [Українська](../uk/CONFIGURATION.md) | [日本語](../ja/CONFIGURATION.md)

# 設定リファレンス

SimpleCMS はインフラ構成を環境変数（Docker Compose の `.env` またはシェル環境）で受け取り、記事・外観設定を `/setup` および `<ADMIN_PATH>/settings` 経由で SQLite に保存します。

## 1. 環境変数一覧

| 変数名 | 既定値 | 説明 |
| :--- | :--- | :--- |
| `SIMPLECMS_ADDR` | `:8080` | HTTP 待受アドレス（コンテナブリッジ外では `127.0.0.1:8080` 推奨）。 |
| `SIMPLECMS_DB_PATH` | `./data/simplecms.db` | SQLite WAL データベースファイルパス（コンテナ内は `/data/simplecms.db`）。 |
| `SIMPLECMS_MEDIA_DIR` | `./data/media` | アップロード画像・ディザ変換済みメディア保存ディレクトリ。 |
| `SIMPLECMS_MAX_UPLOAD_BYTES` | `5242880` (`5 MiB`) | アップロード上限サイズ（バイト単位、`65536..52428800` = `64 KiB..50 MiB` に制限）。 |
| `SIMPLECMS_BACKUP_DIR` | `./data/backups` | 管理対象バックアップアーカイブの保存ディレクトリ（`0o750` 権限）。 |
| `SIMPLECMS_DB_ENGINE` | `sqlite` | データベースエンジン選択：`sqlite`（既定）、`postgres`、`mysql`。 |
| `SIMPLECMS_DB_HOST` | `""` | データベースサーバーホスト（`postgres`・`mysql` で必須）。 |
| `SIMPLECMS_DB_PORT` | `0` | データベース TCP ポート（`0` で既定値：PostgreSQL `5432`、MySQL `3306`）。 |
| `SIMPLECMS_DB_NAME` | `""` | データベース名（`postgres`・`mysql` で必須）。 |
| `SIMPLECMS_DB_USER` | `""` | データベースユーザー名（`postgres`・`mysql` で必須）。 |
| `SIMPLECMS_DB_PASSWORD` | `""` | データベースパスワード（機密。エラーやサマリーから除外）。 |
| `SIMPLECMS_DB_TLS` | `prefer` | 外部 DB の TLS モード（`disable`、`allow`、`prefer`、`require`、`verify-ca`、`verify-full`）。 |
| `SIMPLECMS_BASE_URL` | `http://localhost:8080` | OpenGraph・Sitemap・RSS・IndexNow・リダイレクト用の正規公開オリジン。 |
| `SIMPLECMS_SECRET` | `""` | **本番環境で必須**（16 文字以上）：Cookie/CSRF HMAC 鍵、DB 暗号化用 AES-256-GCM 鍵（HKDF）、`X-Origin-Auth` を導出。未指定時は起動ごと一時生成。 |
| `SIMPLECMS_SECURE_COOKIES` | `false` | 認証・CSRF Cookie に `Secure` 属性を付与（本番 HTTPS 環境では `true` を推奨、ローカル `http://localhost` では `false`）。 |
| `SIMPLECMS_ADMIN_PATH` | `/_sysadmin` | 管理コンソールのカスタムプレフィックス（変更時、旧 `/_sysadmin` は `404`）。 |
| `SIMPLECMS_ADMIN_CONCEAL` | `false` | 未認証の管理リクエストへ一律 `404` を返却（多層防御のみ、主認証の代替ではない）。 |
| `SIMPLECMS_ADMIN_IP_ALLOWLIST` | `""` | 管理アクセスを制限するカンマ/改行区切りの IPv4/IPv6/CIDR 許可リスト。 |
| `SIMPLECMS_METRICS_TOKEN` | `""` | Prometheus 形式 `GET /metrics` を有効化する Bearer トークン（空なら `404`）。 |
| `SIMPLECMS_HEALTHCHECK_INTERVAL` | `5m` | Construct ヘルスチェック URL 巡回ワーカーの間隔（`<= 0` で停止）。 |
| `SIMPLECMS_DISABLE_HEALTHCHECKS` | `false` | `true` にするとサーバー IP 漏洩防止のため外向きプローブ送信を完全停止。 |
| `SIMPLECMS_CF_MODE` | `off` | Cloudflare 連携モード：`off`、`proxy`、`tunnel`。 |
| `SIMPLECMS_CF_ORIGIN_LOCK` | `false` | `true` で直接アクセスを拒否（`off` 以外で `Hijack+Close`）。 |
| `SIMPLECMS_ORIGIN_AUTH_TOKEN` | `""` | `Caddyfile.cloudflare` が `X-Origin-Auth` に付与する共有 HKDF トークン（サーバー側では `SIMPLECMS_SECRET` から導出、`simplecms origin-auth-token` で出力）。 |
| `SIMPLECMS_TRUSTED_PROXIES` | `127.0.0.1/32,::1/128,172.16.0.0/12,10.0.0.0/8` | `CF-Connecting-IP` と `X-Origin-Auth` 転送を信頼するプロキシ/Docker CIDR。 |
| `SIMPLECMS_TURNSTILE_SITEKEY` | `""` | Cloudflare Turnstile サイトキーの環境変数上書き（DB 設定より優先）。 |
| `SIMPLECMS_TURNSTILE_SECRET` | `""` | Turnstile `siteverify` シークレットの環境変数上書き（HTML/ログ/エクスポートへ非露出）。 |
| `CLOUDFLARE_TUNNEL_TOKEN` | `""` | `--profile tunnel` の `cloudflared` サービスが使用する Zero Trust Tunnel トークン。 |
| `SIMPLECMS_DOMAIN` | `localhost` | `Caddyfile` および `Caddyfile.cloudflare` で展開されるドメイン。 |
| `CADDYFILE` | `./Caddyfile` | `--profile caddy` でマウントする Caddy 設定（`./Caddyfile` または `./Caddyfile.cloudflare`）。 |
| `SIMPLECMS_AUTO_SETUP` | `false` | 初期 DB 起動時の対話なし自動セットアップを有効化。 |
| `SIMPLECMS_ADMIN_USER` | `""` | `SIMPLECMS_AUTO_SETUP=true` 時の初期管理者ユーザー名。 |
| `SIMPLECMS_ADMIN_PASS` | `""` | `SIMPLECMS_AUTO_SETUP=true` 時の初期管理者パスワード（10 文字以上）。 |
| `SIMPLECMS_SITE_NAME` | `SimpleCMS` | 自動セットアップ時の初期サイト名。 |
| `SIMPLECMS_PRESET` | `blog` | モジュール構成プリセット（`minimal`、`blog`、`community`、`full`）。 |
| `SIMPLECMS_MODULES` | `""` | カンマ区切りの明示的モジュール一覧または `all`（プリセット・DB 設定より優先）。 |
| `SIMPLECMS_SMTP_HOST` | `""` | 外部 SMTP リレーホスト（Origin IP 保護のためローカルホストは拒否）。 |
| `SIMPLECMS_SMTP_PORT` | `587` | 外部 SMTP リレー TCP ポート。 |
| `SIMPLECMS_SMTP_USER` | `""` | 外部 SMTP リレー認証ユーザー名。 |
| `SIMPLECMS_SMTP_PASS` | `""` | 外部 SMTP リレーパスワード（機密）。 |
| `SIMPLECMS_SMTP_FROM` | `""` | 外部リレー送信時の `From` アドレス。 |

> **テンプレート基準：** `.env` は常に [`.env.example`](../../.env.example) と一致させてください。

## 2. ランタイム設定と機能フラグ

`/setup` で設定し、`<ADMIN_PATH>/settings` からいつでも変更できます：

- **ノード情報：** サイト名、サブタイトル、ドメイン、既定言語（`en`、`ru`、`fr`、`es`、`de`、`uk`、`ja`）。
- **所有者プロフィール：** 名前/ハンドル、ロール/技術スタック、自己紹介、アバター（1-bit ディザ Floyd-Steinberg 対応）、バナー画像。
- **外観の既定値：** テーマ（`gnome-dark`、`blueprint-cyan`、`gits-phosphor`、`dedsec-crimson`、`night-city`）、WebGL2 バックグラウンドエンジン（`default_background`：`scene`・`rotate`・`static`・`off`、`background_default_scene`、`background_allowed_scenes`、`background_rotate_interval_sec`、`background_event_effects`）、アニメーション設定。
- **モジュール：** `DATALOGS`、`CONSTRUCTS`、端末 `CLI`、HUD `TELEMETRY`、Cookie 不要 `ANALYTICS` の有効/無効。
- **SEO と OPSEC：** `meta generator` 表示、タイトルテンプレート、既定説明文/OG 画像、認証コード、`index_site`、`llms_txt_enabled`、`security_contact`、`indexnow_key`。

- **モデレーション:** `mod_auto_trust_enabled`, `mod_auto_trust_threshold`, `mod_max_links`, `mod_stop_words`, `mod_show_verified_badge`, `mod_max_image_kb`。
- **コミュニティ (`comments`, `reactions`, `notifications`):** `comments_policy`, `comments_max_depth`, `comments_edit_window_min`, `comments_max_length`, `comments_premod_first_n`, `comments_autohide_reports`, `comments_min_account_age_links_hours`, `comments_guest_enabled`, `comments_max_links`, `comments_stop_words`, `reactions_allowed_kinds`, `reactions_enable_dislike`, `notifications_max_per_user`, `notifications_email_enabled`.

## 3. バイナリサブコマンドと Makefile ターゲット

```bash
# Compute Caddy/SimpleCMS X-Origin-Auth token from SIMPLECMS_SECRET
./simplecms origin-auth-token

# Emergency Turnstile recovery against the local SQLite database
./simplecms turnstile disable

# Emergency 2FA, IP allowlist, and admin route recovery
./simplecms 2fa reset --user <username>
./simplecms ipallow disable
./simplecms admin-path reset

# Local quickstart, shell/docs/i18n checks, and full CI suite
make quickstart
make scripts-check
make ci
```

## 文字数の上限（Unicode コードポイント）

| | Max |
|---|---:|
| 投稿タイトル | 200 |
| スラッグ | 120 |
| 概要 | 500 |
| 本文 | 200000 |
| タグ | 20 × 48 |
| プロジェクト名 | 120 |
| 説明 | 2000 |
| コメント | 2000 (50–10000) |
| 表示名 | 64 |
| 自己紹介 | 500 |
