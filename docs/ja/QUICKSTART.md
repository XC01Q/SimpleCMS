[English](../en/QUICKSTART.md) | [Русский](../ru/QUICKSTART.md) | [Français](../fr/QUICKSTART.md) | [Español](../es/QUICKSTART.md) | [Deutsch](../de/QUICKSTART.md) | [Українська](../uk/QUICKSTART.md) | [日本語](../ja/QUICKSTART.md)

# 5 分クイックスタート

**SimpleCMS** を 5 分以内にクリーンな状態で起動します。DNS レコードの追加やポート開放を行う前に、目的に合った構成を選択してください。

> **OPSEC 警告（公開 VPS デプロイ前に必読）：** サーバーの実際の IP を Cloudflare の背後に隠したい場合は、**必ず先にドメインのネームサーバーを Cloudflare へ移行し、ファイアウォールを設定してください**。プロキシなしの `A` レコード追加や、サーバーからの直接 Let's Encrypt 証明書発行を一度でも行うと履歴に残ります。詳細は [Origin IP の秘匿と OPSEC](HIDE-ORIGIN-IP.md) を参照してください。

## 構成パスの選択

| パス | 推奨用途 | 必要条件 | 公開ホストポート | セクション |
| :--- | :--- | :--- | :--- | :--- |
| **ローカルで試す（60 秒）** | 検証と UI プレビュー | Go 1.26+ または Docker | `127.0.0.1:8080` | [経路 1](#経路1-ローカルで60秒お試し起動) |
| **Cloudflare Tunnel 本番運用（推奨）** | Origin IP を隠す公開 VPS | Docker + Cloudflare Tunnel トークン | **0（なし）** | [経路 2](#経路2-cloudflare-tunnel-本番構成) |
| **Cloudflare Proxy + Origin Lock** | CF IP 許可付き `:443` 接続 | Docker + Origin CA 証明書 + CF DNS | `80`, `443` | [経路 3](#経路3-cloudflare-proxy-本番構成) |
| **Cloudflare なし（Direct Caddy）** | Let's Encrypt による標準 HTTPS | Docker + VPS 向け DNS | `80`, `443` | [経路 4](#経路4-cloudflareなし-direct-caddy) |

## 経路1 ローカルで60秒お試し起動

**必要条件：** Go `1.26+` と `make`、または Docker（Compose v2）。

ソースから `make quickstart` で起動：

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
make quickstart
```

または GHCR のビルド済みイメージを使い、ローカルビルドなしで即座に起動：

```bash
curl -fsSLO https://raw.githubusercontent.com/XC01Q/SimpleCMS/main/docker-compose.quickstart.yml
docker compose -f docker-compose.quickstart.yml up -d
```

期待される出力：

```text
SimpleCMS quickstart listening at http://127.0.0.1:8080 (open /setup)
```

ヘルスチェックを確認：

```bash
curl -fsS http://127.0.0.1:8080/api/health
```

期待される JSON 応答：

```json
{"status":"ok"}
```

ブラウザで `http://127.0.0.1:8080/setup` を開きます。

## 経路2 Cloudflare Tunnel 本番構成

**必要条件：** クリーンな Linux VPS（Docker + Compose v2）、Cloudflare 管理下のドメイン、外向き HTTPS（`443`/UDP `7844`）許可、内向き `:80/:443/:8080` 完全遮断。

1. **Cloudflare Zero Trust** で Tunnel を作成し、Public Hostname（`example.com`）を `HTTP` -> `http://simplecms:8080` に設定します。
2. `.env.example` をコピーし、シークレット生成と Tunnel トークン設定を行います：

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

`.env` に以下を設定します：

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_SECRET=<64-hex-chars-from-openssl>
SIMPLECMS_ADMIN_PATH=/_opsec-gate
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

3. `tunnel` プロファイルを起動します（`caddy` は起動せず、ホストポートも公開されません）：

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

4. コンテナ内および外部マシンから確認します：

```bash
docker compose exec simplecms wget -qO- http://127.0.0.1:8080/api/health
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

`https://example.com/setup` を開きます。

## 経路3 Cloudflare Proxy 本番構成

**必要条件：** VPS（Docker + Compose v2）、`80/443` を Cloudflare IP 帯域のみに限定する `DOCKER-USER` / クラウド FW、`./certs/origin.pem` と `./certs/origin.key` の Origin CA 証明書、SSL/TLS モード `Full (strict)`。

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
cp .env.example .env
openssl rand -hex 32
```

`.env` に `SIMPLECMS_SECRET` を設定したあと、`SIMPLECMS_ORIGIN_AUTH_TOKEN` の算出・Cloudflare CIDR 更新を行います：

```bash
docker compose build simplecms
docker compose run --rm --no-deps -T simplecms origin-auth-token
./scripts/update-cf-ips.sh
```

`.env`（`SIMPLECMS_CF_MODE=proxy`、`SIMPLECMS_CF_ORIGIN_LOCK=true`、`SIMPLECMS_ORIGIN_AUTH_TOKEN=<token>`、`CADDYFILE=./Caddyfile.cloudflare`、`SIMPLECMS_DOMAIN=example.com`、`SIMPLECMS_BASE_URL=https://example.com`、`SIMPLECMS_SECURE_COOKIES=true`）を設定して起動します：

```bash
docker compose --profile caddy up -d
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

API 自動設定や Turnstile の詳細は [Cloudflare 連携ガイド](CLOUDFLARE.md) を参照してください。

## 経路4 Cloudflareなし Direct Caddy

**必要条件：** `80` および `443` が開放された VPS と、VPS IP に向けた DNS `A`/`AAAA` レコード。

```bash
git clone https://github.com/XC01Q/SimpleCMS.git && cd SimpleCMS
./install.sh
```

対話インストーラーがドメイン・モード（Let's Encrypt 用の `caddy`）・管理パスを確認し、`docker compose --profile caddy up --build -d` を実行します。

## モジュールプリセットの選択

SimpleCMS には `/setup`、`./install.sh --preset=...`、`SIMPLECMS_PRESET` で選べる 4 つのプリセットが用意されています（後から `<ADMIN_PATH>/modules` で個別変更可能です）：

| プリセット | 有効になるモジュール | 既定の背景 | 推奨用途 |
| :--- | :--- | :--- | :--- |
| `minimal` | `core`, `datalogs`, `seo` | `static`（CSS のみ） | 軽量な個人ブログ |
| `blog`（既定） | `minimal` + `constructs`, `analytics`, `i18n`, `background` | `static` | 会員登録不要のブログ＋作品集・解析 |
| `community` | `blog` + `rbac`, `accounts`, `moderation`, `comments`, `reactions`, `notifications` | `static` | 複数著者・コメント・権限管理コミュニティ |
| `full` | `community` + `cloudflare` | `scene`（WebGL2） | Cloudflare 連携と WebGL2 全機能本番構成 |

## セットアップウィザードと最初の Datalog 投稿

1. `/setup` にアクセスします（`settings.is_installed != "true"` の間はすべてのアクセスがリダイレクトされます）。
2. **ノード**（タイトル・ドメイン・サブタイトル・言語）、**プロフィール**（名前・スタック・自己紹介・任意で Floyd-Steinberg ディザ付きアバター・バナー）、**管理者**（ユーザー名と Argon2id 用強固パスワード）、**テーマ**（既定の `gnome-dark` 他 4 種）、**プリセット**（`minimal` / `blog` / `community` / `full`、または `./install.sh --preset=...`）、**機能フラグ**（`DATALOGS`、`CONSTRUCTS`、`CLI`、`TELEMETRY`、`ANALYTICS`）を設定します。
3. 送信後、`/setup` は恒久的に `404` を返すようになります。
4. 設定した管理パス（既定 `/_sysadmin` または `SIMPLECMS_ADMIN_PATH`）からログインします。
5. **DATALOGS** で記事を作成して `published` に公開し、`/` または `/{lang}/datalogs/<slug>` でレンダリング結果・JSON-LD・RSS/Sitemap を確認します。

## トラブル時の確認ポイント

1. **`/setup` で Invalid CSRF token が出る：** `SIMPLECMS_SECURE_COOKIES=true` のまま `http://` で開いています。ローカル HTTP 検証時は `false` にするか HTTPS を利用してください。
2. **UFW を有効化しても Docker ポートが開いている：** UFW は Docker 公開ポートを遮断しません。`--profile tunnel` を使うか `DOCKER-USER` を設定してください。
3. **Cloudflare で 521 / 522 / 525 / 526 エラー：** SSL モード誤り（`Flexible` はリダイレクトループの原因）または `:443` での Cloudflare IP 遮断を確認してください。
4. **Cloudflare 管理画面での `SIMPLECMS_SECRET` 警告：** AES-256-GCM 暗号化用に `.env` へ 16 文字以上のランダム文字列を設定してください。
5. **Turnstile によるロックアウト：** `./simplecms turnstile disable`（または `docker compose exec` 経由）で SQLite 上の Turnstile を即座に `off` へ戻せます。
6. **`make quickstart` のポート競合：** `127.0.0.1:8080` が使用中です。`SIMPLECMS_ADDR=127.0.0.1:8090` を指定するか既存プロセスを停止してください。

その他の解決策は [トラブルシューティング](TROUBLESHOOTING.md) にまとめています。

## 次のステップ

- メタデータ・IndexNow・リダイレクト・監査は [SEO と多言語ガイド](SEO.md) をご覧ください。
- 5 つの Cyber-GNOME テーマ、イベント連動付き 14 シーン WebGL2 背景エンジン（`scene` / `rotate` / `static` / `off`）、CLI は [背景エンジンガイド](BACKGROUNDS.md) で解説しています。
- ユーザー登録・RBAC ロール・モデレーション・通知は [アカウントとモデレーション](ACCOUNTS.md) を参照してください。
- 定期的な `.zip` バックアップ（`VACUUM INTO`）、`.md` エクスポート、更新手順は [概要](README.md) と `<ADMIN_PATH>/settings` にあります。
- 変更のコントリビュート前には `make scripts-check` と `make ci` を実行してください。

## ユーザー登録と RBAC の有効化

`/setup` または `<ADMIN_PATH>/modules` で `community` / `full` プリセットを選び、`<ADMIN_PATH>/users` で登録モードを `invite` または `open` にして招待コードを発行し `/register` で登録できます。

```bash
# Example invite-enabled boot via environment variables
SIMPLECMS_PRESET=community ./simplecms
```
