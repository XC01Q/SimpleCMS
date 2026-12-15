[English](../../en/modules/notifications.md) | [Русский](../../ru/modules/notifications.md) | [Français](../../fr/modules/notifications.md) | [Español](../../es/modules/notifications.md) | [Deutsch](../../de/modules/notifications.md) | [Українська](../../uk/modules/notifications.md) | [日本語](../../ja/modules/notifications.md)

# `notifications` — アプリ内通知と外部 SMTP メール通知 (`notifications`)

リアルタイム SSE 通知バッジ、`/me/notifications` 受信トレイ、リアクション集約（ほか N 人）、保持上限管理、およびオリジン IP を漏らさない外部 SMTP 専用メール通知を提供します。

## 1. 機能概要

- `comment.created`、`reaction.added`、`post.published` およびモデレーション決定イベントを購読します。
- 未読の同一リアクションを多言語複数形対応（`notif.and_more`）で 1 件に集約し、ユーザーごとの保持上限（`notifications_max_per_user`）を適用します。
- `/me/notifications/sse` 経由で HUD 通知ベルをリアルタイム更新します。

## 2. 対象ユーザー

- オリジン IP を露出させずに投稿者・コメンター・購読者へリアルタイム通知を届けたいサイト向けです。

## 3. 有効化と無効化

- `community` と `full` プリセットに含まれます。`core` と `accounts` が必須です。

```bash
go test -cover ./internal/notifications/...
```

## 4. 設定

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `notifications_max_per_user` | `10..2000` | `200` | Max notifications retained per account |
| `notifications_email_enabled` | `true` / `false` | `false` | Allows opt-in email notifications when external SMTP is validated |

## 5. 環境変数

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_SMTP_HOST` | `""` | No | Must be a public external SMTP relay (`localhost`/private IPs blocked) |
| `SIMPLECMS_SMTP_PORT` | `587` | No | Relay TCP port |
| `SIMPLECMS_SMTP_USER` | `""` | No | Relay username |
| `SIMPLECMS_SMTP_PASS` | `""` | No | Relay secret/password |
| `SIMPLECMS_SMTP_FROM` | `""` | No | Sender address |

## 6. 権限

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| Authenticated session | Any active account | Manage own `/me/notifications` inbox and preferences (IDOR-isolated) |

## 7. ルーティング

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/me/notifications`, `/me/notifications/sse` | Authenticated user session (IDOR-scoped) | `404 Not Found` |
| `POST` | `/me/notifications/{id}/read`, `read-all`, `prefs` | Authenticated user session + CSRF + Rate limiter | `404 Not Found` |

## 8. プライバシーと IP 保護

- **VPS からの直接送信を禁止:** `ValidateRelayConfig` により `localhost` やプライベート IP の SMTP ホストは拒否されます。
- **内部リンク露出の防止:** 非公開ベース URL や秘匿 `SIMPLECMS_ADMIN_PATH` は通知メールから自動除外されます。

## 9. 主な利用シナリオ

- `reader` が記事にコメントすると `author` の HUD 通知ベルが SSE で即時加算され、`/me/notifications` で確認・既読化できます。

## 10. トラブルシューティング

- **メールが送信されない場合:** `SIMPLECMS_SMTP_HOST` が外部パブリックリレーを指定しており、`SIMPLECMS_SECRET` が設定されているか確認してください。

## 11. 無効化・削除時のデータ保持

- 無効化すると HUD ベルとリスナーが停止し、`/me/notifications*` は `404` を返しますが、通知履歴と設定テーブルは保持されます。

## 12. 関連モジュール

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`reactions`](reactions.md) | [`moderation`](moderation.md)
- [`EVENTS.md`](../EVENTS.md) | [`TROUBLESHOOTING.md`](../TROUBLESHOOTING.md)
