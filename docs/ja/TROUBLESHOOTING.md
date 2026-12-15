[English](../en/TROUBLESHOOTING.md) | [Русский](../ru/TROUBLESHOOTING.md) | [Français](../fr/TROUBLESHOOTING.md) | [Español](../es/TROUBLESHOOTING.md) | [Deutsch](../de/TROUBLESHOOTING.md) | [Українська](../uk/TROUBLESHOOTING.md) | [日本語](../ja/TROUBLESHOOTING.md)

# トラブルシューティングガイド

セットアップ・Docker・Cloudflare・UI・SEO・ローカル CI チェックに関する一般的な問題の切り分けと解決手順です。

## 1. セットアップウィザードと認証

- **`/setup` やログインで Invalid CSRF token (`403`)：** `SIMPLECMS_SECURE_COOKIES=true` のまま `http://` でアクセスしています。ブラウザは非 HTTPS で `Secure` Cookie を送信しません。ローカル HTTP 検証では `SIMPLECMS_SECURE_COOKIES=false` にするか、Caddy/Cloudflare 経由の HTTPS を利用してください。
- **`/setup` が `404` を返す：** すでにセットアップ完了済み（`settings.is_installed = "true"`）です。設定変更は `<ADMIN_PATH>/settings` から行います。
- **Cloudflare Turnstile によるロックアウト：** Cloudflare 到達不能やキー誤設定時は、ローカル SQLite に対して直接 Turnstile を無効化できます：

```bash
docker compose exec simplecms /usr/local/bin/simplecms turnstile disable
# Or with local binary:
./simplecms turnstile disable
```

## 2. Docker と Origin Lock

- **`:80` / `:443` / `:8080` に UFW ルールが効かない：** Docker は UFW の `INPUT` より手前に `NAT`/`FORWARD` ルールを挿入します。`--profile tunnel`（公開ポート 0）またはクラウド FW + `DOCKER-USER` を使用してください（[Origin IP の秘匿](HIDE-ORIGIN-IP.md) 参照）。
- **Cloudflare 管理画面に `SIMPLECMS_SECRET` 未設定警告が出る：** AES-256-GCM 暗号化と一貫した `X-Origin-Auth` のため、`.env` に 16 文字以上のランダム文字列を設定してください。
- **Docker 内での SQLite / メディア書き込み権限エラー：** コンテナは非 root ユーザー・読み取り専用ルートと `/data` ボリューム（`simplecms_data`）で動作します。独自バインドマウント時はコンテナ UID への書き込み権限を確認してください。

## 3. Cloudflare HTTP 5xx とプロキシ

- **リダイレクトループ (`ERR_TOO_MANY_REDIRECTS`)：** Caddy が HTTP->HTTPS リダイレクトを行う状態で Cloudflare SSL/TLS が `Flexible` になっています。`Full (strict)` に切り替えてください。
- **HTTP `521` または `522`：** FW または `DOCKER-USER` が `:443` への Cloudflare 帯域を遮断しているか、`deploy/cloudflare-ips.caddy` が古い状態です。`./scripts/update-cf-ips.sh` を実行し `docker compose ps` を確認してください。
- **HTTP `525` または `526`：** `Full (strict)` で `./certs/origin.pem` と `./certs/origin.key` が欠落または無効です。
- **`VISIBLE_IP` に `127.0.0.1` や `172.18.x.x` が表示される：** `Caddyfile.cloudflare` が `SIMPLECMS_ORIGIN_AUTH_TOKEN` と一致する `header_up X-Origin-Auth` を送信しているか、Docker サブネットが `SIMPLECMS_TRUSTED_PROXIES` に含まれているか確認してください。

## 4. UI・生成背景・SSE

- **生成背景が `static` に切り替わる：** `prefers-reduced-motion: reduce`、`navigator.connection.saveData`、`hardwareConcurrency <= 2`、Canvas 2D エラー、またはフレーム時間 `24 ms` 超で自動フォールバックします。HUD（`[BG: GEN|STATIC|OFF]`）または CLI（`bg generative`）で切り替え可能です。
- **Cloudflare 経由で管理 SSE ストリームが約 100 秒ごとに切れる：** Cloudflare プロキシのアイドル制限（約 100 秒）によるもので、ブラウザの `EventSource` が自動再接続します。

- **コメントが承認待ちのまま／ゲスト投稿できない場合:** `comments_premod_first_n > 0` やゲスト投稿は `<ADMIN_PATH>/comments` で承認されるまで `pending` となり、ゲスト投稿には Turnstile キー設定が必須です。
- **通知メールが送信されない場合:** オリジン IP 保護のため `localhost` やプライベート IP の SMTP は拒否されます。外部公開 SMTP リレー（`SIMPLECMS_SMTP_HOST`）と `SIMPLECMS_SECRET` を設定してください。

## 5. SEO・リダイレクト・ローカル CI チェック

- **記事 URL 変更後にリダイレクトが追加された：** 公開済み記事の `slug` 変更時に検索評価維持のため `301` を自動登録します。`<ADMIN_PATH>/seo` -> リダイレクトから編集可能です。
- **`./scripts/check-docs.sh` や `./scripts/check-i18n.sh` が失敗する：** `.sh` ファイルは必ず LF（`\n`）改行で保存し、コミット前にローカル検証を実行してください：

```bash
make scripts-check
make ci
```
