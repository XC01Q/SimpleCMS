[English](../en/EVENTS.md) | [Русский](../ru/EVENTS.md) | [Français](../fr/EVENTS.md) | [Español](../es/EVENTS.md) | [Deutsch](../de/EVENTS.md) | [Українська](../uk/EVENTS.md) | [日本語](../ja/EVENTS.md)

# SimpleCMS Typed EventBus Reference

`internal/eventbus` decouples SimpleCMS modules with non-blocking, panic-isolated pub/sub delivery. Typed domain events publish both to their exact topic (for example `post.published`) and to the `"domain"` aggregate topic for SSE logs and listeners.

## Typed Events Catalog

| Event Constant | Topic Name | Payload Struct | Emitted By | Subscribers |
| :--- | :--- | :--- | :--- | :--- |
| `EventPostSubmitted` | `post.submitted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | SSE logs (`domain`) |
| `EventPostPublished` | `post.published` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Cache Purge) |
| `EventPostUpdated` | `post.updated` | `PostEventPayload` | `datalogs` | `seo` (IndexNow), `cloudflare` (Cache Purge) |
| `EventPostDeleted` | `post.deleted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Cache Purge) |
| `EventConstructStatusChanged` | `construct.status_changed` | `ConstructEventPayload` | `constructs` | SSE logs / telemetry |
| `EventCommentCreated` | `comment.created` | `CommentEventPayload` | `comments` | `notifications`, `/comments/sse` |
| `EventReactionAdded` | `reaction.added` | `ReactionEventPayload` | `reactions` | `comments`, `notifications` |
| `EventUserRegistered` | `user.registered` | `UserEventPayload` | Community preset (future) | Notifications / audit |
| `EventModuleEnabled` | `module.enabled` | `ModuleEventPayload` | `module.Registry` | Admin SSE logs |
| `EventModuleDisabled` | `module.disabled` | `ModuleEventPayload` | `module.Registry` | Admin SSE logs |
| `EventPresetApplied` | `preset.applied` | `PresetEventPayload` | `module.Registry` | Admin SSE logs |
| `EventUserDeleted` | `user.deleted` | `UserEventPayload` | `accounts` | Audit / cleanup |
| `EventRoleUpdated` | `role.updated` | `RoleEventPayload` | `rbac` | Admin SSE logs |
| `EventPostApproved` | `post.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostRejected` | `post.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostChangesRequested` | `post.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectSubmitted` | `project.submitted` | `ModerationEventPayload` | `moderation` | Queue / notifications |
| `EventProjectApproved` | `project.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectRejected` | `project.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectChangesRequested` | `project.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventReportCreated` | `report.created` | `ReportEventPayload` | `moderation` / `comments` | `moderation` reports queue |
| `EventNotificationCreated` | `notification.created` | `NotificationEventPayload` | `notifications` | `/me/notifications/sse` |

## Publishing and Subscribing

Use generic helpers `PublishTyped[T]` and `SubscribeTyped[T]` so payload mismatches fail safely at compile time or drop cleanly without blocking callers:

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

## Delivery and Security Guarantees

- **Non-blocking channels:** slow or full subscriber channels drop events rather than stalling HTTP handlers.
- **Zero secrets:** never include API tokens, credentials, Turnstile secrets, or raw visitor IPs in `Payload` structs.
- **Clean shutdown:** `SubscribeTyped` returns a cancel callback and binds to the worker `context.Context` managed by `module.Registry`.
