[English](../en/CLOUDFLARE.md) | [Русский](../ru/CLOUDFLARE.md) | [Français](../fr/CLOUDFLARE.md) | [Español](../es/CLOUDFLARE.md) | [Deutsch](../de/CLOUDFLARE.md) | [Українська](../uk/CLOUDFLARE.md) | [日本語](../ja/CLOUDFLARE.md)

# Cloudflare 連携ガイド

**SimpleCMS** を Cloudflare へ接続する手順ガイドです。モード選択、ドメイン準備、トンネル (Tunnel) とプロキシ (Proxy)、Origin Lock（`X-Origin-Auth`）、API 自動設定、Turnstile、WAF、キャッシュパージ、実 IP 確認、障害診断を網羅します。

## 1. モード比較

| 項目 | `tunnel`（Cloudflare Tunnel） | `proxy`（Caddy + Origin Lock） | `off`（Direct Caddy） |
| :--- | :--- | :--- | :--- |
| **サーバー側の内向き開放ポート** | **0（すべて閉鎖）** | `80`, `443` | `80`, `443` |
| **Origin IP の保護** | 最大（外向き接続のみ） | 高（FW で CF CIDR のみ許可） | なし（DNS に公開） |
| **Origin 側の TLS** | 不要 | Cloudflare Origin CA 証明書（`/certs`） | Caddy による Let's Encrypt |
| **運用難易度** | 低（トンネルトークン 1 つ） | 中（Origin CA + `update-cf-ips.sh`） | 最小 |
| **Cloudflare 無料プロキシの制限** | 無通信 SSE 約 100 秒で切断、上限 約 100 MB | 同上（SSE 約 100 秒、送信 約 100 MB） | プロキシ制限なし |

> **SSE とアップロードに関する注意：** Cloudflare が約 100 秒のアイドル後に SSE ストリームを切断しても、SimpleCMS フロントエンドの `EventSource` は自動的に再接続します。管理画面からのメディアアップロード上限も 100 MB より十分低く制限されています。

## 2. ドメイン準備と取り消せない手順

> **重要：** 新しい VPS の IP を指す DNS `A`/`AAAA` レコードを作成する**前**に、必ずドメインのネームサーバーを Cloudflare へ移行してください。DNS 履歴および Certificate Transparency ログは永久に公開記録へ残ります。詳細は [Origin IP の秘匿と OPSEC](HIDE-ORIGIN-IP.md) をご覧ください。

Cloudflare プロキシまたは Tunnel 有効化前に絶対行ってはいけない事項：

1. グレークラウド（DNS のみ）で実サーバー IP 向けレコードを作成しない。
2. 対象ドメイン向けに VPS の IP から直接 Let's Encrypt HTTP-01 公開証明書を発行しない。
3. ウェブサーバー IP を露呈する `MX`、`SPF`、`mail.` レコードを追加しない。

## 3. 選択肢 1 Cloudflare Tunnel

Tunnel モードではホスト側に内向き Web ポートを一切開きません（`docker-compose.yml` は `--profile tunnel` 配下で `cloudflared` のみを起動し `caddy` を停止したままにします）。

1. **Cloudflare Zero Trust -> Networks -> Tunnels -> Create a tunnel** で **Cloudflared** を選び、ノード名を付けてトークンをコピーします。
2. **Public Hostname** にドメイン `example.com`、Service Type `HTTP`、URL `simplecms:8080` を設定します。
3. `.env` に以下を追記します：

```env
SIMPLECMS_BASE_URL=https://example.com
SIMPLECMS_SECURE_COOKIES=true
SIMPLECMS_CF_MODE=tunnel
SIMPLECMS_CF_ORIGIN_LOCK=true
CLOUDFLARE_TUNNEL_TOKEN=<your-tunnel-token>
```

4. `tunnel` プロファイルを起動し、ホストポートが公開されていないことを確認します：

```bash
docker compose --profile tunnel up --build -d
docker compose --profile tunnel ps
```

