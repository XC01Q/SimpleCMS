[English](../../en/modules/comments.md) | [Русский](../../ru/modules/comments.md) | [Français](../../fr/modules/comments.md) | [Español](../../es/modules/comments.md) | [Deutsch](../../de/modules/comments.md) | [Українська](../../uk/modules/comments.md) | [日本語](../../ja/modules/comments.md)

# `comments` — ネストコメントとスパム対策 (`comments`)

厳格なインライン Markdown サニタイズ、事前承認、編集ウィンドウ、ライブ SSE 更新、スパム対策、通報機能を備えた記事・プロジェクト向けスレッドコメントを提供します。

## 1. 機能概要

- HTMX ページネーション、並び替え、`comments_max_depth`（既定 3）、および `/comments/sse` リアルタイム更新に対応したスレッドコメントを提供します。
- Goldmark + Bluemonday で画像や生 HTML を除去し、リンクには `rel="nofollow ugc noopener"` を付与します。
- EventBus 経由で `comment.created` を発行し、通報を `moderation` または `comment_reports` に保存します。

## 2. 対象ユーザー

- 登録ユーザーや認証済み投稿者、Turnstile 保護されたゲスト向けにスパム耐性のある議論欄を求めるサイト。

## 3. 有効化と無効化

- `community` と `full` プリセットに含まれます。`core`、`rbac`、`accounts` が必須です。

```bash
go test -cover ./internal/comments/...
```

## 4. 設定

| Key | Values | Default | Notes |
| :--- | :--- | :--- | :--- |
| `comments_policy` | `all_registered` / `verified_only` / `disabled` | `all_registered` | Global policy |
| `comments_max_depth` | `1..6` | `3` | Reply nesting depth |
| `comments_edit_window_min` | `0..1440` | `15` | Author edit timeout (min) |
| `comments_max_length` | `50..10000` | `2000` | Max comment characters |
| `comments_premod_first_n` | `0..50` | `1` | Premoderate first N user comments |
| `comments_autohide_reports` | `0..100` | `3` | Auto-hide threshold |
| `comments_min_account_age_links_hours` | `0..720` | `24` | Min account age for links |
| `comments_guest_enabled` | `true` / `false` | `false` | Guest commenting (+Turnstile + pending) |
| `comments_max_links` | `0..20` | `2` | Links limit per comment |
| `comments_stop_words` | Comma-separated | `""` | Blocked substrings |

## 5. 環境変数

| Variable | Default | Required | Notes |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | No | `community` or `full` activates `comments` |

## 6. 権限

| Permission | Roles | Scope |
| :--- | :--- | :--- |
| `comment.moderate` | `admin`, `moderator` | Access `/_sysadmin/comments`, approve/hide/delete comments, resolve local reports |

## 7. ルーティング

| Method | Path | Protection | Disabled |
| :--- | :--- | :--- | :--- |
| `GET` | `/comments`, `/comments/sse` | Public (`target_type`, `target_id`) | `404 Not Found` |
| `POST` | `/comments` | Rate limiter + CSRF + Auth or Guest Turnstile | `404 Not Found` |
| `POST` | `/comments/{id}/edit`, `delete`, `report` | Auth + CSRF + IDOR ownership check | `404 Not Found` |
| `GET/POST` | `/_sysadmin/comments*` | Admin Auth + CSRF + `comment.moderate` / `core.settings` | `404 Not Found` |
| `GET` | `/_sysadmin/comments/export.json` | Admin Auth + `analytics.read` | `404 Not Found` |

## 8. プライバシーと IP 保護

- 生の訪問者 IP は保存されません。レート制限および重複検出にはソルト付きハッシュのみを使用します。
- 正規 URL（canonical）にはコメントの並び替えパラメータを含めず、`Comment` JSON-LD は出力しません。

## 9. 主な利用シナリオ

- 登録ユーザーがコメントを投稿し、`comments_premod_first_n > 0` の場合は承認待ち（pending）となり、`/_sysadmin/comments` で承認されます。

## 10. トラブルシューティング

- **ゲストコメントが拒否される場合:** `comments_guest_enabled = true` と有効な Turnstile キーが設定されているか確認してください。
- **編集時に 404 が返る場合:** `comments_edit_window_min` を過ぎているか、作成者以外のアカウントです。

## 11. 無効化・削除時のデータ保持

- 無効化すると `/comments*` はすべて `404` を返しますが、SQLite の `comments` 関連テーブルは保持されます。

## 12. 関連モジュール

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`moderation`](moderation.md) | [`notifications`](notifications.md)
- [`ACCOUNTS.md`](../ACCOUNTS.md) | [`EVENTS.md`](../EVENTS.md)
