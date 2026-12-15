[English](../en/EVENTS.md) | [Русский](../ru/EVENTS.md) | [Français](../fr/EVENTS.md) | [Español](../es/EVENTS.md) | [Deutsch](../de/EVENTS.md) | [Українська](../uk/EVENTS.md) | [日本語](../ja/EVENTS.md)

# Справочник типизированной шины событий EventBus

Пакет `internal/eventbus` связывает модули SimpleCMS без прямых зависимостей с помощью неблокирующей доставки сообщений и изоляции паник. Типизированные события публикуются в свой топик (например `post.published`) и в общий поток `"domain"` для живого SSE-терминала.

## Каталог типизированных событий

| Константа | Топик | Структура Payload | Источник | Подписчики |
| :--- | :--- | :--- | :--- | :--- |
| `EventPostSubmitted` | `post.submitted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | SSE-лог (`domain`) |
| `EventPostPublished` | `post.published` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Purge кэша) |
| `EventPostUpdated` | `post.updated` | `PostEventPayload` | `datalogs` | `seo` (IndexNow), `cloudflare` (Purge кэша) |
| `EventPostDeleted` | `post.deleted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Purge кэша) |
| `EventConstructStatusChanged` | `construct.status_changed` | `ConstructEventPayload` | `constructs` | SSE-лог / телеметрия |
| `EventCommentCreated` | `comment.created` | `CommentEventPayload` | `comments` | `notifications`, `/comments/sse` |
| `EventReactionAdded` | `reaction.added` | `ReactionEventPayload` | `reactions` | `comments`, `notifications` |
| `EventUserRegistered` | `user.registered` | `UserEventPayload` | Профиль `community` (резерв) | Уведомления / аудит |
| `EventModuleEnabled` | `module.enabled` | `ModuleEventPayload` | `module.Registry` | SSE-лог админки |
| `EventModuleDisabled` | `module.disabled` | `ModuleEventPayload` | `module.Registry` | SSE-лог админки |
| `EventPresetApplied` | `preset.applied` | `PresetEventPayload` | `module.Registry` | SSE-лог админки |
| `EventUserDeleted` | `user.deleted` | `UserEventPayload` | `accounts` | Аудит / очистка |
| `EventRoleUpdated` | `role.updated` | `RoleEventPayload` | `rbac` | SSE-лог админки |
| `EventPostApproved` | `post.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostRejected` | `post.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostChangesRequested` | `post.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectSubmitted` | `project.submitted` | `ModerationEventPayload` | `moderation` | Queue / notifications |
| `EventProjectApproved` | `project.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectRejected` | `project.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectChangesRequested` | `project.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventReportCreated` | `report.created` | `ReportEventPayload` | `moderation` / `comments` | `moderation` reports queue |
| `EventNotificationCreated` | `notification.created` | `NotificationEventPayload` | `notifications` | `/me/notifications/sse` |

## Публикация и подписка

Используйте типобезопасные функции `PublishTyped[T]` и `SubscribeTyped[T]` внутри фоновых воркеров модуля:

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

## Гарантии доставки и безопасности

- **Неблокирующие каналы:** при переполнении очереди событие отбрасывается без задержки HTTP-запросов.
- **Без секретов:** токены API, пароли, ключи Turnstile и сырые IP посетителей запрещено помещать в `Payload`.
- **Контроль жизненного цикла:** `SubscribeTyped` привязан к `context.Context` фоновой задачи и автоматически останавливается при выключении модуля.