5. トンネルトークンを紛失・更新した場合は Zero Trust 側で再発行し、`.env` 更新後に `cloudflared` を再作成します：

```bash
docker compose --profile tunnel up -d --force-recreate cloudflared
```

## 4. 選択肢 2 Cloudflare Proxy と Origin Lock

Proxy モードは `Caddyfile.cloudflare` を介して Cloudflare IP 帯域からの `80`/`443` 通信のみを受理し、クライアント側の `X-Origin-Auth` ヘッダーを除去したうえで、SimpleCMS が定数時間で検証する HKDF 導出トークン `SIMPLECMS_ORIGIN_AUTH_TOKEN` を付与します。

1. **Cloudflare DNS** で `example.com` に対しプロキシ有効（オレンジクラウド）の `A`/`AAAA`/`CNAME` を作成します。
2. **SSL/TLS -> Overview** を **Full (strict)** にし、**Edge Certificates** で **Always Use HTTPS** と **Minimum TLS Version: TLS 1.2** を有効化します。
3. **SSL/TLS -> Origin Server -> Create Certificate** から証明書を発行し、`./certs/origin.pem` と `./certs/origin.key` に保存します（`certs/` は `.gitignore` 対象）。
4. 16 文字以上の `SIMPLECMS_SECRET` から `SIMPLECMS_ORIGIN_AUTH_TOKEN` を生成します：

```bash
docker compose build simplecms
ORIGIN_TOK=$(docker compose run --rm --no-deps -T simplecms origin-auth-token)
```

5. `.env` に設定します：

```env
SIMPLECMS_CF_MODE=proxy
SIMPLECMS_CF_ORIGIN_LOCK=true
SIMPLECMS_ORIGIN_AUTH_TOKEN=<ORIGIN_TOK>
SIMPLECMS_SECURE_COOKIES=true
CADDYFILE=./Caddyfile.cloudflare
SIMPLECMS_DOMAIN=example.com
SIMPLECMS_BASE_URL=https://example.com
```

6. [deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy) を更新して `caddy` プロファイルを起動します：

```bash
./scripts/update-cf-ips.sh
docker compose --profile caddy up -d
```

7. 新規 Cloudflare CIDR を無停止反映できるよう `./scripts/update-cf-ips.sh` を cron へ登録してください。アプリ本体も 24 時間ごとにインメモリ範囲を更新します。

## 5. API トークンと管理画面自動設定

`<SIMPLECMS_ADMIN_PATH>/cloudflare` を開くと、トークン検証、IP 漏洩警告の確認、読み取り専用の **Plan**、パスワード再認証を伴う **Apply** を実行できます。

必要な Cloudflare API トークン最小権限：

- `Zone -> Zone -> Read`
- `Zone -> DNS -> Edit`
- `Zone -> Zone Settings -> Edit`（SSL/TLS、Always Use HTTPS、最小 TLS、任意で HSTS）
- `Zone -> SSL and Certificates -> Edit`（Origin CA 証明書生成）
- `Zone -> Firewall Services -> Edit`（管理画面用 WAF ルール作成）
- `Zone -> Cache Purge -> Purge`（SEO パネルからのキャッシュ削除）
- `Account -> Cloudflare Tunnel -> Edit`（自動 Tunnel 作成）
- `Account -> Turnstile -> Edit`（自動 Turnstile ウィジェット作成）

セキュリティ仕様：

- API トークンは `SIMPLECMS_SECRET` から HKDF 導出した AES-256-GCM で暗号化保存され、保存および **Apply** 実行時に管理者パスワード確認が必要です。
- **Plan** は変更リクエストを一切送信せず、不足権限を一覧表示します。
- **Disconnect** はローカル暗号化データを消去するだけで Cloudflare 側の設定は削除しません（トークン失効は Cloudflare Dashboard 側で行ってください）。

## 6. Turnstile と緊急復旧コマンド

Turnstile の設定は `<ADMIN_PATH>/cloudflare` または DB より優先される環境変数 `SIMPLECMS_TURNSTILE_SITEKEY` / `SIMPLECMS_TURNSTILE_SECRET` で制御します。

