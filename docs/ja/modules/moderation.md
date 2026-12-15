[English](../../en/modules/moderation.md) | [Русский](../../ru/modules/moderation.md) | [Français](../../fr/modules/moderation.md) | [Español](../../es/modules/moderation.md) | [Deutsch](../../de/modules/moderation.md) | [Українська](../../uk/modules/moderation.md) | [日本語](../../ja/modules/moderation.md)

# `moderation` — コンテンツモデレーションと審査キュー (`moderation`)

公開前審査ワークフロー（`draft -> pending -> changes_requested | rejected | published`）、`/me` 投稿者ワークスペース、自動事前チェック、コンテンツ通報、取り消し可能なモデレーション操作、および自動信頼昇格を提供します。

## 1. モジュールの機能

- 既存の `blog` / `minimal` データベースを破壊せずに `posts` と `constructs` を拡張します。
- `/me/posts/*` および `/me/projects/*` にライブ HTMX プレビュー付きエディタを提供し、権限なしの直接公開を防止します。
- 公開済み記事の編集は `moderation_submissions` に保留リビジョンとして保存し、承認まで公開版を維持します。

## 2. 対象ユーザー

- 登録ユーザー（`author`）が記事やプロジェクトを提出し、`moderator` / `admin` が審査するコミュニティノード。

## 3. 有効化と無効化

- `community` および `full` プリセットに含まれます（`core`, `rbac`, `accounts`, `datalogs` に依存）。

```bash
go test -cover ./internal/moderation/...
```

## 4. 設定項目

| キー | 許可値 | デフォルト | 説明 |
| :--- | :--- | :--- | :--- |
| `mod_auto_trust_enabled` | `true` / `false` | `false` | 承認しきい値達成後に自動で `maintainer` へ昇格 |
| `mod_auto_trust_threshold` | `1..1000` | `5` | 自動信頼昇格に必要な承認済み提出数 |
| `mod_max_links` | `0..500` | `10` | `too_many_links` フラグまでのリンク数上限 |
| `mod_stop_words` | カンマ区切り | `""` | 自動チェック対象の NG ワード一覧 |
| `mod_show_verified_badge` | `true` / `false` | `true` | 公開ページにモデレーター承認バッジを表示 |
| `mod_max_image_kb` | `64..10240` | `5120` | 参照画像の最大サイズ上限 (KB) |

## 5. 環境変数

| 変数名 | デフォルト | 必須 | 説明 |
| :--- | :--- | :--- | :--- |
| `SIMPLECMS_PRESET` | `blog` | いいえ | `community` または `full` で自動有効化 |

## 6. 権限一覧

| 権限キー | ロール | 適用範囲 |
| :--- | :--- | :--- |
| `moderation.review` | `moderator`, `admin` | `/_sysadmin/moderation` のキュー・差分・通報管理 |

## 7. ルート一覧

| メソッド | パス | 認証 / 権限 | 無効時の動作 |
| :--- | :--- | :--- | :--- |
| `GET/POST` | `/me/posts/*`, `/me/projects/*` | ユーザーセッション（`*.submit` + IDOR） | 一律 `404 Not Found` |
| `POST` | `/reports` | ユーザーセッション + CSRF | 一律 `404 Not Found` |
| `GET/POST` | `/_sysadmin/moderation*` | 管理セッション（`moderation.review`） | 一律 `404 Not Found` |
| `POST` | `/_sysadmin/moderation/settings` | 管理セッション（`core.settings`） | 一律 `404 Not Found` |

## 8. プライバシーと IP 保護

- 生 IP は保存せず、非公開プレビューには `X-Robots-Tag: noindex, nofollow` を付与します。
- 未承認プロジェクトはヘルスチェック対象外です。

## 9. 主な運用シナリオ

1. 投稿者が `/me/posts/new` で下書きを作成し、審査へ提出します。
2. モデレーターが `/_sysadmin/moderation` でフラグと差分を確認し、承認・修正依頼・却下を実行します。
3. 通報に対してスナップショット復元可能な操作（`hide`, `delete`, `warn`, `mute`, `ban`）を実行できます。

## 10. トラブルシューティング

- **`/me` にプロジェクト一覧が表示されない:** `constructs` モジュールが有効か確認してください。
- **直接公開で 403:** 審査に提出するか `mod_auto_trust_enabled` を有効にしてください。

## 11. 無効化および削除時のデータ保持

モジュールを無効化しても SQLite の `moderation_*` テーブルデータは削除されません。

## 12. 関連モジュール

- [`accounts`](accounts.md) | [`rbac`](rbac.md) | [`datalogs`](datalogs.md) | [`constructs`](constructs.md)
- [ACCOUNTS.md](../ACCOUNTS.md) | [EVENTS.md](../EVENTS.md)
