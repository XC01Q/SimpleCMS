[English](../en/SECURITY.md) | [Русский](../ru/SECURITY.md) | [Français](../fr/SECURITY.md) | [Español](../es/SECURITY.md) | [Deutsch](../de/SECURITY.md) | [Українська](../uk/SECURITY.md) | [日本語](../ja/SECURITY.md)

# セキュリティモデル・セッション・RBAC・プライバシー

SimpleCMS は一般アカウントセッションと管理コンソールを完全に分離し、統合 RBAC 判定と Origin IP 秘匿を維持します。

## 1. 二重セッション分離と管理パスの非公開

- **管理者セッション (`simplecms_session`):** `HttpOnly`・`SameSite=Strict` で `<ADMIN_PATH>` のみに限定されます。
- **ユーザーセッション (`simplecms_user_session`):** `HttpOnly`・`SameSite=Lax` で独立した署名鍵を使い、`<ADMIN_PATH>` を開けません。
- **非漏洩保証：** `/login`・`/register`・`/recover`・`/me` は `SIMPLECMS_ADMIN_PATH` を一切出力しません。

## 2. RBAC 強制と自己ロックアウト防止

- 権限評価はすべて `rbac.Service.Can(...)` と `{{if can ...}}` を経由し、ロール名直書きバイパスは AST テストで禁止されています。
- 最後の有効な `role.manage` 権限を取り消す操作はブロックされます。

## 3. パスワード・レート制限・Vault・回復コード

- 10 文字以上＋頻出パスワード拒否リスト＋Argon2id ハッシュを採用しています。
- 日次ソルト SHA-256 IP ハッシュ＋アカウント別の二軸レート制限、指数バックオフ、Turnstile を備えます。
- 任意のメールは `SIMPLECMS_SECRET`（AES-256-GCM）で暗号化され、SMTP なしでも使い捨て回復コードで復旧できます。

## 4. 外部 SMTP OPSEC とデータポータビリティ

- メール送信は外部リレー限定（Origin IP 漏洩を防ぐためループバックやプライベートホストを拒否）。
- `/me/export` はパスワードハッシュや秘密値を含まない JSON を出力し、`/me/delete` は投稿保持・削除を選択してアカウントを消去します。

## 5. 脅威モデルと運用者の責任範囲

| 脅威 / 保護対象 | SimpleCMS が自動で防御する範囲 | 運用者側に残る責任 |
| :--- | :--- | :--- |
| 総当たり攻撃とアカウント乗っ取り | Argon2id、頻出パスワード拒否リスト、二軸レート制限、Turnstile fail-closed、署名付き `HttpOnly` Cookie | 10 文字以上の強固なパスワード、HTTPS、`SIMPLECMS_SECURE_COOKIES=true` の維持 |
| XSS / CSRF / SQLi / IDOR / オープンリダイレクト | SQLite パラメータ化クエリ、`bluemonday` 無害化、`script-src 'self'` CSP、CSRF 検証、RBAC `Can(...)` | 保護ミドルウェアを無効化せず、拡張モジュールも `CONTRIBUTING.md` 準拠で検証すること |
| Origin VPS の IP 露出 | `X-Origin-Auth` Origin Lock、公開ポート不要の Tunnel モード、バナー除去、生 IP 非保存、外部 SMTP 限定 | VPS 初回起動前に Cloudflare DNS へ移行し、`DOCKER-USER` で `:80/:443` を制限すること（[Hide Origin IP](HIDE-ORIGIN-IP.md)） |
| 秘密鍵漏洩とバックアップ | Vault 暗号化（`SIMPLECMS_SECRET`）、`/me/export` と SSE からの秘密値除外 | 強固な `SIMPLECMS_SECRET` 管理、オフサイトバックアップの暗号化、脆弱性の非公開報告（[SECURITY.md](../../SECURITY.md)） |

```bash
go test -v ./internal/rbac ./internal/accounts
go test -v ./internal/server -run TestAccountsRBACFullLifecycleE2E
```
