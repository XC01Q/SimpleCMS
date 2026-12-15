[English](../../en/modules/accounts.md) | [Русский](../../ru/modules/accounts.md) | [Français](../../fr/modules/accounts.md) | [Español](../../es/modules/accounts.md) | [Deutsch](../../de/modules/accounts.md) | [Українська](../../uk/modules/accounts.md) | [日本語](../../ja/modules/accounts.md)

# `accounts` — アカウント・個人ポータル (`accounts`)

切替可能な登録モード（`closed` / `invite` / `open`）、管理者と分離されたセッション（`simplecms_user_session`）、`/me` ポータル、使い捨て回復コード、JSON エクスポートとアカウント削除を提供します。

## 1. モジュールの役割

- 切替可能な登録モード（`closed` / `invite` / `open`）、管理者と分離されたセッション（`simplecms_user_session`）、`/me` ポータル、使い捨て回復コード、JSON エクスポートとアカウント削除を提供します。
- 既存管理者を損なわず `users` を拡張し、Floyd-Steinberg ディザ付きアバター、二重レート制限・指数バックオフ、Turnstile、テンプレートスロット（`me.dashboard` / `profile.content`）を統合します。

## 2. 対象ユーザー

- コミュニティ運用、複数執筆者によるブログ、招待制ノード向けです。

## 3. 有効化と無効化

- `community` と `full` プリセットで有効化されます（依存: `core`、`rbac`）。

```bash
go test -v ./internal/accounts/...
```

## 4. 設定項目

| Key | Allowed Values | Default | Description |
| :--- | :--- | :--- | :--- |
| `registration_mode` | `closed`, `invite`, `open` | `closed` | Public sign-up mode |
| `smtp_enabled` | `true` / `false` | `false` | Enables outbound email via external SMTP relay |
| `smtp_host` | External hostname | `""` | External SMTP relay host (loopback/private blocked) |
| `smtp_port` | `1..65535` | `587` | External SMTP relay TCP port |
| `smtp_user` | String | `""` | External SMTP authentication username |
| `smtp_pass_enc` | Vault encrypted string | `""` | External SMTP password encrypted with `SIMPLECMS_SECRET` |
| `smtp_from` | Email address | `""` | Sender envelope `From` header |

## 5. 環境変数

| Variable | Default | Required | Description |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | External SMTP relay host |
| `SIMPLECMS_SMTP_PORT` | `587` | No | External SMTP relay port |
| `SIMPLECMS_SMTP_USER` | `""` | No | External SMTP username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | External SMTP password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address for relay delivery |

## 6. 権限一覧

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `user.manage` | `admin` | Manage user statuses, registration mode, invites, and SMTP relay settings |

## 7. ルート一覧

| Method | Path | Auth / Permission | Behavior When Disabled |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/login`, `/register`, `/recover` | Public (`noindex`, CSRF, rate-limited) | Plain `404 Not Found` |
| `GET/POST` | `/me`, `/me/*` | User session (`simplecms_user_session`) + CSRF | Plain `404 Not Found` |
| `GET` | `/u/{username}` | Public (only when `public_profile=true`) | Plain `404 Not Found` |
| `GET/POST` | `/_sysadmin/users`, `/_sysadmin/invites/*` | Admin + CSRF + `user.manage` | Plain `404 Not Found` |

## 8. プライバシーと IP の扱い

- `simplecms_user_session`（`SameSite=Lax`）は秘匿された `<ADMIN_PATH>` へのアクセス権を一切付与しません。
- 制限機構は日次ソルト SHA-256 ハッシュのみを扱い生 IP を保存せず、`last_seen_at` は時間単位に丸めます。
- 任意のメール保存には `SIMPLECMS_SECRET` 暗号化が必要で、SMTP は外部リレーのみ許可されます。

## 9. よくある利用シナリオ

1. `/setup` または `/_sysadmin/users` で `registration_mode = invite` に設定し招待コードを発行します。
2. `/register` から登録し、一度だけ表示される 8 個の回復コードを保存した上で `/me` を利用します。

## 10. トラブルシューティング

- **招待コードエラー：** 招待コードは 1 回限りかつ有効期限付きです。
- **SMTP 拒否：** Origin IP 漏洩防止のためローカルホスト送信は遮断されます。

## 11. 無効化・削除時のデータ保護

`accounts` を無効化すると `/login`・`/register`・`/me`・`/_sysadmin/users` は一律 `404` を返し、SQLite データは保護されます。

## 12. 関連モジュール

- [`rbac`](rbac.md)
- [`moderation`](moderation.md)
- [`core`](core.md)
- [SECURITY.md](../SECURITY.md) | [ACCOUNTS.md](../ACCOUNTS.md) | [CONFIGURATION.md](../CONFIGURATION.md)