- 保護モード：`off`、`login`、`login+cli+setup`。
- ウィジェット形式：`managed`、`non-interactive`、`invisible`（外観は `data-theme` に連動）。
- ログイン保護は **fail-closed** 動作です。万一ロックアウトされた場合や Cloudflare 障害時はローカルの SQLite から直接無効化できます：

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Local binary:
./simplecms turnstile disable
```

## 7. WAF・レート制限・キャッシュルール

1. **WAF カスタムルール：** `URI Path starts with <あなたのSIMPLECMS_ADMIN_PATH>` に一致 -> **Managed Challenge** または IP 許可リストによる **Block**。
2. **Rate Limiting Rule：** `POST <ADMIN_PATH>/login` と `POST /api/cli` を IP あたり毎分 10 リクエストなどに制限。
3. **Cache Rules：** `/static/*`・`/media/*`・`/og/*` をキャッシュ（Edge TTL 1 ヶ月）、`<ADMIN_PATH>*`・`/api/*`・`/setup*` は **Bypass Cache**。
4. **キャッシュパージ：** `Cache Purge` 権限付きトークンと `cf_zone_id` が接続されている場合、公開時の自動パージに加え `<ADMIN_PATH>/seo` から手動パージが可能です。

## 8. 実 IP・解析・Prometheus の確認

`<ADMIN_PATH>/cloudflare` の `1. CLOUDFLARE_STATUS` に以下が表示されます：

- `VISIBLE_IP`：`CF-Connecting-IP` 由来のクライアント IP（`proxy` / `tunnel` モードでは `X-Forwarded-For` を無視します）。
- `CF_RAY` と `CF_COUNTRY`：エッジ拠点および国コード。
- `CF_IP_RANGES`：読み込み済み CIDR 数と更新時刻。

Prometheus `GET /metrics` は `SIMPLECMS_METRICS_TOKEN` 設定時のみ有効となり、正しい `Authorization: Bearer` なしでは通常の `404` を返します。

## 9. 主な Cloudflare エラー対処表

| 症状 / ステータス | 主な原因 | 対処法 |
| :--- | :--- | :--- |
| **HTTP 521 (Web server is down)** | SimpleCMS/Caddy 停止、`:443` 閉鎖、または `DOCKER-USER` 遮断 | `docker compose ps`、FW、[deploy/cloudflare-ips.caddy](../../deploy/cloudflare-ips.caddy) を確認。 |
| **HTTP 522 (Connection timed out)** | クラウド FW が `:443` への Cloudflare 通信を破棄 | TCP `443` で CF IPv4/IPv6 を許可するか `--profile tunnel` へ移行。 |
| **HTTP 525 / 526 (SSL エラー)** | `Full (strict)` 下で `./certs/origin.pem` が不在または期限切れ | Origin CA 証明書・秘密鍵と `Full (strict)` 設定を確認。 |
| **HTTP 1020 / Access Denied** | Cloudflare WAF または Zero Trust ルールが遮断 | Cloudflare Dashboard の **Security -> Events** を確認。 |
| **リダイレクトループ (`ERR_TOO_MANY_REDIRECTS`)** | SSL が `Flexible` のまま Caddy が HTTPS へ転送 | Cloudflare SSL/TLS を `Full (strict)` へ変更。 |
| **`VISIBLE_IP` が `172.18.x.x` や `127.0.0.1` になる** | `X-Origin-Auth` 不一致、または Docker ブリッジが `SIMPLECMS_TRUSTED_PROXIES` 外 | `SIMPLECMS_ORIGIN_AUTH_TOKEN` と `SIMPLECMS_TRUSTED_PROXIES` を確認。 |
| **SSE ログが約 100 秒ごとに切れる** | Cloudflare プロキシのアイドルストリーム上限（約 100 秒） | 正常動作であり、フロントエンドの `EventSource` が自動再接続します。 |
