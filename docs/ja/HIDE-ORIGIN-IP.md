[English](../en/HIDE-ORIGIN-IP.md) | [Русский](../ru/HIDE-ORIGIN-IP.md) | [Français](../fr/HIDE-ORIGIN-IP.md) | [Español](../es/HIDE-ORIGIN-IP.md) | [Deutsch](../de/HIDE-ORIGIN-IP.md) | [Українська](../uk/HIDE-ORIGIN-IP.md) | [日本語](../ja/HIDE-ORIGIN-IP.md)

# Origin IP の秘匿と OPSEC ガイド

Cloudflare の背後にオリジンサーバーの実際の IP を隠し、HTTP・DNS・TLS・リポジトリ上の指紋（フィンガープリント）を最小化するための実践ガイドです。

## 1. 脅威モデル：Origin IP が漏洩する経路

Cloudflare を導入していても、自動スキャナーは次の 6 つの経路から VPS の IP を特定します：

1. **インターネット全体の IPv4 スキャン（Shodan / Censys / ZMap）：** ボットが `:80`・`:443`・`:8080` を総当たりし、タイトル・ファビコン・TLS 証明書・`/api/health` を照合します。
2. **Certificate Transparency ログ（crt.sh）：** VPS から直接 Let's Encrypt 公開証明書を一度でも発行すると、追記専用の CT ログにドメインと IP が永久結合されます。
3. **過去の DNS 履歴（SecurityTrails / ViewDNS）：** Cloudflare 前に一度でもプロキシなし `A`/`AAAA` を公開するとアーカイブに永久記録されます。
4. **メールおよびサブドメイン：** `MX`、`SPF`（`ip4:...`）、グレークラウドのサブドメイン（`mail.`、`direct.`、`dev.`）は直接ホストを露出させます。
5. **HTTP レスポンス指紋：** `Server`、`X-Powered-By`、`<meta name="generator">`、予測可能な `/_sysadmin`、特徴的な `401`/`403` 画面、冗長なヘルスエンドポイント。
6. **サーバーからの外向き通信：** 外部 Construct ヘルスチェック、IndexNow ping、API 呼び出しはサーバー IP から送信されます。

## 2. 初回起動の順序とチェックリスト

DNS 履歴・CT ログ・メールヘッダーに一度でも IP が残ると、清潔に戻す方法は新しい IP/VPS への移行しかありません。以下の順序を厳守してください：

- [ ] **1.** 対象ドメインと紐づいた履歴のない新しい VPS（クリーンな IP）を用意する。
- [ ] **2.** プロキシなしレコードを一切作らずにドメインの NS を Cloudflare へ移行する。
- [ ] **3.** プロバイダのクラウド FW とホストの `DOCKER-USER` を設定する：
  - **Tunnel モード：** 内向き `80`、`443`、`8080` を完全閉鎖（SSH は鍵認証または VPN/Tailscale のみに限定）。
  - **Proxy モード：** `8080` を遮断し、`80`/`443` は Cloudflare の `ips-v4` / `ips-v6` のみ許可。
- [ ] **4.** 強固な `SIMPLECMS_SECRET` とランダムな `SIMPLECMS_ADMIN_PATH`（例：`/_k9m2p7-console`）を設定し、`tunnel` または `proxy`（`Caddyfile.cloudflare` + `X-Origin-Auth` + Origin CA）を有効化する。
- [ ] **5.** SimpleCMS を起動して直ちに `/setup` を完了する（完了後 `/setup` は恒久的に `404` を返します）。
- [ ] **6.** 別の外部ホストから `scripts/check-origin.sh` で漏洩がないか検査する。

