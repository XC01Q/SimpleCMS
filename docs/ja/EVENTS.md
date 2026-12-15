[English](../en/EVENTS.md) | [Русский](../ru/EVENTS.md) | [Français](../fr/EVENTS.md) | [Español](../es/EVENTS.md) | [Deutsch](../de/EVENTS.md) | [Українська](../uk/EVENTS.md) | [日本語](../ja/EVENTS.md)

# SimpleCMS 型付き EventBus リファレンス

`internal/eventbus` はノンブロッキングかつパニック分離された Pub/Sub により SimpleCMS モジュール間を疎結合に保ちます。型付きドメインイベントは個別トピック（例: `post.published`）と SSE ログ用 `"domain"` ストリームの双方へ配信されます。

## 型付きイベント一覧

| 定数名 | トピック | ペイロード構造体 | 発行元 | 購読者 |
| :--- | :--- | :--- | :--- | :--- |
| `EventPostSubmitted` | `post.submitted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | SSE ログ (`domain`) |
| `EventPostPublished` | `post.published` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (キャッシュ削除) |
| `EventPostUpdated` | `post.updated` | `PostEventPayload` | `datalogs` | `seo` (IndexNow), `cloudflare` (キャッシュ削除) |
| `EventPostDeleted` | `post.deleted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (キャッシュ削除) |
| `EventConstructStatusChanged` | `construct.status_changed` | `ConstructEventPayload` | `constructs` | SSE ログ / テレメトリ |
| `EventCommentCreated` | `comment.created` | `CommentEventPayload` | `comments` | `notifications`, `/comments/sse` |
| `EventReactionAdded` | `reaction.added` | `ReactionEventPayload` | `reactions` | `comments`, `notifications` |
| `EventUserRegistered` | `user.registered` | `UserEventPayload` | `community` プリセット（予定） | 通知 / 監査 |
| `EventModuleEnabled` | `module.enabled` | `ModuleEventPayload` | `module.Registry` | 管理画面 SSE ログ |
| `EventModuleDisabled` | `module.disabled` | `ModuleEventPayload` | `module.Registry` | 管理画面 SSE ログ |
| `EventPresetApplied` | `preset.applied` | `PresetEventPayload` | `module.Registry` | 管理画面 SSE ログ |
| `EventUserDeleted` | `user.deleted` | `UserEventPayload` | `accounts` | 監査 / クリーンアップ |
| `EventRoleUpdated` | `role.updated` | `RoleEventPayload` | `rbac` | 管理画面 SSE ログ |
| `EventPostApproved` | `post.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostRejected` | `post.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostChangesRequested` | `post.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectSubmitted` | `project.submitted` | `ModerationEventPayload` | `moderation` | Queue / notifications |
| `EventProjectApproved` | `project.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectRejected` | `project.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectChangesRequested` | `project.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventReportCreated` | `report.created` | `ReportEventPayload` | `moderation` / `comments` | `moderation` reports queue |
| `EventNotificationCreated` | `notification.created` | `NotificationEventPayload` | `notifications` | `/me/notifications/sse` |

## 発行と購読の方法

モジュールのバックグラウンドジョブではジェネリック関数 `PublishTyped[T]` と `SubscribeTyped[T]` を利用します。

```go
eventbus.PublishTyped(bus, eventbus.EventPostPublished, eventbus.PostEventPayload{
	PostID: post.ID,
	Slug:   post.Slug,
	Title:  post.Title,
	Lang:   post.Lang,
	Status: string(post.Status),
})

stop := eventbus.SubscribeTyped(bus, ctx, eventbus.EventPostPublished, func(evCtx context.Context, p eventbus.PostEventPayload) {
	// React asynchronously without blocking HTTP request handlers
})
defer stop()
```

## 配信およびセキュリティ保証

- **ノンブロッキング：** 購読チャネルが満杯でも HTTP リクエストを遅延させず安全に破棄します。
- **機密情報の排除：** API トークン、認証情報、Turnstile シークレット、生 IP アドレスを `Payload` に含めないでください。
- **安全な停止：** `SubscribeTyped` は `module.Registry` が管理する `context.Context` と連動し、モジュール無効化時に自動停止します。
