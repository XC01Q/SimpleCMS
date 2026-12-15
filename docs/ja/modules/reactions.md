[English](../../en/modules/reactions.md) | [Русский](../../ru/modules/reactions.md) | [Français](../../fr/modules/reactions.md) | [Español](../../es/modules/reactions.md) | [Deutsch](../../de/modules/reactions.md) | [Українська](../../uk/modules/reactions.md) | [日本語](../../ja/modules/reactions.md)

# `reactions` — リアクション・ブックマーク・購読 (`reactions`)

原子的なリアクション集計（`like`/`heart`/`fire` など）、`/me` のブックマーク保存、著者および記事への購読機能を提供します。

## 1. 機能概要

- ユーザーあたり 1 ターゲットにつき 1 リアクションをトランザクションで保証し、高速集計用カウンタを更新します。
- 登録ユーザーは `/me` にブックマークを保存したり、著者や記事を購読できます。
- 未ログイン訪問者には Cookie なしで閲覧専用カウンタを表示します。

## 2. 対象ユーザー

- 軽量な読者エンゲージメント、ブックマーク、著者フォロー機能が必要なノード向けです。

## 3. 有効化と無効化

- `community` と `full` プリセットに含まれます。`core` と `accounts` が必須です。

```bash
go test -cover ./internal/reactions/...
```

## 4. 設定

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `reactions_allowed_kinds` | CSV of kinds | `like,heart,fire,rocket,eyes` | Enabled reaction pills |
| `reactions_enable_dislike` | `true` / `false` | `false` | Adds optional `dislike` button |

## 5. 環境変数

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `reactions` |

## 6. 権限

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `core.admin` | `admin` | Access `/_sysadmin/reactions` and configure allowed reaction types |
| `analytics.read` | `admin` | Export `/_sysadmin/reactions/export.json` |

## 7. ルーティング

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `POST` | `/reactions/toggle`, `/bookmarks/toggle`, `/subscriptions/toggle` | User Auth + CSRF + Rate limiter | `404 Not Found` |
| `GET/POST` | `/_sysadmin/reactions*` | Admin Auth + CSRF | `404 Not Found` |

## 8. プライバシーと IP 保護

- ログイン済みユーザーの `user_id` のみを記録し、未ログイン訪問者の追跡は行いません。ボタンアニメーションは `prefers-reduced-motion: reduce` を尊重します。

## 9. 主な利用シナリオ

- 読者が HTMX リアクションボタンをクリックすると、`ToggleReaction` が原子的にカウンタを更新し、`reaction.added` イベントを発行します。

## 10. トラブルシューティング

- **未ログイン時に投票できない:** リアクション・ブックマーク・購読には `/login` セッションが必要です。

## 11. 無効化・削除時のデータ保持

- 無効化すると関連ルートは `404` になりますが、SQLite のリアクション・ブックマーク・購読データは保持されます。

## 12. 関連モジュール

- [`accounts`](accounts.md) | [`comments`](comments.md) | [`notifications`](notifications.md)
