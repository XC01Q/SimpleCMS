[English](../en/EVENTS.md) | [Русский](../ru/EVENTS.md) | [Français](../fr/EVENTS.md) | [Español](../es/EVENTS.md) | [Deutsch](../de/EVENTS.md) | [Українська](../uk/EVENTS.md) | [日本語](../ja/EVENTS.md)

# Référence du bus d'événements typé EventBus

`internal/eventbus` découple les modules SimpleCMS par publication/abonnement asynchrone sans blocage. Chaque événement typé est diffusé sur son propre sujet (comme `post.published`) et sur le flux agrégé `"domain"` pour les journaux SSE.

## Catalogue des événements typés

| Constante | Sujet | Structure Payload | Émetteur | Abonnés |
| :--- | :--- | :--- | :--- | :--- |
| `EventPostSubmitted` | `post.submitted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | Journaux SSE (`domain`) |
| `EventPostPublished` | `post.published` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Purge cache) |
| `EventPostUpdated` | `post.updated` | `PostEventPayload` | `datalogs` | `seo` (IndexNow), `cloudflare` (Purge cache) |
| `EventPostDeleted` | `post.deleted` | `PostEventPayload` | `datalogs` (`AdminHandler`) | `seo` (IndexNow), `cloudflare` (Purge cache) |
| `EventConstructStatusChanged` | `construct.status_changed` | `ConstructEventPayload` | `constructs` | Journaux SSE / télémétrie |
| `EventCommentCreated` | `comment.created` | `CommentEventPayload` | `comments` | `notifications`, `/comments/sse` |
| `EventReactionAdded` | `reaction.added` | `ReactionEventPayload` | `reactions` | `comments`, `notifications` |
| `EventUserRegistered` | `user.registered` | `UserEventPayload` | Profil `community` (futur) | Notifications / audit |
| `EventModuleEnabled` | `module.enabled` | `ModuleEventPayload` | `module.Registry` | Journaux SSE admin |
| `EventModuleDisabled` | `module.disabled` | `ModuleEventPayload` | `module.Registry` | Journaux SSE admin |
| `EventPresetApplied` | `preset.applied` | `PresetEventPayload` | `module.Registry` | Journaux SSE admin |
| `EventUserDeleted` | `user.deleted` | `UserEventPayload` | `accounts` | Audit / nettoyage |
| `EventRoleUpdated` | `role.updated` | `RoleEventPayload` | `rbac` | Journaux SSE admin |
| `EventPostApproved` | `post.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostRejected` | `post.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventPostChangesRequested` | `post.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectSubmitted` | `project.submitted` | `ModerationEventPayload` | `moderation` | Queue / notifications |
| `EventProjectApproved` | `project.approved` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectRejected` | `project.rejected` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventProjectChangesRequested` | `project.changes_requested` | `ModerationEventPayload` | `moderation` | Author status / notifications |
| `EventReportCreated` | `report.created` | `ReportEventPayload` | `moderation` / `comments` | `moderation` reports queue |
| `EventNotificationCreated` | `notification.created` | `NotificationEventPayload` | `notifications` | `/me/notifications/sse` |

## Publication et abonnement

Utilisez les helpers génériques `PublishTyped[T]` et `SubscribeTyped[T]` dans les tâches de fond des modules :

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

## Garanties de fiabilité et de sécurité

- **Canaux non bloquants :** les abonnés lents ne bloquent jamais les requêtes HTTP.
- **Zéro secret :** ne placez ni jetons API, ni secrets Turnstile, ni IP brutes dans `Payload`.
- **Arrêt propre :** `SubscribeTyped` respecte le `context.Context` géré par `module.Registry`.
