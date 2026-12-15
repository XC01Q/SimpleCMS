[English](../en/ACCOUNTS.md) | [Русский](../ru/ACCOUNTS.md) | [Français](../fr/ACCOUNTS.md) | [Español](../es/ACCOUNTS.md) | [Deutsch](../de/ACCOUNTS.md) | [Українська](../uk/ACCOUNTS.md) | [日本語](../ja/ACCOUNTS.md)

# アカウント・投稿者・モデレーション運用ガイド

このガイドではユーザーロール（`reader`, `author`, `maintainer`, `moderator`, `admin`）、投稿者になる手順、およびモデレーターの審査手順を説明します。

## 1. ロールと権限境界

- **`reader`:** `/me` でプロフィールを管理し、`POST /reports` で通報できます（`<ADMIN_PATH>` へのアクセス権なし）。
- **`author`:** `post.submit` と `project.submit` を持ち、`/me` で下書き作成と審査提出ができます（直接公開不可）。
- **`maintainer`:** `*.publish_direct` を持つ信頼済み投稿者です。
- **`moderator`:** `moderation.review` を持ち `/_sysadmin/moderation` のみ利用可能で、ロール・設定・モジュール・ユーザー管理は `403 Forbidden` になります。

## 2. 投稿者になる方法

1. 管理者から `author` ロール付き招待コードを受け取るか、`registration_mode = open` 時に登録して権限付与を依頼します。
2. `/register` 完了後に一度だけ表示される 8 個のリカバリーコードを保存し、`/me` を開きます。
3. **新規記事**（`/me/posts/new`）または **新規プロジェクト**（`/me/projects/new`、`constructs` 有効時）を作成します。
4. Markdown ライブプレビューと簡易 SEO を確認し、**審査に提出** をクリックします。
5. `/me` でステータスとコメントを確認します。公開済みコンテンツを編集すると、承認されるまで公開版を維持したまま改訂版がキューに入ります。

```bash
# Assign author role via SQLite/UI or invite flow, then verify permissions
go test ./internal/rbac/...
```

## 3. 提出物を審査する方法

1. `<ADMIN_PATH>/login` に `moderator` または `admin` でサインインします。
2. 種別・状態・投稿者名で絞り込み、ショートカットキー（`j`/`k`, `a`, `c`, `r`, `?`）で効率よく確認します。
3. 自動チェックフラグと行差分（Diff）を確認します。
4. **承認して公開**、**修正を依頼**（コメント必須）、または **却下**（理由必須）を選択します。
5. **通報** タブから `hide` / `delete` / `warn` / `mute` / `ban` を適用し、必要に応じてスナップショットから取り消せます。

## 4. 関連ドキュメント

- [モジュール `moderation`](modules/moderation.md) | [モジュール `accounts`](modules/accounts.md) | [モジュール `rbac`](modules/rbac.md) | [`comments`](modules/comments.md) | [`reactions`](modules/reactions.md) | [`notifications`](modules/notifications.md)
- [セキュリティモデル](SECURITY.md) | [設定リファレンス](CONFIGURATION.md)