```bash
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

## 3. ファイアウォール：クラウド FW・DOCKER-USER・UFW の注意点

> **UFW に関する重要警告：** Docker は `iptables`/`nftables` に `NAT`・`FORWARD` チェーン（`DOCKER`、`PREROUTING`）を直接書き込み、**UFW が管理する `INPUT` チェーンをバイパスします**。Compose で公開されたポートは `ufw deny 443` が有効でもインターネットから到達可能になります。

必ず 2 層で防御してください：

1. **ホスティング事業者のクラウド FW：** VM インターフェース到達前に不要パケットを遮断（`tunnel` 時は SSH のみ、`proxy` 時は Cloudflare IPv4/IPv6 + SSH のみ許可）。
2. **`DOCKER-USER` iptables チェーン（`proxy` モード向け）：**

```bash
iptables -F DOCKER-USER
iptables -A DOCKER-USER -m conntrack --ctstate ESTABLISHED,RELATED -j RETURN
iptables -A DOCKER-USER -i lo -j RETURN
for cidr in $(curl -fsSL https://www.cloudflare.com/ips-v4); do
  iptables -A DOCKER-USER -p tcp --dport 443 -s "$cidr" -j RETURN
done
iptables -A DOCKER-USER -i eth0 -j DROP
```

`eth0` を実際の外部 NIC（`ens3` 等）に置き換え、IPv6 用に `ip6tables` も同様に設定してください。待ち受けソケットとコンテナを確認します：

```bash
ss -tulpn | grep -E ':(80|443|8080)\b'
docker compose --profile tunnel ps
```

## 4. IP 漏洩発生時の復旧手順

現在の IP がすでに DNS アーカイブ・crt.sh・Shodan に記録されている場合：

1. 新しい IPv4/IPv6 を持つ新規 VPS を作成します。
2. `<ADMIN_PATH>/settings` から完全 `.zip` バックアップをエクスポートします（または Docker ボリューム `simplecms_data` をコピー）。
3. DNS や Tunnel エンドポイントを切り替える**前**に、新 VPS 上で FW・Tunnel/Origin Lock・Origin CA 証明書を固めます。
4. 旧 VPS を破棄するか IP アドレスを変更します。

## 5. 漏洩経路と対策一覧

| 漏洩経路 | 仕組み | SimpleCMS / インフラでの対策 |
| :--- | :--- | :--- |
| **IP 指定の直接 HTTP/HTTPS スキャン** | `:80`, `:443`, `:8080` への直接アクセス | `OriginLockMiddleware` の `Hijack+Close`、Caddy の `@cf_only` + `abort`、クラウド FW / `tunnel`。 |
| **偽造 `CF-Ray` ヘッダー** | 非信頼ピアによる `CF-Ray` 送信 | Caddy が受信 `X-Origin-Auth` を除去し HKDF トークンを注入、`subtle.ConstantTimeCompare` で検証。 |
| **`MX` / `SPF` / メールヘッダー** | 同居 SMTP や SPF 内 `ip4:` | Web VPS で SMTP を動かさず、Origin IP を DNS に載せない外部メールを利用。 |
| **グレークラウドのサブドメイン** | プロキシなしの `mail.`, `ftp.`, `dev.` | 露出レコードを削除するか Proxy / Tunnel 配下へ移動。 |
| **外向き通信（Ping / SSRF）** | ヘルスチェック、IndexNow、CF API | 中立な `Mozilla/5.0` UA、リダイレクト禁止、`SIMPLECMS_DISABLE_HEALTHCHECKS=true` で無効化可能。 |
| **SSH / ホスター管理パネル** | 開放された `22`, `8000`, `9090` | SSH を VPN/Tailscale 配下または非標準ポートへ移動し、不要な管理パネルを無効化。 |

## 6. サイトのフィンガープリント低減

SimpleCMS は識別痕跡を自動的に削減します。残りは運用側で調整してください：

- **SimpleCMS の自動対策：** `Server`・`X-Powered-By` 除去、`<meta name="generator">` 既定無効化、`/api/health` をループバック限定（`{"status":"ok"}`）、`/metrics`（有効トークンなし）・インストール済み `/setup`・変更時旧 `/_sysadmin` に対し均一な `404` 応答、未知ユーザーへのダミー Argon2id 検証。
- **運用側の対策：** 既定のファビコン・デザインを差し替え、`SIMPLECMS_ADMIN_PATH` をランダム化し、同一コピーの複数サーバー配置を避ける。

## 7. リポジトリと CI の匿名性

自身のフォークや自動デプロイリポジトリを運用する場合：

```bash
git config user.name "YourHandle"
git config user.email "ID+YourHandle@users.noreply.github.com"
gitleaks detect --source . --verbose --redact --config .gitleaks.toml
```

[`.gitignore`](../../.gitignore) により `.env`・`*.db`・`certs/`・`*.pem`・`*.key` が追跡対象外であることを維持してください。CI では [`.gitleaks.toml`](../../.gitleaks.toml) の検査が自動実行されます。

## 8. check-origin.sh による定期監査

ファイアウォール・Compose・Caddy を変更するたびに、**外部マシン**（別 VPS や VPN 経由）から [`scripts/check-origin.sh`](../../scripts/check-origin.sh) を実行してください：

```bash
./scripts/check-origin.sh --ip=203.0.113.10 --domain=example.com
```

終了コード `0`（全項目 `[OK]`）であれば直接ポート、偽装 `CF-*` ヘッダー、DNS のいずれからも IP は露出していません。`[LEAK]`（終了コード `1`）が出た場合は直ちに FW と Origin Lock を点検してください。

## 9. 運用上の現実的な限界

Origin 秘匿はパブリックスキャナーや第三者による特定を防ぐものであり、基盤事業者に対して完全な不可視性を保証するものではありません：

1. **ホスティング事業者とデータセンター：** 契約者情報・物理 IP 割り当て・暗号化トラフィック量を常に把握できます。
2. **Cloudflare エッジ：** あなたの Origin IP（DNS 先または Tunnel 接続元）を認識し、エッジノード上で TLS を終端します。
3. **通信タイミングとトラフィック相関：** バックボーン監視者は大きなアップロードや公開・SSE ストリームの時刻と通信量を相関分析できます。
4. **法的手続き：** 事業者または Cloudflare に対する適法な情報開示請求は各社の規定に従い処理されます。
