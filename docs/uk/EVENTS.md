[English](../en/EVENTS.md) | [Русский](../ru/EVENTS.md) | [Français](../fr/EVENTS.md) | [Español](../es/EVENTS.md) | [Deutsch](../de/EVENTS.md) | [Українська](../uk/EVENTS.md) | [日本語](../ja/EVENTS.md)

# Довідник типізованої шини подій EventBus

Пакет `internal/eventbus` розв'язує модулі SimpleCMS без прямих залежностей завдяки неблокуючій публікації та підписці. Типізовані події надсилаються у власний топік (наприклад `post.published`) і в спільний потік `"domain"` для SSE-журналу.

## Каталог типізованих подій

| Константа | Топік | Структура Payload | Джерело | Підписники |
| :--- | :--- | :--- | :--- | :--- |
| `EventPostSubmitted` | `post.submitted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | SSE-лог (`domain`) |
| `EventPostPublished` | `post.published` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Purge кешу) |
| `EventPostUpdated` | `post.updated` | `PostEventPayload` | `datalogs` | `seo` (IndexNow), `cloudflare` (Purge кешу) |
| `EventPostDeleted` | `post.deleted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Purge кешу) |
| `EventConstructStatusChanged` | `construct.status_changed` | `ConstructEventPayload` | `constructs` | SSE-лог / телеметрія |
| `EventCommentCreated` | `comment.created` | `CommentEventPayload` | `comments` | `notifications`, `/comments/sse` |
| `EventReactionAdded` | `reaction.added` | `ReactionEventPayload` | `reactions` | `comments`, `notifications` |
| `EventUserRegistered` | `user.registered` | `UserEventPayload` | Пресет `community` (майбутнє) | Сповіщення / аудит |
| `EventModuleEnabled` | `module.enabled` | `ModuleEventPayload` | `module.Registry` | SSE-лог адмінки |
| `EventModuleDisabled` | `module.disabled` | `ModuleEventPayload` | `module.Registry` | SSE-лог адмінки |
| `EventPresetApplied` | `preset.applied` | `PresetEventPayload` | `module.Registry` | SSE-лог адмінки |
| `EventUserDeleted` | `user.deleted` | `UserEventPayload` | `accounts` | Аудит / очищення |
| `EventRoleUpdated` | `role.updated` | `RoleEventPayload` | `rbac` | SSE-лог адмінки |
| `EventPostApproved` | `post.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostRejected` | `post.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostChangesRequested` | `post.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectSubmitted` | `project.submitted` | `ModerationEventPayload` | `moderation` | Queue / notifications |
| `EventProjectApproved` | `project.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectRejected` | `project.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectChangesRequested` | `project.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventReportCreated` | `report.created` | `ReportEventPayload` | `moderation` / `comments` | `moderation` reports queue |
| `EventNotificationCreated` | `notification.created` | `NotificationEventPayload` | `notifications` | `/me/notifications/sse` |

## Публікація та підписка

Використовуйте типізовані допоміжні функції `PublishTyped[T]` і `SubscribeTyped[T]` у фонових воркерах:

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

## Гарантії доставки та безпеки

- **Неблокуючі канали:** за переповнення буфера подія відкидається без затримки HTTP.
- **Жодних секретів:** заборонено додавати токени API, паролі, ключі Turnstile або сирі IP до `Payload`.
- **Коректне завершення:** `SubscribeTyped` зупиняється при вимкненні модуля через `context.Context`.
