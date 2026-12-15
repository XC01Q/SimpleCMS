[English](../en/EVENTS.md) | [Русский](../ru/EVENTS.md) | [Français](../fr/EVENTS.md) | [Español](../es/EVENTS.md) | [Deutsch](../de/EVENTS.md) | [Українська](../uk/EVENTS.md) | [日本語](../ja/EVENTS.md)

# Referencia del EventBus tipado de SimpleCMS

`internal/eventbus` desacopla los módulos de SimpleCMS mediante mensajería pub/sub asíncrona no bloqueante. Cada evento tipado se emite en su propio tema (como `post.published`) y en el flujo agregado `"domain"`.

## Catálogo de eventos tipados

| Constante | Tema | Estructura Payload | Emisor | Suscriptores |
| :--- | :--- | :--- | :--- | :--- |
| `EventPostSubmitted` | `post.submitted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | Logs SSE (`domain`) |
| `EventPostPublished` | `post.published` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Purga caché) |
| `EventPostUpdated` | `post.updated` | `PostEventPayload` | `datalogs` | `seo` (IndexNow), `cloudflare` (Purga caché) |
| `EventPostDeleted` | `post.deleted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Purga caché) |
| `EventConstructStatusChanged` | `construct.status_changed` | `ConstructEventPayload` | `constructs` | Logs SSE / telemetría |
| `EventCommentCreated` | `comment.created` | `CommentEventPayload` | `comments` | `notifications`, `/comments/sse` |
| `EventReactionAdded` | `reaction.added` | `ReactionEventPayload` | `reactions` | `comments`, `notifications` |
| `EventUserRegistered` | `user.registered` | `UserEventPayload` | Perfil `community` (futuro) | Notificaciones / auditoría |
| `EventModuleEnabled` | `module.enabled` | `ModuleEventPayload` | `module.Registry` | Logs SSE admin |
| `EventModuleDisabled` | `module.disabled` | `ModuleEventPayload` | `module.Registry` | Logs SSE admin |
| `EventPresetApplied` | `preset.applied` | `PresetEventPayload` | `module.Registry` | Logs SSE admin |
| `EventUserDeleted` | `user.deleted` | `UserEventPayload` | `accounts` | Auditoría / limpieza |
| `EventRoleUpdated` | `role.updated` | `RoleEventPayload` | `rbac` | Logs SSE admin |
| `EventPostApproved` | `post.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostRejected` | `post.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostChangesRequested` | `post.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectSubmitted` | `project.submitted` | `ModerationEventPayload` | `moderation` | Queue / notifications |
| `EventProjectApproved` | `project.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectRejected` | `project.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectChangesRequested` | `project.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventReportCreated` | `report.created` | `ReportEventPayload` | `moderation` / `comments` | `moderation` reports queue |
| `EventNotificationCreated` | `notification.created` | `NotificationEventPayload` | `notifications` | `/me/notifications/sse` |

## Publicación y suscripción

Emplea las utilidades genéricas `PublishTyped[T]` y `SubscribeTyped[T]` desde trabajos en segundo plano:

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

## Garantías de entrega y seguridad

- **Canales no bloqueantes:** si un consumidor se satura, los eventos se descartan sin frenar HTTP.
- **Cero secretos:** nunca incluyas tokens API, contraseñas ni IP reales en `Payload`.
- **Cierre controlado:** `SubscribeTyped` se vincula al `context.Context` del módulo gestionado por `module.Registry`.
